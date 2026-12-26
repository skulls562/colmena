package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/mc/mctest"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/template"
)

var ctx = context.Background()

// plantJava crea un Java de mentira y devuelve su carpeta.
func plantJava(t *testing.T, major int) string {
	t.Helper()
	home, name, arch := t.TempDir(), "java", "x86_64"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if runtime.GOARCH == "arm64" {
		arch = "aarch64"
	}
	write(t, filepath.Join(home, "bin", name), "x")
	write(t, filepath.Join(home, "release"), fmt.Sprintf("JAVA_VERSION=\"%d.0.1\"\nOS_ARCH=%q\n", major, arch))
	return home
}

func write(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// resolver contesta con descargas de mentira.
type resolver struct {
	fake   *mctest.Fake
	asked  []string
	builds []string
	latest string
	broken bool
}

func (r *resolver) file(name string) versions.File {
	url, body := "https://fuente.example/"+name, "contenido de "+name
	r.fake.Set(url, []byte(body))
	sum := sha256.Sum256([]byte(body))
	return versions.File{URL: url, Algorithm: versions.SHA256, Sum: hex.EncodeToString(sum[:])}
}

func (r *resolver) ResolveBuild(_ context.Context, software, mc, build string) (versions.Release, error) {
	r.asked, r.builds = append(r.asked, mc), append(r.builds, build)
	if r.broken {
		return versions.Release{}, fault.Unavailable("sin red")
	}
	if mc == versions.Latest {
		mc = r.latest
	}
	out := versions.Release{Software: software, MCVersion: mc, Build: "77", JavaMajor: versions.JavaFor(mc), File: r.file(software + "-" + mc + ".jar")}
	if software == versions.Fabric || software == versions.Quilt {
		vanilla := r.file("vanilla-" + mc + ".jar")
		out.Vanilla = &vanilla
	}
	if software == versions.Vanilla && versions.Compare(mc, "1.16.5") <= 0 {
		log := r.file("log.xml")
		out.LogConfig = &log
	}
	return out, nil
}

// machine finge lanzar programas: anota lo pedido y deja los archivos que dejaría un instalador.
type machine struct {
	specs  []isolate.Spec
	leaves []string
	code   int
	says   string
	hang   bool
	err    error
}

func (m *machine) Name() string { return "prueba" }

func (m *machine) Confinement() isolate.Confinement { return isolate.Confinement{} }

func (m *machine) Start(s isolate.Spec) (isolate.Process, error) {
	if m.err != nil {
		return nil, m.err
	}
	m.specs = append(m.specs, s)
	for _, name := range m.leaves {
		full := filepath.Join(s.Dir, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o755), os.WriteFile(full, nil, 0o600)); err != nil {
			return nil, err
		}
	}
	p := &process{output: io.NopCloser(strings.NewReader(m.says)), code: m.code, done: make(chan struct{})}
	if !m.hang {
		close(p.done)
	}
	return p, nil
}

type process struct {
	output io.ReadCloser
	code   int
	done   chan struct{}
}

func (p *process) PID() int                      { return 1 }
func (p *process) Stdin() io.Writer              { return io.Discard }
func (p *process) Output() io.ReadCloser         { return p.output }
func (p *process) Wait() int                     { <-p.done; return p.code }
func (p *process) Interrupt() error              { return nil }
func (p *process) Kill() error                   { close(p.done); return nil }
func (p *process) Usage() (isolate.Usage, error) { return isolate.Usage{}, nil }
func (p *process) Warnings() []string            { return nil }
func (p *process) OutOfMemory() bool             { return false }
func (p *process) Close() error                  { return nil }

type fixture struct {
	t        *testing.T
	dir      string
	resolver *resolver
	machine  *machine
	in       *install.Installer
	javas    []string
	params   map[string]string
	limits   template.Limits
	steps    []string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	fake := mctest.New(t)
	f := &fixture{
		t: t, dir: t.TempDir(), resolver: &resolver{fake: fake, latest: "26.3"}, machine: &machine{},
		in: install.New(fake.Client(), "Colmena/prueba"), javas: []string{plantJava(t, 8), plantJava(t, 17), plantJava(t, 21), plantJava(t, 25)},
		params: map[string]string{
			"software": "paper", "mc_version": "26.3", "eula": "true", "port": "25570", "ram_mb": "2048", "motd": "Hola ñandú",
			"max_players": "10", "difficulty": "hard", "gamemode": "creative", "online_mode": "true", "jvm_profile": "recommended", "jvm_args": "",
		},
	}
	f.in.Register(template.MinecraftServer, &Provider{Versions: f.resolver, Isolator: f.machine, Java: java.New(java.Options{
		Dir: filepath.Join(t.TempDir(), "runtimes"), Homes: func() []string { return f.javas }, Installer: f.in,
		Feed: feed.New(feed.Options{CacheDir: t.TempDir(), HTTP: fake.Client(), Sleep: func(context.Context, time.Duration) error { return nil }}),
	})})
	return f
}

