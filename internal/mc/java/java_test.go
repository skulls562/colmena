package java

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/mctest"
)

var ctx = context.Background()

func release(version, arch string) string {
	return fmt.Sprintf("JAVA_VERSION=%q\nOS_ARCH=%q\nOTRA COSA\n", version, arch)
}

func ownArch() string {
	if runtime.GOARCH == "arm64" {
		return "aarch64"
	}
	return "x86_64"
}

// plant crea un Java de mentira en dir, con el archivo release en releaseDir.
func plant(t *testing.T, dir, releaseDir, content string) {
	t.Helper()
	for name, body := range map[string]string{executable(dir): "x", filepath.Join(releaseDir, "release"): content} {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInspect(t *testing.T) {
	if got := map[string]int{"21.0.12.1": 21, "1.8.0_481": 8, "25": 25, "17-ea": 17, "": 0, "x": 0}; true {
		for version, want := range got {
			if majorOf(version) != want {
				t.Errorf("%q → %d", version, majorOf(version))
			}
		}
	}
	base := t.TempDir()
	plant(t, filepath.Join(base, "normal"), filepath.Join(base, "normal"), release("21.0.1", ownArch()))
	plant(t, filepath.Join(base, "mac/Contents/Home"), filepath.Join(base, "mac/Contents/Home"), release("17.0.1", ownArch()))
	plant(t, filepath.Join(base, "jdk8/jre"), filepath.Join(base, "jdk8"), release("1.8.0_481", ownArch()))
	plant(t, filepath.Join(base, "32bits"), filepath.Join(base, "32bits"), release("1.8.0_481", "i586"))
	plant(t, filepath.Join(base, "openj9"), filepath.Join(base, "openj9"), release("21.0.1", ownArch())+"JVM_VARIANT=\"Openj9\"\n")
	for dir, want := range map[string]int{"normal": 21, "mac": 17, "jdk8/jre": 8, "32bits": 0, "openj9": 0, "nada": 0} {
		r, ok := inspect(filepath.Join(base, dir))
		if ok != (want != 0) || r.Major != want {
			t.Errorf("%s: %+v", dir, r)
		}
	}
}

func TestSystemHomes(t *testing.T) {
	home := t.TempDir()
	plant(t, home, home, release("21.0.1", ownArch()))
	t.Setenv("JAVA_HOME", home)
	t.Setenv("PATH", filepath.Join(home, "bin"))
	homes := systemHomes()
	if len(homes) < 2 || homes[0] != home {
		t.Fatalf("%v", homes)
	}
	if r, ok := inspect(homes[1]); !ok || r.Major != 21 {
		t.Errorf("el del PATH: %s", homes[1])
	}
	t.Setenv("JAVA_HOME", "relativa")
	if slices.Contains(systemHomes(), "relativa") {
		t.Error("una ruta relativa depende de dónde se arranque")
	}
}

// pack crea la descarga de un Java de mentira, con un enlace como los de verdad en Linux.
func pack(t *testing.T, version string, extra ...string) (name string, data []byte) {
	t.Helper()
	files := map[string]string{"jdk-x/release": release(version, ownArch()), filepath.ToSlash(executable("jdk-x")): "#!programa"}
	for _, e := range extra {
		files[e] = "x"
	}
	var b bytes.Buffer
	if runtime.GOOS == "windows" {
		w := zip.NewWriter(&b)
		for n, body := range files {
			f, err := w.Create(n)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = f.Write([]byte(body))
		}
		_ = w.Close()
		return "java.zip", b.Bytes()
	}
	gz := gzip.NewWriter(&b)
	w := tar.NewWriter(gz)
	for n, body := range files {
		_ = w.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = w.Write([]byte(body))
	}
	_ = w.WriteHeader(&tar.Header{Name: "jdk-x/legal/LICENSE", Linkname: "../release", Typeflag: tar.TypeSymlink})
	_, _ = w.Close(), gz.Close()
	return "java.tar.gz", b.Bytes()
}

type fixture struct {
	*Manager
	fake  *mctest.Fake
	steps []string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	fake := mctest.New(t)
	return &fixture{fake: fake, Manager: New(Options{
		Dir: filepath.Join(t.TempDir(), "runtimes"), Homes: func() []string { return nil },
		Feed:      feed.New(feed.Options{CacheDir: t.TempDir(), HTTP: fake.Client()}),
		Installer: install.New(fake.Client(), "Colmena/prueba"),
	})}
}

func (f *fixture) step(s string) { f.steps = append(f.steps, s) }

// publish anuncia una descarga en la API de mentira.
func (f *fixture) publish(major int, kind, link, name string, data []byte) {
	goos, _, _ := platform()
	sum := sha256.Sum256(data)
	body, _ := json.Marshal([]map[string]any{{"binary": map[string]any{"package": map[string]any{
		"link": link, "name": name, "size": len(data), "checksum": hex.EncodeToString(sum[:]),
	}}}})
	f.fake.Set(fmt.Sprintf("%s%d/hotspot-%s-%s", adoptium, major, kind, goos), body)
	f.fake.Set(link, data)
}

func TestEnsureDownloadsOnce(t *testing.T) {
	f := setup(t)
	name, data := pack(t, "21.0.13")
	f.publish(21, "jre", downloads+"x/"+name, name, data)
	// Lo que quedó de un intento cortado no estorba.
	if err := os.MkdirAll(filepath.Join(f.Dir, tmpPrefix+"21", "java", "resto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.Dir, folder+"21", "a medias"), 0o755); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if r, err := f.Ensure(ctx, 21, func(string) {}); err != nil || r.Major != 21 || !r.Managed {
				t.Errorf("%+v, %v", r, err)
			}
		})
	}
	wg.Wait()
	if n := len(f.fake.Hits()); n != 2 {
		t.Errorf("cuatro a la vez deben descargar una sola vez: %v", f.fake.Hits())
	}
	if left, _ := os.ReadDir(f.Dir); len(left) != 1 {
		t.Errorf("dejó restos: %v", left)
	}
	if info, err := os.Stat(executable(f.managed(21))); err != nil || (runtime.GOOS != "windows" && info.Mode()&0o100 == 0) {
		t.Errorf("no se puede ejecutar: %v, %v", info, err)
	}
	if r, err := f.Ensure(ctx, 21, f.step); err != nil || len(f.steps) != 0 {
		t.Errorf("%+v %v: ya estaba", r, err)
	}
}

