package hub

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/discord/hublink"
)

const (
	botToken = "MTIz.token-secreto-del-bot.abc"
	// interactionSecret está en el token de todas las interacciones.
	interactionSecret = "secreto-de-interaccion"
)

type buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// call es lo que la central mandó a Discord.
type call struct{ path, body string }

// fakeDiscord hace de API y de Gateway en 127.0.0.1.
type fakeDiscord struct {
	t   *testing.T
	url string

	mu    sync.Mutex
	gw    *websocket.Conn
	calls []call
	last  int
}

func newDiscord(t *testing.T) *fakeDiscord {
	t.Helper()
	d := &fakeDiscord{t: t}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &httptest.Server{Listener: ln, Config: &http.Server{Handler: http.HandlerFunc(d.serve), ReadHeaderTimeout: time.Second}}
	srv.Start()
	t.Cleanup(srv.Close)
	d.url = srv.URL
	return d
}

func (d *fakeDiscord) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/ws":
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		ctx := context.Background()
		var in map[string]any
		if wsjson.Write(ctx, ws, map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 60000}}) != nil || wsjson.Read(ctx, ws, &in) != nil {
			return
		}
		if wsjson.Write(ctx, ws, map[string]any{"op": 0, "s": 1, "t": "READY", "d": map[string]any{"application": map[string]any{"id": "app1"}}}) != nil {
			return
		}
		d.mu.Lock()
		d.gw = ws
		d.mu.Unlock()
		for wsjson.Read(ctx, ws, &in) == nil {
		}
		return
	case r.URL.Path == "/gateway/bot":
		_ = json.NewEncoder(w).Encode(map[string]any{"url": "ws" + strings.TrimPrefix(d.url, "http") + "/ws"})
		return
	}
	body, _ := io.ReadAll(r.Body)
	d.mu.Lock()
	d.calls = append(d.calls, call{r.URL.Path, string(body)})
	d.mu.Unlock()
	switch {
	case r.URL.Path == "/users/@me/channels":
		var in struct {
			To string `json:"recipient_id"`
		}
		_ = json.Unmarshal(body, &in)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "dm" + in.To})
	default:
		_, _ = w.Write([]byte(`{"id":"1"}`))
	}
}

// send hace llegar una interacción de person y devuelve el trozo de ruta con el que se reconoce su respuesta.
func (d *fakeDiscord) send(person string, kind int, extra map[string]any) string {
	d.t.Helper()
	d.mu.Lock()
	d.last++
	id := fmt.Sprint(1000 + d.last)
	gw := d.gw
	d.mu.Unlock()
	in := map[string]any{"id": id, "application_id": "app1", "type": kind, "token": interactionSecret + "-" + id, "locale": "es-ES",
		"member": map[string]any{"user": map[string]any{"id": person, "username": "nombre-" + person}}}
	for k, v := range extra {
		in[k] = v
	}
	if err := wsjson.Write(context.Background(), gw, map[string]any{"op": 0, "s": 2, "t": "INTERACTION_CREATE", "d": in}); err != nil {
		d.t.Fatal(err)
	}
	return interactionSecret + "-" + id
}

func (d *fakeDiscord) command(person, name string, options ...string) string {
	list := []any{}
	for i := 0; i < len(options); i += 2 {
		list = append(list, map[string]any{"name": options[i], "value": options[i+1]})
	}
	return d.send(person, 2, map[string]any{"data": map[string]any{"name": name, "options": list}})
}

func (d *fakeDiscord) press(person, customID string) string {
	return d.send(person, 3, map[string]any{"data": map[string]any{"custom_id": customID}, "message": map[string]any{"id": "77", "flags": 64}})
}

// sent son las peticiones a Discord cuya ruta contiene part, sin contar las admisiones si no se piden.
func (d *fakeDiscord) sent(part string) []call {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []call
	for _, c := range d.calls {
		if strings.Contains(c.path, part) && (part == "/callback" || !strings.HasSuffix(c.path, "/callback")) {
			out = append(out, c)
		}
	}
	return out
}

// answer espera la primera respuesta a una interacción.
func (d *fakeDiscord) answer(token string) call {
	d.t.Helper()
	var got []call
	eventually(d.t, "la respuesta a "+token, func() bool { got = d.sent(token); return len(got) > 0 })
	return got[0]
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("no llegó %s", what)
}

// world es una central en marcha con su Discord falso.
type world struct {
	t       *testing.T
	hub     *Hub
	discord *fakeDiscord
	logs    *buffer
	stop    func()
	server  atomic.Pointer[server]

	mu   sync.Mutex
	seen []string // todo lo que recibió alguna Colmena
}

func quick() limits {
	l := defaultLimits()
	l.suggest, l.answer, l.housekeeping = 300*time.Millisecond, 700*time.Millisecond, 50*time.Millisecond
	l.ipBurst, l.perIP = 200, 100
	return l
}

