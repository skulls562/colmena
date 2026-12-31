package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakePanel struct {
	mu       sync.Mutex
	names    map[string]string
	servers  []Server
	rights   map[string][]Need // "cuenta/servidor"
	power    []string
	zeroNeed bool
	err      error
}

func newPanel() *fakePanel {
	return &fakePanel{
		names: map[string]string{"ana": "ana", "beto": "beto"},
		servers: []Server{
			{ID: "s1", Name: "Supervivencia", State: "running", Players: []string{"Steve", "Alex_x"}},
			{ID: "s2", Name: "Creativo", State: "stopped"},
			{ID: "s3", Name: "Secreto", State: "running", Players: []string{"Oculto"}},
		},
		rights: map[string][]Need{
			"ana/s1": {NeedView, NeedPlayers, NeedPower}, "ana/s2": {NeedView, NeedPlayers, NeedPower},
			"beto/s1": {NeedView},
		},
	}
}

func (p *fakePanel) AccountName(_ context.Context, id string) (string, error) {
	if n, ok := p.names[id]; ok {
		return n, nil
	}
	return "", &Refusal{Message: "esa cuenta ya no existe"}
}

func (p *fakePanel) Servers(context.Context) ([]Server, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.servers, p.err
}

func (p *fakePanel) Permit(_ context.Context, account, server string, need Need) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if need == 0 {
		p.zeroNeed = true
	}
	r := p.rights[account+"/"+server]
	switch {
	case !slices.Contains(r, NeedView):
		return errors.New("no existe")
	case !slices.Contains(r, need):
		return &Refusal{Message: "tu cuenta no tiene permiso para esto en este servidor"}
	}
	return nil
}

func (p *fakePanel) Power(_ context.Context, account, server string, action Action) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.power = append(p.power, fmt.Sprintf("%s %s %s", account, server, action))
	return nil
}

func (p *fakePanel) Details(context.Context, string, string) (Details, error) {
	tps := 20.0
	return Details{Address: "colmena.playit.gg:1234", LocalAddress: "10.0.0.5:25565", Software: "Paper", MCVersion: "1.21.4",
		PlayersMax: 20, StartedAt: time.Unix(1700000000, 0), RAMMB: 1200, RAMMaxMB: 4096, TPS: &tps}, nil
}

func (p *fakePanel) change(server string, f func(*Server)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.servers = slices.Clone(p.servers)
	for i := range p.servers {
		if p.servers[i].ID == server {
			f(&p.servers[i])
		}
	}
}

func (p *fakePanel) setState(server, state string) {
	p.change(server, func(s *Server) { s.State = state })
}

func (p *fakePanel) setPlayers(server string, names ...string) {
	p.change(server, func(s *Server) { s.Players = names })
}

func (p *fakePanel) revoke(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.rights, key)
}

func (p *fakePanel) powered() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.power)
}

type memSettings map[string]string

func (m memSettings) Setting(_ context.Context, k string) (string, error) { return m[k], nil }
func (m memSettings) SetSetting(_ context.Context, k, v string) error     { m[k] = v; return nil }

type session struct {
	bot   *Bot
	t     *testing.T
	f     *fakeDiscord
	c     *fakeConn
	links *Links
	logs  *syncBuffer
	seq   int
	// locale es el idioma de Discord de quien pulsa o escribe.
	locale string
}

func connect(t *testing.T, panel Panel, links *Links) *session {
	t.Helper()
	f := newFake(t)
	b, logs := testBot(t, f, panel, links)
	run(t, b)
	c := take(t, f.conns, "la conexión")
	f.ready(c, 1)
	f.nextCall("/commands")
	return &session{bot: b, t: t, f: f, c: c, links: links, logs: logs, seq: 1}
}

func (s *session) interaction(kind int, user, name string, opts map[string]string, focused string) {
	s.seq++
	options := []map[string]any{}
	for k, v := range opts {
		options = append(options, map[string]any{"name": k, "type": 3, "value": v, "focused": k == focused})
	}
	s.c.send(s.t, map[string]any{"op": 0, "s": s.seq, "t": "INTERACTION_CREATE", "d": map[string]any{
		"id": fmt.Sprint("i", s.seq), "application_id": "app1", "type": kind, "token": fmt.Sprint("itoken", s.seq), "locale": s.locale,
		"member": map[string]any{"user": map[string]any{"id": user, "username": "nombre-" + user}},
		"data":   map[string]any{"name": name, "options": options},
	}})
}

// command ejecuta una orden y devuelve el texto con el que se contesta.
func (s *session) command(user, name string, opts map[string]string) string {
	s.t.Helper()
	s.interaction(2, user, name, opts, "")
	ack := s.f.nextCall("/callback")
	d, _ := ack.Body["data"].(map[string]any)
	if ack.Path != fmt.Sprintf("/interactions/i%d/itoken%d/callback", s.seq, s.seq) || ack.Body["type"] != float64(5) ||
		d["flags"] != float64(64) || ack.Auth != "" {
		s.t.Fatalf("respuesta inicial: %s %s", ack.Path, ack.Raw)
	}
	edit := s.f.nextCall("/messages/@original")
	if edit.Method != http.MethodPatch || edit.Path != fmt.Sprintf("/webhooks/app1/itoken%d/messages/@original", s.seq) ||
		edit.Auth != "" || !strings.Contains(edit.Raw, `"allowed_mentions":{"parse":[]}`) {
		s.t.Fatalf("contestación: %s %s %s", edit.Method, edit.Path, edit.Raw)
	}
	text, _ := edit.Body["content"].(string)
	return text
}

