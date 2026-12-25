package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/versions"
)

func TestTakesRealIP(t *testing.T) {
	for _, c := range []struct {
		software, version string
		want              bool
	}{
		{versions.Paper, "1.21.11", true}, {versions.Purpur, "1.19", true}, {versions.Folia, "1.19.4", true}, {versions.Paper, "26.3", true},
		{versions.Paper, "1.18.2", false}, {versions.Vanilla, "1.21.11", false}, {versions.Fabric, "1.21.11", false}, {versions.NeoForge, "1.21.1", false},
	} {
		if got := (Installed{Software: c.software, MCVersion: c.version}).TakesRealIP(); got != c.want {
			t.Errorf("%s %s: %v", c.software, c.version, got)
		}
	}
}

func proxyOption(t *testing.T, text, section string) any {
	t.Helper()
	var all map[string]any
	if err := yaml.Unmarshal([]byte(text), &all); err != nil {
		t.Fatalf("%v en %s", err, text)
	}
	inside, _ := all[section].(map[string]any)
	return inside["proxy-protocol"]
}

const paperFile = `# Lee la documentación antes de tocar nada
_version: 30
proxies:
  bungee-cord:
    online-mode: true
  proxy-protocol: false # solo con un proxy
  velocity:
    enabled: false
    secret: ''
watchdog:
  early-warning-delay: 10000
`

func (f *fixture) realIP(loopback, real bool) (install.Command, error) {
	tpl, c := f.template()
	c.Loopback, c.RealIP = loopback, real
	return f.in.Prepare(f.dir, tpl, c)
}

func TestRealIPIsTurnedOnAndGivenBack(t *testing.T) {
	f := setup(t)
	f.must(f.install())
	write(t, filepath.Join(f.dir, "config", "paper-global.yml"), paperFile)
	for _, step := range []struct {
		loopback, real, want bool
	}{
		{true, false, false},
		{false, true, false}, // sin portería el juego está abierto a la red: cualquiera podría inventar su dirección
		{true, true, true}, {true, true, true}, {true, false, false}, {true, true, true}, {false, false, false},
	} {
		cmd, err := f.realIP(step.loopback, step.real)
		text := f.read("config/paper-global.yml")
		if err != nil || cmd.RealIP != step.want || proxyOption(t, text, "proxies") != step.want {
			t.Errorf("%+v: %v %v %s", step, cmd.RealIP, err, text)
		}
		for _, kept := range []string{"# Lee la documentación", "_version: 30", "# solo con un proxy", "secret: ''", "early-warning-delay: 10000"} {
			if !strings.Contains(text, kept) {
				t.Errorf("%+v: se perdió %q en %s", step, kept, text)
			}
		}
	}
	// Reinstalar o actualizar no olvida que la encendió Colmena.
	if _, err := f.realIP(true, true); err != nil {
		t.Fatal(err)
	}
	f.must(f.install())
	if _, err := f.realIP(false, false); err != nil || proxyOption(t, f.read("config/paper-global.yml"), "proxies") != false {
		t.Errorf("tras reinstalar queda encendida y nadie podría entrar: %v", err)
	}
}

