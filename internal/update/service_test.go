package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakePlatform apunta lo que pide el ayudante. fail dice qué paso falla, con su nombre.
type fakePlatform struct {
	t     *testing.T
	exe   string // el programa instalado; vacío con paquetes
	ready string
	calls []string
	fail  map[string]error
	skip  map[string]int // cuántas veces dejar pasar un paso antes de aplicar fail
	busy  bool
	// deaf son las versiones que nunca atienden.
	deaf string
}

func (f *fakePlatform) step(name string) error {
	f.calls = append(f.calls, name)
	if f.skip[name] > 0 {
		f.skip[name]--
		return nil
	}
	return f.fail[name]
}
func (f *fakePlatform) running() string            { return f.ready }
func (f *fakePlatform) stop(context.Context) error { return f.step("parar") }
func (f *fakePlatform) start(context.Context) error {
	return f.step("encender")
}
func (f *fakePlatform) healthy(_ context.Context, version string) error {
	if strings.Contains(f.deaf, version) {
		_ = f.step("muda " + version)
		return errors.New("no atiende")
	}
	return f.step("atiende " + version)
}
func (f *fakePlatform) saveDatabase(context.Context) error    { return f.step("copiar base") }
func (f *fakePlatform) restoreDatabase(context.Context) error { return f.step("devolver base") }
func (f *fakePlatform) lockPackages() (func(), error) {
	if f.busy {
		return nil, ErrBusy
	}
	return func() { f.calls = append(f.calls, "soltar") }, nil
}
func (f *fakePlatform) unpack(_ context.Context, _, dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	program, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "usr", "bin")
	return errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, "colmena.exe"), program, 0o755))
}
func (f *fakePlatform) installPackage(_ context.Context, pack string) error {
	if _, err := os.Stat(pack); err != nil {
		f.t.Errorf("el paquete no estaba: %v", err)
	}
	return f.step("instalar " + filepath.Base(pack))
}

func newHelper(t *testing.T, u *Updater, f *fakePlatform) *helper {
	t.Helper()
	u.state = t.TempDir()
	request := filepath.Join(t.TempDir(), requestName)
	if err := os.WriteFile(request, []byte("9.9.9; rm -rf /"), 0o600); err != nil { // lo que diga no importa
		t.Fatal(err)
	}
	f.t, f.ready = t, u.Version
	return &helper{Updater: u, platform: f, request: request}
}

