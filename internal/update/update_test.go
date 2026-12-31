package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aead.dev/minisign"
)

const (
	fakeVersionEnv = "COLMENA_PRUEBA_VERSION" // lo que dice ser la Colmena de mentira
	fakeRemoveEnv  = "COLMENA_PRUEBA_BORRAR"  // borra este archivo ya instalada y falla (prueba restore)
	fakeWaitArg    = "esperar"                // se queda abierta hasta que le cierren la entrada
)

// TestMain convierte al propio programa de pruebas en la Colmena que se descarga.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "version" && os.Args[2] == "--check" {
		if rm := os.Getenv(fakeRemoveEnv); rm != "" && !strings.Contains(os.Args[0], stagePrefix) {
			_ = os.Remove(rm)
			os.Exit(1)
		}
		// «vieja,nueva» contesta distinto según el nombre con el que se ejecuta: permite fallar solo ya instalada.
		staged, installed, two := strings.Cut(os.Getenv(fakeVersionEnv), ",")
		if two && !strings.Contains(os.Args[0], stagePrefix) {
			staged = installed
		}
		if staged == "" {
			os.Exit(1)
		}
		fmt.Println(VersionLine(staged))
		os.Exit(0)
	}
	if len(os.Args) == 2 && os.Args[1] == fakeWaitArg {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// testKey es una clave de usar y tirar: se crea en memoria en cada ejecución.
var testKey = sync.OnceValues(func() (minisign.PublicKey, minisign.PrivateKey) {
	public, private, err := minisign.GenerateKey(nil)
	if err != nil {
		panic(err)
	}
	return public, private
})

func keyText(t *testing.T, key minisign.PublicKey) string {
	t.Helper()
	text, err := key.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// github contesta como GitHub, sin red. Lo que no está da 404.
type github map[string][]byte

func (g github) RoundTrip(r *http.Request) (*http.Response, error) {
	data, ok := g[r.URL.String()]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(bytes.NewReader(data)), Request: r}, nil
}

// publish añade una versión firmada. comment es lo que dice el comentario firmado.
func (g github) publish(version, comment string, files map[string][]byte) {
	var sums strings.Builder
	for name, data := range files {
		g[download(version, name)] = data
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), name)
	}
	_, private := testKey()
	g[download(version, sumsFile)] = []byte(sums.String())
	g[download(version, signatureFile)] = minisign.SignWithComments(private, []byte(sums.String()), comment, "prueba")
}

func (g github) list(json string) { g[releasesURL] = []byte(json) }

func updater(t *testing.T, g github, version string) (*Updater, *bytes.Buffer) {
	t.Helper()
	public, _ := testKey()
	out := new(bytes.Buffer)
	u := New(version)
	u.http, u.key, u.Out = &http.Client{Transport: g}, keyText(t, public), out
	u.exists = func(string) bool { return false }
	return u, out
}

func TestLatest(t *testing.T) {
	const list = `[{"tag_name":"v9.0.0","draft":true},{"tag_name":"v0.3.0-beta.1","prerelease":true},{"tag_name":"v0.10.0-rc.1"},
		{"tag_name":"v0.2.0"},{"tag_name":"v0.2.0-beta.10","prerelease":true},{"tag_name":"v0.1.0"},{"tag_name":"8.0.0"},{"tag_name":"v7"},
		{"tag_name":"v8.0.0/../../x"},{"tag_name":"vieja"}]`
	for current, want := range map[string]string{
		"0.1.0": "0.2.0", "v0.1.0": "0.2.0", // una estable no salta a una de prueba, lo diga la marca o el número
		"0.2.0": "", "0.2.1": "", "1.0.0": "", // ni repetir ni bajar
		"0.2.0-beta.2": "0.10.0-rc.1", "0.10.0-rc.1": "", "0.10.0-rc.2": "",
	} {
		g := github{}
		g.list(list)
		u, _ := updater(t, g, current)
		if got, err := u.Latest(t.Context()); err != nil || got != want {
			t.Errorf("desde %s: %q, %v; quería %q", current, got, err, want)
		}
	}
	for _, current := range []string{"0.1.0-dev", "prueba", "", "0.1"} {
		u, _ := updater(t, github{}, current)
		if _, err := u.Latest(t.Context()); !errors.Is(err, ErrNotReleased) {
			t.Errorf("desde %q: %v", current, err)
		}
	}
	for name, body := range map[string]string{"no es JSON": "<html>", "enorme": strings.Repeat(" ", maxList+1)} {
		g := github{}
		g.list(body)
		u, _ := updater(t, g, "0.1.0")
		if v, err := u.Latest(t.Context()); err == nil {
			t.Errorf("%s: %q", name, v)
		}
	}
}

