package discord

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// ---- ayudas ----

type button struct {
	ID       string
	Label    string
	Disabled bool
}

// view es un mensaje del bot visto por una prueba.
type view struct {
	raw     string
	call    call
	buttons []button
	options []string
	flags   float64
}

func parse(c call) view {
	v := view{raw: c.Raw, call: c}
	body := c.Body
	if d, ok := body["data"].(map[string]any); ok {
		body = d
	}
	v.flags, _ = body["flags"].(float64)
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			if id, ok := x["custom_id"].(string); ok && x["type"] == float64(2) {
				off, _ := x["disabled"].(bool)
				label, _ := x["label"].(string)
				v.buttons = append(v.buttons, button{id, label, off})
			}
			if x["type"] == float64(3) {
				for _, o := range x["options"].([]any) {
					v.options = append(v.options, o.(map[string]any)["value"].(string))
				}
			}
			walk(x["components"])
		}
	}
	walk(body["components"])
	return v
}

// button busca un botón por el principio de su custom_id.
func (v view) button(t *testing.T, prefix string) button {
	t.Helper()
	for _, b := range v.buttons {
		if strings.HasPrefix(b.ID, prefix) {
			return b
		}
	}
	t.Fatalf("no hay botón %q en %s", prefix, v.raw)
	return button{}
}

func (v view) has(prefix string) bool {
	return slices.ContainsFunc(v.buttons, func(b button) bool { return strings.HasPrefix(b.ID, prefix) })
}

type message struct {
	id    string
	flags int
}

var private = message{"700", ephemeral}

// click pulsa un componente y comprueba que se admite como edición diferida.
func (s *session) click(user, customID string, on message, values ...string) {
	s.t.Helper()
	s.seq++
	data := map[string]any{"custom_id": customID, "component_type": 2}
	if len(values) > 0 {
		data["component_type"], data["values"] = 3, values
	}
	s.c.send(s.t, map[string]any{"op": 0, "s": s.seq, "t": "INTERACTION_CREATE", "d": map[string]any{
		"id": fmt.Sprint("i", s.seq), "application_id": "app1", "type": 3, "token": fmt.Sprint("itoken", s.seq),
		"locale":  s.locale,
		"member":  map[string]any{"user": map[string]any{"id": user, "username": "nombre-" + user}},
		"message": map[string]any{"id": on.id, "flags": on.flags},
		"data":    data,
	}})
}

func (s *session) admitted() {
	s.t.Helper()
	ack := s.f.nextCall("/callback")
	if ack.Body["type"] != float64(6) || ack.Auth != "" {
		s.t.Fatalf("respuesta inicial: %s", ack.Raw)
	}
}

func (s *session) edited() view {
	s.t.Helper()
	c := s.f.nextCall("/messages/@original")
	if c.Method != http.MethodPatch || !strings.Contains(c.Raw, `"allowed_mentions":{"parse":[]}`) {
		s.t.Fatalf("edición: %s %s", c.Method, c.Raw)
	}
	return parse(c)
}

// followup es un mensaje nuevo tras una pulsación.
func (s *session) followup() view {
	s.t.Helper()
	c := take(s.t, s.f.calls, "el mensaje aparte")
	if c.Method != http.MethodPost || !strings.HasPrefix(c.Path, "/webhooks/app1/itoken") || strings.Contains(c.Path, "/messages") ||
		!strings.Contains(c.Raw, `"allowed_mentions":{"parse":[]}`) {
		s.t.Fatalf("mensaje aparte: %s %s %s", c.Method, c.Path, c.Raw)
	}
	return parse(c)
}

func (s *session) press(user, customID string, on message, values ...string) view {
	s.t.Helper()
	s.click(user, customID, on, values...)
	s.admitted()
	return s.edited()
}

// reply pulsa algo que contesta en privado sin tocar el mensaje.
func (s *session) reply(user, customID string, on message, values ...string) view {
	s.t.Helper()
	s.click(user, customID, on, values...)
	s.admitted()
	v := s.followup()
	if v.flags != ephemeral {
		s.t.Fatalf("contestó a la vista de todos: %s", v.raw)
	}
	return v
}