func outcome(t *testing.T, h *helper) Progress {
	t.Helper()
	p, err := readProgress(filepath.Join(h.state, stateFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(h.request); !os.IsNotExist(err) {
		t.Error("la petición sigue ahí: systemd volvería a encender el ayudante")
	}
	return *p
}

func TestHelperReplacesProgram(t *testing.T) {
	u, _, exe := installed(t, github{}, "0.1.0", "0.2.0")
	f := new(fakePlatform)
	h := newHelper(t, u, f)
	if err := h.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"parar", "copiar base", "encender", "atiende 0.2.0"}; !slices.Equal(f.calls, want) {
		t.Errorf("pasos %q; quería %q", f.calls, want)
	}
	if p := outcome(t, h); p.State != StateOK || p.From != "0.1.0" || p.Version != "0.2.0" {
		t.Errorf("%+v", p)
	}
	if isOld(t, exe) || !isOld(t, previousPath(exe)) {
		t.Error("no quedó la nueva con la anterior al lado")
	}
	if list, _ := os.ReadDir(filepath.Dir(exe)); len(list) != 2 {
		t.Errorf("quedaron restos: %v", list)
	}
}

// TestHelperGoesBack: arranca al probarla, pero ya puesta no atiende.
func TestHelperGoesBack(t *testing.T) {
	u, _, exe := installed(t, github{}, "0.1.0", "0.2.0")
	f := &fakePlatform{deaf: "0.2.0"}
	h := newHelper(t, u, f)
	if err := h.run(t.Context()); err == nil {
		t.Error("no dijo que falló")
	}
	want := []string{"parar", "copiar base", "encender", "muda 0.2.0", "parar", "devolver base", "encender", "atiende 0.1.0"}
	if !slices.Equal(f.calls, want) {
		t.Errorf("pasos %q; quería %q", f.calls, want)
	}
	if p := outcome(t, h); p.State != StateReverted {
		t.Errorf("%+v", p)
	}
	untouched(t, exe)
}

func TestHelperStopsBeforeChanging(t *testing.T) {
	for name, c := range map[string]struct {
		fail  map[string]error
		deaf  string
		want  string
		calls []string
	}{
		"no se puede parar":  {map[string]error{"parar": errors.New("x")}, "", StateFailed, []string{"parar", "encender", "atiende 0.1.0"}},
		"sin copia no sigue": {map[string]error{"copiar base": errors.New("x")}, "", StateFailed, []string{"parar", "copiar base", "encender", "atiende 0.1.0"}},
		"ni la de antes":     {map[string]error{"copiar base": errors.New("x")}, "0.1.0", StateBroken, []string{"parar", "copiar base", "encender", "muda 0.1.0"}},
	} {
		t.Run(name, func(t *testing.T) {
			u, _, exe := installed(t, github{}, "0.1.0", "0.2.0")
			f := &fakePlatform{fail: c.fail, deaf: c.deaf}
			h := newHelper(t, u, f)
			if err := h.run(t.Context()); err == nil {
				t.Error("no dijo que falló")
			}
			if p := outcome(t, h); p.State != c.want || !slices.Equal(f.calls, c.calls) {
				t.Errorf("%s: %q", p.State, f.calls)
			}
			untouched(t, exe)
		})
	}
}

func TestHelperCannotGoBack(t *testing.T) {
	t.Run("falla parar en vuelta atrás", func(t *testing.T) {
		u, _, exe := installed(t, github{}, "0.1.0", "0.2.0")
		f := &fakePlatform{deaf: "0.2.0", fail: map[string]error{"parar": errors.New("no para")}, skip: map[string]int{"parar": 1}}
		h := newHelper(t, u, f)
		if err := h.run(t.Context()); !errors.Is(err, ErrRestoreFailed) {
			t.Errorf("%v", err)
		}
		want := []string{"parar", "copiar base", "encender", "muda 0.2.0", "parar"}
		if p := outcome(t, h); p.State != StateBroken || !slices.Equal(f.calls, want) {
			t.Errorf("%s: %q; quería %q", p.State, f.calls, want)
		}
		if isOld(t, exe) {
			t.Error("no debía deshacer el programa si no se paró el servicio")
		}
	})
	t.Run("falla deshacer paquete", func(t *testing.T) {
		const fresh, old = "instalar colmena_0.2.0_amd64.deb", "instalar colmena_0.1.0_amd64.deb"
		h, f := packaged(t, github{})
		f.deaf = "0.2.0"
		f.fail = map[string]error{old: errors.New("dpkg roto")}
		if err := h.run(t.Context()); !errors.Is(err, ErrRestoreFailed) {
			t.Errorf("%v", err)
		}
		want := []string{"parar", "copiar base", fresh, "encender", "muda 0.2.0", "parar", old, "soltar"}
		if p := outcome(t, h); p.State != StateBroken || !slices.Equal(f.calls, want) {
			t.Errorf("%s: %q; quería %q", p.State, f.calls, want)
		}
	})
	t.Run("falla devolver base", func(t *testing.T) {
		u, _, _ := installed(t, github{}, "0.1.0", "0.2.0")
		f := &fakePlatform{deaf: "0.2.0", fail: map[string]error{"devolver base": errors.New("disco lleno")}}
		h := newHelper(t, u, f)
		if err := h.run(t.Context()); !errors.Is(err, ErrRestoreFailed) {
			t.Errorf("%v", err)
		}
		want := []string{"parar", "copiar base", "encender", "muda 0.2.0", "parar", "devolver base"}
		if p := outcome(t, h); p.State != StateBroken || !slices.Equal(f.calls, want) {
			t.Errorf("%s: %q; quería %q", p.State, f.calls, want)
		}
	})
}

// TestHelperRefuses: ante cualquier duda ni siquiera se para el servicio.
func TestHelperRefuses(t *testing.T) {
	sums, signature := download("0.2.0", sumsFile), download("0.2.0", signatureFile)
	for name, c := range map[string]struct {
		spoil func(*helper, *fakePlatform, github)
		want  string
	}{
		"sin firma":             {func(_ *helper, _ *fakePlatform, g github) { delete(g, signature) }, StateFailed},
		"huellas cambiadas":     {func(_ *helper, _ *fakePlatform, g github) { g[sums] = append(g[sums], '\n') }, StateFailed},
		"sin clave":             {func(h *helper, _ *fakePlatform, _ github) { h.key = "" }, StateFailed},
		"programa cambiado":     {func(h *helper, _ *fakePlatform, g github) { g[download("0.2.0", h.asset())] = []byte("x") }, StateFailed},
		"no arranca":            {func(*helper, *fakePlatform, github) { os.Setenv(fakeVersionEnv, "0.1.5") }, StateFailed},
		"solo hay más viejas":   {func(_ *helper, _ *fakePlatform, g github) { g.list(`[{"tag_name":"v0.0.9"}]`) }, StateNone},
		"solo hay la misma":     {func(_ *helper, _ *fakePlatform, g github) { g.list(`[{"tag_name":"v0.1.0"}]`) }, StateNone},
		"sin red":               {func(_ *helper, _ *fakePlatform, g github) { g.list(`roto`) }, StateFailed},
		"servicio parado":       {func(_ *helper, f *fakePlatform, _ github) { f.ready = "" }, StateFailed},
		"servicio sin reinicio": {func(_ *helper, f *fakePlatform, _ github) { f.ready = "0.0.9" }, StateFailed},
	} {
		t.Run(name, func(t *testing.T) {
			g := github{}
			u, _, exe := installed(t, g, "0.1.0", "0.2.0")
			f := new(fakePlatform)
			h := newHelper(t, u, f)
			c.spoil(h, f, g)
			if err := h.run(t.Context()); (err == nil) != (c.want == StateNone) {
				t.Errorf("%v", err)
			}
			if p := outcome(t, h); p.State != c.want || len(f.calls) != 0 {
				t.Errorf("%s: %q; quería %s sin tocar el servicio", p.State, f.calls, c.want)
			}
			untouched(t, exe)
		})
	}
}

// packaged es una Colmena puesta con el .deb, con la versión instalada y la nueva publicadas.
func packaged(t *testing.T, g github) (*helper, *fakePlatform) {
	t.Helper()
	u, _ := updater(t, g, "0.1.0")
	u.exe, u.goos, u.goarch = "/usr/bin/colmena.exe", "linux", "amd64"
	u.exists = func(path string) bool { return path == "/var/lib/dpkg/info/colmena.list" }
	t.Setenv(fakeVersionEnv, "0.2.0")
	g.publish("0.1.0", "colmena 0.1.0", map[string][]byte{"colmena_0.1.0_amd64.deb": []byte("viejo")})
	g.publish("0.2.0", "colmena 0.2.0", map[string][]byte{"colmena_0.2.0_amd64.deb": []byte("nuevo")})
	g.list(`[{"tag_name":"v0.2.0"},{"tag_name":"v0.1.0"}]`)
	f := new(fakePlatform)
	h := newHelper(t, u, f)
	// Un intento anterior que murió a medias.
	if err := os.Mkdir(filepath.Join(h.state, packStage+"viejo"), 0o700); err != nil {
		t.Fatal(err)
	}
	return h, f
}

func onlyState(t *testing.T, h *helper) {
	t.Helper()
	if list, _ := os.ReadDir(h.state); len(list) != 1 {
		t.Errorf("quedaron restos: %v", list)
	}
}

func TestHelperInstallsPackage(t *testing.T) {
	h, f := packaged(t, github{})
	if err := h.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []string{"parar", "copiar base", "instalar colmena_0.2.0_amd64.deb", "encender", "atiende 0.2.0", "soltar"}
	if p := outcome(t, h); p.State != StateOK || !slices.Equal(f.calls, want) {
		t.Errorf("%s: %q; quería %q", p.State, f.calls, want)
	}
	onlyState(t, h)
}

func TestHelperPackageGoesBack(t *testing.T) {
	const fresh, old = "instalar colmena_0.2.0_amd64.deb", "instalar colmena_0.1.0_amd64.deb"
	for name, c := range map[string]struct {
		platform fakePlatform
		want     []string
	}{
		"no atiende": {fakePlatform{deaf: "0.2.0"},
			[]string{"parar", "copiar base", fresh, "encender", "muda 0.2.0", "parar", old, "devolver base", "encender", "atiende 0.1.0", "soltar"}},
		"dpkg falla": {fakePlatform{fail: map[string]error{fresh: errors.New("x")}},
			[]string{"parar", "copiar base", fresh, "parar", old, "devolver base", "encender", "atiende 0.1.0", "soltar"}},
	} {
		t.Run(name, func(t *testing.T) {
			h, f := packaged(t, github{})
			f.fail, f.deaf = c.platform.fail, c.platform.deaf
			if err := h.run(t.Context()); err == nil {
				t.Error("no dijo que falló")
			}
			if p := outcome(t, h); p.State != StateReverted || !slices.Equal(f.calls, c.want) {
				t.Errorf("%s: %q; quería %q", p.State, f.calls, c.want)
			}
			onlyState(t, h)
		})
	}
}

func TestHelperPackageRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(*helper, *fakePlatform, github)
		want  string
	}{
		"apt ocupado":      {func(_ *helper, f *fakePlatform, _ github) { f.busy = true }, StateBusy},
		"sin vuelta atrás": {func(_ *helper, _ *fakePlatform, g github) { delete(g, download("0.1.0", signatureFile)) }, StateFailed},
		"paquete cambiado": {func(_ *helper, _ *fakePlatform, g github) {
			g[download("0.2.0", "colmena_0.2.0_amd64.deb")] = []byte("x")
		}, StateFailed},
		"dice ser otra": {func(*helper, *fakePlatform, github) { os.Setenv(fakeVersionEnv, "0.1.5") }, StateFailed},
		"rpm, solo a mano": {func(h *helper, _ *fakePlatform, _ github) {
			h.exists = func(p string) bool { return p == "/var/lib/rpm" }
		}, StateFailed},
		"gestor de paquete": {func(h *helper, _ *fakePlatform, _ github) { h.exists = func(string) bool { return false } }, StateFailed},
	} {
		t.Run(name, func(t *testing.T) {
			g := github{}
			h, f := packaged(t, g)
			c.spoil(h, f, g)
			if err := h.run(t.Context()); err == nil {
				t.Error("no dijo que falló")
			}
			if p := outcome(t, h); p.State != c.want || len(f.calls) != 0 {
				t.Errorf("%s: %q; quería %s sin tocar nada", p.State, f.calls, c.want)
			}
		})
	}
}

