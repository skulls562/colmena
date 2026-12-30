package schedule

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/netguard"
	"github.com/skulls562/colmena/internal/store"
)

// fakeSealer cifra de mentira: lo cifrado no contiene el secreto y solo se abre con la misma clave.
type fakeSealer string

func (k fakeSealer) SealSecret(name, secret string) string {
	return base64.StdEncoding.EncodeToString([]byte(string(k) + "|" + name + "|" + secret))
}

func (k fakeSealer) OpenSecret(name, sealed string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(sealed)
	secret, ok := strings.CutPrefix(string(raw), string(k)+"|"+name+"|")
	if err != nil || !ok {
		return "", errors.New("no se puede abrir")
	}
	return secret, nil
}

// onDisk es lo que leería quien se lleve los archivos de la base de datos.
func onDisk(t *testing.T, path string) string {
	t.Helper()
	files, err := filepath.Glob(path + "*")
	must(t, err)
	var all []byte
	for _, name := range files {
		data, err := os.ReadFile(name)
		must(t, err)
		all = append(all, data...)
	}
	return string(all)
}

// TestOldWebhooksAreSealed: lo que una versión anterior guardó en claro se cifra al arrancar, sigue
// funcionando y no queda en ningún hueco del archivo, tampoco lo que ya se había borrado.
func TestOldWebhooksAreSealed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "colmena.db")
	db, err := store.Open(path)
	must(t, err)
	defer db.Close()
	var hits []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { hits = append(hits, r.URL.Path) }))
	defer srv.Close()
	old := func(id string) {
		must(t, db.PutDoc(ctx, store.Webhooks, store.Doc{ID: id, CreatedAt: time.Now(),
			Data: []byte(`{"id":"` + id + `","name":"Discord","host":"x","allow_private":true,"created_at":"2026-12-01T00:00:00Z","url":"` + srv.URL + `/clavesecreta-` + id + `"}`)}))
	}
	old("uno")
	old("dos")
	old("borrado")
	must(t, db.DeleteDoc(ctx, store.Webhooks, "borrado"))
	if !strings.Contains(onDisk(t, path), "clavesecreta") {
		t.Fatal("la prueba no prueba nada")
	}

	load := func(s Sealer) {
		t.Helper()
		e := New(Options{Store: db, Sealer: s, Log: slog.New(slog.DiscardHandler)})
		must(t, e.Load(ctx))
		e.Shutdown()
	}
	load(fakeSealer("k"))
	if strings.Contains(onDisk(t, path), "clavesecreta") {
		t.Error("queda la dirección en claro en el archivo")
	}
	client := func(p netguard.Policy) *http.Client {
		c := p.Client(5 * time.Second)
		c.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
		return c
	}
	send := func(s Sealer, id string) error {
		return Notifier{Store: db, Sealer: s, client: client}.Send(ctx, id, Notice{})
	}
	must(t, send(fakeSealer("k"), "uno"))
	must(t, send(fakeSealer("k"), "dos"))
	if want := []string{"/clavesecreta-uno", "/clavesecreta-dos"}; !slices.Equal(hits, want) {
		t.Errorf("%q", hits)
	}
	if err := send(fakeSealer("otra"), "uno"); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "session.key") {
		t.Errorf("con otra clave: %v", err)
	}

	// Quien vuelva a una versión anterior y cree otro lo tendrá en claro hasta que actualice.
	old("tres")
	load(fakeSealer("k"))
	if strings.Contains(onDisk(t, path), "clavesecreta") {
		t.Error("el segundo arranque no lo cifró")
	}
	must(t, send(fakeSealer("k"), "tres"))
	must(t, send(fakeSealer("k"), "uno"))
}

// badSealer no sabe abrir lo que cierra.
type badSealer struct{ fakeSealer }

func (badSealer) OpenSecret(string, string) (string, error) { return "", errors.New("rota") }

