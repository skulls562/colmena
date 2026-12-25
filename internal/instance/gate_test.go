package instance

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/internal/testgame"
)

// fakeMinecraft arranca el juego falso y anota lo que se le pidió.
type fakeMinecraft struct {
	exe string
	// deaf: su software no entiende la IP real.
	deaf bool
	mu   sync.Mutex
	jobs []install.Job
}

func (p *fakeMinecraft) Install(context.Context, install.Job) error { return nil }

func (p *fakeMinecraft) Prepare(job install.Job) (install.Command, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.jobs = append(p.jobs, job)
	return install.Command{Path: p.exe, Args: []string{testgame.Subcommand, "--startup=1ms", "--port=" + job.Params["port"]}, RealIP: job.RealIP && !p.deaf}, nil
}

func (p *fakeMinecraft) last() install.Job {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.jobs[len(p.jobs)-1]
}

// doorman anota los pasos que se abren y cuántos siguen abiertos.
type doorman struct {
	mu    sync.Mutex
	doors []Door
	open  int
	fail  error
}

func (d *doorman) do(door Door) (func(), error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fail != nil {
		return nil, d.fail
	}
	d.doors = append(d.doors, door)
	d.open++
	return func() { d.mu.Lock(); defer d.mu.Unlock(); d.open-- }, nil
}

func (d *doorman) state() (last Door, open int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.doors) > 0 {
		last = d.doors[len(d.doors)-1]
	}
	return last, d.open
}

func gated(t *testing.T) (*fixture, *fakeMinecraft, *doorman, string) {
	t.Helper()
	f := setup(t)
	mc, dm := &fakeMinecraft{exe: f.opts.Exe}, &doorman{}
	f.opts.Installer.Register(template.MinecraftServer, mc)
	f.opts.Doors = dm.do
	return f, mc, dm, f.minecraft()
}

func (f *fixture) minecraft() string {
	f.t.Helper()
	// En un puerto libre: el habitual puede ser el de un Minecraft de verdad en este equipo.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		f.t.Fatal(err)
	}
	defer l.Close()
	return f.create(Input{Template: ptr("minecraft-java"), Variables: map[string]any{"eula_accepted": true}, Ports: map[string]int{"game": l.Addr().(*net.TCPAddr).Port}})
}

// gatedAgain enciende una instancia con portería. Otra prueba de otro paquete, a la vez, puede haber cogido el
// puerto interno: entonces se elige otro, como hace una persona.
func (f *fixture) gatedAgain(id string) Gate {
	f.t.Helper()
	for tries := 0; ; tries++ {
		_, err := f.Start(id)
		if err == nil {
			break
		}
		if !strings.Contains(err.Error(), "otro programa usa el puerto") || tries == 10 {
			f.t.Fatal(err)
		}
		if err := f.SetGate(ctx, id, true); err != nil {
			f.t.Fatal(err)
		}
	}
	f.until(id, "en marcha", func(View) bool { i, _ := f.Get(id); _, on := i.ActiveGate(); return on })
	return f.gate(id)
}

func (f *fixture) gate(id string) Gate {
	f.t.Helper()
	i, err := f.Get(id)
	if err != nil {
		f.t.Fatal(err)
	}
	return i.Gate()
}

func (f *fixture) running(id string) {
	f.t.Helper()
	if _, err := f.Start(id); err != nil {
		f.t.Fatal(err)
	}
	f.until(id, "en marcha", func(View) bool { i, _ := f.Get(id); _, on := i.ActiveGate(); return on })
}