// panel es el lado de la web en un Linux con el ayudante puesto.
func panel(t *testing.T, version string) *Checker {
	t.Helper()
	g := github{}
	g.list(`[{"tag_name":"v0.2.0"}]`)
	u, _ := updater(t, g, version)
	u.exe, u.goos = "/usr/local/bin/colmena", "linux"
	u.exists = func(path string) bool { return path == watchUnit }
	u.runtime, u.state, u.pickup = t.TempDir(), t.TempDir(), 5*time.Second
	return &Checker{Updater: u}
}

func TestHandsOverOnlyWithHelper(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Checker)
		want   bool
	}{
		"con ayudante":       {func(*Checker) {}, true},
		"vigilante apagado":  {func(c *Checker) { c.exists = func(string) bool { return false } }, false},
		"fuera del servicio": {func(c *Checker) { c.runtime = "" }, false},
		"sin clave":          {func(c *Checker) { c.key = "" }, false},
		"compilada a mano":   {func(c *Checker) { c.Version = "0.1.0-dev" }, false},
		"windows":            {func(c *Checker) { c.goos, c.key = "windows", "" }, false},
		"deb": {func(c *Checker) {
			c.exe, c.exists = "/usr/bin/colmena", func(p string) bool { return !strings.Contains(p, "rpm") }
		}, true},
		"rpm": {func(c *Checker) {
			c.exe, c.exists = "/usr/bin/colmena", func(p string) bool { return !strings.Contains(p, "dpkg") }
		}, false},
		"otro gestor (/usr)": {func(c *Checker) { c.exe = "/usr/bin/colmena" }, false},
	} {
		p := panel(t, "0.1.0")
		c.change(p)
		if p.HandsOver() != c.want || p.CanApply() != c.want {
			t.Errorf("%s: %v %v", name, p.HandsOver(), p.CanApply())
		}
	}
}