func (s *session) panel(user string) view {
	s.t.Helper()
	s.interaction(2, user, "panel", nil, "")
	ack := s.f.nextCall("/callback")
	d, _ := ack.Body["data"].(map[string]any)
	if ack.Body["type"] != float64(5) || d["flags"] != float64(ephemeral) {
		s.t.Fatalf("respuesta inicial: %s", ack.Raw)
	}
	return s.edited()
}

func (s *session) quiet() {
	s.t.Helper()
	select {
	case c := <-s.f.calls:
		s.t.Fatalf("sobra una petición: %s %s %s", c.Method, c.Path, c.Raw)
	case <-time.After(150 * time.Millisecond):
	}
}

func panelSession(t *testing.T) (*session, *fakePanel, *Links) {
	t.Helper()
	p, links := newPanel(), NewLinks(memSettings{})
	s := connect(t, p, links)
	link(t, links, "ana", "d1")
	link(t, links, "beto", "d2")
	return s, p, links
}

// ---- el panel ----

func TestPanelShowsOnlyWhatTheAccountMaySee(t *testing.T) {
	s, _, _ := panelSession(t)
	v := s.panel("d1")
	has(t, v.raw, `"color":16761374`, "Supervivencia", "Creativo", "Encendido", "Apagado", "Steve", "10.0.0.5:25565", "TPS")
	lacks(t, v.raw, "Secreto", "Oculto")
	if !slices.Equal(v.options, []string{"s1", "s2"}) {
		t.Errorf("menú = %v", v.options)
	}
	if !v.button(t, "p:start:s1").Disabled || v.button(t, "p:stop:s1").Disabled || v.button(t, "p:restart:s1").Disabled ||
		v.button(t, "p:players:s1").Disabled {
		t.Errorf("botones de un servidor encendido: %+v", v.buttons)
	}

	v = s.press("d1", "p:sel", private, "s2")
	if v.button(t, "p:start:s2").Disabled || !v.button(t, "p:stop:s2").Disabled || !v.button(t, "p:restart:s2").Disabled {
		t.Errorf("botones de un servidor apagado: %+v", v.buttons)
	}

	v = s.panel("d2") // solo puede mirar
	lacks(t, v.raw, "Creativo", "Steve", "👥")
	if !v.button(t, "p:stop:s1").Disabled || !v.button(t, "p:restart:s1").Disabled || !v.button(t, "p:players:s1").Disabled {
		t.Errorf("botones sin permiso: %+v", v.buttons)
	}
	has(t, s.panel("d9").raw, "/vincular")
}

func TestPanelSaysWhereToConnectAndWhatRuns(t *testing.T) {
	s, _, _ := panelSession(t)
	v := s.panel("d1")
	has(t, v.raw, "Para tus amigos: `colmena.playit.gg:1234`", "En tu red: `10.0.0.5:25565`", "Paper 1.21.4",
		"2 / 20 conectados", "En marcha desde \\u003ct:1700000000:R\\u003e")
	if strings.Index(v.raw, "Para tus amigos") > strings.Index(v.raw, "En tu red") {
		t.Errorf("la de fuera va primero: %s", v.raw)
	}
	if n := strings.Count(v.raw, "En marcha desde"); n != 1 { // el apagado no la enseña
		t.Errorf("tiempo en marcha = %d veces", n)
	}
	lacks(t, s.panel("d2").raw, "/ 20") // sin ver jugadores, tampoco cuántos caben
}

func TestAddressLines(t *testing.T) {
	for _, c := range []struct {
		d    Details
		want []string
	}{
		{Details{}, nil},
		{Details{LocalAddress: "localhost:25565"}, []string{"En este equipo: `localhost:25565`"}},
		{Details{LocalAddress: "127.0.0.1:25565"}, []string{"En este equipo: `127.0.0.1:25565`"}},
		{Details{Address: "a.example:1"}, []string{"Para tus amigos: `a.example:1`"}},
	} {
		if got := addressLines("es", c.d); !slices.Equal(got, c.want) {
			t.Errorf("%+v = %q", c.d, got)
		}
	}
}