func TestEnsurePrefersInstalled(t *testing.T) {
	f := setup(t)
	home := t.TempDir()
	plant(t, home, home, release("17.0.1", ownArch()))
	f.Homes = func() []string { return []string{"no-existe", home} }
	if r, err := f.Ensure(ctx, 17, f.step); err != nil || r.Home != home || r.Managed || len(f.fake.Hits()) != 0 {
		t.Errorf("%+v, %v", r, err)
	}
	if _, ok := f.Find(21); ok {
		t.Error("un 17 no sirve cuando se pide un 21")
	}
}

func TestEnsureFallsBackToJDK(t *testing.T) {
	f := setup(t)
	name, data := pack(t, "16.0.2")
	f.publish(16, "jdk", downloads+"x/"+name, name, data)
	if r, err := f.Ensure(ctx, 16, f.step); err != nil || r.Major != 16 {
		t.Errorf("%+v, %v", r, err)
	}
	if want := []string{"Descargando Java 16", "Instalando Java 16"}; !slices.Equal(f.steps, want) {
		t.Errorf("avance %q", f.steps)
	}
}

func TestEnsureRejects(t *testing.T) {
	good, data := pack(t, "21.0.13")
	_, two := pack(t, "21.0.13", "otra/cosa")
	_, other := pack(t, "17.0.1")
	_, escape := pack(t, "21.0.13", "../../fuera")
	for _, c := range []struct {
		why, link, name string
		data            []byte
		want            string
	}{
		{"otro sitio", "https://malo.example/adoptium/x.zip", good, data, "no publica Java 21"},
		{"formato", downloads + "x.msi", "x.msi", data, "formato"},
		{"contenido", downloads + "x/" + good, good, two, "contenido esperado"},
		{"otra versión", downloads + "x/" + good, good, other, "no funciona"},
		{"se sale", downloads + "x/" + good, good, escape, "no permitida"},
		{"dañada", downloads + "x/" + good, good, []byte("roto"), "dañado"},
	} {
		f := setup(t)
		f.publish(21, "jre", c.link, c.name, c.data)
		f.publish(21, "jdk", "https://malo.example/x", c.name, c.data)
		if r, err := f.Ensure(ctx, 21, f.step); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %+v, %v", c.why, r, err)
		}
	}
	f := setup(t)
	f.publish(21, "jre", downloads+"x/"+good, good, data)
	f.fake.Set(downloads+"x/"+good, []byte("cambiado"))
	if _, err := f.Ensure(ctx, 21, f.step); err == nil || !strings.Contains(err.Error(), "huella") {
		t.Errorf("huella: %v", err)
	}
	f.fake.Fail(http.StatusForbidden)
	if _, err := f.Ensure(ctx, 8, f.step); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("sin red: %v", err)
	}
}

