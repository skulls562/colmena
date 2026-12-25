package doctor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/templates"
)

type memSettings struct {
	mu   sync.Mutex
	data map[string]string
}

func (m *memSettings) Setting(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data[key], nil
}

func (m *memSettings) SetSetting(_ context.Context, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = map[string]string{}
	}
	m.data[key] = value
	return nil
}

// fakeInstance es una instancia de Minecraft de mentira con la consola de verdad: las líneas pasan
// por el mismo intérprete que usa Colmena, con los patrones de la plantilla.
type fakeInstance struct {
	id, dir string
	hub     *console.Hub
	tpl     *template.Template
	parser  *console.Parser

	mu      sync.Mutex
	state   instance.State
	lastErr string
	params  map[string]string
}

func loadTemplate(t testing.TB) *template.Template {
	t.Helper()
	catalog, err := template.LoadCatalog(templates.FS)
	if err != nil {
		t.Fatal(err)
	}
	tpl, ok := catalog.Get("minecraft-java")
	if !ok {
		t.Fatal("falta la plantilla minecraft-java")
	}
	return tpl
}

func newFake(t testing.TB, id string) *fakeInstance {
	tpl := loadTemplate(t)
	return &fakeInstance{
		id: id, dir: t.TempDir(), hub: console.NewHub(2000, "stopped"), tpl: tpl, parser: console.NewParser(tpl.Patterns()),
		state: instance.StateStopped, params: map[string]string{"software": "paper", "mc_version": "1.21.11", "ram_mb": "2048", "port": "25565"},
	}
}

func (f *fakeInstance) ID() string                   { return f.id }
func (f *fakeInstance) Dir() string                  { return f.dir }
func (f *fakeInstance) Template() *template.Template { return f.tpl }
func (f *fakeInstance) Subscribe(n int) ([]console.Event, *console.Subscription) {
	return f.hub.Subscribe(n)
}
func (f *fakeInstance) ProviderParams() (map[string]string, error) { return f.params, nil }
func (f *fakeInstance) View() instance.View {
	f.mu.Lock()
	defer f.mu.Unlock()
	return instance.View{ID: f.id, State: f.state, LastError: f.lastErr}
}

func (f *fakeInstance) setState(s instance.State, lastErr string) {
	f.mu.Lock()
	f.state, f.lastErr = s, lastErr
	f.mu.Unlock()
	f.hub.PublishState(string(s))
}

// say publica una línea como la publicaría Colmena: con el nivel que le da la plantilla.
func (f *fakeInstance) say(text string) {
	f.hub.PublishLine(console.Line{TS: time.Now().UnixMilli(), Level: f.parser.Parse(text, true).Level, Text: text, Whole: true})
}

// sayAt lo mismo con la hora que se diga.
func (f *fakeInstance) sayAt(at time.Time, text string) {
	f.hub.PublishLine(console.Line{TS: at.UnixMilli(), Level: f.parser.Parse(text, true).Level, Text: text, Whole: true})
}

func (f *fakeInstance) sayLevel(level, text string) {
	f.hub.PublishLine(console.Line{TS: time.Now().UnixMilli(), Level: level, Text: text, Whole: true})
}

type fakeHost struct {
	mu      sync.Mutex
	insts   map[string]*fakeInstance
	started []string
	fail    error
}

func (h *fakeHost) IDs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var ids []string
	for id := range h.insts {
		ids = append(ids, id)
	}
	return ids
}

func (h *fakeHost) Get(id string) (Instance, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f, ok := h.insts[id]; ok {
		return f, nil
	}
	return nil, errors.New("no existe")
}

func (h *fakeHost) Start(id string) error {
	h.mu.Lock()
	h.started = append(h.started, id)
	f, err := h.insts[id], h.fail
	h.mu.Unlock()
	if err == nil {
		f.setState(instance.StateStarting, "")
	}
	return err
}

func (h *fakeHost) startCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.started)
}

type sink struct {
	mu     sync.Mutex
	joins  []string
	leaves []string
	closed int
}

func (s *sink) Observe(_ string, _ time.Time, f console.Facts) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.Join != "" {
		s.joins = append(s.joins, f.Join)
	}
	if f.Leave != "" {
		s.leaves = append(s.leaves, f.Leave)
	}
}

func (s *sink) Closed(string, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed++
}

type audited struct {
	mu      sync.Mutex
	actions []string
}

func (a *audited) record(user, action, target, detail string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.actions = append(a.actions, fmt.Sprintf("%s %s %s %s %v", user, action, target, detail, err))
}

func (a *audited) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.actions)
}

type rig struct {
	t     *testing.T
	d     *Doctor
	host  *fakeHost
	inst  *fakeInstance
	set   *memSettings
	sink  *sink
	audit *audited
}

// newRig monta un doctor que vigila una instancia, con intervalos cortos.
func newRig(t *testing.T) *rig {
	t.Helper()
	inst := newFake(t, "i1")
	host := &fakeHost{insts: map[string]*fakeInstance{"i1": inst}}
	r := &rig{t: t, host: host, inst: inst, set: &memSettings{}, sink: &sink{}, audit: &audited{}}
	r.d = New(Options{
		Host: host, Settings: r.set, Sinks: []Sink{r.sink}, Log: slog.New(slog.DiscardHandler), Audit: r.audit.record,
		Discover: 5 * time.Millisecond, Poll: 10 * time.Millisecond, RestartDelay: 30 * time.Millisecond, HostRAMMB: func() int { return 8192 },
	})
	return r
}

func (r *rig) start() {
	r.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r.d.Start(ctx)
	r.t.Cleanup(func() { cancel(); r.d.Stop() })
	r.eventually("la vigilancia empieza", func() bool { return r.d.watcher("i1") != nil })
	// Hasta que no se suscribe, lo que se publica no se ve: se espera a que cuente como suscriptor.
	r.eventually("la suscripción", func() bool {
		w := r.d.watcher("i1")
		return w != nil && w.subscribed()
	})
}

func (w *watcher) subscribed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ready
}