func TestFailedSealingKeepsTheWebhook(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "colmena.db"))
	must(t, err)
	defer db.Close()
	const doc = `{"id":"uno","name":"Discord","host":"x","url":"https://a.example/clave"}`
	must(t, db.PutDoc(ctx, store.Webhooks, store.Doc{ID: "uno", CreatedAt: time.Now(), Data: []byte(doc)}))
	var logs strings.Builder
	e := New(Options{Store: db, Sealer: badSealer{}, Log: slog.New(slog.NewTextHandler(&logs, nil))})
	must(t, e.Load(ctx)) // Colmena arranca igual
	defer e.Shutdown()
	if d, err := db.Doc(ctx, store.Webhooks, "uno"); err != nil || string(d.Data) != doc {
		t.Errorf("se perdió la dirección: %s %v", d.Data, err)
	}
	if !strings.Contains(logs.String(), "sin cifrar") || strings.Contains(logs.String(), "a.example") {
		t.Errorf("registro: %s", logs.String())
	}
}

func TestWebhookNeverShowsItsURL(t *testing.T) {
	f := setup(t)
	w, err := f.CreateWebhook(ctx, "ana", WebhookInput{Name: " Discord ", URL: "https://discord.example/api/webhooks/1/clavesecreta"})
	must(t, err)
	list, err := f.Webhooks(ctx, "ana")
	must(t, err)
	d, err := f.db.Doc(ctx, store.Webhooks, w.ID)
	must(t, err)
	if strings.Contains(string(d.Data), "clavesecreta") {
		t.Errorf("se guardó en claro: %s", d.Data)
	}
	data, _ := json.Marshal([]any{w, list})
	if strings.Contains(string(data), "clavesecreta") || len(list) != 1 || w.Host != "discord.example" || w.Name != "Discord" {
		t.Errorf("%s", data)
	}
	for _, in := range []WebhookInput{
		{Name: "", URL: "https://a.example"}, {Name: "x", URL: "http://a.example"}, {Name: "x", URL: "https://127.0.0.1/x"}, {Name: "x", URL: "https://192.168.1.1/x"},
		{Name: "x", URL: "https://169.254.169.254", AllowPrivate: true}, {Name: "x", URL: "file:///x"}, {Name: "x", URL: "https://a.example/" + strings.Repeat("a", maxURL)},
	} {
		if _, err := f.CreateWebhook(ctx, "ana", in); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

func TestNotifier(t *testing.T) {
	f := setup(t)
	status := http.StatusNoContent
	var got map[string]any
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
	}))
	defer srv.Close()
	private, err := f.CreateWebhook(ctx, "ana", WebhookInput{Name: "Local", URL: srv.URL + "/clavesecreta", AllowPrivate: true})
	must(t, err)
	// «localhost» pasa la revisión al crearlo; lo que lo para es la IP al conectar.
	public, err := f.CreateWebhook(ctx, "ana", WebhookInput{Name: "Trampa", URL: strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/clavesecreta"})
	must(t, err)
	n := Notifier{Store: f.db, Sealer: fakeSealer("k")}
	if err := n.Send(ctx, public.ID, Notice{}); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "no está permitida") || got != nil {
		t.Errorf("%v", err)
	}
	trusting := Notifier{Store: f.db, Sealer: fakeSealer("k"), client: func(p netguard.Policy) *http.Client {
		c := p.Client(5 * time.Second)
		c.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
		return c
	}}
	must(t, trusting.Send(ctx, private.ID, Notice{"i", "Mundo", "Tarea", "ready", "hola @everyone"}))
	if got["content"] != "hola @everyone" || got["event"] != "ready" || len(got["allowed_mentions"].(map[string]any)["parse"].([]any)) != 0 {
		t.Errorf("%v", got)
	}
	status = http.StatusTooManyRequests
	if err := trusting.Send(ctx, private.ID, Notice{}); err == nil || !strings.Contains(err.Error(), "429") {
		t.Errorf("%v", err)
	}
	if got := withoutURL(&url.Error{URL: "https://x/clavesecreta", Err: context.DeadlineExceeded}); got != "el servidor tardó demasiado" {
		t.Error(got)
	}
	for _, err := range []error{n.Send(ctx, private.ID, Notice{}), n.Send(ctx, "nada", Notice{})} {
		if !fault.Is(err, fault.KindConflict) || strings.Contains(err.Error(), "clavesecreta") {
			t.Errorf("el error enseña la dirección: %v", err)
		}
	}
}