func (f *fixture) set(pairs ...string) *fixture {
	f.params = maps.Clone(f.params)
	for i := 0; i < len(pairs); i += 2 {
		f.params[pairs[i]] = pairs[i+1]
	}
	return f
}

func (f *fixture) template() (*template.Template, template.Context) {
	step := template.Step{Provider: &template.Provider{Name: template.MinecraftServer, Params: f.params}}
	return &template.Template{ID: "mc", Install: []template.Step{step}}, template.Context{InstanceID: "i1", Limits: f.limits}
}

func (f *fixture) install() error {
	tpl, c := f.template()
	f.steps = nil
	return f.in.Run(ctx, f.dir, tpl, c, func(s string) { f.steps = append(f.steps, s) })
}

func (f *fixture) prepare() (install.Command, error) {
	tpl, c := f.template()
	return f.in.Prepare(f.dir, tpl, c)
}

func (f *fixture) read(name string) string {
	data, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		return ""
	}
	return string(data)
}

func (f *fixture) lock() Installed {
	f.t.Helper()
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		f.t.Fatal(err)
	}
	defer root.Close()
	l, err := ReadLock(root)
	if err != nil {
		f.t.Fatal(err)
	}
	return l
}

func (f *fixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func TestInstallAndPreparePaper(t *testing.T) {
	f := setup(t)
	f.must(f.install())
	if want := []string{"Buscando Paper", "Descargando servidor"}; !slices.Equal(f.steps, want) {
		t.Errorf("avance %q", f.steps)
	}
	if f.read(serverJar) != "contenido de paper-26.3.jar" || !strings.Contains(f.read(eulaFile), "eula=true") {
		t.Error("faltan archivos")
	}
	if l := f.lock(); l.Software != "paper" || l.MCVersion != "26.3" || l.Build != "77" || l.JavaMajor != 25 || l.Launch.Jar != serverJar {
		t.Errorf("%+v", l)
	}
	props := f.read("server.properties")
	for _, want := range []string{"server-port=25570", `motd=Hola \u00f1and\u00fa`, "max-players=10", "difficulty=hard", "gamemode=creative", "online-mode=true"} {
		if !strings.Contains(props, want+"\n") {
			t.Errorf("falta %s en\n%s", want, props)
		}
	}
	cmd, err := f.prepare()
	f.must(err)
	if !strings.HasPrefix(cmd.Path, f.javas[3]) {
		t.Errorf("debe usar Java 25: %s", cmd.Path)
	}
	if n := len(cmd.Args); !slices.Contains(cmd.Args, "-Xmx2048M") || !slices.Equal(cmd.Args[n-3:], []string{"-jar", serverJar, "--nogui"}) {
		t.Errorf("%q", cmd.Args)
	}
	if len(f.machine.specs) != 0 {
		t.Error("Paper no necesita instalador")
	}
}

func TestLoaders(t *testing.T) {
	neo, forge := "libraries/net/neoforged/neoforge/77/", "libraries/net/minecraftforge/forge/1.20.1-77/"
	for _, c := range []struct {
		software, mc string
		leaves       []string
		args         []string
		installJava  int // índice en javas
		launch       string
	}{
		{"fabric", "26.3", []string{"fabric-server-launch.jar"}, []string{"server", "-dir", ".", "-mcversion", "26.3", "-loader", "77"}, 3, "-jar fabric-server-launch.jar --nogui"},
		{"quilt", "1.16.5", []string{"quilt-server-launch.jar"}, []string{"install", "server", "1.16.5", "77", "--install-dir=."}, 1, "-jar quilt-server-launch.jar --nogui"},
		{"neoforge", "1.21.1", []string{neo + "win_args.txt", neo + "unix_args.txt"}, []string{"--installServer"}, 2, "@" + neo + argsFile(runtime.GOOS) + " --nogui"},
		{"forge", "1.20.1", []string{forge + "win_args.txt", forge + "unix_args.txt"}, []string{"--installServer"}, 1, "@" + forge + argsFile(runtime.GOOS) + " --nogui"},
		{"forge", "1.12.2", []string{"forge-1.12.2-77.jar"}, []string{"--installServer"}, 0, "-jar forge-1.12.2-77.jar nogui"},
	} {
		f := setup(t).set("software", c.software, "mc_version", c.mc)
		f.machine.leaves = c.leaves
		if err := f.install(); err != nil {
			t.Errorf("%s: %v", c.software, err)
			continue
		}
		spec := f.machine.specs[0]
		jar := slices.Index(spec.Args, "-jar")
		if spec.ID != "i1" || spec.Dir != f.dir || spec.Args[jar+1] != installJar || !slices.Equal(spec.Args[jar+2:], c.args) {
			t.Errorf("%s: instalador %+v", c.software, spec)
		}
		if !strings.HasPrefix(spec.Command, f.javas[c.installJava]) {
			t.Errorf("%s: el instalador usó %s", c.software, spec.Command)
		}
		if f.read(installJar) != "" {
			t.Errorf("%s: dejó el instalador", c.software)
		}
		if hasVanilla := f.read(serverJar) == "contenido de vanilla-"+c.mc+".jar"; hasVanilla != (c.software == "fabric" || c.software == "quilt") {
			t.Errorf("%s: server.jar = %q", c.software, f.read(serverJar))
		}
		cmd, err := f.prepare()
		f.must(err)
		if line := strings.Join(cmd.Args, " "); !strings.HasSuffix(line, " "+c.launch) {
			t.Errorf("%s: %s", c.software, line)
		}
	}
}

func TestInstallerFailures(t *testing.T) {
	f := setup(t).set("software", "fabric")
	if err := f.install(); err == nil || !strings.Contains(err.Error(), "no dejó el servidor") {
		t.Errorf("no dejó nada: %v", err)
	}
	f.machine.code, f.machine.says = 3, "línea 1\nError: sin red\n"
	if err := f.install(); err == nil || !strings.Contains(err.Error(), "código 3") || !strings.Contains(err.Error(), "sin red") {
		t.Errorf("%v", err)
	}
	f.machine.err = errors.New("no se puede lanzar")
	if err := f.install(); !errors.Is(err, f.machine.err) {
		t.Errorf("%v", err)
	}
	f.machine.err, f.machine.hang = nil, true
	tpl, c := f.template()
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if err := f.in.Run(short, f.dir, tpl, c, func(string) {}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("colgado: %v", err)
	}
	if _, err := f.prepare(); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("a medias no se puede encender: %v", err)
	}
}