func TestGateMovesTheGameToAnotherPort(t *testing.T) {
	f, mc, dm, id := gated(t)
	port := f.view(id).Ports[0].Port
	f.running(id)
	if job := mc.last(); job.Loopback || job.Params["port"] != strconv.Itoa(port) {
		t.Errorf("sin portería nada cambia: %+v", job)
	}
	if d, open := dm.state(); d != (Door{Instance: id, Public: port, Backend: port, Dir: f.folder(id)}) || open != 1 {
		t.Errorf("%+v %d", d, open)
	}
	// Con la instancia en marcha se guarda, pero vale al reiniciar.
	if err := f.SetGate(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	g := f.gate(id)
	i, _ := f.Get(id)
	if now, _ := i.ActiveGate(); !g.On || g.Port < gateBase || now.On {
		t.Errorf("elegida %+v, en uso %+v", g, now)
	}
	if _, err := f.Stop(id); err != nil {
		t.Fatal(err)
	}
	f.state(id, StateStopped)
	if _, open := dm.state(); open != 0 {
		t.Error("el paso quedó abierto")
	}
	g = f.gatedAgain(id)
	if job := mc.last(); !job.Loopback || job.Params["port"] != strconv.Itoa(g.Port) {
		t.Errorf("%+v", job)
	}
	if d, _ := dm.state(); d != (Door{Instance: id, Gated: true, Public: port, Backend: g.Port, Dir: f.folder(id)}) {
		t.Errorf("%+v", d)
	}
	if v := f.view(id); v.Ports[0].Port != port {
		t.Errorf("el puerto de los jugadores no cambia: %+v", v.Ports)
	}
	if params, err := i.ProviderParams(); err != nil || params["port"] != strconv.Itoa(port) {
		t.Errorf("%v %v", params, err)
	}
	if err := f.SetGate(ctx, id, false); err != nil || f.gate(id).On {
		t.Errorf("%v", err)
	}
}

// TestRealIPGoesWithTheGate: la portería solo manda la cabecera si el juego que se encendió la espera, y
// quitar la portería también la quita: sin ella, el juego creería a cualquiera de la red.
func TestRealIPGoesWithTheGate(t *testing.T) {
	f, mc, dm, id := gated(t)
	if err := f.SetRealIP(ctx, id, true); !fault.Is(err, fault.KindConflict) {
		t.Errorf("sin portería: %v", err)
	}
	if err := errors.Join(f.SetGate(ctx, id, true), f.SetRealIP(ctx, id, true)); err != nil {
		t.Fatal(err)
	}
	i, _ := f.Get(id)
	for _, deaf := range []bool{false, true} {
		mc.deaf = deaf
		f.gatedAgain(id)
		d, _ := dm.state()
		if job := mc.last(); !job.RealIP || !job.Loopback || d.RealIP == deaf || !d.Gated {
			t.Errorf("sordo %v: %+v %+v", deaf, job, d)
		}
		if now, _ := i.ActiveGate(); now.RealIP == deaf || !i.Gate().RealIP {
			t.Errorf("sordo %v: en uso %+v", deaf, now)
		}
		if _, err := f.Stop(id); err != nil {
			t.Fatal(err)
		}
		f.state(id, StateStopped)
	}
	if err := errors.Join(f.SetGate(ctx, id, false), f.SetGate(ctx, id, true)); err != nil || f.gate(id).RealIP {
		t.Errorf("%+v %v", f.gate(id), err)
	}
	if err := f.SetRealIP(ctx, "noexiste", true); !fault.Is(err, fault.KindNotFound) {
		t.Error(err)
	}
}

func TestGatePortIsReserved(t *testing.T) {
	f, _, _, a := gated(t)
	b := f.minecraft()
	for _, id := range []string{a, b} {
		if err := f.SetGate(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	first, second := f.gate(a).Port, f.gate(b).Port
	if first == second {
		t.Errorf("dos instancias comparten el puerto %d", first)
	}
	for _, id := range []string{a, b} {
		if _, err := f.Update(ctx, id, Input{Ports: map[string]int{"game": first}}); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "portería") {
			t.Errorf("el puerto interno se pudo repartir: %v", err)
		}
	}
	// Apagada y con el puerto ocupado por otro programa: no enciende, y repetir la orden busca otro.
	l, err := net.Listen("tcp", net.JoinHostPort(loopback, strconv.Itoa(first)))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err := f.Start(a); err == nil || !strings.Contains(err.Error(), strconv.Itoa(first)) {
		t.Errorf("%v", err)
	}
	if err := f.SetGate(ctx, a, true); err != nil || f.gate(a).Port == first || f.gate(a).Port == second {
		t.Errorf("%+v %v", f.gate(a), err)
	}
}

func TestGateFailsClosed(t *testing.T) {
	f, mc, dm, id := gated(t)
	if err := f.SetGate(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	dm.fail = errors.New("puerto ocupado")
	if _, err := f.Start(id); err == nil || !strings.Contains(err.Error(), "puerto ocupado") || f.view(id).State != StateCrashed {
		t.Errorf("%v", err)
	}
	f.opts.Doors = nil
	if _, err := f.Start(id); err == nil {
		t.Error("sin portería no se puede encender una instancia que la usa")
	}
	f.opts.Doors, dm.fail, mc.exe = dm.do, nil, mc.exe+"-no-existe"
	if _, err := f.Start(id); err == nil {
		t.Error("el programa no existe")
	}
	if _, open := dm.state(); open != 0 {
		t.Error("el paso quedó abierto tras fallar")
	}
	game := f.create(Input{})
	if err := f.SetGate(ctx, game, true); !fault.Is(err, fault.KindConflict) {
		t.Errorf("esa plantilla no admite portería: %v", err)
	}
	if err := f.SetGate(ctx, "noexiste", true); !fault.Is(err, fault.KindNotFound) {
		t.Error(err)
	}
}

// TestOldInstancesKeepWorking lee una configuración guardada antes de que existiera la portería.
func TestOldInstancesKeepWorking(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"name":"Vieja","template":"minecraft-java","ports":{"game":25565}}`), &cfg); err != nil || cfg.Gate.On {
		t.Errorf("%+v %v", cfg, err)
	}
	if data, err := json.Marshal(cfg); err != nil || strings.Contains(string(data), "gate") {
		t.Errorf("%s %v", data, err)
	}
}

func TestPublishAccess(t *testing.T) {
	f := setup(t)
	id := f.create(Input{})
	i, _ := f.Get(id)
	_, sub := i.Subscribe(0)
	defer sub.Cancel()
	f.PublishAccess("noexiste", console.Access{})
	want := console.Access{Request: "abc", Name: "Ana", Invited: true, Pending: 2}
	f.PublishAccess(id, want)
	select {
	case e := <-sub.C:
		data, _ := json.Marshal(e)
		if e.Access == nil || *e.Access != want || string(data) != `{"type":"access","access":{"request":"abc","name":"Ana","invited":true,"pending":2}}` {
			t.Errorf("%s", data)
		}
	case <-time.After(patience):
		t.Error("no llegó")
	}
}

func TestFreeGatePort(t *testing.T) {
	var used []portUse
	for n := range 5 {
		used = append(used, portUse{gateBase + n, template.ProtocolTCP, ""})
	}
	got := freeGatePort(used, gateBase+5)
	if got <= gateBase+5 || slices.ContainsFunc(used, func(u portUse) bool { return u.port == got }) {
		t.Error(got)
	}
}

func TestWakeSleepsAndStopsWhenEmpty(t *testing.T) {
	f := setup(t)
	f.opts.Installer.Register(template.MinecraftServer, &fakeMinecraft{exe: f.opts.Exe})
	f.opts.Doors = (&doorman{}).do
	var mu sync.Mutex
	var waker Waker
	f.opts.Sleepers = func(_ Door, w Waker) (func(), error) {
		mu.Lock()
		defer mu.Unlock()
		waker = w
		return func() {}, nil
	}
	f.opts.SampleEvery, f.opts.Second = 10*time.Millisecond, time.Millisecond
	id := f.minecraft()
	i, _ := f.Get(id)
	if i.Asleep() {
		t.Fatal("la opción viene apagada")
	}
	if err := f.SetWake(ctx, id, Wake{On: true, IdleMinutes: 1}); err != nil {
		t.Fatal(err)
	}
	if !i.Asleep() {
		t.Fatal("apagada y con la opción, tiene que escuchar")
	}
	release, err := i.Seize("copiando")
	if err != nil {
		t.Fatal(err)
	}
	if waker.Ready() {
		t.Error("no se despierta con una copia en curso")
	}
	release()
	waker.Wake()
	i.mu.Lock()
	i.ready() // el juego falso no dice la línea de «listo» de Minecraft
	i.mu.Unlock()
	f.until(id, "apagada por vacía y escuchando otra vez", func(v View) bool { return v.State == StateStopped && i.Asleep() })
}

func (f *fixture) folder(id string) string {
	i, _ := f.Get(id)
	return i.Dir()
}
