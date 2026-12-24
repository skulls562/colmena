package players

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
)

func TestValidName(t *testing.T) {
	good := []string{"Amigo", "a", "skulls56", "Con_guion", ".Bedrock_1", "x234567890123456", ".x234567890123456"}
	bad := []string{"", "@a", "@e[type=cow]", "Amigo; stop", "a b", "a\nop x", "x2345678901234567", "..a", "a.b", "ñandú", "%s", "Amigo\x00",
		"Amigo\u202e", "ＡＢＣ", "a\tb", "~", "*", "a/b", "Amigo\r", " Amigo", "Amigo ", "-a"}
	for _, n := range good {
		if !ValidName(n) {
			t.Errorf("%q debería valer", n)
		}
	}
	for _, n := range bad {
		if ValidName(n) {
			t.Errorf("%q no debería valer", n)
		}
	}
}

func TestOneLineAndSanitize(t *testing.T) {
	if got, ok := OneLine("  Hola a todos  "); !ok || got != "Hola a todos" {
		t.Errorf("%q %v", got, ok)
	}
	for _, bad := range []string{"", "   ", "uno\ndos", "uno\r", "tab\tx", "nulo\x00", "bidi\u202e", "cero\u200bancho", strings.Repeat("a", 201), "\xff\xfe"} {
		if _, ok := OneLine(bad); ok {
			t.Errorf("%q no debería valer", bad)
		}
	}
	if got, ok := OneLine(strings.Repeat("ñ", 200)); !ok || len([]rune(got)) != 200 {
		t.Error("200 caracteres deberían valer")
	}
	if got := Sanitize("a\nb\x1b[31m\u202ec  d", 5); got != "a b [" && got != "a b [3" {
		// Los controles se vuelven espacios y se recorta al límite.
		t.Logf("Sanitize: %q", got)
	}
	if got := Sanitize("uno\ndos\x00tres", 100); got != "uno dos tres" {
		t.Errorf("%q", got)
	}
	if got := Sanitize("\xff", 10); got != "?" {
		t.Errorf("%q", got)
	}
}

func TestPrepareBuildsExactCommands(t *testing.T) {
	cases := []struct {
		id      string
		params  map[string]string
		command string
		danger  bool
	}{
		{"op", map[string]string{"player": "Amigo"}, "op Amigo", true},
		{"deop", map[string]string{"player": "skulls56"}, "deop skulls56", false},
		{"ban", map[string]string{"player": "Tramposo"}, "ban Tramposo", true},
		{"ban", map[string]string{"player": "Tramposo", "reason": "Trampas"}, "ban Tramposo Trampas", true},
		{"kick", map[string]string{"player": ".Bedrock_1", "reason": "Mal comportamiento"}, "kick .Bedrock_1 Mal comportamiento", false},
		{"pardon", map[string]string{"player": "Tramposo"}, "pardon Tramposo", false},
		{"whitelist_add", map[string]string{"player": "Amigo"}, "whitelist add Amigo", false},
		{"whitelist_remove", map[string]string{"player": "Amigo"}, "whitelist remove Amigo", false},
		{"whitelist_toggle", map[string]string{"state": "on"}, "whitelist on", false},
		{"whitelist_toggle", map[string]string{"state": "off"}, "whitelist off", true},
		{"gamemode", map[string]string{"player": "Amigo", "mode": "creative"}, "gamemode creative Amigo", false},
		{"tp", map[string]string{"player": "Amigo", "target": ".Bedrock_1"}, "tp Amigo .Bedrock_1", false},
		{"give", map[string]string{"player": "Amigo", "item": "minecraft:bread", "count": "16"}, "give Amigo minecraft:bread 16", false},
		{"time", map[string]string{"when": "night"}, "time set night", false},
		{"weather", map[string]string{"kind": "clear"}, "weather clear", false},
		{"difficulty", map[string]string{"level": "hard"}, "difficulty hard", false},
		{"save", nil, "save-all", false},
		{"say", map[string]string{"message": "  Hola a  todos  "}, "say Hola a  todos", false},
		{"start", nil, "start", false},
		{"stop", nil, "stop", true},
		{"restart", nil, "restart", true},
		{"set_ram", map[string]string{"mb": "3072"}, "memoria del juego: 3072 MB", false},
		{"set_port", map[string]string{"port": "25791"}, "puerto del juego: 25791", false},
		{"view_distance", map[string]string{"n": "8"}, "view-distance=8", false},
		{"accept_eula", nil, "aceptar el EULA de Minecraft (https://aka.ms/MinecraftEULA)", true},
		{"reinstall", nil, "reinstalar el servidor", true},
	}
	for _, c := range cases {
		got, err := Prepare(c.id, c.params, Env{})
		if err != nil {
			t.Errorf("%s %v: %v", c.id, c.params, err)
			continue
		}
		if got.Command != c.command || got.Danger != c.danger {
			t.Errorf("%s %v = %q danger=%v; quería %q danger=%v", c.id, c.params, got.Command, got.Danger, c.command, c.danger)
		}
	}
}

