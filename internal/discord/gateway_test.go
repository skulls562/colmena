package discord

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func data(t *testing.T, f frame) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(f.D, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestIdentifiesRegistersCommandsAndReportsStatus(t *testing.T) {
	f := newFake(t)
	b, logs := testBot(t, f, newPanel(), NewLinks(memSettings{}))
	stop, result := run(t, b)

	c := take(t, f.conns, "la conexión")
	d := data(t, c.first)
	if c.first.Op != 2 || d["token"] != testToken || d["intents"] != float64(0) {
		t.Fatalf("identify = op %d %v", c.first.Op, d["intents"])
	}
	gw := f.nextCall("/gateway/bot")
	if gw.Auth != "Bot "+testToken || !strings.HasPrefix(gw.Agent, "DiscordBot (") {
		t.Fatalf("cabeceras: agente %q", gw.Agent)
	}
	f.ready(c, 1)
	reg := f.nextCall("/applications/app1/commands")
	if reg.Method != http.MethodPut || reg.Auth != "Bot "+testToken {
		t.Fatalf("registro = %s", reg.Method)
	}
	for _, name := range []string{"estado", "jugadores", "encender", "apagar", "vincular", "desvincular"} {
		if !strings.Contains(reg.Raw, `"name":"`+name+`"`) {
			t.Errorf("falta la orden %s", name)
		}
	}
	waitFor(t, func() bool { return b.Status().Connected })
	if s := b.Status(); s.Name != "ColmenaBot" || s.ApplicationID != "app1" || !strings.Contains(InviteURL(s.ApplicationID), "client_id=app1") {
		t.Fatalf("estado = %+v", s)
	}
	stop()
	if err := take(t, result, "el final"); err != nil {
		t.Fatalf("al pararlo: %v", err)
	}
	if strings.Contains(logs.String(), testToken) {
		t.Fatal("el token salió en el registro")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no llegó a cumplirse")
		}
	}
}

func TestResumesAfterReconnectAndDrop(t *testing.T) {
	for name, cut := range map[string]func(t *testing.T, c *fakeConn){
		"reconnect":         func(t *testing.T, c *fakeConn) { c.send(t, map[string]any{"op": 7, "d": nil}) },
		"se corta":          func(_ *testing.T, c *fakeConn) { _ = c.ws.CloseNow() },
		"cierre reanudable": func(_ *testing.T, c *fakeConn) { go c.ws.Close(4000, "x") },
		"sesión reanudable": func(t *testing.T, c *fakeConn) { c.send(t, map[string]any{"op": 9, "d": true}) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			b, _ := testBot(t, f, newPanel(), NewLinks(memSettings{}))
			run(t, b)
			c := take(t, f.conns, "la conexión")
			f.ready(c, 7)
			f.nextCall("/commands")
			cut(t, c)
			c2 := take(t, f.conns, "la reconexión")
			d := data(t, c2.first)
			if c2.path != "/resume-ws" || c2.first.Op != 6 || d["session_id"] != "sesion-1" || d["seq"] != float64(7) {
				t.Fatalf("resume = %s op %d %v %v", c2.path, c2.first.Op, d["session_id"], d["seq"])
			}
		})
	}
}

func TestIdentifiesAgainWhenTheSessionIsGone(t *testing.T) {
	for name, cut := range map[string]func(t *testing.T, c *fakeConn){
		"sesión inválida": func(t *testing.T, c *fakeConn) { c.send(t, map[string]any{"op": 9, "d": false}) },
		"4009":            func(_ *testing.T, c *fakeConn) { go c.ws.Close(4009, "x") },
		"4007":            func(_ *testing.T, c *fakeConn) { go c.ws.Close(4007, "x") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			b, _ := testBot(t, f, newPanel(), NewLinks(memSettings{}))
			run(t, b)
			c := take(t, f.conns, "la conexión")
			f.ready(c, 3)
			f.nextCall("/commands")
			cut(t, c)
			if c2 := take(t, f.conns, "la reconexión"); c2.first.Op != 2 || c2.path != "/gateway-ws" {
				t.Fatalf("op %d en %s", c2.first.Op, c2.path)
			}
		})
	}
}