// Sin aceptar el EULA no se descarga ni se escribe nada.
func TestEULAIsRequired(t *testing.T) {
	for _, value := range []string{"false", "", "TRUE", "1"} {
		f := setup(t).set("eula", value)
		if err := f.install(); !fault.Is(err, fault.KindInvalid) || !strings.Contains(err.Error(), "EULA") {
			t.Errorf("%q: %v", value, err)
		}
		if _, err := f.prepare(); err == nil {
			t.Errorf("%q: no debe encender", value)
		}
		if left, _ := os.ReadDir(f.dir); len(left) != 0 || len(f.resolver.asked) != 0 {
			t.Errorf("%q: %v", value, left)
		}
	}
}

func TestBadParams(t *testing.T) {
	for _, pair := range [][]string{{"software", "spigot"}, {"software", "velocity"}, {"ram_mb", "100"}, {"ram_mb", "x"}} {
		f := setup(t).set(pair...)
		if err := f.install(); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("%v: %v", pair, err)
		}
	}
	f := setup(t)
	f.must(f.install())
	for _, pair := range [][]string{{"jvm_profile", "x"}, {"jvm_profile", "advanced", "jvm_args", "-javaagent:x"}} {
		if _, err := f.set(pair...).prepare(); err == nil {
			t.Errorf("%v: debía rechazarse", pair)
		}
	}
	if cmd, err := f.set("jvm_profile", "advanced", "jvm_args", "-XX:+UseZGC").prepare(); err != nil || !slices.Contains(cmd.Args, "-XX:+UseZGC") {
		t.Errorf("%v, %v", cmd, err)
	}
	f.resolver.broken = true
	if err := f.install(); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("%v", err)
	}
	f.javas = nil
	if _, err := f.set("jvm_profile", "").prepare(); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "falta Java 25") {
		t.Errorf("%v", err)
	}
}

