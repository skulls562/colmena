package preflight

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/listen"
	"github.com/skulls562/colmena/internal/mc/mctest"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/template"
)

type fixture struct {
	t     *testing.T
	c     *Checker
	in    Input
	free  int
	dials []string
	down  bool // nada contesta en la red
	host  string
}

const lock = `{"schema":1,"minecraft":{"software":"paper","mc_version":"1.21.11","build":"1","java_major":21,"launch":{"jar":"server.jar"}}}`

func write(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func javaHome(t *testing.T) string {
	home, name, arch := t.TempDir(), "java", "x86_64"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if runtime.GOARCH == "arm64" {
		arch = "aarch64"
	}
	write(t, filepath.Join(home, "bin", name), "x")
	write(t, filepath.Join(home, "release"), fmt.Sprintf("JAVA_VERSION=\"21.0.1\"\nOS_ARCH=%q\n", arch))
	return home
}

func setup(t *testing.T, properties string) *fixture {
	t.Helper()
	f := &fixture{t: t, free: 8000, host: "192.168.1.20"}
	home := javaHome(t)
	m := server.New(server.Options{DataDir: t.TempDir(), UserAgent: "Colmena/prueba", Installer: install.New(nil, ""), HTTP: mctest.New(t).Client(), JavaHomes: func() []string { return []string{home} }})
	m.Inspector.Memory = func() (int, int) { return 16000, f.free }
	f.c = &Checker{Inspector: m.Inspector, Address: func() string { return f.host }, Dial: func(_ context.Context, address string) error {
		f.dials = append(f.dials, address)
		if f.down {
			return errors.New("nadie contesta")
		}
		return nil
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	f.in = Input{Phase: players.PhaseStopped, Situation: server.Describe(t.TempDir(), false, map[string]string{
		"software": "paper", "mc_version": "1.21.11", "eula": "true", "ram_mb": "4096", "port": strconv.Itoa(port)}, template.Limits{})}
	write(t, filepath.Join(f.in.Dir, server.LockFile), lock)
	write(t, filepath.Join(f.in.Dir, "server.properties"), properties)
	return f
}

func (f *fixture) run(full bool) map[string]Check {
	f.t.Helper()
	list, err := f.c.Run(context.Background(), f.in, full)
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string]Check{}
	for _, c := range list {
		if c.Title == "" || c.Detail == "" || c.Fixes == nil || (c.State != server.OK && c.Fix == "") {
			f.t.Errorf("explica poco: %+v", c)
		}
		for _, x := range c.Fixes {
			if x.Title == "" || (x.Command == "" && len(x.Needs) == 0) {
				f.t.Errorf("arreglo sin orden exacta: %+v", x)
			}
		}
		if _, twice := out[c.ID]; twice {
			f.t.Errorf("repetida: %s", c.ID)
		}
		out[c.ID] = c
	}
	return out
}

func (f *fixture) want(id string, full bool, state server.State, text, command string) Check {
	f.t.Helper()
	c, ok := f.run(full)[id]
	if !ok || c.State != state || !strings.Contains(c.Title+" "+c.Detail+" "+c.Fix, text) {
		f.t.Errorf("%s: %+v; quería %s con «%s»", id, c, state, text)
	}
	if command != "" && (len(c.Fixes) == 0 || !strings.Contains(c.Fixes[0].Command, command)) {
		f.t.Errorf("%s: %+v; quería proponer «%s»", id, c.Fixes, command)
	}
	return c
}

func TestHealthyServerHasNothingToFix(t *testing.T) {
	f := setup(t, "white-list=false\nmotd=hola\n")
	for id, c := range f.run(false) {
		if c.State != server.OK || len(c.Fixes) != 0 {
			t.Errorf("%s: %+v", id, c)
		}
	}
	if len(f.dials) != 0 {
		t.Error("la barata no toca la red")
	}
}

func TestFixesComeFromTheCatalog(t *testing.T) {
	f := setup(t, "")
	f.in.EULA = false
	if c := f.want("eula", false, server.Bad, "EULA", "aceptar el EULA"); !c.Fixes[0].Admin || !c.Fixes[0].Danger || !c.Fixes[0].Available {
		t.Errorf("%+v", c.Fixes)
	}
	f.in.EULA = true
	f.in.Version = "26.3"
	f.want("version", false, server.Warn, "otra versión", "reinstalar")
	f.in.Version = "1.21.11"

	l, err := net.Listen("tcp", net.JoinHostPort(listen.Host(""), strconv.Itoa(f.in.Port)))
	if err != nil {
		t.Fatal(err)
	}
	c := f.want("port", false, server.Bad, "ocupado", "puerto del juego: ")
	first := c.Fixes[0].Params["port"]
	taken, _ := strconv.Atoi(first)
	f.in.Taken = []int{taken}
	if again := f.want("port", false, server.Bad, "ocupado", "").Fixes[0].Params["port"]; again == first {
		t.Error("ese puerto es de otra instancia")
	}
	l.Close()
}

func TestMemory(t *testing.T) {
	f := setup(t, "")
	f.free = 4000 // hacen falta 5120
	f.want("ram", false, server.Warn, "quedan 4000", "memoria del juego: 3072 MB")
	f.free = 2000
	f.want("ram", false, server.Bad, "ahora quedan 2000 de los 16000", "memoria del juego: 1280 MB")
	f.free = 700
	if c := f.want("ram", false, server.Bad, "quedan 700", ""); len(c.Fixes) != 0 {
		t.Errorf("no cabe ninguna: %+v", c.Fixes)
	}
	f.free = 15000
	f.in.RAMMB = 64000
	f.want("ram", false, server.Bad, "este equipo tiene 16000", "memoria del juego: 9472 MB")
	f.in.RAMMB, f.in.LimitMB = 4096, 2000
	if c := f.want("ram", false, server.Warn, "límite", ""); len(c.Fixes) != 0 {
		t.Errorf("%+v", c.Fixes)
	}
}

func TestWhoCanEnter(t *testing.T) {
	f := setup(t, "online-mode=false\nwhite-list=true\n")
	f.want("online_mode", false, server.Warn, "solo mira el nombre", "online-mode=true")
	if c := f.want("whitelist", false, server.Warn, "vacía", "white-list=false"); !c.Fixes[0].Danger {
		t.Error("abrir el servidor se confirma")
	}
	f.in.Phase, f.in.Online = players.PhaseRunning, true
	if c := f.want("whitelist", false, server.Warn, "vacía", ""); len(c.Fixes) != 2 || !slices.Equal(c.Fixes[0].Needs, []string{"player"}) || c.Fixes[1].Command != "whitelist off" {
		t.Errorf("%+v", c.Fixes)
	}

	f = setup(t, "white-list=false\n")
	f.in.Tunnel = Tunnel{Published: true}
	f.want("access", false, server.Warn, "sin filtro", "")
	f.in.Gated = true
	if _, ok := f.run(false)["access"]; ok {
		t.Error("con la portería no entra cualquiera")
	}
	f = setup(t, "prevent-proxy-connections=true\n")
	f.in.Gated = true
	f.want("gate", false, server.Bad, "Nadie", "prevent-proxy-connections=false")
}

// levelDat es un level.dat mínimo de esa versión.
func levelDat(version string) string {
	text := func(s string) string {
		return string(binary.BigEndian.AppendUint16(nil, uint16(len(s)))) + s
	}
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	fmt.Fprintf(w, "\x0a%s\x0a%s\x0a%s\x08%s%s\x00\x00\x00", text(""), text("Data"), text("Version"), text("Name"), text(version))
	_ = w.Close()
	return b.String()
}

func TestWorldAndSettings(t *testing.T) {
	f := setup(t, "level-name=mundo\npvp=true\nallow-nether=true\nspawn-animals=true\nspawn-npcs=true\nspawn-monsters=true\nenable-command-block=true\n")
	f.want("settings", false, server.Warn, "y 1 más", "quitar de server.properties")
	write(t, filepath.Join(f.in.Dir, "mundo", "level.dat"), levelDat("1.21.11"))
	if _, ok := f.run(false)["world"]; ok {
		t.Error("la misma versión vale")
	}
	write(t, filepath.Join(f.in.Dir, "mundo", "level.dat"), levelDat("26.3"))
	f.want("world", false, server.Bad, "26.3 y este servidor es 1.21.11", "")
	// Sin instalar no se sabe con qué se abriría.
	if err := os.Remove(filepath.Join(f.in.Dir, server.LockFile)); err != nil {
		t.Fatal(err)
	}
	if got := f.run(false); got["world"].ID != "" || got["settings"].ID != "" {
		t.Errorf("%+v", got)
	}
}

func TestReach(t *testing.T) {
	f := setup(t, "white-list=false\n")
	where := net.JoinHostPort(f.host, strconv.Itoa(f.in.Port))
	f.want("reach", true, server.OK, "no puede comprobarlo", "")
	if len(f.dials) != 0 {
		t.Error("apagado no hay nada que probar")
	}
	f.in.Phase, f.in.Online = players.PhaseRunning, true
	f.want("reach", true, server.OK, "Se llega desde tu red; desde Internet, sin comprobar", "")
	if !slices.Equal(f.dials, []string{where}) {
		t.Errorf("solo se llama a este equipo: %v", f.dials)
	}
	f.down = true
	f.want("reach", true, server.Warn, "cortafuegos", "")
	f.down = false
	f.in.Tunnel = Tunnel{Published: true, Error: "el nombre es de otra persona"}
	f.want("reach", true, server.Warn, "es de otra persona", "")
	f.in.Tunnel = Tunnel{Published: true, Open: true, Address: "amigos.ejemplo.com"}
	f.want("reach", true, server.OK, "amigos.ejemplo.com", "")
	f.in.Tunnel = Tunnel{}
	f.host = "203.0.113.7"
	f.want("reach", true, server.OK, "directamente en Internet", "")
	f.host = "100.70.1.1"
	f.want("reach", true, server.OK, "sin comprobar", "")

	f = setup(t, "server-ip=127.0.0.1\n")
	f.want("reach", true, server.Warn, "Solo se puede entrar desde este equipo", "")
	// Con la portería, ese 127.0.0.1 es del juego: los jugadores entran por otro lado.
	f.in.Gated, f.in.Phase, f.down = true, players.PhaseRunning, true
	f.want("reach", true, server.Warn, "La portería está en marcha", "")
}

func TestRealDial(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &Checker{Inspector: &server.Inspector{}}
	if err := c.dial(context.Background(), l.Addr().String()); err != nil {
		t.Error(err)
	}
	l.Close()
	if err := c.dial(context.Background(), l.Addr().String()); err == nil {
		t.Error("ya no escucha")
	}
	if total, _ := c.memory(); total <= 0 && runtime.GOOS == "windows" {
		t.Error("no leyó la memoria del equipo")
	}
	if c.address() == "" {
		t.Error("sin dirección")
	}
	if _, err := c.Run(context.Background(), Input{Situation: server.Situation{Dir: "no-existe"}}, false); err == nil {
		t.Error("carpeta inexistente")
	}
}

func TestReachDoesNotDialNonLocalServerIP(t *testing.T) {
	for _, ip := range []string{"10.1.2.3", "externo.ejemplo"} {
		f := setup(t, "server-ip="+ip+"\n")
		f.in.Phase, f.in.Online = players.PhaseRunning, true
		f.want("reach", true, server.OK, "no comprobado", "")
		if len(f.dials) != 0 {
			t.Errorf("server-ip=%s abrió conexión a %v", ip, f.dials)
		}
	}

	// Incluso llamando a dial directamente, no se conecta a direcciones que no son de este equipo.
	called := false
	c := &Checker{Inspector: &server.Inspector{}, Dial: func(context.Context, string) error {
		called = true
		return nil
	}}
	if err := c.dial(context.Background(), "10.1.2.3:25565"); err == nil || called {
		t.Errorf("dial debía rechazar 10.1.2.3 sin conectar: err=%v called=%v", err, called)
	}
}