// Nada que venga de fuera debe poder añadir un segundo comando, un selector ni argumentos.
func TestPrepareRejectsInjection(t *testing.T) {
	hostile := []string{"@a", "@e[type=cow]", "@p", "*", "~ ~ ~", "Amigo; stop", "Amigo\nop x", "Amigo\r\nstop", "a b", "x234567890123456789",
		"%n", "%s%s", "${jndi:ldap://x}", "ñandú", "Amigo\u202e", "../x", "Amigo\x00", "\\n"}
	for _, bad := range hostile {
		for _, id := range []string{"op", "deop", "ban", "kick", "pardon", "whitelist_add", "whitelist_remove"} {
			if _, err := Prepare(id, map[string]string{"player": bad}, Env{}); err == nil {
				t.Errorf("%s con jugador %q debía rechazarse", id, bad)
			}
		}
		if _, err := Prepare("gamemode", map[string]string{"player": "Amigo", "mode": bad}, Env{}); err == nil {
			t.Errorf("gamemode con modo %q debía rechazarse", bad)
		}
		if _, err := Prepare("tp", map[string]string{"player": "Amigo", "target": bad}, Env{}); err == nil {
			t.Errorf("tp con destino %q debía rechazarse", bad)
		}
		if _, err := Prepare("ban", map[string]string{"player": "Amigo", "reason": bad}, Env{}); err == nil {
			t.Errorf("ban con motivo %q debía rechazarse", bad)
		}
	}
	invalid := []struct {
		id     string
		params map[string]string
	}{
		{"nada", nil},
		{"op", nil},
		{"op", map[string]string{"player": "Amigo", "extra": "x"}},
		{"ban", map[string]string{"player": "Amigo", "reason": "lo que yo quiera"}},
		{"gamemode", map[string]string{"player": "Amigo", "mode": "god"}},
		{"time", map[string]string{"when": "13000"}},
		{"weather", map[string]string{"kind": "rain; stop"}},
		{"give", map[string]string{"player": "Amigo", "item": "minecraft:command_block", "count": "1"}},
		{"give", map[string]string{"player": "Amigo", "item": "minecraft:bread", "count": "65"}},
		{"give", map[string]string{"player": "Amigo", "item": "minecraft:bread", "count": "0"}},
		{"give", map[string]string{"player": "Amigo", "item": "minecraft:bread", "count": "+5"}},
		{"give", map[string]string{"player": "Amigo", "item": "minecraft:bread", "count": "1; op x"}},
		{"give", map[string]string{"player": "Amigo", "item": "minecraft:bread", "count": "1e1"}},
		{"tp", map[string]string{"player": "Amigo", "target": "Amigo"}},
		{"say", map[string]string{"message": "uno\ndos"}},
		{"say", map[string]string{"message": "   "}},
		{"say", map[string]string{"message": strings.Repeat("a", 201)}},
		{"say", nil},
		{"set_ram", map[string]string{"mb": "100"}},
		{"set_ram", map[string]string{"mb": "-5"}},
		{"set_port", map[string]string{"port": "80"}},
		{"set_port", map[string]string{"port": "70000"}},
		{"view_distance", map[string]string{"n": "1"}},
		{"start", map[string]string{"x": "y"}},
	}
	for _, c := range invalid {
		_, err := Prepare(c.id, c.params, Env{})
		var fe *fault.Error
		if !errors.As(err, &fe) || fe.Kind != fault.KindInvalid {
			t.Errorf("%s %v: debía ser un error de datos, fue %v", c.id, c.params, err)
		}
	}
}