// «latest» no puede actualizar un mundo por sorpresa al reinstalar, y bajar de versión lo rompería.
func TestVersionChanges(t *testing.T) {
	f := setup(t).set("mc_version", "latest")
	f.must(f.install())
	f.resolver.latest = "26.4.1"
	f.must(f.install())
	if got := f.lock().MCVersion; got != "26.3" {
		t.Errorf("reinstalar pasó a %s", got)
	}
	f.must(f.set("mc_version", "26.4.1").install())
	if got := f.lock().MCVersion; got != "26.4.1" {
		t.Errorf("pedir una versión concreta sí actualiza: %s", got)
	}
	f.must(f.set("mc_version", "26.3").install()) // aún no hay mundo
	f.must(f.set("mc_version", "26.4.1").install())
	write(t, filepath.Join(f.dir, "world", "level.dat"), "x")
	if err := f.set("mc_version", "26.3").install(); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "estropearía") {
		t.Errorf("%v", err)
	}
	if got := f.lock().MCVersion; got != "26.4.1" {
		t.Errorf("el rechazo no debe tocar nada: %s", got)
	}
}

// Los ajustes de la plantilla se escriben al cambiar; lo que se edite en el archivo se respeta.
func TestPropertiesAreNotOverwritten(t *testing.T) {
	f := setup(t)
	f.must(f.install())
	path := filepath.Join(f.dir, "server.properties")
	edited := strings.NewReplacer("difficulty=hard", "difficulty=peaceful", "server-port=25570", "server-port=1").Replace(f.read("server.properties"))
	write(t, path, "# mío\n"+edited+"otro=1\n")
	if _, err := f.prepare(); err != nil {
		t.Fatal(err)
	}
	got := f.read("server.properties")
	for _, want := range []string{"# mío\n", "difficulty=peaceful\n", "otro=1\n", "server-port=25570\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en\n%s", want, got)
		}
	}
	if _, err := f.set("difficulty", "easy").prepare(); err != nil {
		t.Fatal(err)
	}
	if got := f.read("server.properties"); !strings.Contains(got, "difficulty=easy\n") {
		t.Errorf("un cambio en la instancia sí se aplica:\n%s", got)
	}
	f = setup(t).set("software", "vanilla", "mc_version", "1.12.2")
	f.must(f.install())
	if got := f.read("server.properties"); !strings.Contains(got, "difficulty=3\n") || !strings.Contains(got, "gamemode=1\n") {
		t.Errorf("antes de 1.14 eran números:\n%s", got)
	}
}

func TestLog4Shell(t *testing.T) {
	for mc, want := range map[string]string{
		"1.12.2": "-Dlog4j.configurationFile=" + logConfig, "1.17.1": "-Dlog4j2.formatMsgNoLookups=true", "1.18": "-Dlog4j2.formatMsgNoLookups=true", "1.18.1": "", "26.3": "",
	} {
		f := setup(t).set("software", "vanilla", "mc_version", mc)
		f.javas = append(f.javas, plantJava(t, 16))
		f.must(f.install())
		cmd, err := f.prepare()
		f.must(err)
		line := strings.Join(cmd.Args, " ")
		if (want == "") == strings.Contains(line, "log4j") || !strings.Contains(line, want) {
			t.Errorf("%s: %s", mc, line)
		}
	}
}

func TestMemoryLimit(t *testing.T) {
	f := setup(t)
	f.must(f.install())
	f.limits.RAMMB = 2048
	if cmd, err := f.prepare(); err != nil || !slices.Contains(cmd.Args, "-Xmx1536M") {
		t.Errorf("debe caber en el límite: %v, %v", cmd.Args, err)
	}
	f.limits.RAMMB = 512
	if _, err := f.prepare(); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
}