func link(t *testing.T, l *Links, account, user string) {
	t.Helper()
	code, _ := l.NewCode(account)
	if _, err := l.Redeem(context.Background(), code, user, user); err != nil {
		t.Fatal(err)
	}
}

func has(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("falta %q en %q", w, text)
		}
	}
}

func lacks(t *testing.T, text string, bad ...string) {
	t.Helper()
	for _, w := range bad {
		if strings.Contains(text, w) {
			t.Errorf("sobra %q en %q", w, text)
		}
	}
}

func TestUnlinkedPeopleGetNothing(t *testing.T) {
	p := newPanel()
	s := connect(t, p, NewLinks(memSettings{}))
	for _, name := range []string{"estado", "jugadores", "encender", "apagar"} {
		text := s.command("d9", name, map[string]string{"servidor": "s1"})
		has(t, text, "/vincular")
		lacks(t, text, "Supervivencia")
	}
	if len(p.powered()) != 0 {
		t.Fatal("encendió algo")
	}
}

func TestLinkThenStatusAndPlayersFollowPermissions(t *testing.T) {
	links := NewLinks(memSettings{})
	s := connect(t, newPanel(), links)
	code, _ := links.NewCode("ana")
	has(t, s.command("d1", "vincular", map[string]string{"codigo": " " + strings.ToLower(code) + " "}), "ana")

	text := s.command("d1", "estado", nil)
	has(t, text, "Supervivencia", "encendido", "2 jugadores", "Creativo", "apagado")
	lacks(t, text, "Secreto")
	has(t, s.command("d1", "jugadores", nil), "Steve", `Alex\_x`)
	lacks(t, s.command("d1", "jugadores", nil), "Oculto")

	link(t, links, "beto", "d2") // solo puede mirar
	lacks(t, s.command("d2", "estado", nil), "jugadores", "Creativo")
	text = s.command("d2", "jugadores", map[string]string{"servidor": "s1"})
	has(t, text, "no tiene permiso")
	lacks(t, text, "Steve")
}

func TestPowerUsesTheSameRule(t *testing.T) {
	links, p := NewLinks(memSettings{}), newPanel()
	s := connect(t, p, links)
	link(t, links, "ana", "d1")
	link(t, links, "beto", "d2")

	has(t, s.command("d2", "encender", map[string]string{"servidor": "s1"}), "no tiene permiso")
	// Un servidor ajeno contesta lo mismo que uno que no existe.
	ajeno := s.command("d2", "apagar", map[string]string{"servidor": "s3"})
	if ajeno != s.command("d2", "apagar", map[string]string{"servidor": "nada"}) {
		t.Error("se distingue un servidor ajeno de uno que no existe")
	}
	if len(p.powered()) != 0 {
		t.Fatalf("actuó sin permiso: %v", p.powered())
	}
	has(t, s.command("d1", "encender", map[string]string{"servidor": "creativo"}), "Encendiendo", "Creativo")
	has(t, s.command("d1", "apagar", map[string]string{"servidor": "s1"}), "Apagando", "Supervivencia")
	if got := p.powered(); !slices.Equal(got, []string{"ana s2 start", "ana s1 stop"}) {
		t.Fatalf("órdenes = %v", got)
	}
}

func TestInternalErrorsStayOutOfDiscord(t *testing.T) {
	links, p := NewLinks(memSettings{}), newPanel()
	p.err = errors.New("abrir C:/Users/x/colmena.db")
	s := connect(t, p, links)
	link(t, links, "ana", "d1")
	lacks(t, s.command("d1", "estado", nil), "colmena.db")
	has(t, s.logs.String(), "colmena.db")
	lacks(t, s.logs.String(), "itoken", testToken)
}

func TestAutocompleteOffersOnlyWhatTheAccountMayDo(t *testing.T) {
	links := NewLinks(memSettings{})
	s := connect(t, newPanel(), links)
	link(t, links, "ana", "d1")
	link(t, links, "beto", "d2")
	for _, c := range []struct {
		user, command, typed string
		want                 []string
	}{
		{"d1", "encender", "", []string{"s1", "s2"}},
		{"d1", "encender", "crea", []string{"s2"}},
		{"d2", "estado", "", []string{"s1"}},
		{"d2", "apagar", "", []string{}},
		{"d9", "estado", "", []string{}},
	} {
		s.interaction(4, c.user, c.command, map[string]string{"servidor": c.typed}, "servidor")
		got := s.f.nextCall("/callback")
		var body struct {
			Type int
			Data struct {
				Choices []struct{ Name, Value string }
			}
		}
		if err := json.Unmarshal([]byte(got.Raw), &body); err != nil {
			t.Fatal(err)
		}
		values := []string{}
		for _, ch := range body.Data.Choices {
			values = append(values, ch.Value)
		}
		if body.Type != 8 || !slices.Equal(values, c.want) || !strings.Contains(got.Raw, `"choices":[`) {
			t.Errorf("%+v: %s", c, got.Raw)
		}
	}
}