// TestEmbeddedKey: o no hay clave, o la que hay sirve. Una mal pegada no llega a publicarse.
func TestEmbeddedKey(t *testing.T) {
	if _, err := parseKey(embeddedKey); err != nil && !errors.Is(err, ErrNoKey) {
		t.Fatalf("internal/update/colmena.pub: %v", err)
	}
}

func TestKey(t *testing.T) {
	public, _ := testKey()
	text := keyText(t, public)
	for _, good := range []string{text, strings.ReplaceAll(text, "\n", "\r\n"), text + "\n\n"} {
		if key, err := parseKey(good); err != nil || !key.Equal(public) {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, none := range []string{"", "\n", "untrusted comment: sin configurar\n", "untrusted comment: sin configurar"} {
		if _, err := parseKey(none); !errors.Is(err, ErrNoKey) {
			t.Errorf("%q: %v", none, err)
		}
	}
	old, _, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"untrusted comment: x\nno es una clave\n", text[:len(text)-9], keyText(t, old)} {
		if _, err := parseKey(bad); err == nil || errors.Is(err, ErrNoKey) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// installed deja una Colmena «instalada» y publica otra que dice ser reported.
func installed(t *testing.T, g github, version, reported string) (*Updater, *bytes.Buffer, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	u, out := updater(t, g, version)
	dir := t.TempDir()
	exe := filepath.Join(dir, "colmena"+filepath.Ext(self))
	if err := os.WriteFile(exe, append(program, "vieja"...), 0o755); err != nil {
		t.Fatal(err)
	}
	u.exe = exe
	t.Setenv(fakeVersionEnv, reported)
	g.publish("0.2.0", "colmena 0.2.0", map[string][]byte{u.asset(): append(program, "nueva"...), "otro": []byte("x")})
	g.list(`[{"tag_name":"v0.2.0"}]`)
	return u, out, exe
}

func isOld(t *testing.T, path string) bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.HasSuffix(data, []byte("vieja"))
}

// untouched comprueba que un intento fallido no dejó rastro.
func untouched(t *testing.T, exe string) {
	t.Helper()
	if !isOld(t, exe) {
		t.Error("cambió el programa")
	}
	if list, _ := os.ReadDir(filepath.Dir(exe)); len(list) != 1 {
		t.Errorf("quedaron restos: %v", list)
	}
}

func TestReplacesAProgramInUse(t *testing.T) {
	u, out, exe := installed(t, github{}, "0.1.0", "0.2.0")
	running := exec.Command(exe, fakeWaitArg)
	stdin, err := running.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stdin.Close(); _ = running.Wait() })

	if err := u.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if isOld(t, exe) || !isOld(t, previousPath(exe)) {
		t.Error("no quedó la nueva en su sitio y la anterior al lado")
	}
	if !strings.Contains(out.String(), "0.2.0") || !strings.Contains(out.String(), previousPath(exe)) {
		t.Error(out)
	}
	if info, err := os.Stat(exe); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o755) {
		t.Errorf("%v %v", info.Mode(), err)
	}
	if list, _ := os.ReadDir(filepath.Dir(exe)); len(list) != 2 {
		t.Errorf("quedaron restos: %v", list)
	}

	// Con la anterior todavía abierta, Windows no deja pisarla: se dice y no se toca nada.
	err = u.Run(t.Context())
	if runtime.GOOS == "windows" && (err == nil || !strings.Contains(err.Error(), "ciérrala")) {
		t.Errorf("con la anterior abierta: %v", err)
	}
	if isOld(t, exe) {
		t.Error("volvió la vieja")
	}
}