func TestPanelButtonsAskForPermissionAgain(t *testing.T) {
	s, p, _ := panelSession(t)
	for _, id := range []string{"p:stop:s1", "p:restart:s1", "p:start:s1", "y:stop:s1:inventado"} {
		has(t, s.reply("d2", id, private).raw, "no tiene permiso")
	}
	// Un servidor ajeno contesta lo mismo que uno que no existe.
	if a, b := s.reply("d2", "p:start:s3", private), s.reply("d2", "p:start:nada", private); a.call.Body["content"] != b.call.Body["content"] {
		t.Errorf("se distinguen: %s / %s", a.raw, b.raw)
	}
	has(t, s.reply("d9", "p:start:s1", private).raw, "/vincular")
	if len(p.powered()) != 0 {
		t.Fatalf("actuó sin permiso: %v", p.powered())
	}
	for _, bad := range []string{"", "p", "p:start", "p:start:../x", "p:start:S1", "zz:start:s1", "p:kill:s1",
		"y:kill:s1:nonce", "y:stop:s1:0:9999999999:-", "p:pinyes:s1", "p:start:s1:extra", strings.Repeat("a", 101)} {
		s.click("d1", bad, private)
		time.Sleep(10 * time.Millisecond) // el bot solo atiende unas pocas a la vez
	}
	s.click("d1", "p:sel", private) // un menú sin elección
	s.panel("d1")
	if len(p.powered()) != 0 {
		t.Fatalf("un custom_id inventado actuó: %v", p.powered())
	}
}

func TestPanelStartsAndTellsWhenItIsReady(t *testing.T) {
	s, p, _ := panelSession(t)
	v := s.press("d1", "p:start:s2", private)
	has(t, v.raw, "Encendiendo", "Creativo")
	if got := p.powered(); !slices.Equal(got, []string{"ana s2 start"}) {
		t.Fatalf("órdenes = %v", got)
	}
	p.setState("s2", "running")
	s.bot.Observe(Event{Server: "s2", Kind: EventReady})
	v = s.edited()
	has(t, v.raw, "ya está encendido")
	if v.call.Path != fmt.Sprintf("/webhooks/app1/itoken%d/messages/@original", s.seq) {
		t.Errorf("editó %s", v.call.Path)
	}
	s.bot.Observe(Event{Server: "s2", Kind: EventReady}) // ya no lo sigue
	s.quiet()
}

func TestPanelTellsWhenTheStartFails(t *testing.T) {
	s, p, _ := panelSession(t)
	s.press("d1", "p:start:s2", private)
	p.setState("s2", "crashed")
	s.bot.Observe(Event{Server: "s2", Kind: EventCrashed})
	has(t, s.edited().raw, "se cerró con un fallo")
}

func TestPanelAsksBeforeStopping(t *testing.T) {
	s, p, _ := panelSession(t)
	v := s.press("d1", "p:stop:s1", private)
	has(t, v.raw, "2 jugadores", "Steve")
	yes := v.button(t, "y:stop:s1:")
	v.button(t, "x:s1")
	if len(p.powered()) != 0 {
		t.Fatal("apagó sin confirmar")
	}
	has(t, s.press("d1", "x:s1", private).raw, "Supervivencia")

	// Entró alguien más desde que se preguntó: se vuelve a preguntar.
	p.setPlayers("s1", "Steve", "Alex_x", "Nuevo")
	v = s.press("d1", yes.ID, private)
	has(t, v.raw, "3 jugadores")
	if len(p.powered()) != 0 {
		t.Fatal("apagó con más jugadores de los confirmados")
	}
	// Una confirmación inventada tampoco vale.
	v = s.press("d1", "y:stop:s1:inventado", private)
	yes2 := v.button(t, "y:stop:s1:")
	if len(p.powered()) != 0 {
		t.Fatal("apagó con una confirmación inventada")
	}
	// Y una confirmación real que caducó tampoco vale.
	nonce := strings.TrimPrefix(yes2.ID, "y:stop:s1:")
	s.bot.follow.mu.Lock()
	pc := s.bot.follow.confirms[nonce]
	pc.expires = time.Now().Add(-time.Second)
	s.bot.follow.confirms[nonce] = pc
	s.bot.follow.mu.Unlock()
	v = s.press("d1", yes2.ID, private)
	yes3 := v.button(t, "y:stop:s1:")
	if len(p.powered()) != 0 {
		t.Fatal("apagó con una confirmación caducada")
	}
	has(t, s.press("d1", yes3.ID, private).raw, "Apagando")
	if got := p.powered(); !slices.Equal(got, []string{"ana s1 stop"}) {
		t.Fatalf("órdenes = %v", got)
	}
	p.setState("s1", "stopped")
	s.bot.Observe(Event{Server: "s1", Kind: EventStopped})
	has(t, s.edited().raw, "ya está apagado")
	// Reutilizar la misma confirmación ya gastada vuelve a preguntar y no apaga otra vez.
	v = s.press("d1", yes3.ID, private)
	v.button(t, "y:stop:s1:")
	if got := p.powered(); len(got) != 1 {
		t.Fatalf("reutilizó una confirmación gastada: %v", got)
	}
}

