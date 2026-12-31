package instance

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/internal/testgame"
	"github.com/skulls562/colmena/templates"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	testgame.MaybeRun()
	os.Exit(m.Run())
}

const patience = 15 * time.Second

var ctx = context.Background()

// Plantillas solo para pruebas; todas lanzan el juego falso.
var testTemplates = fstest.MapFS{
	"signal.yaml": {Data: []byte(`
schema: 1
id: signal
version: 1.0.0
name: Con señal
variables: [{key: crash, type: string, default: 0s}]
start: {default: {command: "{{sys.colmena}}", args: [testgame, --startup=1ms, "--crash-after={{vars.crash}}"]}}
stop: {signal: interrupt, timeout_s: 60}
`)},
	"broken.yaml": {Data: []byte(`
schema: 1
id: broken
version: 1.0.0
name: Sin programa
start: {default: {command: bin/no-existe}}
stop: {command: stop}
restart: {enabled: true, max_attempts: 2, delay_s: 1}
`)},
	"nofile.yaml": {Data: []byte(`
schema: 1
id: nofile
version: 1.0.0
name: Instalación fallida
start: {default: {command: x}}
stop: {command: stop}
install: [{extract: {src: falta.zip}}]
`)},
	"beos.yaml": {Data: []byte(`
schema: 1
id: other-os
version: 1.0.0
name: Otro sistema
start: {OTHER: {command: x}}
stop: {command: stop}
`)},
}

type fixture struct {
	*Manager
	t     *testing.T
	dir   string
	store *store.Store
}

func setup(t *testing.T) *fixture { return setupIn(t, t.TempDir()) }