func TestHandOver(t *testing.T) {
	c := panel(t, "0.1.0")
	request := filepath.Join(c.runtime, requestName)
	taken := make(chan string, 1)
	go func() { // el ayudante
		for {
			if data, err := os.ReadFile(request); err == nil {
				taken <- string(data)
				for os.Remove(request) != nil {
					time.Sleep(time.Millisecond)
				}
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	if v, err := c.Apply(t.Context()); v != "0.2.0" || err != nil {
		t.Fatalf("%q %v", v, err)
	}
	if text := <-taken; text != "" {
		t.Errorf("la petición no puede decir nada: %q", text)
	}
	if c.Installed() != "" {
		t.Error("todavía no hay nada instalado")
	}

	// Nadie la recoge: se retira, para que no se cumpla más tarde sin que nadie lo espere.
	c.pickup = 50 * time.Millisecond
	if _, err := c.Apply(t.Context()); !errors.Is(err, ErrNoHelper) {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(request); !os.IsNotExist(err) {
		t.Error("dejó la petición puesta")
	}
}

func TestProgress(t *testing.T) {
	for name, c := range map[string]struct {
		current, state, version string
		age                     time.Duration
		want                    string
	}{
		"en marcha":                     {"0.1.0", StateRunning, "0.2.0", time.Minute, StateRunning},
		"la nueva, aún en observación":  {"0.2.0", StateRunning, "0.2.0", time.Minute, StateRunning},
		"el ayudante murió":             {"0.1.0", StateRunning, "0.2.0", 2 * time.Hour, StateBroken},
		"murió, pero la nueva funciona": {"0.2.0", StateRunning, "0.2.0", 2 * time.Hour, ""},
		"terminó bien":                  {"0.2.0", StateOK, "0.2.0", time.Minute, ""},
		"volvió atrás":                  {"0.1.0", StateReverted, "0.2.0", time.Minute, StateReverted},
		"hace días":                     {"0.1.0", StateReverted, "0.2.0", 48 * time.Hour, ""},
		"actualizada después a mano":    {"0.3.0", StateFailed, "0.2.0", time.Minute, ""},
		"falló sin saber la versión":    {"0.1.0", StateFailed, "", time.Minute, StateFailed},
	} {
		p := panel(t, c.current)
		data := `{"state":"` + c.state + `","from":"0.1.0","version":"` + c.version + `","at":"` + time.Now().Add(-c.age).Format(time.RFC3339) + `"}`
		if err := os.WriteFile(filepath.Join(p.state, stateFile), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		got := ""
		if v := p.Progress(); v != nil {
			got = v.State
		}
		if got != c.want {
			t.Errorf("%s: %q; quería %q", name, got, c.want)
		}
		if c.want == StateRunning {
			if _, err := p.Apply(t.Context()); !errors.Is(err, ErrBusy) {
				t.Errorf("%s: %v; quería ErrBusy", name, err)
			}
		}
	}
	if p := panel(t, "0.1.0").Progress(); p != nil {
		t.Errorf("sin haber pedido nada: %+v", p)
	}
}

func TestMarkReady(t *testing.T) {
	t.Setenv("RUNTIME_DIRECTORY", "")
	if err := MarkReady("0.1.0"); err != nil {
		t.Error(err)
	}
	dir := t.TempDir()
	if strings.Contains(dir, ":") {
		t.Skip("en Windows la ruta lleva «:», que en systemd separa carpetas")
	}
	t.Setenv("RUNTIME_DIRECTORY", dir)
	if err := MarkReady("0.1.0"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, readyName)); err != nil || string(data) != "0.1.0" {
		t.Errorf("%q %v", data, err)
	}
}

// TestHelperRefusesDirectoryRequest: root nunca borra recursivamente dentro de la carpeta del servicio.
func TestHelperRefusesDirectoryRequest(t *testing.T) {
	u, _, exe := installed(t, github{}, "0.1.0", "0.2.0")
	f := new(fakePlatform)
	h := newHelper(t, u, f)
	if err := os.Remove(h.request); err != nil {
		t.Fatal(err)
	}
	canary := filepath.Join(h.request, "intacto")
	if err := os.Mkdir(h.request, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(canary, []byte("no borrar"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.run(t.Context()); err == nil {
		t.Fatal("aceptó una carpeta como petición")
	}
	if data, err := os.ReadFile(canary); err != nil || string(data) != "no borrar" {
		t.Errorf("entró a borrar dentro de la carpeta: %q %v", data, err)
	}
	if len(f.calls) != 0 {
		t.Errorf("tocó el servicio: %q", f.calls)
	}
	untouched(t, exe)
}

func TestRemoveRequestRejectsSymlinkParent(t *testing.T) {
	realDir := t.TempDir()
	target := filepath.Join(realDir, requestName)
	if err := os.WriteFile(target, []byte("no borrar"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(t.TempDir(), "run")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("sin permiso para enlaces simbólicos: %v", err)
	}
	if err := removeRequest(filepath.Join(linkDir, requestName)); err == nil {
		t.Fatal("siguió un enlace simbólico en la carpeta padre")
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("borró a través del enlace: %v", err)
	}
}

func TestHelperUndoIgnoresStalePrevious(t *testing.T) {
	u, _, exe := installed(t, github{}, "0.1.0", "0.2.0")
	// Simula un -anterior viejo que impide apartar el programa (es una carpeta) y un fallo en swap.
	stale := previousPath(exe)
	if err := os.Mkdir(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	f := new(fakePlatform)
	h := newHelper(t, u, f)
	sums, err := h.verified(t.Context(), "0.2.0")
	if err != nil {
		t.Fatal(err)
	}
	c, err := h.prepareProgram(t.Context(), "0.2.0", sums)
	if err != nil {
		t.Fatal(err)
	}
	defer c.release()
	if err := c.install(t.Context()); err == nil {
		t.Fatal("install debía fallar al no poder apartar el programa")
	}
	// Aunque la comprobación de arranque fallara en ese instante, undo no puede restaurar un -anterior ajeno.
	t.Setenv(fakeVersionEnv, "")
	if err := c.undo(t.Context()); err != nil {
		t.Errorf("undo falló sin haber cambiado el programa: %v", err)
	}
	if !isOld(t, exe) {
		t.Error("se perdió el programa original")
	}
}

func TestCappedWriter(t *testing.T) {
	w := &cappedWriter{max: 16}
	if n, err := w.Write([]byte("0123456789")); err != nil || n != 10 || w.overflow {
		t.Fatalf("%d %v %v", n, err, w.overflow)
	}
	if n, err := w.Write([]byte("abcdefghij")); err != nil || n != 10 || !w.overflow {
		t.Fatalf("%d %v %v", n, err, w.overflow)
	}
	if string(w.buf) != "0123456789abcdef" {
		t.Errorf("buf = %q", w.buf)
	}
}