func TestPanelRestartAndPlayers(t *testing.T) {
	s, p, _ := panelSession(t)
	v := s.press("d1", "p:restart:s1", private)
	s.press("d1", v.button(t, "y:restart:s1:").ID, private)
	if got := p.powered(); !slices.Equal(got, []string{"ana s1 restart"}) {
		t.Fatalf("órdenes = %v", got)
	}
	has(t, s.reply("d1", "p:players:s1", private).raw, "Steve", `Alex\\_x`)
	has(t, s.reply("d2", "p:players:s1", private).raw, "no tiene permiso")
}

// ---- panel fijado ----

func pin(t *testing.T, s *session) message {
	t.Helper()
	s.f.mu.Lock()
	s.f.reply = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/webhooks/") {
			return false
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "900"})
		return true
	}
	s.f.mu.Unlock()
	v := s.press("d1", "p:pin:s1", private)
	has(t, v.raw, "Cualquiera")
	s.click("d1", v.button(t, "p:pinyes:s1").ID, private)
	s.admitted()
	shared := s.followup()
	if shared.flags != 0 {
		t.Fatalf("el panel fijado salió privado: %s", shared.raw)
	}
	has(t, shared.raw, "Supervivencia", "10.0.0.5:25565")
	lacks(t, shared.raw, "Steve", "Secreto", "p:pin")
	has(t, s.edited().raw, "Fijado")
	return message{"900", 0}
}

func TestPinnedPanelChecksWhoeverPresses(t *testing.T) {
	s, p, links := panelSession(t)
	shared := pin(t, s)
	for _, id := range []string{"p:start:s1", "p:stop:s1", "p:restart:s1"} {
		has(t, s.reply("d2", id, shared).raw, "no tiene permiso")
	}
	has(t, s.reply("d9", "p:refresh:s1", shared).raw, "/vincular")
	// Quien solo ve s1 actualiza el panel: lo que se pinta sigue siendo lo de quien lo fijó, sin nombres.
	v := s.press("d2", "p:refresh:s1", shared)
	has(t, v.raw, "Creativo")
	lacks(t, v.raw, "Steve")
	has(t, s.reply("d2", "p:sel", shared, "s2").raw, "No encuentro")

	// Apagar desde el fijado: se confirma en privado y se actualizan los dos mensajes.
	s.click("d1", "p:stop:s1", shared)
	s.admitted()
	confirm := s.followup()
	if confirm.flags != ephemeral {
		t.Fatalf("la confirmación salió a la vista: %s", confirm.raw)
	}
	click := s.seq
	s.click("d1", confirm.button(t, "y:stop:s1:").ID, message{"901", ephemeral})
	s.admitted()
	has(t, s.edited().raw, "Apagando")
	has(t, s.edited().raw, "Apagando")
	if got := p.powered(); !slices.Equal(got, []string{"ana s1 stop"}) {
		t.Fatalf("órdenes = %v", got)
	}
	p.setState("s1", "stopped")
	s.bot.Observe(Event{Server: "s1", Kind: EventStopped})
	paths := []string{s.edited().call.Path, s.edited().call.Path}
	want := fmt.Sprintf("/webhooks/app1/itoken%d/messages/@original", click)
	if !slices.Contains(paths, want) {
		t.Errorf("no actualizó el fijado (%s): %v", want, paths)
	}

	// Un mensaje público que el bot no fijó no vale.
	has(t, s.reply("d1", "p:start:s2", message{"123", 0}).raw, "/panel")
	// Si quien lo fijó se desvincula, el panel deja de enseñar nada.
	if err := links.UnlinkDiscord(t.Context(), "d1"); err != nil {
		t.Fatal(err)
	}
	lacks(t, s.press("d2", "p:refresh:s1", shared).raw, "Supervivencia", "10.0.0.5")
}

