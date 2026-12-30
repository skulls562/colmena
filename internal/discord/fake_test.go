package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/skulls562/colmena/internal/listen"
	"github.com/skulls562/colmena/internal/throttle"
)

const testToken = "MTIz.token-secreto-de-prueba.abc"

type call struct {
	Method, Path, Auth, Agent string
	Body                      map[string]any
	Raw                       string
}

type frame struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d,omitempty"`
	S  *int64          `json:"s,omitempty"`
	T  string          `json:"t,omitempty"`
}

// fakeDiscord hace de API y de Gateway en 127.0.0.1.
type fakeDiscord struct {
	t     *testing.T
	srv   *httptest.Server
	calls chan call
	// conns entrega cada conexión del Gateway, ya saludada, con lo primero que mandó el bot.
	conns chan *fakeConn

	mu sync.Mutex
	// reply decide la respuesta a una petición REST; nil deja la normal.
	reply  func(w http.ResponseWriter, r *http.Request) bool
	beat   time.Duration
	noAck  bool
	last   []byte
	closed bool
}

type fakeConn struct {
	ws    *websocket.Conn
	path  string
	first frame
	beats chan struct{}
	done  chan struct{}
}

func newFake(t *testing.T) *fakeDiscord {
	t.Helper()
	f := &fakeDiscord{t: t, calls: make(chan call, 100), conns: make(chan *fakeConn, 20), beat: time.Minute}
	ln, err := net.Listen("tcp", listen.Addr("127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	f.srv = &httptest.Server{Listener: ln, Config: &http.Server{Handler: http.HandlerFunc(f.serve), ReadHeaderTimeout: time.Second}}
	f.srv.Start()
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeDiscord) wsURL(path string) string {
	return "ws" + strings.TrimPrefix(f.srv.URL, "http") + path
}

func (f *fakeDiscord) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/gateway-ws") || strings.HasPrefix(r.URL.Path, "/resume-ws") {
		f.gateway(w, r)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	c := call{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Agent: r.Header.Get("User-Agent"), Raw: string(raw)}
	_ = json.Unmarshal(raw, &c.Body)
	f.calls <- c
	f.mu.Lock()
	f.last = raw
	reply := f.reply
	f.mu.Unlock()
	if reply != nil && reply(w, r) {
		return
	}
	switch {
	case r.URL.Path == "/gateway/bot":
		_ = json.NewEncoder(w).Encode(map[string]any{"url": f.wsURL("/gateway-ws"), "shards": 1,
			"session_start_limit": map[string]any{"total": 1000, "remaining": 999, "reset_after": 0, "max_concurrency": 1}})
	case strings.HasSuffix(r.URL.Path, "/callback"):
		w.WriteHeader(http.StatusNoContent)
	default:
		_, _ = w.Write([]byte("{}"))
	}
}

// lastBody es el cuerpo de la petición que se está contestando.
func (f *fakeDiscord) lastBody() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

func (f *fakeDiscord) gateway(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx := context.Background()
	f.mu.Lock()
	beat := f.beat
	f.mu.Unlock()
	if wsjson.Write(ctx, ws, map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": beat.Milliseconds()}}) != nil {
		return
	}
	c := &fakeConn{ws: ws, path: r.URL.Path, beats: make(chan struct{}, 100), done: make(chan struct{})}
	defer close(c.done)
	announced := false
	for {
		var in frame
		if wsjson.Read(ctx, ws, &in) != nil {
			return
		}
		if in.Op == 1 {
			select {
			case c.beats <- struct{}{}:
			default:
			}
			f.mu.Lock()
			noAck := f.noAck
			f.mu.Unlock()
			if !noAck {
				_ = wsjson.Write(ctx, ws, map[string]any{"op": 11})
			}
			continue
		}
		if !announced {
			announced, c.first = true, in
			f.conns <- c
		}
	}
}

func (c *fakeConn) send(t *testing.T, v any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, c.ws, v); err != nil {
		t.Fatal(err)
	}
}

func (f *fakeDiscord) ready(c *fakeConn, seq int) {
	c.send(f.t, map[string]any{"op": 0, "s": seq, "t": "READY", "d": map[string]any{
		"session_id": "sesion-1", "resume_gateway_url": f.wsURL("/resume-ws"),
		"application": map[string]any{"id": "app1"}, "user": map[string]any{"id": "bot1", "username": "ColmenaBot"},
	}})
}

func take[T any](t *testing.T, ch chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("no llegó %s", what)
		var zero T
		return zero
	}
}

// nextCall salta las peticiones de arranque hasta la que acabe en suffix.
func (f *fakeDiscord) nextCall(suffix string) call {
	f.t.Helper()
	for {
		if c := take(f.t, f.calls, "la petición "+suffix); strings.HasSuffix(c.Path, suffix) {
			return c
		}
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// testBot apunta un bot al Discord simulado, con esperas cortas.
func testBot(t *testing.T, f *fakeDiscord, panel Panel, links *Links) (*Bot, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	b, err := New(Config{Token: NewToken(testToken), Panel: panel, Links: links, Version: "1.1.0",
		Log: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	if err != nil {
		t.Fatal(err)
	}
	b.api = f.srv.URL
	b.gatewayAllowed = func(u string) bool { return strings.HasPrefix(u, f.wsURL("/")) }
	b.minBackoff, b.maxBackoff, b.identifyGap = 5*time.Millisecond, 20*time.Millisecond, 0
	b.minHeartbeat = 10 * time.Millisecond
	b.alerts = throttle.New(200*time.Millisecond, time.Second)
	return b, logs
}

// run arranca el bot y devuelve cómo acaba.
func run(t *testing.T, b *Bot) (stop func(), result chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	result = make(chan error, 1)
	done := make(chan struct{})
	go func() {
		result <- b.Run(ctx)
		close(done)
	}()
	stop = func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("el bot no se detuvo")
		}
	}
	t.Cleanup(stop)
	return stop, result
}