func TestRealIPFiles(t *testing.T) {
	const global = "config/paper-global.yml"
	for name, text := range map[string]string{"sin archivo": "", "vacío": "\n", "solo comentarios": "# nada\n", "sin la sección": "_version: 30\n", "sección vacía": "proxies:\n"} {
		f := setup(t)
		f.must(f.install())
		if text != "" {
			write(t, filepath.Join(f.dir, global), text)
		}
		if cmd, err := f.realIP(true, true); err != nil || !cmd.RealIP || proxyOption(t, f.read(global), "proxies") != true {
			t.Errorf("%s: %v %s", name, err, f.read(global))
		}
	}
	for name, text := range map[string]string{"roto": "proxies: [", "otra cosa": "- a\n", "sección rara": "proxies: 3\n"} {
		f := setup(t)
		f.must(f.install())
		write(t, filepath.Join(f.dir, global), text)
		if _, err := f.realIP(true, false); err != nil {
			t.Errorf("%s: sin pedirla no se mira: %v", name, err)
		}
		if _, err := f.realIP(true, true); err == nil || !strings.Contains(err.Error(), "paper-global.yml") || f.read(global) != text {
			t.Errorf("%s: %v", name, err)
		}
	}
	// La encendió su dueño antes: al apagarla se queda como estaba.
	f := setup(t)
	f.must(f.install())
	write(t, filepath.Join(f.dir, global), "proxies:\n  proxy-protocol: true\n")
	for _, real := range []bool{true, false} {
		if _, err := f.realIP(true, real); err != nil || proxyOption(t, f.read(global), "proxies") != true {
			t.Errorf("%v %s", err, f.read(global))
		}
	}
	// Al pasar de una versión vieja, Paper convierte paper.yml y pisa el archivo nuevo.
	f = setup(t)
	f.must(f.install())
	write(t, filepath.Join(f.dir, "paper.yml"), "settings:\n  proxy-protocol: false\nworld-settings:\n  default: {}\n")
	if _, err := f.realIP(true, true); err != nil || proxyOption(t, f.read("paper.yml"), "settings") != true {
		t.Errorf("%v %s", err, f.read("paper.yml"))
	}
}

func TestRealIPNeedsPaper(t *testing.T) {
	f := setup(t)
	f.must(f.install())
	if _, err := f.realIP(true, true); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(f.dir)
	f.must(err)
	defer root.Close()
	now := f.lock()
	now.Software = versions.Vanilla
	f.must(writeLock(root, now))
	if cmd, err := f.realIP(true, true); err != nil || cmd.RealIP || f.lock().RealIP {
		t.Errorf("Vanilla no la entiende: %+v %v", cmd, err)
	}
}

func TestDetachedCopyForgetsRealIP(t *testing.T) {
	f := setup(t)
	f.must(f.install())
	if _, err := f.realIP(true, true); err != nil {
		t.Fatal(err)
	}
	f.must(Detach(f.dir, false))
	if proxyOption(t, f.read("config/paper-global.yml"), "proxies") != false || f.lock().RealIP {
		t.Errorf("a la copia no podría entrar nadie: %s", f.read("config/paper-global.yml"))
	}
}

func TestPreflightWithRealIP(t *testing.T) {
	x := inspect(t)
	x.s.Gated, x.s.RealIP = true, true
	write(t, filepath.Join(x.s.Dir, LockFile), lock263)
	write(t, filepath.Join(x.s.Dir, "server.properties"), "white-list=false\nprevent-proxy-connections=true\n")
	if c := x.check(t, false)["gate"]; c.State != OK {
		t.Errorf("con la IP real, «prevent-proxy-connections» ya no los rechaza a todos: %+v", c)
	}
}

// TestPreflightFindsForeignProxyOption: un servidor traído de detrás de otro proxy llega con la opción puesta.
func TestPreflightFindsForeignProxyOption(t *testing.T) {
	marked := strings.Replace(lock263, `"software":"paper"`, `"software":"paper","real_ip":true`, 1)
	for _, c := range []struct {
		name, lock, yaml string
		gated, real      bool
		want             State
	}{
		{"con portería", lock263, "true", true, false, Bad},
		{"abierto", lock263, "true", false, false, Warn},
		{"con la IP real", lock263, "true", true, true, ""},
		{"la puso Colmena y la quita al encender", marked, "true", true, false, ""},
		{"apagada", lock263, "false", true, false, ""},
	} {
		x := inspect(t)
		x.s.Gated, x.s.RealIP = c.gated, c.real
		write(t, filepath.Join(x.s.Dir, LockFile), c.lock)
		write(t, filepath.Join(x.s.Dir, "config", "paper-global.yml"), "proxies:\n  proxy-protocol: "+c.yaml+"\n")
		if got := x.check(t, false)["proxy_protocol"].State; got != c.want {
			t.Errorf("%s: %q, quería %q", c.name, got, c.want)
		}
	}
}