func (r *rig) eventually(what string, ok func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			r.t.Fatalf("no ocurrió: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// rules devuelve los incidentes por regla.
func (r *rig) rules() map[string]Incident {
	out := map[string]Incident{}
	for _, in := range r.d.Incidents("i1") {
		out[in.Rule] = in
	}
	return out
}

func (r *rig) waitRule(rule string) Incident {
	r.t.Helper()
	var got Incident
	r.eventually("el incidente "+rule, func() bool { got = r.rules()[rule]; return got.ID != "" })
	return got
}

// direct monta un watcher sin goroutines, para probar las reglas de forma determinista.
func direct(t *testing.T) (*watcher, *fakeInstance) {
	t.Helper()
	inst := newFake(t, "i1")
	d := New(Options{Host: &fakeHost{insts: map[string]*fakeInstance{"i1": inst}}, Log: slog.New(slog.DiscardHandler), HostRAMMB: func() int { return 8192 }})
	return newWatcher(d, inst), inst
}

func (w *watcher) ingest(f *fakeInstance, text string) {
	w.onLine(console.Line{TS: time.Now().UnixMilli(), Level: f.parser.Parse(text, true).Level, Text: text, Whole: true})
}

func incidentRules(w *watcher) []string {
	var out []string
	for _, in := range w.snapshot() {
		out = append(out, in.Rule)
	}
	slices.Sort(out)
	return out
}

// loadTSV lee un registro guardado de la consola: «nivel<TAB>texto» por línea; los que empiezan por
// «#» son avisos de estado que se saltan.
func loadTSV(t *testing.T, name string) []console.Line {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []console.Line
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		level, text, ok := strings.Cut(sc.Text(), "\t")
		if !ok || strings.HasPrefix(level, "#") {
			continue
		}
		out = append(out, console.Line{Level: level, Text: text})
	}
	return out
}

func TestRealPaperStartupIsQuiet(t *testing.T) {
	w, inst := direct(t)
	lines := loadTSV(t, "paper-1.21.11-console.tsv")
	if len(lines) < 50 {
		t.Fatalf("el registro de prueba es muy corto: %d", len(lines))
	}
	for _, l := range lines {
		if l.Level == console.LevelSystem || l.Level == console.LevelCommand {
			w.onLine(l)
			continue
		}
		w.ingest(inst, l.Text)
	}
	if got := incidentRules(w); len(got) != 0 {
		t.Errorf("un arranque normal de Paper no debe dar incidentes: %v", got)
	}
}

func TestRealWatchdogAndOutOfMemory(t *testing.T) {
	w, inst := direct(t)
	for _, l := range loadTSV(t, "paper-1.21.11-watchdog-oom.tsv") {
		w.ingest(inst, l.Text)
	}
	got := map[string]Incident{}
	for _, in := range w.snapshot() {
		got[in.Rule] = in
	}
	if got["watchdog"].ID == "" || got["oom"].ID == "" {
		t.Fatalf("faltan incidentes: %v", incidentRules(w))
	}
	if len(got) != 2 {
		t.Errorf("el volcado de hilos no debe llenar la lista de errores sueltos: %v", incidentRules(w))
	}
	oom := got["oom"]
	if oom.Severity != Bad || !strings.Contains(oom.Detail, "Java heap space") || oom.Count != 1 {
		t.Errorf("%+v", oom)
	}
	// Con 2048 MB y 8 GB de equipo se propone subir la memoria y bajar la distancia de vista; nada se aplica.
	var actions []string
	for _, f := range oom.Fixes {
		actions = append(actions, f.Action)
		if f.Command == "" || !f.Admin && f.Action == "set_ram" {
			t.Errorf("%+v", f)
		}
	}
	if !slices.Equal(actions, []string{"set_ram", "view_distance"}) || oom.Fixes[0].Command != "memoria del juego: 3072 MB" {
		t.Errorf("%v %+v", actions, oom.Fixes)
	}
}

func TestRealLatestLogScanOnAttach(t *testing.T) {
	w, inst := direct(t)
	if err := os.MkdirAll(filepath.Join(inst.dir, "logs"), 0o750); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("testdata", "paper-1.21.11-latest.log"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inst.dir, "logs", "latest.log"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	w.replay(nil, true)
	if got := incidentRules(w); len(got) != 0 {
		t.Errorf("el registro de un arranque normal no da incidentes: %v", got)
	}
}

// Cada caso es una línea tal como la deja la consola: nivel de la plantilla y texto. Las marcadas
// «real» salen de un Paper 1.21.11 que se ejecutó para esto; las demás reproducen el formato que
// documentan Paper, Fabric, Forge, NeoForge y Java (no se pudieron provocar aquí).
func TestRulesRecognizeKnownLines(t *testing.T) {
	cases := []struct {
		name, rule, text string
	}{
		{"real: watchdog", "watchdog", "[09:44:52 ERROR]: The server has not responded for 10 seconds! Creating thread dump"},
		{"real: colgado", "watchdog", "[09:45:42 ERROR]: The server has stopped responding! This is (probably) not a Paper bug."},
		{"real: memoria", "oom", "java.lang.OutOfMemoryError: Java heap space"},
		{"memoria en un hilo", "oom", `Exception in thread "Server thread" java.lang.OutOfMemoryError: GC overhead limit exceeded`},
		{"memoria nativa", "oom", "There is insufficient memory for the Java Runtime Environment to continue."},
		{"causa de memoria", "oom", "Caused by: java.lang.OutOfMemoryError: Metaspace"},
		{"java antiguo", "java_version", `Exception in thread "main" java.lang.UnsupportedClassVersionError: net/minecraft/bundler/Main has been compiled by a more recent version of the Java Runtime (class file version 65.0), this version of the Java Runtime only recognizes class file versions up to 61.0`},
		{"java de Paper", "java_version", "[10:00:00 ERROR]: Unsupported Java detected (61.0). This version of Minecraft requires at least Java 21. Check your Java version with the command 'java -version'."},
		{"java sin memoria", "jvm_memory", "Error occurred during initialization of VM"},
		{"java sin espacio", "jvm_memory", "Could not reserve enough space for 8388608KB object heap"},
		{"java opción", "jvm_memory", "Invalid maximum heap size: -Xmx99999999m"},
		{"eula", "eula", "[10:00:00 INFO]: You need to agree to the EULA in order to run the server. Go to eula.txt for more info."},
		{"puerto Paper", "port", "[10:00:00 WARN]: **** FAILED TO BIND TO PORT!"},
		{"puerto Fabric", "port", "[10:00:00] [Server thread/WARN]: **** FAILED TO BIND TO PORT!"},
		{"puerto excepción", "port", "[10:00:00 WARN]: The exception was: java.net.BindException: Address already in use: bind"},
		{"puerto sugerencia", "port", "[10:00:00 WARN]: Perhaps a server is already running on that port?"},
		{"puerto crudo", "port", "java.net.BindException: Address already in use"},
		{"disco", "disk", "java.io.IOException: No space left on device"},
		{"dependencia Fabric", "dependency", "\t - Mod 'Sodium' (sodium) 0.5.8 requires version 0.100.0 or later of mod 'Fabric API' (fabric-api), which is missing!"},
		{"dependencia Fabric cualquiera", "dependency", "\t - Mod 'Sodium' (sodium) 0.5.8 requires any version of mod 'Fabric API' (fabric-api), which is missing!"},
		{"dependencia Forge", "dependency", "\tMod ID: 'jei', Requested by: 'mekanism', Expected range: '[15.0,)', Actual version: '[MISSING]'"},
		{"dependencia Bukkit", "dependency", "org.bukkit.plugin.UnknownDependencyException: Unknown/missing dependency plugins: [Vault, WorldEdit]. Please download and install these plugins to run 'Foo'."},
		{"mixin mod", "mixin", "[10:00:00] [main/ERROR]: Mixin apply for mod sodium failed sodium.mixins.json:core.Foo from mod sodium -> net.minecraft.Bar"},
		{"mixin error", "mixin", "org.spongepowered.asm.mixin.throwables.MixinApplyError: Mixin [x.mixins.json:Foo] from phase [DEFAULT] in config [x.mixins.json] FAILED during APPLY"},
		{"mod de cliente", "client_mod", "java.lang.NoClassDefFoundError: net/minecraft/client/Minecraft"},
		{"mod de cliente Forge", "client_mod", "java.lang.RuntimeException: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER"},
		{"mod de cliente Fabric", "client_mod", "Cannot load class net.minecraft.client.MinecraftClient in environment type SERVER"},
		{"plugin falla", "plugin", "[10:00:00 ERROR]: Error occurred while enabling Multiverse-Core v5.0 (Is it up to date?)"},
		{"plugin evento", "plugin", "[10:00:00 ERROR]: Could not pass event PlayerJoinEvent to WorldGuard v7.0.9"},
		{"plugin no carga", "plugin_load", "[10:00:00 ERROR]: Could not load 'plugins/Foo.jar' in folder 'plugins'"},
		{"plugin de otra versión", "plugin_api", "org.bukkit.plugin.InvalidPluginException: Unsupported API version 1.22"},
		{"mundo nuevo", "world_newer", "[10:00:00 ERROR]: Failed to load level: this world was last played in a newer version of Minecraft"},
		{"informe", "crash", "[10:00:00 ERROR]: This crash report has been saved to: C:\\srv\\crash-reports\\crash-2026-12-24_10.00.00-server.txt"},
		{"excepción en el bucle", "crash", "[10:00:00 ERROR]: Encountered an unexpected exception"},
		{"no arranca", "crash", "[10:00:00] [Server thread/ERROR]: Failed to start the minecraft server"},
		{"lag", "lag", "[10:00:00 WARN]: Can't keep up! Is the server overloaded? Running 5012ms or 100 ticks behind"},
		{"lag Fabric", "lag", "[10:00:00] [Server thread/WARN]: Can't keep up! Is the server overloaded? Running 2400ms or 48 ticks behind"},
		{"lag Forge", "lag", "[24dic.2026 10:00:00.123] [Server thread/WARN] [net.minecraft.server.MinecraftServer/]: Can't keep up! Is the server overloaded? Running 2000ms or 40 ticks behind"},
		{"excepción en un hilo", "exception", `Exception in thread "Netty Epoll Server IO #1" java.lang.NullPointerException`},
		{"error sin regla", "error", "[10:00:00 ERROR]: Something very odd happened in 12345 ms"},
		{"Fabric a medio formato", "mixin", "[10:00:00] [main/ERROR] (FabricLoader) Mixin apply for mod lithium failed lithium.mixins.json"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, inst := direct(t)
			w.ingest(inst, c.text)
			got := incidentRules(w)
			if !slices.Equal(got, []string{c.rule}) {
				t.Errorf("%q dio %v; quería %s", c.text, got, c.rule)
			}
		})
	}
}

// El mod que se estaba cargando sale justo antes de la traza; si no sale, no se inventa.
func TestClientModIsNamed(t *testing.T) {
	const cause = "Caused by: java.lang.RuntimeException: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER"
	const plain = "Hay un mod que solo sirve para el cliente"
	forge := "[25dic.2026 10:00:00.123] [modloading-worker-0/ERROR] [net.minecraftforge.fml.javafmlmod.FMLModContainer/LOADING]: Failed to create mod instance. ModID: freecam, class net.xolt.freecam.forge.FreecamForge"
	for name, c := range map[string]struct {
		lines []string
		want  string
	}{
		"Forge":     {[]string{forge, "java.lang.ExceptionInInitializerError: null", "\tat java.lang.Class.forName0(Native Method) ~[?:?] {}", cause}, plain + ": freecam"},
		"Fabric":    {[]string{"java.lang.RuntimeException: Could not execute entrypoint stage 'main' due to errors, provided by 'zoomify' at 'dev.isxander.zoomify.Zoomify'!", "Caused by: java.lang.NoClassDefFoundError: net/minecraft/client/Minecraft"}, plain + ": zoomify"},
		"sin decir": {[]string{cause}, plain},
		"otra cosa": {[]string{forge, "[10:00:01] [main/INFO]: Loading 3 mods", cause}, plain},
		"inventado": {[]string{"[10:00:00 INFO]: Failed to create mod instance. ModID: bueno, class x", cause}, plain},
	} {
		w, inst := direct(t)
		for _, l := range c.lines {
			w.ingest(inst, l)
		}
		i := slices.IndexFunc(w.snapshot(), func(i Incident) bool { return i.Rule == "client_mod" })
		if i < 0 || w.snapshot()[i].Title != c.want {
			t.Errorf("%s: %+v; quería %q", name, w.snapshot(), c.want)
		}
	}
}

// Lo que un jugador puede hacer aparecer en la consola nunca debe crear un incidente.
func TestPlayerTextNeverRaisesIncidents(t *testing.T) {
	forged := []string{
		// Chat con los formatos de Paper, Fabric y Forge, también con el prefijo de «no seguro».
		"[10:00:00 INFO]: <Amigo> java.lang.OutOfMemoryError: Java heap space",
		"[10:00:00 INFO]: [Not Secure] <Amigo> **** FAILED TO BIND TO PORT!",
		"[10:00:00] [Server thread/INFO]: <Amigo> You need to agree to the EULA in order to run the server",
		"[24dic.2026 10:00:00.1] [Server thread/INFO] [net.minecraft.server.dedicated.DedicatedServer/]: <Amigo> Can't keep up! Is the server overloaded? Running 5000ms or 100 ticks behind",
		"[10:00:00 INFO]: <Amigo> [10:00:01 ERROR]: Encountered an unexpected exception",
		// Órdenes de jugadores.
		"[10:00:00 INFO]: Amigo issued server command: /msg x java.lang.OutOfMemoryError",
		"[10:00:00 INFO]: Amigo issued server command: /say **** FAILED TO BIND TO PORT!",
		// Anuncios y formatos de chat de plugins.
		"[10:00:00 INFO]: [Not Secure] [Server] Encountered an unexpected exception",
		"[10:00:00 INFO]: [Member] Amigo: FAILED TO BIND TO PORT",
		"[10:00:00 INFO]: [Admin] Amigo: java.lang.OutOfMemoryError: Java heap space",
		"[10:00:00 INFO]: Amigo was slain by Bob using [java.lang.OutOfMemoryError]",
		"[10:00:00 INFO]: Amigo: Error occurred while enabling Falso1 (Is it up to date?)",
		"[10:00:00 INFO]: Amigo lost connection: **** FAILED TO BIND TO PORT!",
		"[10:00:00 INFO]: Disconnecting Amigo (/203.0.113.9:5555): java.lang.OutOfMemoryError",
		// Nivel equivocado: una línea de información no puede ser un error de plugin.
		"[10:00:00 INFO]: Error occurred while enabling Falso2 (Is it up to date?)",
		"[10:00:00 INFO]: Can't keep up! Is the server overloaded? Running 5ms or 1 ticks behind",
		// Con el texto «en medio» de la línea.
		"[10:00:00 WARN]: Amigo dice: **** FAILED TO BIND TO PORT!",
	}
	w, inst := direct(t)
	for _, line := range forged {
		w.ingest(inst, line)
	}
	if got := incidentRules(w); len(got) != 0 {
		t.Errorf("texto de jugadores creó incidentes: %v", got)
	}
	// Un error sin regla escrito por el servidor sí se apunta, pero nunca como una regla conocida.
	w.ingest(inst, "[10:00:00 ERROR]: Amigo escribe Failed to start the minecraft server")
	if got := incidentRules(w); !slices.Equal(got, []string{"error"}) {
		t.Errorf("%v", got)
	}
	// Líneas con el nivel de chat, de comando o de sistema: no se miran aunque su texto sea de un error.
	w, _ = direct(t)
	for _, level := range []string{console.LevelChat, console.LevelCommand, console.LevelSystem} {
		w.onLine(console.Line{TS: 1, Level: level, Text: "java.lang.OutOfMemoryError: Java heap space", Whole: true})
		w.onLine(console.Line{TS: 1, Level: level, Text: "[10:00:00 ERROR]: Encountered an unexpected exception", Whole: true})
	}
	if got := incidentRules(w); len(got) != 0 {
		t.Errorf("el nivel %v debe ignorarse: %v", "chat/comando/sistema", got)
	}
}

func TestEvidenceHidesIPsAndKeepsOneLine(t *testing.T) {
	w, inst := direct(t)
	w.ingest(inst, "[10:00:00 ERROR]: Fallo raro con 203.0.113.9:25565 y fe80:0:0:0:1:2:3:4 y 2001:db8::1 y ::1 y \x1b[31mrojo\x00 "+strings.Repeat("x", 600))
	in := w.snapshot()[0]
	if len(in.Examples) != 1 {
		t.Fatalf("%+v", in)
	}
	ex := in.Examples[0]
	if strings.Contains(ex, "203.0.113.9") || strings.Contains(ex, "fe80") || strings.Contains(ex, "2001:db8") || strings.Contains(ex, "::1") || strings.ContainsAny(ex, "\x1b\x00\n") || len([]rune(ex)) > maxExample {
		t.Errorf("%q", ex)
	}
	if strings.Count(ex, "[ip]") != 4 || !strings.HasPrefix(ex, "[10:00:00 ERROR]: Fallo raro") {
		t.Errorf("%q", ex)
	}
}

// TestHideAddressesFromPaper usa las formas en que Java escribe la dirección de un jugador: con la IP real
// activada, son las que ve quien mira la consola.
func TestHideAddressesFromPaper(t *testing.T) {
	for _, line := range []string{
		"[12:00:00 INFO]: Ana[/203.0.113.7:54321] logged in with entity id 12 at ([world]1.5, 64.0, -3.2)",
		"[12:00:00 INFO]: Ana[/203.0.113.7:0] logged in with entity id 12 at ([world]1.5, 64.0, -3.2)",
		"[12:00:00 INFO]: Ana[/[2001:db8:0:0:0:0:0:1]:54321] logged in with entity id 12 at ([world]1.5, 64.0, -3.2)",
		"[12:00:00 INFO]: Ana[/[2001:db8:1:2:a:b:c:d]:0] logged in with entity id 12 at ([world]1.5, 64.0, -3.2)",
		"[12:00:00 INFO]: Disconnecting Ana (/[2001:db8:0:0:0:0:0:1]:54321): You are banned from this server!",
		"[12:00:00 INFO]: /203.0.113.7:54321 lost connection: Disconnected",
		"[12:00:00 INFO]: Banned IP 2001:db8:0:0:0:0:0:1: spam",
	} {
		got := HideAddresses(line)
		if strings.Contains(got, "203.0") || strings.Contains(got, "2001") || strings.Contains(got, "db8") || !strings.Contains(got, "[ip]") || !strings.HasPrefix(got, "[12:00:00 INFO]: ") {
			t.Errorf("%s", got)
		}
	}
}

func TestGroupingNormalizesAndBounds(t *testing.T) {
	w, inst := direct(t)
	for i := range 5 {
		w.ingest(inst, fmt.Sprintf("[10:00:0%d WARN]: Can't keep up! Is the server overloaded? Running %dms or %d ticks behind", i, 2000+i, 40+i))
	}
	if got := w.snapshot(); len(got) != 1 || got[0].Count != 5 || len(got[0].Examples) != maxExamples {
		t.Errorf("%+v", got)
	}
	// Los errores sin regla que solo cambian en los números son uno.
	w2, inst2 := direct(t)
	w2.quietUntil = time.Time{}
	for i := range 6 {
		w2.ingest(inst2, fmt.Sprintf("[10:00:00 ERROR]: Chunk %d,%d took %d ms", i, i*3, 300+i))
	}
	if got := w2.snapshot(); len(got) != 1 || got[0].Count != 6 || got[0].Rule != "error" {
		t.Errorf("%+v", got)
	}
	// Hay un tope de incidentes: se van antes los menos graves.
	w3, inst3 := direct(t)
	for i := range maxIncidents + 20 {
		w3.ingest(inst3, fmt.Sprintf("[10:00:00 ERROR]: Cosa rara tipo %c%c", 'A'+i/26, 'A'+i%26))
	}
	w3.ingest(inst3, "java.lang.OutOfMemoryError: Java heap space")
	got := w3.snapshot()
	if len(got) != maxIncidents {
		t.Errorf("%d incidentes", len(got))
	}
	if got[0].Rule != "oom" {
		t.Errorf("lo grave se queda y va primero: %v", got[0].Rule)
	}
}

func TestPluginNamesAreChecked(t *testing.T) {
	w, inst := direct(t)
	w.ingest(inst, "[10:00:00 ERROR]: Error occurred while enabling Multiverse-Core v5.0 (Is it up to date?)")
	w.ingest(inst, "[10:00:00 ERROR]: Error occurred while enabling Otro v1.0 (Is it up to date?)")
	got := w.snapshot()
	if len(got) != 2 {
		t.Fatalf("un incidente por plugin: %+v", got)
	}
	titles := []string{got[0].Title, got[1].Title}
	slices.Sort(titles)
	if titles[0] != "Falla el plugin Multiverse-Core" || titles[1] != "Falla el plugin Otro" {
		t.Errorf("%v", titles)
	}
	// Un nombre con formato raro no se usa en el texto.
	w2, inst2 := direct(t)
	w2.ingest(inst2, "[10:00:00 ERROR]: Error occurred while enabling Foo\u202eBar v1")
	if got := w2.snapshot(); len(got) != 1 || strings.Contains(got[0].Title, "\u202e") {
		t.Errorf("%+v", got)
	}
}

func TestJavaVersionMapAndFixes(t *testing.T) {
	for in, want := range map[string]string{"52": "8", "55": "11", "61": "17", "65": "21", "69": "25", "61.0": "17", "21": "21", "17.0.9": "17", "x": "x"} {
		if got := javaOf(in); got != want {
			t.Errorf("javaOf(%s) = %s, quería %s", in, got, want)
		}
	}
	w, inst := direct(t)
	w.ingest(inst, `Exception in thread "main" java.lang.UnsupportedClassVersionError: net/minecraft/bundler/Main has been compiled by a more recent version of the Java Runtime (class file version 69.0), this version of the Java Runtime only recognizes class file versions up to 65.0`)
	in := w.snapshot()[0]
	if in.Title != "Java demasiado antiguo: hace falta Java 25 y hay Java 21" {
		t.Errorf("%q", in.Title)
	}
	if len(in.Fixes) != 1 || in.Fixes[0].Action != "reinstall" || !in.Fixes[0].Danger || in.Fixes[0].Command != "reinstalar el servidor" {
		t.Errorf("%+v", in.Fixes)
	}
}

func TestFixesAreProposalsFromTheClosedCatalog(t *testing.T) {
	w, inst := direct(t)
	w.ingest(inst, "[10:00:00 WARN]: **** FAILED TO BIND TO PORT!")
	w.ingest(inst, "[10:00:00 INFO]: You need to agree to the EULA in order to run the server. Go to eula.txt for more info.")
	w.ingest(inst, "Error occurred during initialization of VM")
	byRule := map[string]Incident{}
	for _, in := range w.snapshot() {
		byRule[in.Rule] = in
	}
	port := byRule["port"].Fixes[0]
	if port.Action != "set_port" || port.Params["port"] != "25566" || port.Command != "puerto del juego: 25566" || !port.Available || !port.Admin {
		t.Errorf("%+v", port)
	}
	eula := byRule["eula"].Fixes[0]
	if eula.Action != "accept_eula" || !eula.Danger || !strings.Contains(eula.Command, "aka.ms/MinecraftEULA") {
		t.Errorf("%+v", eula)
	}
	mem := byRule["jvm_memory"].Fixes[0]
	if mem.Action != "set_ram" || mem.Params["mb"] != "1024" {
		t.Errorf("%+v", mem)
	}
	// Con la instancia encendida, lo que exige apagarla se propone pero dice por qué no se puede aún.
	inst.setState(instance.StateRunning, "")
	if f := w.snapshot()[0].Fixes; len(f) > 0 {
		for _, fix := range f {
			if fix.Action == "set_port" && (fix.Available || fix.WhyNot == "") {
				t.Errorf("%+v", fix)
			}
		}
	}
	// Todo arreglo es una acción que existe en el catálogo.
	for _, in := range w.snapshot() {
		for _, f := range in.Fixes {
			if f.Action == "" || f.Title == "" {
				t.Errorf("%+v", f)
			}
		}
	}
}

func TestRAMSuggestions(t *testing.T) {
	cases := []struct {
		env      FixEnv
		more     int
		moreOK   bool
		less     int
		lessOK   bool
		describe string
	}{
		{FixEnv{RAMMB: 2048, HostRAMMB: 8192}, 3072, true, 1024, true, "normal"},
		{FixEnv{RAMMB: 6000, HostRAMMB: 8192}, 6144, false, 2816, true, "casi todo el equipo"},
		{FixEnv{RAMMB: 512, HostRAMMB: 8192}, 768, true, 512, false, "ya en el mínimo"},
		{FixEnv{RAMMB: 8000, HostRAMMB: 0}, 12000 / 256 * 256, true, 4000 / 256 * 256, true, "sin saber el equipo"},
		{FixEnv{RAMMB: 0}, 0, false, 0, false, "sin dato"},
		{FixEnv{RAMMB: 20000, HostRAMMB: 4096}, 3072, false, 2048, true, "más que el equipo"},
	}
	for _, c := range cases {
		more, ok := moreRAM(c.env)
		if ok != c.moreOK || (ok && more != c.more) {
			t.Errorf("%s: moreRAM = %d %v", c.describe, more, ok)
		}
		less, ok := lessRAM(c.env)
		if ok != c.lessOK || (ok && less != c.less) {
			t.Errorf("%s: lessRAM = %d %v", c.describe, less, ok)
		}
	}
}

func TestDismissAndReappear(t *testing.T) {
	w, inst := direct(t)
	set := &memSettings{}
	w.d.opts.Settings = set
	base := time.Now().Add(-time.Hour)
	line := "[10:00:00 WARN]: Can't keep up! Is the server overloaded? Running 5012ms or 100 ticks behind"
	w.onLine(console.Line{TS: base.UnixMilli(), Level: "warn", Text: line, Whole: true})
	id := w.snapshot()[0].ID
	if err := w.dismiss(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if len(w.snapshot()) != 0 {
		t.Error("descartado no debe verse")
	}
	if err := w.dismiss(context.Background(), id); !errors.Is(err, ErrNoIncident) {
		t.Errorf("descartar dos veces: %v", err)
	}
	// La misma línea vieja (por ejemplo al volver a leer el registro) no lo resucita.
	w.onLine(console.Line{TS: base.UnixMilli(), Level: "warn", Text: line, Whole: true})
	if len(w.snapshot()) != 0 {
		t.Error("una línea anterior al descarte no cuenta")
	}
	// Una nueva, sí, y empieza de cero.
	w.ingest(inst, line)
	if got := w.snapshot(); len(got) != 1 || got[0].Count != 1 || got[0].ID != id {
		t.Errorf("%+v", got)
	}
	// El descarte sobrevive a reiniciar Colmena.
	if err := w.dismiss(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	again := newWatcher(w.d, inst)
	again.loadDismissed(context.Background())
	again.onLine(console.Line{TS: time.Now().Add(-time.Minute).UnixMilli(), Level: "warn", Text: line, Whole: true})
	if len(again.snapshot()) != 0 {
		t.Error("el descarte debe guardarse")
	}
}

func TestCrashReportsAndHsErr(t *testing.T) {
	w, inst := direct(t)
	dir := filepath.Join(inst.dir, "crash-reports")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	report := "---- Minecraft Crash Report ----\n// Why is it breaking :(\n\nTime: 2026-12-24 10:00:00\nDescription: Exception in server tick loop\n\n" +
		"java.lang.OutOfMemoryError: Java heap space\n\tat net.minecraft.Foo.bar(Foo.java:1)\n\n-- System Details --\nDetails:\n\tEntity's Custom Name: Descripción: falsa\n"
	if err := os.WriteFile(filepath.Join(dir, "crash-2026-12-24_10.00.00-server.txt"), []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	// Archivos que no son informes, y un informe viejo, no cuentan.
	for _, name := range []string{"otro.txt", "crash-..\\..\\x.txt"} {
		_ = os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600)
	}
	old := filepath.Join(dir, "crash-2020-01-01_00.00.00-server.txt")
	if err := os.WriteFile(old, []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	hs := "#\n# A fatal error has been detected by the Java Runtime Environment:\n#\n#  EXCEPTION_ACCESS_VIOLATION\n"
	if err := os.WriteFile(filepath.Join(inst.dir, "hs_err_pid1234.log"), []byte(hs), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(inst.dir, "hs_err_pid999.log"), []byte("no es de Java"), 0o600)

	w.poll()
	w.poll() // la segunda vuelta no repite
	got := map[string]Incident{}
	for _, in := range w.snapshot() {
		got[in.Rule] = in
	}
	cr, ok := got["crash_report"]
	if !ok || len(got) != 2 || got["jvm_crash"].ID == "" {
		t.Fatalf("%v", incidentRules(w))
	}
	if cr.Count != 1 || cr.Source != SourceCrashReport || !strings.Contains(cr.Detail, "Exception in server tick loop") ||
		!strings.Contains(cr.Detail, "java.lang.OutOfMemoryError: Java heap space") || strings.Contains(cr.Detail, "falsa") {
		t.Errorf("%+v", cr)
	}
	// Un informe con falta de memoria propone lo mismo que una falta de memoria en la consola.
	if len(cr.Fixes) == 0 || cr.Fixes[0].Action != "set_ram" {
		t.Errorf("%+v", cr.Fixes)
	}
}

func TestParseCrashReport(t *testing.T) {
	d, e := parseCrashReport("---- Minecraft Crash Report ----\r\nTime: x\r\nDescription: Ticking entity\r\n\r\njava.lang.NullPointerException: algo\r\n\tat a.b")
	if d != "Ticking entity" || e != "java.lang.NullPointerException: algo" {
		t.Errorf("%q %q", d, e)
	}
	d, e = parseCrashReport("Description: solo esto\n\n\tat a.b\n")
	if d != "solo esto" || e != "" {
		t.Errorf("%q %q", d, e)
	}
	if d, e := parseCrashReport(""); d != "" || e != "" {
		t.Error("vacío")
	}
	d, _ = parseCrashReport("Description: " + strings.Repeat("x", 500) + "\x1b[31m\n")
	if len([]rune(d)) > 160 || strings.Contains(d, "\x1b") {
		t.Errorf("%q", d)
	}
}

func TestHostileFilesDoNotHangOrEscape(t *testing.T) {
	w, inst := direct(t)
	// crash-reports como archivo, logs como carpeta con un latest.log que es una carpeta.
	if err := os.WriteFile(filepath.Join(inst.dir, "crash-reports"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(inst.dir, "logs", "latest.log"), 0o750); err != nil {
		t.Fatal(err)
	}
	w.replay(nil, true)
	w.poll()
	if len(w.snapshot()) != 0 {
		t.Error("nada que ver")
	}
}

func TestWhitelistEmptyIsLiveAndResolves(t *testing.T) {
	w, inst := direct(t)
	if err := os.WriteFile(filepath.Join(inst.dir, "server.properties"), []byte("white-list=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.setPhase("running")
	w.poll()
	w.poll()
	in := w.snapshot()
	if len(in) != 1 || in[0].Rule != "whitelist_empty" || in[0].Count != 1 {
		t.Fatalf("%+v", in)
	}
	var actions []string
	for _, f := range in[0].Fixes {
		actions = append(actions, f.Action)
	}
	if !slices.Equal(actions, []string{"whitelist_add", "whitelist_toggle"}) || len(in[0].Fixes[0].Needs) != 1 || in[0].Fixes[0].Needs[0] != "player" || in[0].Fixes[1].Command != "whitelist off" || !in[0].Fixes[1].Danger {
		t.Errorf("%+v", in[0].Fixes)
	}
	if err := os.WriteFile(filepath.Join(inst.dir, "whitelist.json"), []byte(`[{"name":"Amigo"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	w.poll()
	if len(w.snapshot()) != 0 {
		t.Error("con alguien en la lista deja de ser un problema")
	}
	// Apagado el servidor no se vigila.
	if err := os.WriteFile(filepath.Join(inst.dir, "whitelist.json"), []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	w.setPhase("stopped")
	w.poll()
	if len(w.snapshot()) != 0 {
		t.Error("apagado no cuenta")
	}
}

func TestRunDiscoversOnlyMinecraftAndFeedsSinks(t *testing.T) {
	r := newRig(t)
	other := newFake(t, "i2")
	// Una instancia de otra plantilla no se vigila.
	catalog, err := template.LoadCatalog(templates.FS)
	if err != nil {
		t.Fatal(err)
	}
	if tpl, ok := catalog.Get("testgame"); ok {
		other.tpl = tpl
		r.host.insts["i2"] = other
	}
	r.start()
	r.inst.say("[10:00:00 INFO]: Amigo joined the game")
	r.inst.say("[10:00:01 INFO]: <Otro> Otro joined the game") // chat que imita una entrada
	r.inst.say("[10:00:02 INFO]: Amigo left the game")
	r.inst.say("[10:00:03 WARN]: Can't keep up! Is the server overloaded? Running 5012ms or 100 ticks behind")
	r.waitRule("lag")
	r.sink.mu.Lock()
	joins, leaves := slices.Clone(r.sink.joins), slices.Clone(r.sink.leaves)
	r.sink.mu.Unlock()
	if !slices.Equal(joins, []string{"Amigo"}) || !slices.Equal(leaves, []string{"Amigo"}) {
		t.Errorf("entradas %v salidas %v", joins, leaves)
	}
	if r.d.watcher("i2") != nil {
		t.Error("una instancia que no es de Minecraft no se vigila")
	}
	r.inst.setState(instance.StateStopped, "")
	r.eventually("cierre anotado", func() bool { r.sink.mu.Lock(); defer r.sink.mu.Unlock(); return r.sink.closed > 0 })
}

func TestAttachingLateReplaysTheConsole(t *testing.T) {
	r := newRig(t)
	r.inst.say("[10:00:00 WARN]: **** FAILED TO BIND TO PORT!")
	r.inst.setState(instance.StateCrashed, "se cerró de forma inesperada (código 1)")
	r.start()
	got := r.waitRule("port")
	if got.Count != 1 {
		t.Errorf("%+v", got)
	}
	// Llegar tarde no es ver caer al servidor: no hay incidente de caída ni se enciende nada.
	time.Sleep(100 * time.Millisecond)
	if _, ok := r.rules()["crashed"]; ok || r.host.startCount() != 0 {
		t.Error("el estado de ahora no es una caída nueva")
	}
}

func TestCrashIsDetectedByStateNotByText(t *testing.T) {
	r := newRig(t)
	r.start()
	// Un servidor que dice «Stopping server» o que escribe un error no está caído.
	r.inst.say("[10:00:00 INFO]: Stopping server")
	r.inst.say("[10:00:00 ERROR]: Encountered an unexpected exception")
	r.waitRule("crash")
	if _, ok := r.rules()["crashed"]; ok {
		t.Error("el texto no es una caída")
	}
	// Apagarlo a propósito no es una caída.
	r.inst.setState(instance.StateStopping, "")
	r.inst.setState(instance.StateStopped, "")
	time.Sleep(50 * time.Millisecond)
	if _, ok := r.rules()["crashed"]; ok {
		t.Error("apagarlo no es caerse")
	}
	// Una caída medida por Colmena, sí.
	r.inst.setState(instance.StateCrashed, "se cerró de forma inesperada (código 70)")
	got := r.waitRule("crashed")
	if got.Severity != Bad || got.Source != SourceState || !strings.Contains(got.Detail, "código 70") || len(got.Fixes) != 1 || got.Fixes[0].Action != "start" || !got.Fixes[0].Available {
		t.Errorf("%+v", got)
	}
}

func TestAutoRestartIsOffByDefault(t *testing.T) {
	r := newRig(t)
	r.start()
	r.inst.setState(instance.StateCrashed, "se cerró de forma inesperada (código 1)")
	r.waitRule("crashed")
	time.Sleep(200 * time.Millisecond)
	if r.host.startCount() != 0 {
		t.Error("el autoencendido está apagado por defecto")
	}
	st, err := r.d.AutoRestart(context.Background(), "i1")
	if err != nil || st.Enabled || st.Max != 3 || st.WindowSeconds != 1800 || st.Attempts != 0 {
		t.Errorf("%+v %v", st, err)
	}
}

func TestAutoRestartRestartsWithACap(t *testing.T) {
	r := newRig(t)
	r.start()
	st, err := r.d.SetAutoRestart(context.Background(), "i1", true)
	if err != nil || !st.Enabled {
		t.Fatalf("%+v %v", st, err)
	}
	crash := func(n int) {
		r.inst.setState(instance.StateCrashed, "se cerró de forma inesperada (código 1)")
		if n < 3 {
			r.eventually(fmt.Sprintf("intento %d", n+1), func() bool { return r.host.startCount() == n+1 })
		}
	}
	for n := range 3 {
		crash(n)
	}
	// El cuarto cae y ya no se enciende: dejó de intentarlo y lo dice.
	r.inst.setState(instance.StateCrashed, "se cerró de forma inesperada (código 1)")
	gave := r.waitRule("gave_up")
	time.Sleep(150 * time.Millisecond)
	if r.host.startCount() != 3 {
		t.Errorf("se encendió %d veces, el tope es 3", r.host.startCount())
	}
	if gave.Severity != Bad || !strings.Contains(gave.Detail, "3 veces en 30 minutos") {
		t.Errorf("%+v", gave)
	}
	if auto := r.rules()["autorestart"]; auto.Count != 3 || !strings.Contains(auto.Detail, "intento 3 de 3") {
		t.Errorf("%+v", auto)
	}
	st, _ = r.d.AutoRestart(context.Background(), "i1")
	if !st.GaveUp || st.Attempts != 3 || st.LastAttemptAt == nil {
		t.Errorf("%+v", st)
	}
	if r.audit.count() < 4 {
		t.Errorf("cada intento y el rendirse quedan en la auditoría: %d", r.audit.count())
	}
	// Apagarlo y volver a encenderlo empieza de cero.
	st, _ = r.d.SetAutoRestart(context.Background(), "i1", true)
	if st.GaveUp || st.Attempts != 0 {
		t.Errorf("%+v", st)
	}
}

func TestAutoRestartSkipsWhenSomeoneElseRestarted(t *testing.T) {
	r := newRig(t)
	r.start()
	if _, err := r.d.SetAutoRestart(context.Background(), "i1", true); err != nil {
		t.Fatal(err)
	}
	r.inst.setState(instance.StateCrashed, "caída")
	r.inst.setState(instance.StateStarting, "") // alguien (o su política de reintentos) lo enciende antes
	time.Sleep(200 * time.Millisecond)
	if r.host.startCount() != 0 {
		t.Error("ya estaba encendiéndose")
	}
}

func TestAutoRestartTurnedOffDuringTheWait(t *testing.T) {
	r := newRig(t)
	r.start()
	_, _ = r.d.SetAutoRestart(context.Background(), "i1", true)
	r.inst.setState(instance.StateCrashed, "caída")
	_, _ = r.d.SetAutoRestart(context.Background(), "i1", false)
	time.Sleep(200 * time.Millisecond)
	if r.host.startCount() != 0 {
		t.Error("lo apagaron antes de que pasara la espera")
	}
}

func TestEnablingAutoRestartDoesNotReviveOldCrash(t *testing.T) {
	r := newRig(t)
	r.start()
	r.inst.setState(instance.StateCrashed, "caída")
	r.waitRule("crashed")
	if _, err := r.d.SetAutoRestart(context.Background(), "i1", true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if r.host.startCount() != 0 {
		t.Error("activarlo después no revive una caída vieja")
	}
}

func TestAutoRestartFailureIsAudited(t *testing.T) {
	r := newRig(t)
	r.host.fail = errors.New("no hay Java")
	r.start()
	_, _ = r.d.SetAutoRestart(context.Background(), "i1", true)
	r.inst.setState(instance.StateCrashed, "caída")
	r.eventually("intento", func() bool { return r.host.startCount() == 1 && r.audit.count() >= 1 })
	r.audit.mu.Lock()
	defer r.audit.mu.Unlock()
	if !strings.Contains(r.audit.actions[0], "no hay Java") || !strings.HasPrefix(r.audit.actions[0], "colmena minecraft.autorestart i1") {
		t.Errorf("%v", r.audit.actions)
	}
}

func TestSlowSubscriberResubscribesWithoutRecounting(t *testing.T) {
	r := newRig(t)
	r.start()
	w := r.d.watcher("i1")
	// Se inunda la consola para que el hub corte la suscripción por lenta.
	for i := range 3000 {
		r.inst.sayAt(time.UnixMilli(int64(1_000_000+i)), "[10:00:00 WARN]: Can't keep up! Is the server overloaded? Running 5012ms or 100 ticks behind")
	}
	r.eventually("todas las líneas contadas", func() bool { return r.rules()["lag"].Count >= 2000 })
	time.Sleep(200 * time.Millisecond)
	count := r.rules()["lag"].Count
	if count > 3000 {
		t.Errorf("se contó de más: %d", count)
	}
	// Tras la tanda sigue atendiendo líneas nuevas.
	r.inst.sayAt(time.UnixMilli(5_000_000), "[10:00:00 WARN]: **** FAILED TO BIND TO PORT!")
	r.waitRule("port")
	if r.d.watcher("i1") != w {
		t.Error("no debe haber cambiado de vigilante")
	}
}

func TestIncidentsOfUnknownInstanceAreEmpty(t *testing.T) {
	d := New(Options{Host: &fakeHost{}, Log: slog.New(slog.DiscardHandler)})
	if got := d.Incidents("no"); got == nil || len(got) != 0 {
		t.Errorf("%v", got)
	}
	if err := d.Dismiss(context.Background(), "no", "x"); !errors.Is(err, ErrNoIncident) {
		t.Error(err)
	}
	if _, err := d.Evidence("no", "x"); !errors.Is(err, ErrNoIncident) {
		t.Error(err)
	}
	st, err := d.AutoRestart(context.Background(), "no")
	if err != nil || st.Enabled {
		t.Errorf("%+v %v", st, err)
	}
}

type fakeExplainer struct{ got Evidence }

func (f *fakeExplainer) Explain(_ context.Context, e Evidence) (Explanation, error) {
	f.got = e
	return Explanation{Text: "una explicación", Model: "prueba"}, nil
}

func TestExplainerHook(t *testing.T) {
	r := newRig(t)
	r.start()
	if _, err := r.d.Explain(context.Background(), "i1", "x"); err == nil {
		t.Error("sin asistente debe decir que no está disponible")
	}
	ex := &fakeExplainer{}
	r.d.SetExplainer(ex)
	r.inst.say("[10:00:00 ERROR]: Algo raro en 203.0.113.9")
	in := r.waitRule("error")
	got, err := r.d.Explain(context.Background(), "i1", in.ID)
	if err != nil || got.Text != "una explicación" {
		t.Fatalf("%+v %v", got, err)
	}
	if ex.got.Software != "paper" || ex.got.Version != "1.21.11" || len(ex.got.Lines) != 1 || strings.Contains(ex.got.Lines[0], "203.0.113.9") {
		t.Errorf("%+v", ex.got)
	}
	if _, err := r.d.Explain(context.Background(), "i1", "noexiste"); !errors.Is(err, ErrNoIncident) {
		t.Error(err)
	}
}

func TestFixEnvReadsProperties(t *testing.T) {
	w, inst := direct(t)
	if err := os.WriteFile(filepath.Join(inst.dir, "server.properties"), []byte("view-distance=12\nonline-mode=false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := w.fixEnv()
	if env.ViewDistance != 12 || !env.OfflineMode || env.RAMMB != 2048 || env.Port != 25565 || env.HostRAMMB != 8192 {
		t.Errorf("%+v", env)
	}
	w.ingest(inst, "[10:00:00 WARN]: Can't keep up! Is the server overloaded? Running 5012ms or 100 ticks behind")
	if f := w.snapshot()[0].Fixes; len(f) != 1 || f[0].Action != "view_distance" || f[0].Command != "view-distance=8" {
		t.Errorf("%+v", f)
	}
	// Con la distancia ya baja no se propone otra vez.
	if err := os.WriteFile(filepath.Join(inst.dir, "server.properties"), []byte("view-distance=6\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f := w.snapshot()[0].Fixes; len(f) != 0 {
		t.Errorf("%+v", f)
	}
}

func TestClassifyAndNormalize(t *testing.T) {
	for _, level := range []string{"chat", "command", "system"} {
		if _, ok := classify(level, "x"); ok {
			t.Errorf("%s debe ignorarse", level)
		}
	}
	for text, framed := range map[string]bool{
		"[10:00:00 INFO]: hola":                         true,
		"[10:00:00] [Server thread/INFO]: hola":         true,
		"[24dic.2026 10:00:00.1] [a/INFO] [b.c/]: hola": true,
		"[10:00:00] [main/ERROR] (FabricLoader) hola":   true,
		"[Server] hola":                                 false,
		"[Amigo] hola":                                  false,
		"hola [10:00:00 INFO]: hola":                    false,
		"java.lang.OutOfMemoryError":                    false,
		"\tat a.b.C(C.java:1)":                          false,
		"":                                              false,
	} {
		l, ok := classify("info", text)
		if !ok || l.Framed != framed {
			t.Errorf("%q: framed=%v", text, l.Framed)
		}
	}
	if l, _ := classify("info", "[10:00:00 INFO]: [Server] x"); l.Body != "[Server] x" {
		t.Errorf("%q", l.Body)
	}
	if got := normalize("Chunk 12,40 took 300 ms ñ"); got != "chunk #,# took # ms ñ" {
		t.Errorf("%q", got)
	}
	if got := normalize(strings.Repeat("ñ", 500)); len([]rune(got)) != 120 {
		t.Error(len([]rune(got)))
	}
}

func TestFillLeavesNoHoles(t *testing.T) {
	if got := fill("Falla {mod} y {nada}  ya", map[string]string{"mod": "x"}); got != "Falla x y ya" {
		t.Errorf("%q", got)
	}
	if got := fill("sin huecos", nil); got != "sin huecos" {
		t.Error(got)
	}
	if got := cleanDeps("Vault, ../x, WorldEdit, a b"); got != "Vault, WorldEdit" {
		t.Errorf("%q", got)
	}
}

func TestEveryRuleHasTextAndCompiles(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range rules {
		if r.re == nil || r.title == "" || r.detail == "" || r.hint == "" {
			t.Errorf("la regla %s está incompleta", r.id)
		}
		seen[r.id] = true
		if _, ok := ruleFor(r.id); !ok {
			t.Errorf("ruleFor no encuentra %s", r.id)
		}
	}
	for id, r := range special {
		if r.title == "" || r.detail == "" || r.hint == "" || r.id != id {
			t.Errorf("el incidente %s está incompleto", id)
		}
	}
	if _, ok := ruleFor("no existe"); ok {
		t.Error("no existe")
	}
	if len(seen) < 15 {
		t.Errorf("hay pocas reglas: %d", len(seen))
	}
}