// ---- avisos ----

func (s *session) dms(n int) map[string]view {
	s.t.Helper()
	out := map[string]view{}
	for len(out) < n {
		c := take(s.t, s.f.calls, "un mensaje directo")
		switch {
		case c.Path == "/users/@me/channels":
			continue
		case !strings.HasPrefix(c.Path, "/channels/dm") || c.Method != http.MethodPost || c.Auth != "Bot "+testToken ||
			!strings.Contains(c.Raw, `"allowed_mentions":{"parse":[]}`):
			s.t.Fatalf("mensaje directo: %s %s %s", c.Method, c.Path, c.Raw)
		}
		out[strings.TrimSuffix(strings.TrimPrefix(c.Path, "/channels/dm"), "/messages")] = parse(c)
	}
	return out
}

func dmReplies(f *fakeDiscord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/users/@me/channels" {
			return false
		}
		var in struct {
			Recipient string `json:"recipient_id"`
		}
		_ = json.Unmarshal(f.lastBody(), &in)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "dm" + in.Recipient})
		return true
	}
}

func TestAlertsAreOffUntilAskedAndFollowPermissions(t *testing.T) {
	s, p, _ := panelSession(t)
	s.bot.Observe(Event{Server: "s1", Kind: EventReady})
	s.quiet()
	dmReplies(s.f)
	for user, dm := range map[string]string{"d1": "d1", "d2": "d2"} {
		s.click(user, "p:alerts:s1", private)
		s.admitted()
		has(t, s.dms(1)[dm].raw, "Avisos activados")
		has(t, s.followup().raw, "activados")
		has(t, s.edited().raw, "Desactivar avisos")
	}

	s.bot.Observe(Event{Server: "s1", Kind: EventCrashed})
	got := s.dms(2)
	has(t, got["d1"].raw, "Supervivencia", "fallo")
	got["d1"].button(t, "n:start:s1")
	got["d1"].button(t, "n:panel:s1")
	if got["d2"].has("n:start") {
		t.Error("ofreció encender a quien no puede")
	}

	// Entradas y salidas: solo a quien puede ver quién juega; las seguidas se juntan.
	s.bot.Observe(Event{Server: "s1", Kind: EventJoin, Player: "Steve"})
	has(t, s.dms(1)["d1"].raw, "Steve")
	s.bot.Observe(Event{Server: "s1", Kind: EventJoin, Player: "Ana_"})
	s.bot.Observe(Event{Server: "s1", Kind: EventLeave, Player: "Steve"})
	has(t, s.dms(1)["d1"].raw, `Ana\\_`, "Steve")

	// Un servidor que no ve no le avisa, y el permiso se mira al mandar.
	p.revoke("beto/s1")
	s.bot.Observe(Event{Server: "s1", Kind: EventStopped})
	has(t, s.dms(1)["d1"].raw, "apagó")
	s.quiet()

	// Se desactivan desde el panel.
	s.click("d1", "p:alerts:s1", private)
	s.admitted()
	has(t, s.followup().raw, "desactivados")
	s.edited()
	s.bot.Observe(Event{Server: "s2", Kind: EventReady})
	s.quiet()
}

func TestAlertButtons(t *testing.T) {
	s, p, _ := panelSession(t)
	dm := message{"800", 0}
	s.seq++
	s.click("d1", "n:start:s2", dm)
	ack := s.f.nextCall("/callback")
	if ack.Body["type"] != float64(5) {
		t.Fatalf("respuesta inicial: %s", ack.Raw)
	}
	has(t, s.edited().raw, "Encendiendo")
	p.setState("s2", "running")
	s.bot.Observe(Event{Server: "s2", Kind: EventReady})
	has(t, s.edited().raw, "ya está encendido")
	s.click("d1", "n:panel:s2", dm)
	s.f.nextCall("/callback")
	s.edited().button(t, "p:start:s2")
	s.click("d2", "n:start:s1", dm)
	s.f.nextCall("/callback")
	has(t, s.edited().raw, "no tiene permiso")
	if got := p.powered(); !slices.Equal(got, []string{"ana s2 start"}) {
		t.Fatalf("órdenes = %v", got)
	}
}