// TestNeverWithoutAProgram: fuera de Windows, apartar el programa no lo quita de su sitio ni un instante.
func TestNeverWithoutAProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows no deja reemplazar un programa abierto: hay que apartarlo antes")
	}
	dir := t.TempDir()
	exe, previous, spare := filepath.Join(dir, "colmena"), filepath.Join(dir, "colmena-anterior"), filepath.Join(dir, "libre")
	for path, text := range map[string]string{exe: "vieja", previous: "más vieja"} {
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := keep(exe, previous, spare); err != nil {
		t.Fatal(err)
	}
	if !isOld(t, exe) || !isOld(t, previous) {
		t.Error("tras apartarlo tienen que estar los dos nombres")
	}
	// Sin nada nuevo que poner, swap falla y deja solo el de antes.
	stage := t.TempDir()
	if err := (&Updater{exe: exe}).swap(t.Context(), previous, filepath.Join(stage, "no-existe"), "0.2.0"); err == nil {
		t.Error("cambió por un programa que no existe")
	}
	untouched(t, exe)
}

func TestAlreadyUpToDate(t *testing.T) {
	u, out, exe := installed(t, github{}, "0.2.0", "0.2.0")
	if err := u.Run(t.Context()); err != nil || !strings.Contains(out.String(), "última") {
		t.Errorf("%s %v", out, err)
	}
	untouched(t, exe)
}

// TestRefuses: cualquier duda deja todo como estaba.
func TestRefuses(t *testing.T) {
	_, otherKey, err := minisign.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	sums, signature := download("0.2.0", sumsFile), download("0.2.0", signatureFile)
	for name, c := range map[string]struct {
		reported string
		spoil    func(*Updater, github)
		want     string
	}{
		"sin clave pública": {"0.2.0", func(u *Updater, _ github) { u.key = "untrusted comment: nada\n" }, "clave pública"},
		"sin firma":         {"0.2.0", func(_ *Updater, g github) { delete(g, signature) }, "no está firmada"},
		"firma de otra clave": {"0.2.0", func(_ *Updater, g github) {
			g[signature] = minisign.SignWithComments(otherKey, g[sums], "colmena 0.2.0", "x")
		}, "firma"},
		"huellas cambiadas": {"0.2.0", func(_ *Updater, g github) { g[sums] = append(g[sums], '\n') }, "firma"},
		"firma rota":        {"0.2.0", func(_ *Updater, g github) { g[signature] = []byte("hola") }, "firma"},
		// Un SHA256SUMS viejo y bien firmado, publicado otra vez con un número nuevo.
		"firma de otra versión": {"0.2.0", func(u *Updater, g github) {
			g.publish("0.2.0", "colmena 0.1.5", map[string][]byte{u.asset(): []byte("x")})
		}, "otra versión"},
		"programa cambiado": {"0.2.0", func(u *Updater, g github) {
			g[download("0.2.0", u.asset())] = []byte("otra cosa")
		}, "huella"},
		"sin programa para este equipo": {"0.2.0", func(_ *Updater, g github) {
			g.publish("0.2.0", "colmena 0.2.0", map[string][]byte{"otro": []byte("x")})
		}, "no trae"},
		"no arranca":               {"", nil, "no arranca"},
		"dice ser otra versión":    {"0.1.5", nil, "no arranca"},
		"falla ya instalada":       {"0.2.0,0.1.5", nil, "se dejó la anterior"},
		"versión compilada a mano": {"0.2.0", func(u *Updater, _ github) { u.Version = "0.1.0-dev" }, "publicada"},
	} {
		t.Run(name, func(t *testing.T) {
			g := github{}
			u, _, exe := installed(t, g, "0.1.0", c.reported)
			if c.spoil != nil {
				c.spoil(u, g)
			}
			if err := u.Run(t.Context()); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v; quería «%s»", err, c.want)
			}
			untouched(t, exe)
		})
	}
}