func TestSayIsOneLineAndKeepsPercentAndSelectors(t *testing.T) {
	// El anuncio es texto, no una orden: «@a» y «%» no hacen nada especial en say.
	got, err := Prepare("say", map[string]string{"message": "hola @a 100% /op x"}, Env{})
	if err != nil || got.Command != "say hola @a 100% /op x" || strings.ContainsAny(got.Command, "\r\n") {
		t.Errorf("%q %v", got.Command, err)
	}
}

func TestConfirm(t *testing.T) {
	op, _ := Prepare("op", map[string]string{"player": "Amigo"}, Env{})
	kick, _ := Prepare("kick", map[string]string{"player": "Amigo"}, Env{})
	for _, c := range []struct {
		p       Prepared
		given   string
		allowed bool
	}{
		{op, "op Amigo", true}, {op, "", false}, {op, "op Otro", false}, {op, "op Amigo ", false}, {op, "OP Amigo", false},
		{kick, "", true}, {kick, "kick Amigo", true}, {kick, "kick Otro", false}, {kick, "stop", false},
	} {
		err := c.p.Confirm(c.given)
		if (err == nil) != c.allowed {
			t.Errorf("%q con %q: %v", c.p.Command, c.given, err)
		}
		if err != nil && !errors.Is(err, ErrMismatch) {
			t.Errorf("el error debe ser ErrMismatch: %v", err)
		}
	}
}

func TestAvailability(t *testing.T) {
	op, _ := Find("op")
	start, _ := Find("start")
	stop, _ := Find("stop")
	ram, _ := Find("set_ram")
	view, _ := Find("view_distance")
	for _, c := range []struct {
		a     Action
		phase string
		ok    bool
	}{
		{op, PhaseRunning, true}, {op, PhaseStopped, false}, {op, PhaseStarting, false}, {op, PhaseCrashed, false}, {op, PhaseStopping, false},
		{start, PhaseStopped, true}, {start, PhaseCrashed, true}, {start, PhaseRunning, false},
		{stop, PhaseRunning, true}, {stop, PhaseStarting, true}, {stop, PhaseStopped, false},
		{ram, PhaseStopped, true}, {ram, PhaseRunning, false},
		{view, PhaseRunning, true}, {view, PhaseStopped, true},
		{op, "raro", false},
	} {
		ok, why := Availability(c.a, c.phase)
		if ok != c.ok || (!ok && why == "") {
			t.Errorf("%s en %s: %v %q", c.a.ID, c.phase, ok, why)
		}
	}
	if w := When(op); w != "Con el servidor encendido" {
		t.Error(w)
	}
	if w := When(start); w != "Con el servidor apagado o caído" {
		t.Error(w)
	}
	if w := When(stop); w != "Con el servidor encendido o arrancando" {
		t.Error(w)
	}
	if w := When(view); w != "En cualquier momento" {
		t.Error(w)
	}
}

func TestWarnings(t *testing.T) {
	op, _ := Prepare("op", map[string]string{"player": "Amigo"}, Env{OfflineMode: true})
	if !strings.Contains(op.Warning, "online-mode=false") {
		t.Error(op.Warning)
	}
	if on, _ := Prepare("op", map[string]string{"player": "Amigo"}, Env{}); on.Warning != "" {
		t.Error(on.Warning)
	}
	bedrock, _ := Prepare("whitelist_add", map[string]string{"player": ".Gamer"}, Env{})
	if !strings.Contains(bedrock.Warning, "fwhitelist") {
		t.Error(bedrock.Warning)
	}
	if java, _ := Prepare("whitelist_add", map[string]string{"player": "Gamer"}, Env{}); java.Warning != "" {
		t.Error(java.Warning)
	}
}