func TestHeartbeatsAndDropsAZombieConnection(t *testing.T) {
	f := newFake(t)
	f.beat = 20 * time.Millisecond
	b, _ := testBot(t, f, newPanel(), NewLinks(memSettings{}))
	run(t, b)
	c := take(t, f.conns, "la conexión")
	f.ready(c, 1)
	for range 3 {
		take(t, c.beats, "el latido")
	}
	f.mu.Lock()
	f.noAck = true
	f.mu.Unlock()
	take(t, c.done, "el cierre de la conexión muda")
	if c2 := take(t, f.conns, "la reconexión"); c2.first.Op != 6 {
		t.Fatalf("op %d", c2.first.Op)
	}
}

func TestStopsForGoodOnFatalCloseCodes(t *testing.T) {
	for code, want := range map[websocket.StatusCode]error{4004: ErrToken, 4013: ErrRefused, 4014: ErrRefused} {
		t.Run(fmt.Sprint(int(code)), func(t *testing.T) {
			f := newFake(t)
			b, _ := testBot(t, f, newPanel(), NewLinks(memSettings{}))
			_, result := run(t, b)
			c := take(t, f.conns, "la conexión")
			go c.ws.Close(code, testToken)
			err := take(t, result, "el final")
			if !errors.Is(err, want) || strings.Contains(err.Error(), testToken) {
				t.Fatalf("error = %v", err)
			}
			if b.Status().Problem == "" {
				t.Fatal("el estado no dice qué pasó")
			}
		})
	}
}

func TestABadTokenStopsWithoutInsisting(t *testing.T) {
	f := newFake(t)
	f.reply = func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"401: ` + testToken + `"}`))
		return true
	}
	b, logs := testBot(t, f, newPanel(), NewLinks(memSettings{}))
	_, result := run(t, b)
	err := take(t, result, "el final")
	if !errors.Is(err, ErrToken) || strings.Contains(err.Error()+logs.String(), testToken) {
		t.Fatalf("error = %v", err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("insistió: %d peticiones", len(f.calls))
	}
}

func TestNeverSendsTheTokenToAnotherGateway(t *testing.T) {
	f := newFake(t)
	b, _ := testBot(t, f, newPanel(), NewLinks(memSettings{}))
	b.gatewayAllowed = discordGateway
	run(t, b)
	f.nextCall("/gateway/bot")
	f.nextCall("/gateway/bot")
	if len(f.conns) != 0 {
		t.Fatal("se conectó a un Gateway que no es de Discord")
	}
}

func TestOnlyDiscordHostsAreGateways(t *testing.T) {
	for url, want := range map[string]bool{
		"wss://gateway.discord.gg":                true,
		"wss://gateway-us-east1-b.discord.gg":     true,
		"ws://gateway.discord.gg":                 false,
		"wss://discord.gg.example.com":            false,
		"wss://evildiscord.gg":                    false,
		"wss://gateway.discord.gg@example.com":    false,
		"wss://example.com/?x=gateway.discord.gg": false,
	} {
		if discordGateway(url) != want {
			t.Errorf("%s = %v", url, !want)
		}
	}
}

func TestWaitsWhatDiscordAsksOn429(t *testing.T) {
	f := newFake(t)
	first := true
	var limitedAt, retriedAt time.Time
	f.reply = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/gateway/bot" {
			return false
		}
		if first {
			first, limitedAt = false, time.Now()
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"You are being rate limited.","retry_after":0.2,"global":false}`))
			return true
		}
		retriedAt = time.Now()
		return false
	}
	b, _ := testBot(t, f, newPanel(), NewLinks(memSettings{}))
	run(t, b)
	take(t, f.conns, "la conexión")
	if retriedAt.Sub(limitedAt) < 200*time.Millisecond {
		t.Fatalf("reintentó a los %v", retriedAt.Sub(limitedAt))
	}
}

func TestTokenNeverPrints(t *testing.T) {
	token := NewToken("  " + testToken + "\n")
	cfg := Config{Token: token}
	j, _ := json.Marshal(cfg.Token)
	out := fmt.Sprintf("%v %+v %#v %s %v %+v", token, token, token, token, cfg, &cfg) + string(j)
	if strings.Contains(out, "secreto") {
		t.Fatalf("se ve: %s", out)
	}
	for _, bad := range []string{"", "a b", "a\r\nX: 1", strings.Repeat("x", 500)} {
		if _, err := New(Config{Token: NewToken(bad), Panel: newPanel(), Links: NewLinks(memSettings{})}); !errors.Is(err, ErrToken) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