// TestPackages: lo que puso apt o dnf no se toca; se deja el paquete comprobado y la orden.
func TestPackages(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", os.Getenv("TMPDIR"))
	for _, c := range []struct{ marker, arch, file, command string }{
		{"/var/lib/dpkg/info/colmena.list", "amd64", "colmena_0.2.0_amd64.deb", "sudo apt install "},
		{"/var/lib/rpm", "arm64", "colmena-0.2.0.aarch64.rpm", "sudo dnf install "},
		{"/usr/lib/sysimage/rpm", "amd64", "colmena-0.2.0.x86_64.rpm", "sudo dnf install "},
	} {
		g := github{}
		u, out := updater(t, g, "0.1.0")
		u.exe, u.goos, u.goarch = "/usr/bin/colmena", "linux", c.arch
		u.exists = func(path string) bool { return path == c.marker }
		g.publish("0.2.0", "colmena 0.2.0", map[string][]byte{c.file: []byte("paquete")})
		g.list(`[{"tag_name":"v0.2.0"}]`)
		if err := u.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
		_, path, ok := strings.Cut(out.String(), c.command)
		path, _, _ = strings.Cut(path, "\n")
		if data, err := os.ReadFile(path); !ok || err != nil || string(data) != "paquete" || filepath.Base(path) != c.file {
			t.Errorf("%s: %v\n%s", c.file, err, out)
		}
		// Con la huella mal no queda nada que instalar.
		g[download("0.2.0", c.file)] = []byte("cambiado")
		before, _ := filepath.Glob(filepath.Join(os.TempDir(), "colmena-*"))
		if err := u.Run(t.Context()); err == nil {
			t.Error("aceptó un paquete cambiado")
		}
		if after, _ := filepath.Glob(filepath.Join(os.TempDir(), "colmena-*")); len(after) != len(before) {
			t.Errorf("quedaron restos: %v", after)
		}
	}

	g := github{}
	g.list(`[{"tag_name":"v0.2.0"}]`)
	u, _ := updater(t, g, "0.1.0")
	u.exe, u.goos = "/usr/bin/colmena", "linux"
	if err := u.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "gestor de paquetes") {
		t.Errorf("otro gestor: %v", err)
	}
	u.exe = "/usr/local/bin/colmena" // la de install.sh sí es nuestra
	if name, _, err := u.pack("0.2.0"); name != "" || err != nil {
		t.Errorf("%q %v", name, err)
	}
}

func TestCommand(t *testing.T) {
	u, _ := updater(t, github{}, "0.1.0")
	for _, c := range [][3]string{
		{"windows", `C:\Users\O'Brien\Colmena\colmena.exe`, `& 'C:\Users\O''Brien\Colmena\colmena.exe' update`},
		{"linux", "/usr/local/bin/colmena", "sudo /usr/local/bin/colmena update"},
		{"darwin", "/Users/ana/.local/bin/colmena", "/Users/ana/.local/bin/colmena update"},
		{"linux", "/home/ana/mis cosas/colmena", "sudo '/home/ana/mis cosas/colmena' update"},
	} {
		if u.goos, u.exe = c[0], c[1]; u.Command() != c[2] {
			t.Errorf("%s; quería %s", u.Command(), c[2])
		}
	}
	u.key = ""
	if got := u.Command(); got != "" {
		t.Errorf("sin clave pública no hay orden que ofrecer: %s", got)
	}
}

func TestCheckerRemembers(t *testing.T) {
	g := github{}
	g.list(`[{"tag_name":"v0.2.0"}]`)
	u, _ := updater(t, g, "0.1.0")
	c := &Checker{Updater: u}
	if v, err := c.Latest(t.Context()); v != "0.2.0" || err != nil {
		t.Fatalf("%q %v", v, err)
	}
	g.list(`no es JSON`)
	if v, err := c.Latest(t.Context()); v != "0.2.0" || err != nil {
		t.Errorf("volvió a preguntar: %q %v", v, err)
	}
	c.next = c.next.Add(-2 * checkEvery)
	if _, err := c.Latest(t.Context()); err == nil {
		t.Error("no volvió a preguntar al vencer")
	}
	g.list(`[{"tag_name":"v0.2.0"}]`)
	if _, err := c.Latest(t.Context()); err == nil {
		t.Error("tras un fallo insistió enseguida")
	}
}

func TestCheckerApplies(t *testing.T) {
	g := github{}
	g.list(`[]`)
	u, _ := updater(t, g, "0.1.0")
	c := &Checker{Updater: u}
	if v, err := c.Apply(t.Context()); v != "" || err != nil {
		t.Errorf("sin nada nuevo: %q %v", v, err)
	}
	// Sin nada publicado (404) no es un fallo.
	delete(g, releasesURL)
	if v, err := c.Refresh(t.Context()); v != "" || err != nil {
		t.Errorf("sin releases: %q %v", v, err)
	}
	// Una versión sin firmar no se instala.
	g.list(`[{"tag_name":"v0.2.0"}]`)
	if v, err := c.Apply(t.Context()); v != "" || err == nil || c.Installed() != "" {
		t.Errorf("sin firma: %q %v", v, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCheckerApplySingleLatest(t *testing.T) {
	g := github{}
	u, _, exe := installed(t, g, "0.1.0", "0.2.0")
	var calls atomic.Int32
	u.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == releasesURL && calls.Add(1) > 1 {
			return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader("[]")), Request: r}, nil
		}
		return g.RoundTrip(r)
	})}
	c := &Checker{Updater: u}
	got, err := c.Apply(t.Context())
	if err != nil || got != "0.2.0" || c.Installed() != "0.2.0" {
		t.Fatalf("Apply = %q, %v (installed=%q)", got, err, c.Installed())
	}
	if calls.Load() != 1 {
		t.Errorf("consultó releases %d veces; quería 1", calls.Load())
	}
	if isOld(t, exe) {
		t.Error("no instaló la versión nueva")
	}
}