func TestNotPublished(t *testing.T) {
	for arch, want := range map[string]string{"aarch64": "Apple Silicon", "x64": "para este equipo"} {
		err := notPublished(8, "mac", arch)
		if !fault.Is(err, fault.KindUnavailable) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", arch, err)
		}
	}
}

// Con las respuestas reales guardadas, cada versión que pide Minecraft tiene descarga.
func TestAvailable(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOARCH != "amd64" {
		t.Skip("solo se guardaron las respuestas de Windows y Linux x64")
	}
	f := setup(t)
	for _, major := range []int{8, 16, 21, 25} {
		if err := f.Available(ctx, major); err != nil {
			t.Errorf("Java %d: %v", major, err)
		}
	}
	if err := f.Available(ctx, 99); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("Java 99: %v", err)
	}
}

func TestFlags(t *testing.T) {
	has := func(flags []string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !slices.Contains(flags, w) {
				t.Errorf("falta %s en %v", w, flags)
			}
		}
	}
	small, err := Flags("", "", 21, 2048)
	if err != nil {
		t.Fatal(err)
	}
	has(small, "-Xms2048M", "-Xmx2048M", "-XX:+UseG1GC", "-Dfile.encoding=UTF-8", "-Dstdout.encoding=UTF-8")
	if slices.Contains(small, "-XX:+AlwaysPreTouch") || slices.Contains(small, "-XX:+UseCompactObjectHeaders") {
		t.Errorf("con 2 GB y Java 21 sobran opciones: %v", small)
	}
	medium, _ := Flags(Recommended, "", 25, 4096)
	has(medium, "-XX:+AlwaysPreTouch", "-XX:G1HeapRegionSize=8M", "-XX:G1NewSizePercent=30", "-XX:+UseCompactObjectHeaders")
	large, _ := Flags(Recommended, "", 8, 16384)
	has(large, "-XX:G1HeapRegionSize=16M", "-XX:G1NewSizePercent=40", "-Dsun.stdout.encoding=UTF-8")
	own, err := Flags(Advanced, " -XX:+UseZGC  -Xss2M -Dpaper.x=1 ", 25, 8192)
	if err != nil {
		t.Fatal(err)
	}
	has(own, "-Xmx8192M", "-XX:+UseZGC", "-Xss2M", "-Dpaper.x=1")
	if slices.Contains(own, "-XX:+UseG1GC") {
		t.Error("el perfil avanzado no mezcla las recomendadas")
	}
	if _, err := Flags("turbo", "", 25, 1024); err == nil {
		t.Error("perfil desconocido")
	}
}