func TestPinnedPanelNeverNamesAServerItsOwnerCannotSee(t *testing.T) {
	s, p, _ := panelSession(t)
	p.mu.Lock()
	p.rights["beto/s3"] = []Need{NeedView, NeedPower, NeedPlayers}
	p.mu.Unlock()
	shared := pin(t, s)
	for _, id := range []string{"p:start:s3", "p:stop:s3", "p:players:s3"} {
		has(t, s.reply("d2", id, shared).raw, "No encuentro")
	}
	// Ni por una confirmación inventada: ni actúa ni toca el panel fijado.
	s.press("d1", "p:refresh:s1", shared)
	s.click("d1", "p:stop:s1", shared)
	s.admitted()
	s.followup()
	v := s.press("d2", "y:stop:s3:inventado", message{"901", ephemeral})
	v.button(t, "y:stop:s3:")
	s.quiet()
	if len(p.powered()) != 0 {
		t.Fatalf("una confirmación inventada actuó: %v", p.powered())
	}
	// Incluso al confirmar su propio s3, jamás toca el panel fijado de d1.
	has(t, s.press("d2", v.button(t, "y:stop:s3:").ID, message{"901", ephemeral}).raw, "Apagando")
	s.quiet()
	if got := p.powered(); !slices.Equal(got, []string{"beto s3 stop"}) {
		t.Fatalf("órdenes = %v", got)
	}
}

func TestConfirmationsCannotBeSkippedStolenOrBypassPinWarning(t *testing.T) {
	s, p, _ := panelSession(t)
	p.mu.Lock()
	p.rights["beto/s1"] = []Need{NeedView, NeedPower}
	p.mu.Unlock()

	// Una confirmación creada para d1 no le vale a d2 aunque tenga permiso en s1.
	v := s.press("d1", "p:stop:s1", private)
	yes := v.button(t, "y:stop:s1:")
	v2 := s.press("d2", yes.ID, private)
	v2.button(t, "y:stop:s1:")
	if len(p.powered()) != 0 {
		t.Fatalf("d2 usó la confirmación de d1: %v", p.powered())
	}

	// Si d2 no veía jugadores al preguntar (-1) y luego obtiene permiso con gente dentro, vuelve a preguntar.
	v2 = s.press("d2", "p:stop:s1", private)
	yesD2 := v2.button(t, "y:stop:s1:")
	lacks(t, v2.raw, "Steve")
	p.mu.Lock()
	p.rights["beto/s1"] = []Need{NeedView, NeedPower, NeedPlayers}
	p.mu.Unlock()
	v2 = s.press("d2", yesD2.ID, private)
	has(t, v2.raw, "2 jugadores", "Steve")
	if len(p.powered()) != 0 {
		t.Fatalf("apagó sin avisar de jugadores al ganar NeedPlayers: %v", p.powered())
	}

	// p:pinyes inventado no fija el panel sin pasar por la confirmación.
	vPin := s.press("d1", "p:pinyes:s1:inventado", private)
	has(t, vPin.raw, "Cualquiera")
	vPin.button(t, "p:pinyes:s1:")
	s.quiet()
}