func TestNothingRunsIfDiscordRejectsTheFirstAnswer(t *testing.T) {
	links, p := NewLinks(memSettings{}), newPanel()
	s := connect(t, p, links)
	link(t, links, "ana", "d1")
	s.f.mu.Lock()
	s.f.reply = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/callback") {
			return false
		}
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	s.f.mu.Unlock()
	s.interaction(2, "d1", "encender", map[string]string{"servidor": "s1"}, "")
	s.f.nextCall("/callback")
	waitFor(t, func() bool { return strings.Contains(s.logs.String(), "404") })
	if len(p.powered()) != 0 {
		t.Fatal("encendió sin que Discord admitiera la orden")
	}
	lacks(t, s.logs.String(), "itoken")
}

func TestUnlinkCommand(t *testing.T) {
	links := NewLinks(memSettings{})
	s := connect(t, newPanel(), links)
	link(t, links, "ana", "d1")
	s.command("d1", "desvincular", nil)
	has(t, s.command("d1", "estado", nil), "/vincular")
}

func TestLongAnswersFitInAMessage(t *testing.T) {
	p, links := newPanel(), NewLinks(memSettings{})
	for i := range 200 {
		id := fmt.Sprint("x", i)
		p.servers = append(p.servers, Server{ID: id, Name: strings.Repeat("ñ", 40), State: "stopped"})
		p.rights["ana/"+id] = []Need{NeedView}
	}
	s := connect(t, p, links)
	link(t, links, "ana", "d1")
	if n := len([]rune(s.command("d1", "estado", nil))); n > 2000 {
		t.Fatalf("%d caracteres", n)
	}
}

func TestRejectsUnsafeInteractionTokensAndForeignAppID(t *testing.T) {
	links := NewLinks(memSettings{})
	s := connect(t, newPanel(), links)
	link(t, links, "ana", "d1")

	bad := []map[string]any{
		{"id": "i10", "application_id": "app1", "type": 2, "token": "..",
			"member": map[string]any{"user": map[string]any{"id": "d1", "username": "ana"}},
			"data":   map[string]any{"name": "estado"}},
		{"id": "i11", "application_id": "app1", "type": 2, "token": ".",
			"member": map[string]any{"user": map[string]any{"id": "d1", "username": "ana"}},
			"data":   map[string]any{"name": "estado"}},
		{"id": "i12", "application_id": "app1", "type": 2, "token": "a/b",
			"member": map[string]any{"user": map[string]any{"id": "d1", "username": "ana"}},
			"data":   map[string]any{"name": "estado"}},
		{"id": "i13", "application_id": "app1", "type": 2, "token": strings.Repeat("a", 600),
			"member": map[string]any{"user": map[string]any{"id": "d1", "username": "ana"}},
			"data":   map[string]any{"name": "estado"}},
		{"id": "i14", "application_id": "otraapp", "type": 2, "token": "tokok",
			"member": map[string]any{"user": map[string]any{"id": "d1", "username": "ana"}},
			"data":   map[string]any{"name": "estado"}},
	}
	for _, d := range bad {
		s.seq++
		s.c.send(t, map[string]any{"op": 0, "s": s.seq, "t": "INTERACTION_CREATE", "d": d})
	}
	// Una orden válida detrás demuestra que ninguna de las malas generó llamadas REST.
	text := s.command("d1", "estado", nil)
	has(t, text, "Supervivencia")
}

func TestAutocompleteRejectsUnknownCommandWithoutCallingPermit(t *testing.T) {
	p, links := newPanel(), NewLinks(memSettings{})
	s := connect(t, p, links)
	link(t, links, "ana", "d1")
	for _, cmd := range []string{"desconocida", "vincular"} {
		s.interaction(4, "d1", cmd, map[string]string{"servidor": ""}, "servidor")
		got := s.f.nextCall("/callback")
		if !strings.Contains(got.Raw, `"choices":[]`) {
			t.Fatalf("%s devolvió sugerencias: %s", cmd, got.Raw)
		}
	}
	p.mu.Lock()
	zero := p.zeroNeed
	p.mu.Unlock()
	if zero {
		t.Fatal("se llamó a Permit con need=0")
	}
}

func TestStatusEscapesUnknownState(t *testing.T) {
	p, links := newPanel(), NewLinks(memSettings{})
	p.servers = []Server{{ID: "s1", Name: "S1", State: "**mal**\r\n<@123>"}}
	p.rights["ana/s1"] = []Need{NeedView}
	s := connect(t, p, links)
	link(t, links, "ana", "d1")
	text := s.command("d1", "estado", nil)
	has(t, text, `\*\*mal\*\*`, `<@123\>`)
	lacks(t, text, "\r", "\n<@")
}