func TestExtraIsClosed(t *testing.T) {
	for _, good := range []string{"", "-XX:+UseZGC", "-XX:MaxGCPauseMillis=100", "-Dfoo", "-Dfml.queryResult=confirm", "-Xmn512M", "--add-modules=jdk.incubator.vector", "--enable-native-access=ALL-UNNAMED"} {
		if _, err := ParseExtra(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, bad := range []string{
		"-Xmx9G", "-Xms1G", "-jar x.jar", "@opciones.txt", "-javaagent:x.jar", "-agentlib:jdwp=server=y", "-cp x", "-classpath x",
		"-XX:OnOutOfMemoryError=calc", "-XX:OnError=calc", "-XX:Flags=x", "-XX:VMOptionsFile=x", "-XX:HeapDumpPath=x", "-XX:MaxHeapSize=9g",
		"-XX:MaxRAMPercentage=90", "-XX:ErrorFile=x", "-XX:+EnableDynamicAgentLoading", "-Dcom.sun.management.jmxremote.port=9999", "-Djava.security.manager",
		"-Dlog4j.configurationFile=x", "-Dfile.encoding=x", "-Dx=a/b", `-Dx=a\b`, `-Dx="a"`, "nogui", "-Dx=$(calc)", "-Dx=a;b", "--add-exports=x",
	} {
		if _, err := ParseExtra("-XX:+UseZGC " + bad); err == nil {
			t.Errorf("%q debía rechazarse", bad)
		}
	}
}

func TestCheckArgFile(t *testing.T) {
	good := `
# opciones de Forge / NeoForge
-Djava.net.preferIPv6Addresses=system
-DignoreList=bootstraplauncher,securejarhandler,forge-1.20.1-47.4.32.jar
-DlibraryDirectory=libraries
-p
libraries/cpw/mods/bootstraplauncher/1.1.2/bootstraplauncher-1.1.2.jar:libraries/other.jar
--add-modules
ALL-MODULE-PATH
--add-opens
java.base/java.util.jar=cpw.mods.securejarhandler
--add-exports
jdk.naming.dns/com.sun.jndi.dns=java.naming
cpw.mods.bootstraplauncher.BootstrapLauncher
--launchTarget
forgeserver
`
	if err := CheckArgFile([]byte(good)); err != nil {
		t.Fatalf("argfile legítimo rechazado: %v", err)
	}
	for _, bad := range []string{
		"-XX:OnError=calc",
		`"-XX:OnOutOfMemoryError=calc"`,
		`'-javaagent:evil.jar'`,
		"-XX:\"Flags\"=x",
		"\"-XX:On\\\n  Error=calc\"",
		"-Xmx16G",
		"-Xms4G",
		"@otro.txt",
		`"@otro.txt"`,
		"-agentlib:jdwp=server=y",
		"-agentpath:/tmp/a.so",
		"-Xdebug",
		"-Xrunjdwp:transport=dt_socket",
		"-Xbootclasspath/a:evil.jar",
		"-Xlog:all:file=pwn.txt",
		"-Dcom.sun.management.jmxremote.port=9999",
		"-Djava.security.manager",
		"-Dlog4j.configurationFile=evil.xml",
		`"sin cerrar`,
		"a\x00b",
	} {
		if err := CheckArgFile([]byte(good + "\n" + bad + "\n")); err == nil {
			t.Errorf("%q debía rechazarse", bad)
		}
	}
}

func TestMemory(t *testing.T) {
	for _, heap := range []int{1024, 2048, 4096, 16384} {
		if got := HeapFor(Footprint(heap)); got != heap {
			t.Errorf("HeapFor(Footprint(%d)) = %d", heap, got)
		}
	}
	for _, c := range []struct {
		mods  bool
		total int
		want  int
	}{{false, 0, 3072}, {false, 16384, 3072}, {true, 16384, 6144}, {true, 8192, 3584}, {false, 4096, 1536}, {false, 2048, 1024}} {
		if got := Suggest(c.mods, c.total); got != c.want {
			t.Errorf("Suggest(%v, %d) = %d; quería %d", c.mods, c.total, got, c.want)
		}
	}
}