func newWorld(t *testing.T, l limits) *world {
	t.Helper()
	dir := t.TempDir() + "/central"
	// La dirección se firma, así que hay que saber el puerto antes de crear la central.
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listen := free.Addr().String()
	_ = free.Close()
	if err := Init(dir, Config{Address: "ws://" + listen + hublink.Path, Listen: listen}); err != nil {
		t.Fatal(err)
	}
	h, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, hub: h, discord: newDiscord(t), logs: &buffer{}}
	ctx, cancel := context.WithCancel(context.Background())
	at, done := make(chan net.Addr, 1), make(chan error, 1)
	go func() {
		done <- h.Serve(ctx, Options{Token: discord.NewToken(botToken), Version: "1", simulate: w.discord.url, limits: l, started: &w.server,
			Log: slog.New(slog.NewTextHandler(w.logs, &slog.HandlerOptions{Level: slog.LevelDebug})), Ready: func(a net.Addr) { at <- a }})
	}()
	select {
	case <-at:
	case err := <-done:
		t.Fatal(err)
	}
	w.stop = sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(15 * time.Second):
			t.Error("la central no se detuvo")
		}
		_ = h.Close()
		w.noSecrets()
	})
	t.Cleanup(w.stop)
	eventually(t, "la conexión con Discord", func() bool {
		w.discord.mu.Lock()
		defer w.discord.mu.Unlock()
		return w.discord.gw != nil
	})
	return w
}

// noSecrets comprueba, al final de cada prueba, que ningún token salió de donde debe.
func (w *world) noSecrets() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for where, text := range map[string]string{"el registro": w.logs.String(), "lo que reciben las Colmena": strings.Join(w.seen, "\n")} {
		for _, secret := range []string{"token-secreto", interactionSecret} {
			if strings.Contains(text, secret) {
				w.t.Errorf("hay un token en %s", where)
			}
		}
	}
	if strings.Contains(w.logs.String(), "nombre-") || strings.Contains(w.logs.String(), "203.0.113.") {
		w.t.Error("el registro tiene nombres o direcciones")
	}
}

// colmena es una Colmena falsa: apunta lo que recibe y contesta solo lo que le diga la prueba.
type colmena struct {
	*hublink.Client
	w        *world
	key      ed25519.PrivateKey
	got      chan hublink.Interaction
	unlinked chan string
	ended    chan error
	cut      context.CancelFunc
}

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func (w *world) dial(key ed25519.PrivateKey) (*colmena, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	client, err := hublink.Dial(ctx, w.hub.Address, w.hub.key.Public().(ed25519.PublicKey), key)
	if err != nil {
		return nil, err
	}
	run, cut := context.WithCancel(context.Background())
	c := &colmena{Client: client, w: w, key: key, got: make(chan hublink.Interaction, 50), unlinked: make(chan string, 50), ended: make(chan error, 1), cut: cut}
	go func() {
		c.ended <- client.Run(run, hublink.Handler{
			Interaction: func(_ context.Context, i hublink.Interaction) {
				data, _ := json.Marshal(i)
				w.mu.Lock()
				w.seen = append(w.seen, string(data))
				w.mu.Unlock()
				c.got <- i
			},
			Unlinked: func(_ context.Context, person string) { c.unlinked <- person },
		})
	}()
	w.t.Cleanup(cut)
	return c, nil
}

func (w *world) connect(key ed25519.PrivateKey) *colmena {
	w.t.Helper()
	c, err := w.dial(key)
	if err != nil {
		w.t.Fatal(err)
	}
	return c
}

func (c *colmena) do(kind string, data any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return c.Do(ctx, kind, data)
}

func (c *colmena) must(kind string, data any) {
	c.w.t.Helper()
	if err := c.do(kind, data); err != nil {
		c.w.t.Fatalf("%s: %v", kind, err)
	}
}

func (c *colmena) next() hublink.Interaction {
	c.w.t.Helper()
	select {
	case i := <-c.got:
		return i
	case <-time.After(8 * time.Second):
		c.w.t.Fatal("la Colmena no recibió nada")
		return hublink.Interaction{}
	}
}

func (c *colmena) nothing() {
	c.w.t.Helper()
	select {
	case i := <-c.got:
		c.w.t.Errorf("recibió %+v", i)
	case <-time.After(150 * time.Millisecond):
	}
}

// link une a una persona de Discord con esta Colmena de principio a fin.
func (c *colmena) link(person string) {
	c.w.t.Helper()
	code := "ABCDE-" + person
	c.must(hublink.TypeCode, hublink.Code{Hash: hublink.CodeHash(code), Seconds: 600})
	token := c.w.discord.command(person, "vincular", "codigo", code)
	i := c.next()
	if i.Name != "vincular" || i.Person != person || i.Options["codigo"] != code || i.Username != "nombre-"+person {
		c.w.t.Fatalf("%+v", i)
	}
	c.must(hublink.TypeLinked, hublink.Ref{Ref: i.Ref})
	c.must(hublink.TypeEdit, text(i.Ref, "Listo"))
	if got := c.w.discord.answer(token); !strings.Contains(got.body, "Listo") {
		c.w.t.Fatal(got)
	}
}

func text(ref, s string) hublink.Answer {
	return hublink.Answer{Ref: ref, Message: hublink.Message{Content: s}}
}

func buttons(ids ...string) hublink.Message {
	row := hublink.Component{Type: 1}
	for _, id := range ids {
		row.Components = append(row.Components, hublink.Component{Type: 2, Style: 2, Label: "Pulsa", CustomID: id})
	}
	return hublink.Message{Content: "panel", Components: []hublink.Component{row}}
}

// buttonID es el identificador que Discord recibió para el primer botón.
func buttonID(t *testing.T, body string) string {
	t.Helper()
	var m hublink.Message
	if err := json.Unmarshal([]byte(body), &m); err != nil || len(m.Components) == 0 {
		t.Fatalf("no hay botones en %s", body)
	}
	return m.Components[0].Components[0].CustomID
}

func (w *world) tag(person string) string {
	w.t.Helper()
	to, err := w.hub.db.routeOf(context.Background(), person)
	if err != nil {
		w.t.Fatal(err)
	}
	return to.tag
}