func TestDeadAndRelinkedPinnedPanelCannotActOrLeakNewAccount(t *testing.T) {
	s, p, links := panelSession(t)
	p.mu.Lock()
	p.names["jefa"] = "jefa"
	p.rights["jefa/s3"] = []Need{NeedView, NeedPlayers, NeedPower}
	p.rights["beto/s1"] = []Need{NeedView, NeedPower, NeedPlayers}
	p.rights["beto/s3"] = []Need{NeedView, NeedPower, NeedPlayers}
	p.mu.Unlock()

	shared := pin(t, s)
	if err := links.UnlinkDiscord(t.Context(), "d1"); err != nil {
		t.Fatal(err)
	}
	// Tras desvincularse el dueño, pulsar una acción en el panel muerto lo borra y rechaza la acción.
	s.click("d2", "p:start:s3", shared)
	s.admitted()
	lacks(t, s.edited().raw, "Supervivencia", "10.0.0.5", "Secreto")
	has(t, s.followup().raw, "/panel")
	if len(p.powered()) != 0 {
		t.Fatalf("actuó en un panel fijado cuyo dueño se desvinculó: %v", p.powered())
	}

	// Si d1 se vuelve a vincular con otra cuenta (jefa, que ve Secreto), el panel viejo jamás enseña la cuenta nueva.
	link(t, links, "jefa", "d1")
	v := s.press("d1", "p:refresh:s1", shared)
	has(t, v.raw, "ya no está disponible")
	lacks(t, v.raw, "Secreto", "10.0.0.5")
}

func TestAsyncSettlementRechecksLinkAndPermissions(t *testing.T) {
	t.Run("private unlink", func(t *testing.T) {
		s, p, links := panelSession(t)
		has(t, s.press("d1", "p:start:s2", private).raw, "Encendiendo")
		if err := links.UnlinkDiscord(t.Context(), "d1"); err != nil {
			t.Fatal(err)
		}
		p.setState("s2", "running")
		s.bot.Observe(Event{Server: "s2", Kind: EventReady})
		v := s.edited()
		has(t, v.raw, "/panel")
		lacks(t, v.raw, "Creativo", "10.0.0.5")
	})

	t.Run("pinned revoked server", func(t *testing.T) {
		s, p, _ := panelSession(t)
		shared := pin(t, s)
		has(t, s.press("d1", "p:start:s2", shared).raw, "Encendiendo")
		p.revoke("ana/s2")
		p.setState("s2", "running")
		s.bot.Observe(Event{Server: "s2", Kind: EventReady})
		v := s.edited()
		has(t, v.raw, "Supervivencia")
		lacks(t, v.raw, "Creativo")
	})

	t.Run("alert button unlink", func(t *testing.T) {
		s, p, links := panelSession(t)
		s.click("d1", "n:start:s2", message{"800", 0})
		s.f.nextCall("/callback")
		has(t, s.edited().raw, "Encendiendo")
		if err := links.UnlinkDiscord(t.Context(), "d1"); err != nil {
			t.Fatal(err)
		}
		p.setState("s2", "running")
		s.bot.Observe(Event{Server: "s2", Kind: EventReady})
		s.quiet()
	})
}

func TestAlertsRecheckSubscriptionMidDeliveryAndLimitToggleSpam(t *testing.T) {
	s, _, links := panelSession(t)
	dmReplies(s.f)
	for _, user := range []string{"d1", "d2"} {
		s.click(user, "p:alerts:s1", private)
		s.admitted()
		s.dms(1)
		s.followup()
		s.edited()
	}

	// Durante el envío del primer DM, el otro suscriptor se desvincula: no debe recibir aviso.
	unlinked := false
	s.f.mu.Lock()
	origReply := s.f.reply
	s.f.reply = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasPrefix(r.URL.Path, "/channels/dm") && strings.HasSuffix(r.URL.Path, "/messages") && !unlinked {
			unlinked = true
			other := "d2"
			if strings.Contains(r.URL.Path, "dmd2") {
				other = "d1"
			}
			_ = links.UnlinkDiscord(t.Context(), other)
		}
		return origReply(w, r)
	}
	s.f.mu.Unlock()

	s.bot.Observe(Event{Server: "s1", Kind: EventCrashed})
	got := s.dms(1)
	if len(got) != 1 {
		t.Fatalf("esperaba 1 DM: %v", got)
	}
	s.quiet()

	// Pulsar activar avisos sin parar queda acotado por allowAlert.
	s2, _, _ := panelSession(t)
	dmReplies(s2.f)
	s2.bot.follow.mu.Lock()
	for range maxPerPerson {
		s2.bot.follow.sent["d1"] = append(s2.bot.follow.sent["d1"], time.Now())
	}
	s2.bot.follow.mu.Unlock()
	has(t, s2.reply("d1", "p:alerts:s1", private).raw, "demasiadas veces")
	s2.quiet()
}