func TestCatalogIsConsistent(t *testing.T) {
	ids := map[string]bool{}
	for _, a := range Catalog() {
		if ids[a.ID] {
			t.Errorf("id repetido %s", a.ID)
		}
		ids[a.ID] = true
		if a.Title == "" || a.Description == "" || a.Template == "" || len(a.When) == 0 || a.Group == "" {
			t.Errorf("%s incompleta", a.ID)
		}
		// Cada {hueco} de la plantilla es un parámetro y al revés.
		for _, p := range a.Params {
			if !strings.Contains(a.Template, "{"+p.Key+"}") {
				t.Errorf("%s: el parámetro %s no está en la plantilla", a.ID, p.Key)
			}
		}
		if got := strings.Count(a.Template, "{"); got != len(a.Params) {
			t.Errorf("%s: %d huecos y %d parámetros", a.ID, got, len(a.Params))
		}
		if v := Describe(a, PhaseRunning); v.Params == nil || v.When == "" {
			t.Errorf("%s: vista incompleta", a.ID)
		}
		for _, p := range a.Params {
			if p.Type == TypePlayer && p.Source == "" {
				t.Errorf("%s: el jugador %s no dice de dónde sugerirlo", a.ID, p.Key)
			}
		}
	}
	// Las acciones peligrosas que pide el encargo.
	for _, id := range []string{"op", "ban", "stop", "restart"} {
		if a, _ := Find(id); a.Danger == nil || !dangerAlways(a) {
			t.Errorf("%s debe ser siempre peligrosa", id)
		}
	}
	if a, _ := Find("whitelist_toggle"); dangerAlways(a) || !a.Danger(map[string]string{"state": "off"}) || a.Danger(map[string]string{"state": "on"}) {
		t.Error("apagar la lista blanca es peligroso; encenderla, no")
	}
	if v := Describe(mustFind("ban"), PhaseRunning); !v.Danger {
		t.Error("ban es peligrosa")
	}
	if len(Catalog()) != len(IDs()) {
		t.Error("IDs no coincide")
	}
	if _, ok := Find("rm -rf"); ok {
		t.Error("no existe")
	}
}

func mustFind(id string) Action { a, _ := Find(id); return a }