// Quien edita archivos puede tocar el de lo instalado: nada de lo que ponga sale de la carpeta.
func TestLockIsChecked(t *testing.T) {
	const good = `{"schema":1,"minecraft":{"software":"paper","mc_version":"26.3","build":"1","java_major":25,"launch":{"jar":"server.jar"}}}`
	f := setup(t)
	path := filepath.Join(f.dir, LockFile)
	write(t, path, good)
	if _, err := f.prepare(); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{
		{`"schema":1`, `"schema":2`}, {`"paper"`, `"otro"`}, {`"26.3"`, `"26.3-rc"`}, {`25`, `0`}, {`server.jar`, `../fuera.jar`}, {`server.jar`, `/abs.jar`},
		{`server.jar`, ``}, {`server.jar`, `@evil.txt`}, {`"jar":"server.jar"`, `"jar":"server.jar","args_dir":"x"`},
		{`"jar":"server.jar"`, `"args_dir":"../x"`}, {`"jar":"server.jar"`, `"args_dir":"evil"`},
		{`"jar":"server.jar"`, `"jar":"server.jar","log_config":"C:/x"`}, {`"jar":"server.jar"`, `"jar":"server.jar","log_config":"otro.xml"`},
		{good, `roto`}, {good, strings.Repeat(" ", maxFile+1)},
	} {
		write(t, path, strings.Replace(good, c[0], c[1], 1))
		if cmd, err := f.prepare(); err == nil || !strings.Contains(err.Error(), "dañado") {
			t.Errorf("%.60s: %+v, %v", c[1], cmd, err)
		}
	}
	// En Forge/NeoForge tampoco vale un args_dir distinto al esperado ni un @argfile con banderas bloqueadas.
	forgeLock := `{"schema":1,"minecraft":{"software":"forge","mc_version":"1.20.1","build":"77","java_major":17,"launch":{"args_dir":"libraries/net/minecraftforge/forge/1.20.1-77"}}}`
	write(t, path, strings.Replace(forgeLock, "libraries/net/minecraftforge/forge/1.20.1-77", "propio", 1))
	if cmd, err := f.prepare(); err == nil || !strings.Contains(err.Error(), "dañado") {
		t.Errorf("args_dir arbitrario en Forge: %+v, %v", cmd, err)
	}
	write(t, path, forgeLock)
	argFile := filepath.Join(f.dir, "libraries", "net", "minecraftforge", "forge", "1.20.1-77", argsFile(runtime.GOOS))
	for _, bad := range []string{"-XX:OnError=calc", "-javaagent:malo.jar", "-Xmx99G", "@otro.txt"} {
		write(t, argFile, "-Djava.net.preferIPv6Addresses=system\n"+bad+"\n")
		if cmd, err := f.prepare(); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("argfile con %s: %+v, %v", bad, cmd, err)
		}
	}
	write(t, argFile, "-Djava.net.preferIPv6Addresses=system\n--add-modules\nALL-MODULE-PATH\n")
	if _, err := f.prepare(); err != nil {
		t.Errorf("argfile legítimo: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := f.prepare(); err == nil {
		t.Error("una carpeta con ese nombre")
	}
}

// Un archivo gigante en la carpeta (puede ser hueco y no ocupar nada) no agota la memoria.
func TestHugeFilesAreNotRead(t *testing.T) {
	for _, name := range []string{"server.properties", eulaFile, LockFile, "whitelist.json"} {
		f := setup(t)
		f.must(f.install())
		if err := os.WriteFile(filepath.Join(f.dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(filepath.Join(f.dir, name), 3<<30); err != nil {
			t.Skipf("este disco no admite archivos huecos: %v", err)
		}
		_, err := f.prepare()
		if fails := name == "server.properties" || name == LockFile; (err != nil) != fails {
			t.Errorf("%s: %v", name, err)
		}
		i := &Inspector{Java: java.New(java.Options{Homes: func() []string { return f.javas }})}
		if _, err := i.Preflight(ctx, Describe(f.dir, false, f.params, f.limits), false); (err != nil) != (name == "server.properties") {
			t.Errorf("%s: comprobación %v", name, err)
		}
	}
}

func TestReplaceSurvivesLeftovers(t *testing.T) {
	f := setup(t)
	write(t, filepath.Join(f.dir, LockFile+".nuevo"), "resto de un corte")
	f.must(f.install())
	if left, _ := filepath.Glob(filepath.Join(f.dir, "*.nuevo")); len(left) != 0 {
		t.Errorf("%v", left)
	}
}

func TestInstallUsesTheChosenLoader(t *testing.T) {
	f := setup(t).set("software", "fabric", "loader_version", "0.19.5")
	f.machine.leaves = []string{"fabric-server-launch.jar"}
	f.must(f.install())
	if got := f.resolver.builds; len(got) != 1 || got[0] != "0.19.5" {
		t.Errorf("%q", got)
	}
}
