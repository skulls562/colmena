package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/skulls562/colmena/internal/listen"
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
		"wss://gateway.discord.gg/":               true,
		"wss://gateway.discord.gg:443":            true,
		"wss://gateway.DISCORD.GG":                true,
		"wss://gateway-us-east1-b.discord.gg":     true,
		"ws://gateway.discord.gg":                 false,
		"wss://discord.gg":                        false,
		"wss://.discord.gg":                       false,
		"wss://a..discord.gg":                     false,
		"wss://-a.discord.gg":                     false,
		"wss://gateway.discord.gg:8443":           false,
		"wss://gateway.discord.gg/otro":           false,
		"wss://gateway.discord.gg#frag":           false,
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

func newLocalServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	ln, err := net.Listen("tcp", listen.Addr("127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &httptest.Server{Listener: ln, Config: &http.Server{Handler: h, ReadHeaderTimeout: time.Second}}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

func TestNeverFollowsRedirectsOnRESTOrGateway(t *testing.T) {
	var evilHits atomic.Int32
	evil := newLocalServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))

	t.Run("rest", func(t *testing.T) {
		f := newFake(t)
		f.reply = func(w http.ResponseWriter, r *http.Request) bool {
			http.Redirect(w, r, evil.URL+"/steal", http.StatusFound)
			return true
		}
		b, logs := testBot(t, f, newPanel(), NewLinks(memSettings{}))
		run(t, b)
		f.nextCall("/gateway/bot")
		f.nextCall("/gateway/bot")
		if evilHits.Load() != 0 {
			t.Fatal("siguió una redirección REST")
		}
		if strings.Contains(logs.String(), testToken) {
			t.Fatal("el token salió en el registro")
		}
	})

	t.Run("gateway", func(t *testing.T) {
		var gwHits atomic.Int32
		var srvURL string
		srv := newLocalServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/gateway/bot" {
				_ = json.NewEncoder(w).Encode(map[string]any{"url": "ws" + strings.TrimPrefix(srvURL, "http") + "/gateway-ws"})
				return
			}
			gwHits.Add(1)
			http.Redirect(w, r, evil.URL+"/ws", http.StatusFound)
		}))
		srvURL = srv.URL

		f := newFake(t)
		b, logs := testBot(t, f, newPanel(), NewLinks(memSettings{}))
		b.api = srv.URL
		b.gatewayAllowed = func(u string) bool { return strings.HasPrefix(u, "ws"+strings.TrimPrefix(srv.URL, "http")+"/") }
		run(t, b)
		waitFor(t, func() bool { return gwHits.Load() >= 2 })
		if evilHits.Load() != 0 {
			t.Fatal("el WebSocket siguió una redirección hacia otro host")
		}
		if strings.Contains(logs.String(), testToken) {
			t.Fatal("el token salió en el registro")
		}
	})
}

func TestRejectsMalformedHeartbeatIntervals(t *testing.T) {
	for _, interval := range []int64{0, -10, 1, 3600_000, 9223372036855} {
		t.Run(fmt.Sprint(interval), func(t *testing.T) {
			var gotIdentify atomic.Bool
			var attempts atomic.Int32
			var srvURL string
			srv := newLocalServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/gateway/bot" {
					_ = json.NewEncoder(w).Encode(map[string]any{"url": "ws" + strings.TrimPrefix(srvURL, "http") + "/gateway-ws"})
					return
				}
				ws, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer ws.CloseNow()
				attempts.Add(1)
				_ = wsjson.Write(context.Background(), ws, map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": interval}})
				var in frame
				if wsjson.Read(context.Background(), ws, &in) == nil {
					gotIdentify.Store(true)
				}
			}))
			srvURL = srv.URL

			f := newFake(t)
			b, _ := testBot(t, f, newPanel(), NewLinks(memSettings{}))
			b.api = srv.URL
			b.gatewayAllowed = func(u string) bool { return strings.HasPrefix(u, "ws"+strings.TrimPrefix(srv.URL, "http")+"/") }
			run(t, b)
			waitFor(t, func() bool { return attempts.Load() >= 2 })
			if gotIdentify.Load() {
				t.Fatalf("mandó IDENTIFY tras heartbeat_interval=%d", interval)
			}
		})
	}
}

func TestRetryAfterHandlesMalformedHeaders(t *testing.T) {
	for header, want := range map[string]time.Duration{
		"NaN":  time.Second,
		"-5":   time.Second,
		"-Inf": time.Second,
		"Inf":  24 * time.Hour,
		"+Inf": 24 * time.Hour,
		"":     time.Second,
	} {
		h := http.Header{"Retry-After": {header}}
		if got := retryAfter(h, nil); got != want {
			t.Errorf("Retry-After=%q: got %v, want %v", header, got, want)
		}
	}
}

func TestFlappingReadyStillBacksOff(t *testing.T) {
	f := newFake(t)
	b, _ := testBot(t, f, newPanel(), NewLinks(memSettings{}))
	b.minBackoff = 20 * time.Millisecond
	b.maxBackoff = 200 * time.Millisecond
	b.healthyAfter = time.Second
	run(t, b)

	start := time.Now()
	for i := range 4 {
		c := take(t, f.conns, "la conexión")
		f.ready(c, i+1)
		_ = c.ws.CloseNow()
	}
	// Sin reiniciar backoff tras cortes inmediatos: 20ms + 40ms + 80ms = >= 140ms (más jitter).
	if elapsed := time.Since(start); elapsed < 120*time.Millisecond {
		t.Fatalf("reconectó demasiado rápido (%v): el backoff se reinició al recibir READY", elapsed)
	}
}

func TestSessionStartLimitExhaustedDoesNotTightLoop(t *testing.T) {
	f := newFake(t)
	var hits atomic.Int32
	f.reply = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/gateway/bot" {
			return false
		}
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"url": f.wsURL("/gateway-ws"),
			"session_start_limit": map[string]any{
				"total": 1000, "remaining": 0, "reset_after": 0,
			},
		})
		return true
	}
	b, _ := testBot(t, f, newPanel(), NewLinks(memSettings{}))
	b.maxBackoff = 60 * time.Millisecond
	run(t, b)
	first := time.Now()
	f.nextCall("/gateway/bot")
	f.nextCall("/gateway/bot")
	if elapsed := time.Since(first); elapsed < 50*time.Millisecond {
		t.Fatalf("entró en bucle cerrado con remaining=0 (%v)", elapsed)
	}
	if len(f.conns) != 0 {
		t.Fatal("abrió conexión WebSocket con cupo agotado")
	}
}

func TestRegisterDoesNotDuplicateWhileInFlight(t *testing.T) {
	f := newFake(t)
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	var regCalls atomic.Int32
	f.reply = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/commands") {
			return false
		}
		regCalls.Add(1)
		started <- struct{}{}
		<-release
		_, _ = w.Write([]byte("[]"))
		return true
	}
	b, _ := testBot(t, f, newPanel(), NewLinks(memSettings{}))
	run(t, b)

	c1 := take(t, f.conns, "primera conexión")
	f.ready(c1, 1)
	take(t, started, "inicio del registro")
	// Forzar segunda sesión nueva (otro READY) mientras el primer register sigue bloqueado.
	c1.send(t, map[string]any{"op": 9, "d": false})
	c2 := take(t, f.conns, "segunda conexión")
	f.ready(c2, 1)
	time.Sleep(30 * time.Millisecond)
	close(release)
	if n := regCalls.Load(); n != 1 {
		t.Fatalf("se registraron las órdenes %d veces en paralelo", n)
	}
}