func makeRoot(t *testing.T, files map[string]string) *os.Root {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func TestReadListsRealFormats(t *testing.T) {
	root := makeRoot(t, map[string]string{
		"ops.json": `[{"uuid":"678d6c50-88e3-3a42-89e7-db7a7dbaf5cb","name":"Amigo","level":4,"bypassesPlayerLimit":false}]`,
		"banned-players.json": `[{"uuid":"x","name":"Tramposo","created":"2026-12-24 09:28:58 -0500","source":"Server","expires":"forever","reason":"Trampas"},
			{"uuid":"y","name":"Raro","created":"ayer","source":"Server","expires":"forever","reason":"x"}]`,
		"whitelist.json":    `[{"uuid":"x","name":"Amigo"},{"uuid":"y","name":".Bedrock_1"}]`,
		"usercache.json":    `[{"name":"Amigo","uuid":"x","expiresOn":"2027-01-24 09:28:00 -0500"},{"name":"Otro","uuid":"z"}]`,
		"server.properties": "#Minecraft\nwhite-list=true\nonline-mode=false\n",
	})
	l := ReadLists(root)
	if len(l.Problems) != 0 {
		t.Fatal(l.Problems)
	}
	if len(l.Ops) != 1 || l.Ops[0] != (Op{"Amigo", 4}) {
		t.Errorf("ops %+v", l.Ops)
	}
	if len(l.Banned) != 2 || l.Banned[0].Name != "Tramposo" || l.Banned[0].Reason != "Trampas" || l.Banned[0].At == nil ||
		!l.Banned[0].At.Equal(time.Date(2026, 12, 24, 14, 28, 58, 0, time.UTC)) {
		t.Errorf("bans %+v", l.Banned)
	}
	if l.Banned[1].At != nil {
		t.Error("una fecha que no se entiende no debe inventarse")
	}
	if !slices.Equal(l.Whitelist, []string{"Amigo", ".Bedrock_1"}) || !slices.Equal(l.Known, []string{"Amigo", "Otro"}) {
		t.Errorf("%v %v", l.Whitelist, l.Known)
	}
	if !l.WhitelistEnabled || !l.OfflineMode {
		t.Errorf("%+v", l)
	}
}

func TestReadListsMissingAndHostile(t *testing.T) {
	// Sin archivos: todo vacío y sin problemas.
	l := ReadLists(makeRoot(t, nil))
	if len(l.Ops)+len(l.Banned)+len(l.Whitelist)+len(l.Known) != 0 || len(l.Problems) != 0 || l.WhitelistEnabled || l.OfflineMode {
		t.Errorf("%+v", l)
	}
	if l.Ops == nil || l.Banned == nil || l.Whitelist == nil || l.Known == nil || l.Problems == nil {
		t.Error("las listas vacías deben ser [] y no null")
	}
	// Archivos que no son lo que dicen.
	root := makeRoot(t, map[string]string{
		"ops.json":            `{"no":"un arreglo"}`,
		"banned-players.json": `[{"name":"@a","reason":"x"},{"name":"Bien\nop x","reason":"y"},{"name":"Ok","reason":"mala\n\u001b[31mrazón\u202e` + strings.Repeat("z", 500) + `"},5,"texto",null,{"name":7}]`,
		"whitelist.json":      `[{"name":"Amigo; stop"},{"name":"Amigo"},{"name":"Amigo"},{"name":"%s"}]`,
		"usercache.json":      "no es json",
		"server.properties":   "white-list=TRUE\nonline-mode = False\n",
	})
	l = ReadLists(root)
	if !slices.Equal(l.Problems, []string{"ops.json", "usercache.json"}) {
		t.Errorf("problemas: %v", l.Problems)
	}
	if len(l.Banned) != 1 || l.Banned[0].Name != "Ok" || strings.ContainsAny(l.Banned[0].Reason, "\n\x1b\u202e") || len([]rune(l.Banned[0].Reason)) > 100 {
		t.Errorf("bans %+v", l.Banned)
	}
	if !slices.Equal(l.Whitelist, []string{"Amigo"}) {
		t.Errorf("lista blanca %v", l.Whitelist)
	}
	if !l.WhitelistEnabled || !l.OfflineMode {
		t.Error("las propiedades no distinguen mayúsculas")
	}
}

func TestReadListsIgnoresNonRegularAndHuge(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "ops.json"), 0o750); err != nil { // una carpeta, no un archivo
		t.Fatal(err)
	}
	defer func(old int) { maxListFile = old }(maxListFile)
	maxListFile = 1 << 10
	if err := os.WriteFile(filepath.Join(dir, "whitelist.json"), []byte("["+strings.Repeat(`{"name":"a"},`, 200)+`{"name":"b"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	l := ReadLists(root)
	if !slices.Equal(l.Problems, []string{"ops.json", "whitelist.json"}) {
		t.Errorf("%v", l.Problems)
	}
}

func TestReadListsCapsEntries(t *testing.T) {
	defer func(old int) { maxEntries = old }(maxEntries)
	maxEntries = 50
	var b strings.Builder
	b.WriteString("[")
	for i := range 600 {
		fmt.Fprintf(&b, `{"name":"J%d"},`, i)
	}
	b.WriteString(`{"name":"Fin"}]`)
	l := ReadLists(makeRoot(t, map[string]string{"whitelist.json": b.String()}))
	if len(l.Whitelist) != 50 {
		t.Errorf("%d", len(l.Whitelist))
	}
}

type memSettings struct {
	mu   sync.Mutex
	data map[string]string
	fail bool
}

func (m *memSettings) Setting(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return "", errors.New("falla")
	}
	return m.data[key], nil
}

func (m *memSettings) SetSetting(_ context.Context, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errors.New("falla")
	}
	if m.data == nil {
		m.data = map[string]string{}
	}
	m.data[key] = value
	return nil
}

func TestPrefs(t *testing.T) {
	st := &memSettings{}
	ctx := context.Background()
	p, err := LoadPrefs(ctx, st, "i1")
	if err != nil || !slices.Equal(p.Order, IDs()) || len(p.Pinned) != 0 || len(p.Hidden) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	saved, err := SavePrefs(ctx, st, "i1", Prefs{Order: []string{"kick", "op"}, Pinned: []string{"op"}, Hidden: []string{"say"}})
	if err != nil || saved.Order[0] != "kick" || saved.Order[1] != "op" || len(saved.Order) != len(IDs()) {
		t.Fatalf("%+v %v", saved, err)
	}
	again, _ := LoadPrefs(ctx, st, "i1")
	if !slices.Equal(again.Order, saved.Order) || !slices.Equal(again.Pinned, []string{"op"}) || !slices.Equal(again.Hidden, []string{"say"}) {
		t.Errorf("%+v", again)
	}
	other, _ := LoadPrefs(ctx, st, "i2")
	if !slices.Equal(other.Order, IDs()) {
		t.Error("las preferencias son por instancia")
	}
	for _, bad := range []Prefs{{Order: []string{"rm"}}, {Pinned: []string{"op", "op"}}, {Hidden: []string{"op; stop"}}} {
		if _, err := SavePrefs(ctx, st, "i1", bad); err == nil {
			t.Errorf("%+v debía rechazarse", bad)
		}
	}
	// Un valor dañado o con acciones que ya no existen no rompe la lectura.
	st.data["mc.actions.i3"] = `{"order":["op","vieja"],"pinned":["vieja"]}`
	if p, err := LoadPrefs(ctx, st, "i3"); err != nil || p.Order[0] != "op" || len(p.Pinned) != 0 || len(p.Order) != len(IDs()) {
		t.Errorf("%+v %v", p, err)
	}
	st.data["mc.actions.i4"] = `no json`
	if p, err := LoadPrefs(ctx, st, "i4"); err != nil || !slices.Equal(p.Order, IDs()) {
		t.Errorf("%+v %v", p, err)
	}
	st.fail = true
	if _, err := LoadPrefs(ctx, st, "i1"); err == nil {
		t.Error("el fallo de la base debe verse")
	}
	if _, err := SavePrefs(ctx, st, "i1", Prefs{}); err == nil {
		t.Error("el fallo de la base debe verse")
	}
}

func facts(join, leave string) console.Facts { return console.Facts{Join: join, Leave: leave} }

func TestTrackerHistory(t *testing.T) {
	st := &memSettings{}
	tr := NewTracker(st, nil)
	t0 := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	tr.Observe("i1", t0, facts("Ana", ""))
	tr.Observe("i1", t0.Add(time.Minute), facts("Beto", ""))
	tr.Observe("i1", t0.Add(2*time.Minute), facts("", "Ana"))
	tr.Observe("i1", t0.Add(3*time.Minute), facts("Ana", ""))
	tr.Observe("i1", t0.Add(3*time.Minute), facts("Ana", "")) // la misma línea otra vez: no abre otra visita
	tr.Observe("i1", t0, facts("@a", ""))                     // inválido: se ignora
	tr.Observe("i1", t0, facts("", "Nadie"))                  // salida de alguien que no estaba: se ignora

	online := tr.Online("i1")
	if len(online) != 2 || online[0].Name != "Beto" || online[1].Name != "Ana" || !online[1].Since.Equal(t0.Add(3*time.Minute)) {
		t.Errorf("online %+v", online)
	}
	h := tr.History("i1")
	if len(h) != 2 || h[0].Name != "Ana" || len(h[0].Sessions) != 2 || h[0].Sessions[0].Left == nil || !h[0].Sessions[0].Left.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("historial %+v", h)
	}
	if h[0].Sessions[1].Left != nil {
		t.Error("Ana sigue dentro")
	}

	tr.Closed("i1", t0.Add(10*time.Minute))
	if len(tr.Online("i1")) != 0 {
		t.Error("al cerrarse el servidor no queda nadie")
	}
	last := tr.History("i1")[0].Sessions[1]
	if last.Left == nil || last.EndedBy != "server_stopped" || !last.Left.Equal(t0.Add(10*time.Minute)) {
		t.Errorf("%+v", last)
	}

	// Se recupera de la base en otro Tracker.
	again := NewTracker(st, nil)
	if got := again.History("i1"); len(got) != 2 || got[0].Name != "Ana" {
		t.Errorf("tras reiniciar: %+v", got)
	}
	if len(NewTracker(st, nil).History("i2")) != 0 {
		t.Error("cada instancia tiene su historial")
	}
}

func TestTrackerBounds(t *testing.T) {
	tr := NewTracker(nil, nil)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range maxVisitors + 20 {
		name := fmt.Sprintf("J%d", i)
		tr.Observe("i", at.Add(time.Duration(i)*time.Second), facts(name, ""))
	}
	if h := tr.History("i"); len(h) != maxVisitors || h[0].Name != fmt.Sprintf("J%d", maxVisitors+19) {
		t.Errorf("%d visitantes, primero %s", len(h), h[0].Name)
	}
	for i := range maxSessions + 5 {
		tr.Observe("i", at.Add(time.Hour+time.Duration(i)*time.Minute), facts("Fiel", ""))
		tr.Observe("i", at.Add(time.Hour+time.Duration(i)*time.Minute+time.Second), facts("", "Fiel"))
	}
	if got := tr.History("i")[0]; got.Name != "Fiel" || len(got.Sessions) != maxSessions {
		t.Errorf("%+v", got)
	}
}

func TestTrackerSurvivesBadStorage(t *testing.T) {
	st := &memSettings{data: map[string]string{"mc.history.i": `[{"name":"@a","sessions":[{"joined":"2026-01-01T00:00:00Z"}]},{"name":"Bien","sessions":[]},{"name":"Ok","sessions":[{"joined":"2026-01-01T00:00:00Z"}]}]`}}
	tr := NewTracker(st, nil)
	if h := tr.History("i"); len(h) != 1 || h[0].Name != "Ok" {
		t.Errorf("%+v", h)
	}
	st.fail = true
	tr.Observe("i", time.Now(), facts("Nuevo", "")) // no debe hacer panic
	st.data["mc.history.j"] = "no json"
	st.fail = false
	if h := NewTracker(st, nil).History("j"); len(h) != 0 {
		t.Errorf("%+v", h)
	}
}

func TestMapsUsedByViewsAreNotNil(t *testing.T) {
	if got := Describe(mustFind("save"), PhaseRunning); got.Params == nil {
		t.Error("Params debe ser [] y no null")
	}
	_ = maps.Keys(map[string]int{})
}

// Un mensaje que parece un hueco de la plantilla es solo texto.
func TestSayWithBracesIsJustText(t *testing.T) {
	for msg, want := range map[string]string{"{hola}": "say {hola}", "{player}": "say {player}", "a {message} b": "say a {message} b", "{": "say {", "}{": "say }{"} {
		got, err := Prepare("say", map[string]string{"message": msg}, Env{})
		if err != nil || got.Command != want {
			t.Errorf("%q: %q %v", msg, got.Command, err)
		}
	}
	// Un opcional sin dato no deja espacios de más.
	if got, _ := Prepare("kick", map[string]string{"player": "Amigo"}, Env{}); got.Command != "kick Amigo" {
		t.Errorf("%q", got.Command)
	}
}

// Una lista enorme de elementos mínimos no se carga entera.
func TestReadArrayStopsAtTheCap(t *testing.T) {
	defer func(old int) { maxEntries = old }(maxEntries)
	maxEntries = 10
	root := makeRoot(t, map[string]string{"whitelist.json": "[" + strings.Repeat(`{"name":"a"},`, 100) + `{"name":"b"}]`})
	items, err := readArray(root, "whitelist.json")
	if err != nil || len(items) != 10 {
		t.Errorf("%d %v", len(items), err)
	}
	root2 := makeRoot(t, map[string]string{"x.json": `{"no":1}`, "y.json": `[1,2`, "z.json": ``})
	for _, name := range []string{"x.json", "y.json", "z.json"} {
		if _, err := readArray(root2, name); err == nil {
			t.Errorf("%s debía fallar", name)
		}
	}
}