func setupIn(t *testing.T, dir string) *fixture {
	t.Helper()
	other := "linux"
	if os.PathSeparator == '/' {
		other = "windows"
	}
	extra := fstest.MapFS{}
	for name, f := range testTemplates {
		extra[name] = &fstest.MapFile{Data: []byte(strings.Replace(string(f.Data), "OTHER", other, 1))}
	}
	catalog, err := template.LoadCatalog(templates.FS, fs.FS(extra))
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(dir, "colmena.db"))
	if err != nil {
		t.Fatal(err)
	}
	iso, err := isolate.New(isolate.Options{Confine: true})
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(ctx, Options{
		Store: s, Catalog: catalog, Isolator: iso, Installer: install.New(nil, ""), Log: slog.New(slog.DiscardHandler),
		DataDir: dir, Exe: exe, ReservedPorts: []int{8420},
		SampleEvery: 50 * time.Millisecond, StoreEvery: 200 * time.Millisecond, Second: 300 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{Manager: m, t: t, dir: dir, store: s}
	t.Cleanup(f.close)
	return f
}

func (f *fixture) close() {
	c, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	f.Shutdown(c)
	f.store.Close()
}

func ptr[T any](v T) *T { return &v }

// create crea una instancia y espera a que quede instalada.
func (f *fixture) create(in Input) string {
	f.t.Helper()
	if in.Name == nil {
		in.Name = ptr("Prueba")
	}
	if in.Template == nil {
		in.Template = ptr("testgame")
	}
	if *in.Template == "testgame" {
		vars := map[string]any{"bots": 0}
		for k, v := range in.Variables {
			vars[k] = v
		}
		in.Variables = vars
	}
	v, err := f.Create(ctx, in)
	if err != nil {
		f.t.Fatal(err)
	}
	f.until(v.ID, "instalada", func(v View) bool { return v.Install.Status == InstallReady })
	return v.ID
}

func (f *fixture) view(id string) View {
	f.t.Helper()
	i, err := f.Get(id)
	if err != nil {
		f.t.Fatal(err)
	}
	return i.View()
}

func (f *fixture) until(id, what string, cond func(View) bool) View {
	f.t.Helper()
	deadline := time.Now().Add(patience)
	for {
		v := f.view(id)
		if cond(v) {
			return v
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("no llegó a: %s\n%+v\n%s", what, v, f.log(id))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (f *fixture) state(id string, s State) View {
	f.t.Helper()
	return f.until(id, string(s), func(v View) bool { return v.State == s })
}

func (f *fixture) log(id string) string {
	i, err := f.Get(id)
	if err != nil {
		return ""
	}
	events, sub := i.Subscribe(consoleLines)
	sub.Cancel()
	var b strings.Builder
	for _, e := range events {
		if e.Type == console.EventLine {
			b.WriteString(e.Level + " " + e.Text + "\n")
		}
	}
	return b.String()
}

func (f *fixture) logs(id, pattern string) []string {
	f.t.Helper()
	re := regexp.MustCompile(pattern)
	f.until(id, "consola con "+pattern, func(View) bool { return re.MatchString(f.log(id)) })
	return re.FindStringSubmatch(f.log(id))
}

func (f *fixture) must(v View, err error) View {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

func wantKind(t *testing.T, err error, kind fault.Kind, field string) {
	t.Helper()
	e, ok := fault.As(err)
	if !ok || e.Kind != kind || (field != "" && e.Field != field) {
		t.Errorf("error %v (%+v); quería clase %d en %q", err, e, kind, field)
	}
}

func TestFullLifecycle(t *testing.T) {
	f := setup(t)
	id := f.create(Input{Variables: map[string]any{"max_players": 5, "token": "supersecreto"}, Tags: &[]string{"a", " a ", "b"}})
	v := f.view(id)
	if v.State != StateStopped || v.Metrics != nil || len(v.Tags) != 2 || v.Variables["max_players"] != 5 {
		t.Errorf("recién creada: %+v", v)
	}
	if v.Variables["token"] != nil || !slices.Equal(v.SecretsSet, []string{"token"}) {
		t.Errorf("el secreto se filtra: %+v", v.Variables)
	}
	if v := f.must(f.Start(id)); v.State != StateStarting && v.State != StateRunning {
		t.Errorf("tras encender: %s", v.State)
	}
	_, err := f.Start(id)
	wantKind(t, err, fault.KindConflict, "")
	v = f.state(id, StateRunning)
	if v.StartedAt == nil {
		t.Error("falta started_at")
	}
	cfg, err := os.ReadFile(filepath.Join(v.Dir, "config", "servidor.txt"))
	if err != nil || !strings.Contains(string(cfg), "nombre=Prueba\npuerto=27500\njugadores=5") {
		t.Errorf("configuración: %q, %v", cfg, err)
	}

	for _, c := range []string{"join Ana", "join Leo", "leave Ana", "say hola", "token"} {
		if err := f.Command(id, c); err != nil {
			t.Fatal(err)
		}
	}
	f.logs(id, `chat .*<Servidor> hola`)
	f.logs(id, `command join Ana`)
	f.logs(id, `El token es \*\*\*`)
	if err := f.Command(id, "say supersecreto"); err != nil {
		t.Fatal(err)
	}
	f.logs(id, `command say \*\*\*`)
	if strings.Contains(f.log(id), "supersecreto") {
		t.Error("el secreto aparece en la consola")
	}
	v = f.until(id, "métricas", func(v View) bool { return v.Metrics != nil && v.Metrics.Players == 1 && v.Metrics.RAMMB > 0 })
	if !slices.Equal(v.Players, []string{"Leo"}) || v.Metrics.PlayersMax != 5 || v.Metrics.RAMMaxMB != 256 {
		t.Errorf("jugadores %v, métricas %+v", v.Players, v.Metrics)
	}

	if v := f.must(f.Stop(id)); v.State != StateStopping {
		t.Errorf("tras apagar: %s", v.State)
	}
	v = f.state(id, StateStopped)
	if *v.ExitCode != 0 || v.Metrics != nil || len(v.Players) != 0 || v.LastError != "" {
		t.Errorf("apagada con código %d: %+v\n%s", *v.ExitCode, v, f.log(id))
	}
	f.logs(id, "Servidor cerrado")
	_, err = f.Stop(id)
	wantKind(t, err, fault.KindConflict, "")
	wantKind(t, f.Command(id, "say x"), fault.KindConflict, "")
	points, err := f.store.Metrics(ctx, id, time.Now().Add(-time.Hour), time.Millisecond)
	// El último punto puede caer cuando el proceso ya salía, sin memoria: basta con que alguno la tenga.
	if err != nil || !slices.ContainsFunc(points, func(p store.MetricPoint) bool { return p.RAMMB > 0 }) {
		t.Errorf("no se guardaron métricas: %v, %v", points, err)
	}
}

func TestHungServerIsForcedAndLeavesNoOrphans(t *testing.T) {
	f := setup(t)
	id := f.create(Input{Variables: map[string]any{"hang": true}})
	f.must(f.Start(id))
	f.state(id, StateRunning)
	i, _ := f.Get(id)
	i.mu.Lock()
	pid := i.run.proc.PID()
	i.mu.Unlock()
	_ = f.Command(id, "child")
	child := f.logs(id, `Proceso hijo (\d+)`)[1]
	f.must(f.Stop(id))
	v := f.state(id, StateStopped)
	f.logs(id, "No se cerró a tiempo; se fuerza el cierre")
	if v.LastError != "" {
		t.Errorf("un apagado pedido no es una caída: %q", v.LastError)
	}
	for _, p := range []string{child, itoa(pid)} {
		if processExists(t, p) {
			t.Errorf("el proceso %s sigue vivo", p)
		}
	}
}

func TestKillAndRestart(t *testing.T) {
	f := setup(t)
	id := f.create(Input{})
	_, err := f.Kill(id)
	wantKind(t, err, fault.KindConflict, "")
	f.must(f.Restart(id)) // apagada: solo enciende
	first := f.state(id, StateRunning).StartedAt
	f.must(f.Restart(id))
	v := f.until(id, "reiniciada", func(v View) bool { return v.State == StateRunning && v.StartedAt.After(*first) })
	if v.ExitCode != nil {
		t.Error("exit_code debe vaciarse al encender de nuevo")
	}
	// Apagar durante un reinicio cancela el encendido.
	f.must(f.Restart(id))
	f.must(f.Stop(id))
	f.state(id, StateStopped)
	time.Sleep(100 * time.Millisecond)
	f.state(id, StateStopped)

	f.must(f.Start(id))
	f.must(f.Kill(id))
	if v := f.state(id, StateStopped); *v.ExitCode == 0 {
		t.Error("un cierre forzado no da código 0")
	}
}

func TestSignalStopAndNoReadyPattern(t *testing.T) {
	f := setup(t)
	id := f.create(Input{Template: ptr("signal")})
	f.must(f.Start(id))
	f.state(id, StateRunning) // sin patrón de listo: encendida desde el principio
	f.logs(id, "Servidor listo")
	f.must(f.Stop(id))
	if v := f.state(id, StateStopped); *v.ExitCode != 0 {
		t.Errorf("código %d", *v.ExitCode)
	}
	f.logs(id, "Señal de cierre recibida")
}

func TestCrashWithoutRetry(t *testing.T) {
	f := setup(t)
	id := f.create(Input{})
	f.must(f.Start(id))
	f.state(id, StateRunning)
	_ = f.Command(id, "crash")
	v := f.state(id, StateCrashed)
	if *v.ExitCode != testgame.ExitCrash || !strings.Contains(v.LastError, "código 42") {
		t.Errorf("%+v", v)
	}
	f.must(f.Start(id)) // se puede volver a encender a mano
	if v := f.state(id, StateRunning); v.LastError != "" {
		t.Error("el error viejo debe borrarse")
	}
	_ = f.Command(id, "stop") // el propio juego se apaga: no es una caída
	f.state(id, StateStopped)
	f.logs(id, "El servidor se cerró solo")
}

func TestCrashRetriesUntilTheLimit(t *testing.T) {
	f := setup(t)
	id := f.create(Input{Template: ptr("signal"), Variables: map[string]any{"crash": "1ms"},
		Restart: &template.Restart{Enabled: true, MaxAttempts: 2, DelayS: 1}})
	f.must(f.Start(id))
	f.logs(id, `(?s)Reintento 1 de 2.*Reintento 2 de 2.*Se agotaron los 2 reintentos`)
	f.state(id, StateCrashed)
}

func TestStopCancelsAPendingRetry(t *testing.T) {
	f := setup(t)
	for name, stop := range map[string]func(string) (View, error){"stop": f.Stop, "kill": f.Kill} {
		id := f.create(Input{Name: &name, Template: ptr("signal"), Variables: map[string]any{"crash": "1ms"},
			Restart: &template.Restart{Enabled: true, MaxAttempts: 2, DelayS: 3000}})
		f.must(f.Start(id))
		f.logs(id, "Reintento 1 de 2")
		if v := f.must(stop(id)); v.State != StateStopped {
			t.Errorf("%s: %s", name, v.State)
		}
	}
}

func TestLaunchFailure(t *testing.T) {
	f := setup(t)
	id := f.create(Input{Template: ptr("broken")})
	_, err := f.Start(id)
	wantKind(t, err, fault.KindConflict, "")
	if !strings.Contains(err.Error(), "no existe el programa") {
		t.Errorf("error poco claro: %v", err)
	}
	f.logs(id, "Se agotaron los 2 reintentos")
	if v := f.view(id); v.State != StateCrashed || v.LastError == "" {
		t.Errorf("%+v", v)
	}
}

func TestInstallFailureBlocksStart(t *testing.T) {
	f := setup(t)
	v := f.must(f.Create(ctx, Input{Name: ptr("x"), Template: ptr("nofile")}))
	v = f.until(v.ID, "fallo", func(v View) bool { return v.Install.Status == InstallFailed })
	if !strings.Contains(v.Install.Error, "Extraer falta.zip") {
		t.Errorf("%+v", v.Install)
	}
	_, err := f.Start(v.ID)
	wantKind(t, err, fault.KindConflict, "")
	f.must(f.Reinstall(v.ID))
	f.until(v.ID, "segundo fallo", func(v View) bool { return v.Install.Status == InstallFailed })
}

func TestCreateValidation(t *testing.T) {
	f := setup(t)
	name, tpl := ptr("x"), ptr("testgame")
	cases := []struct {
		field string
		kind  fault.Kind
		in    Input
	}{
		{"name", fault.KindInvalid, Input{Template: tpl}},
		{"name", fault.KindInvalid, Input{Name: ptr("  "), Template: tpl}},
		{"name", fault.KindInvalid, Input{Name: ptr("a\nb"), Template: tpl}},
		{"name", fault.KindInvalid, Input{Name: ptr(strings.Repeat("a", 61)), Template: tpl}},
		{"template", fault.KindInvalid, Input{Name: name}},
		{"template", fault.KindInvalid, Input{Name: name, Template: ptr("../../x")}},
		{"template", fault.KindInvalid, Input{Name: name, Template: ptr("other-os")}},
		{"variables.nada", fault.KindInvalid, Input{Name: name, Template: tpl, Variables: map[string]any{"nada": 1}}},
		{"variables.nada", fault.KindInvalid, Input{Name: name, Template: tpl, Variables: map[string]any{"nada": nil}}},
		{"variables.motd", fault.KindInvalid, Input{Name: name, Template: tpl, Variables: map[string]any{"motd": "a\nb"}}},
		{"variables.token", fault.KindInvalid, Input{Name: name, Template: tpl, Variables: map[string]any{"token": "abc"}}},
		{"ports.nada", fault.KindInvalid, Input{Name: name, Template: tpl, Ports: map[string]int{"nada": 3000}}},
		{"ports.game", fault.KindInvalid, Input{Name: name, Template: tpl, Ports: map[string]int{"game": 80}}},
		{"ports.game", fault.KindInvalid, Input{Name: name, Template: tpl, Ports: map[string]int{"game": 0}}},
		{"limits", fault.KindInvalid, Input{Name: name, Template: tpl, Limits: &template.Limits{RAMMB: -1}}},
		{"restart", fault.KindInvalid, Input{Name: name, Template: tpl, Restart: &template.Restart{MaxAttempts: 99}}},
		{"tags", fault.KindInvalid, Input{Name: name, Template: tpl, Tags: &[]string{""}}},
		{"tags", fault.KindInvalid, Input{Name: name, Template: tpl, Tags: &[]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}}},
	}
	for _, c := range cases {
		_, err := f.Create(ctx, c.in)
		wantKind(t, err, c.kind, c.field)
	}
	if left, _ := os.ReadDir(filepath.Join(f.dir, "instances")); len(left) != 0 || len(f.List()) != 0 {
		t.Error("una creación rechazada dejó restos")
	}
}

func TestPortsAreAssignedWithoutClashes(t *testing.T) {
	f := setup(t)
	a, b := f.create(Input{Name: ptr("A")}), f.create(Input{})
	if p := f.view(a).Ports[0].Port; p != 27500 {
		t.Errorf("primer puerto %d", p)
	}
	if p := f.view(b).Ports[0].Port; p != 27501 {
		t.Errorf("segundo puerto %d", p)
	}
	_, err := f.Update(ctx, b, Input{Ports: map[string]int{"game": 27500}})
	wantKind(t, err, fault.KindConflict, "ports.game")
	if !strings.Contains(err.Error(), "«A»") {
		t.Errorf("debe decir quién lo usa: %v", err)
	}
	// La interfaz usa 8420 en TCP; el juego va por UDP y no choca.
	if v := f.must(f.Update(ctx, b, Input{Ports: map[string]int{"game": 8420}})); v.Ports[0].Port != 8420 {
		t.Errorf("%+v", v.Ports)
	}
	if !(portUse{1, "tcp", ""}).clashes(1, "both") || (portUse{1, "tcp", ""}).clashes(1, "udp") || (portUse{1, "tcp", ""}).clashes(2, "tcp") {
		t.Error("choque de protocolos mal calculado")
	}
}

func TestUpdate(t *testing.T) {
	f := setup(t)
	id := f.create(Input{Variables: map[string]any{"motd": "uno"}})
	v := f.must(f.Update(ctx, id, Input{Name: ptr(" Nuevo "), Autostart: ptr(true), Restart: &template.Restart{Enabled: true},
		Variables: map[string]any{"max_players": float64(9)}, Limits: &template.Limits{RAMMB: 512, CPUPercent: 50}}))
	if v.Name != "Nuevo" || !v.Autostart || v.Variables["max_players"] != 9 || v.Variables["motd"] != "uno" ||
		v.Limits.RAMMB != 512 || v.Restart != (template.Restart{Enabled: true, MaxAttempts: 3, DelayS: 5}) {
		t.Errorf("%+v", v)
	}
	if v = f.must(f.Update(ctx, id, Input{Variables: map[string]any{"motd": nil}})); v.Variables["motd"] != "Hola" {
		t.Error("null debe volver al valor de la plantilla")
	}
	_, err := f.Update(ctx, id, Input{Template: ptr("signal")})
	wantKind(t, err, fault.KindInvalid, "template")
	_, err = f.Update(ctx, "noexiste00", Input{})
	wantKind(t, err, fault.KindNotFound, "")
	f.must(f.Start(id))
	_, err = f.Update(ctx, id, Input{Limits: &template.Limits{}})
	wantKind(t, err, fault.KindConflict, "")
	f.must(f.Update(ctx, id, Input{Name: ptr("En marcha")})) // el nombre sí se puede
	_, err = f.Reinstall(id)
	wantKind(t, err, fault.KindConflict, "")
}

func TestDeleteMovesFilesToTrash(t *testing.T) {
	f := setup(t)
	id := f.create(Input{})
	i, _ := f.Get(id)
	_, sub := i.Subscribe(0)
	f.must(f.Start(id))
	wantKind(t, f.Delete(ctx, id), fault.KindConflict, "")
	f.must(f.Stop(id))
	f.state(id, StateStopped)
	if err := f.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	for range sub.C {
	}
	if !sub.Removed() {
		t.Error("quien miraba la consola debe enterarse")
	}
	trash, _ := filepath.Glob(filepath.Join(f.dir, "trash", id+"-*", "config", "servidor.txt"))
	if len(trash) != 1 {
		t.Error("los archivos deben quedar en la papelera")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "instances", id)); err == nil {
		t.Error("la carpeta sigue en su sitio")
	}
	wantKind(t, f.Delete(ctx, id), fault.KindNotFound, "")
	for _, err := range []error{i.start(true), i.requestStop(false), i.kill()} {
		wantKind(t, err, fault.KindNotFound, "")
	}
	_, err := f.Start(id)
	wantKind(t, err, fault.KindNotFound, "")
}

func TestCommandValidation(t *testing.T) {
	f := setup(t)
	id := f.create(Input{})
	f.must(f.Start(id))
	f.state(id, StateRunning)
	for _, bad := range []string{"", "   ", "say a\nstop", "a\x00", strings.Repeat("a", 501), "\xff"} {
		wantKind(t, f.Command(id, bad), fault.KindInvalid, "text")
	}
}

func TestReloadAfterRestart(t *testing.T) {
	dir := t.TempDir()
	f := setupIn(t, dir)
	auto := f.create(Input{Name: ptr("auto"), Autostart: ptr(true), Variables: map[string]any{"token": "supersecreto"}})
	half := f.create(Input{Name: ptr("a medias")})
	gone := f.create(Input{Name: ptr("huérfana")})
	f.must(f.Start(auto))
	f.state(auto, StateRunning)
	f.close()
	// Simula una instalación interrumpida y una plantilla que ya no existe.
	s, err := store.Open(filepath.Join(dir, "colmena.db"))
	if err != nil {
		t.Fatal(err)
	}
	records, _ := s.Instances(ctx)
	for _, r := range records {
		var cfg Config
		if err := json.Unmarshal(r.Config, &cfg); err != nil {
			t.Fatal(err)
		}
		switch r.ID {
		case auto:
			cfg.Variables["retirada"] = "x"
		case half:
			cfg.Install = Install{Status: InstallInstalling}
		case gone:
			cfg.Template = "borrada"
		}
		r.Config, _ = json.Marshal(cfg)
		if err := s.SaveInstance(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()

	f = setupIn(t, dir)
	if v := f.view(auto); v.State != StateStopped || !slices.Equal(v.SecretsSet, []string{"token"}) || v.Variables["retirada"] != nil {
		t.Errorf("recargada: %+v", v)
	}
	f.Boot()
	f.state(auto, StateRunning)
	f.until(half, "reinstalada", func(v View) bool { return v.Install.Status == InstallReady })
	if v := f.view(gone); !strings.Contains(v.LastError, "falta la plantilla «borrada»") {
		t.Errorf("%+v", v)
	}
	_, err = f.Start(gone)
	wantKind(t, err, fault.KindConflict, "")
	_, err = f.Update(ctx, gone, Input{Name: ptr("x")})
	wantKind(t, err, fault.KindConflict, "")
	if err := f.Delete(ctx, gone); err != nil {
		t.Errorf("debe poder borrarse: %v", err)
	}
}

func TestShutdownForcesWhatDoesNotStop(t *testing.T) {
	f := setup(t)
	id := f.create(Input{Template: ptr("signal")})
	hung := f.create(Input{Variables: map[string]any{"hang": true}})
	f.opts.Second = time.Hour // la parada limpia nunca vence
	f.must(f.Start(id))
	f.must(f.Start(hung))
	f.state(hung, StateRunning)
	c, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { f.Shutdown(c); close(done) }()
	select {
	case <-done:
	case <-time.After(patience):
		t.Fatal("el cierre se quedó colgado")
	}
	for _, x := range []string{id, hung} {
		if v := f.view(x); v.State != StateStopped {
			t.Errorf("%s: %s", x, v.State)
		}
	}
	_, err := f.Start(id)
	wantKind(t, err, fault.KindConflict, "")
	_, err = f.Create(ctx, Input{})
	wantKind(t, err, fault.KindConflict, "")
}

func TestResolveCommand(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "bin", "srv.exe")
	_ = os.MkdirAll(filepath.Dir(exe), 0o755)
	_ = os.WriteFile(exe, nil, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "bin", "x.bat"), nil, 0o755)
	if got, err := resolveCommand(dir, "bin/srv.exe"); err != nil || got != exe {
		t.Errorf("%q, %v", got, err)
	}
	for _, bad := range []string{"../srv.exe", "bin/x.bat", "bin/nada", "programa-que-no-existe", "./bin/."} {
		if got, err := resolveCommand(dir, bad); err == nil {
			t.Errorf("%s: aceptó %q", bad, got)
		}
	}
}

func TestEnvironmentDoesNotLeakSecrets(t *testing.T) {
	t.Setenv("CLAVE_PRIVADA", "x")
	exe, _ := os.Executable()
	i := &Instance{id: "i", dir: t.TempDir(), tpl: &template.Template{}}
	spec, _, err := i.launchSpec(template.Context{ColmenaExe: exe},
		template.Start{Command: "{{sys.colmena}}", Env: map[string]string{"MODO": "{{instance.id}}"}})
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Join(spec.Env, "\n")
	if strings.Contains(env, "CLAVE_PRIVADA") || !strings.Contains(env, "PATH=") && !strings.Contains(env, "Path=") {
		t.Errorf("entorno: %s", env)
	}
	if !slices.Contains(spec.Env, "MODO=") {
		t.Errorf("falta la variable de la plantilla: %s", env)
	}
}

func TestAccumulatorAverages(t *testing.T) {
	var saved []store.MetricPoint
	a := accumulator{every: time.Minute, save: func(p store.MetricPoint) { saved = append(saved, p) }}
	base := time.UnixMilli(0)
	a.add(base.Add(time.Second), console.Metrics{CPU: 10, RAMMB: 100, Players: 3})
	a.add(base.Add(2*time.Second), console.Metrics{CPU: 21, RAMMB: 200, Players: 1})
	a.add(base.Add(61*time.Second), console.Metrics{CPU: 1})
	a.flush()
	a.flush()
	if len(saved) != 2 || saved[0] != (store.MetricPoint{TS: 0, CPU: 15.5, RAMMB: 150, Players: 3}) || saved[1].TS != 60_000 {
		t.Errorf("%+v", saved)
	}
	if cpuPercent(time.Second, 0) != 0 || cpuPercent(-1, 1) != 0 || cpuPercent(time.Hour, time.Second) != 100 {
		t.Error("porcentaje de CPU fuera de rango")
	}
}