func TestCheckerApplyConcurrent(t *testing.T) {
	g := github{}
	u, _, _ := installed(t, g, "0.1.0", "0.2.0")
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	u.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == releasesURL {
			once.Do(func() { close(started) })
			<-release
		}
		return g.RoundTrip(r)
	})}
	c := &Checker{Updater: u}
	first := make(chan error, 1)
	go func() {
		_, err := c.Apply(t.Context())
		first <- err
	}()
	<-started
	if v, err := c.Apply(t.Context()); !errors.Is(err, ErrBusy) || v != "" {
		t.Errorf("segundo Apply = %q, %v; quería ErrBusy", v, err)
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatalf("primer Apply falló: %v", err)
	}
}

func TestCrossProcessLock(t *testing.T) {
	g := github{}
	u, _, exe := installed(t, g, "0.1.0", "0.2.0")
	unlock, err := lockUpdate(updateLockPath(exe))
	if err != nil {
		t.Fatal(err)
	}
	err = u.Run(t.Context())
	unlock()
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("con candado activo: %v; quería ErrBusy", err)
	}
	untouched(t, exe)
}

func TestCheckerShutdownWaits(t *testing.T) {
	g := github{}
	u, _, _ := installed(t, g, "0.1.0", "0.2.0")
	started, release := make(chan struct{}), make(chan struct{})
	u.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == releasesURL {
			close(started)
			<-release
		}
		return g.RoundTrip(r)
	})}
	c := &Checker{Updater: u}
	applyDone := make(chan error, 1)
	go func() {
		_, err := c.Apply(t.Context())
		applyDone <- err
	}()
	<-started
	shutDone := make(chan struct{})
	go func() {
		c.Shutdown()
		close(shutDone)
	}()
	select {
	case <-shutDone:
		t.Fatal("Shutdown volvió antes de terminar Apply")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	if err := <-applyDone; err != nil {
		t.Fatalf("Apply falló: %v", err)
	}
	<-shutDone
	if v, err := c.Apply(t.Context()); !errors.Is(err, context.Canceled) || v != "" {
		t.Errorf("Apply tras Shutdown = %q, %v; quería context.Canceled", v, err)
	}
}

func TestSwapRestoreFailed(t *testing.T) {
	g := github{}
	u, _, exe := installed(t, g, "0.1.0", "0.2.0")
	t.Setenv(fakeRemoveEnv, previousPath(exe))
	if err := u.Run(t.Context()); !errors.Is(err, ErrRestoreFailed) {
		t.Fatalf("esperaba ErrRestoreFailed, obtuve: %v", err)
	}
}

// Una instalación de install.sh sin las unidades del actualizador (las de 1.0) se entera al actualizar.
func TestWarnsAboutMissingUnits(t *testing.T) {
	const units = "/etc/systemd/system/"
	all := []string{units + "colmena.service", units + "colmena-update.service", units + "colmena-update.path"}
	for _, c := range []struct {
		name, exe string
		present   []string
		warns     bool
	}{
		{"faltan las dos", "/usr/local/bin/colmena", all[:1], true},
		{"falta una", "/usr/local/bin/colmena", all[:2], true},
		{"están todas", "/usr/local/bin/colmena", all, false},
		{"programa suelto sin servicio", "/usr/local/bin/colmena", nil, false},
		{"programa en otra carpeta", "/home/ana/colmena", all[:1], false},
	} {
		g := github{}
		g.list(`[]`)
		u, out := updater(t, g, "0.1.0")
		u.exe, u.goos = c.exe, "linux"
		u.exists = func(path string) bool { return slices.Contains(c.present, path) }
		if err := u.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(out.String(), "install.sh | sudo sh"); got != c.warns {
			t.Errorf("%s: avisó=%v\n%s", c.name, got, out)
		}
	}
}
