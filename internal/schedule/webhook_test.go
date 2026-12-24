package schedule

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/netguard"
)

func TestWebhookNeverShowsItsURL(t *testing.T) {
	f := setup(t)
	w, err := f.CreateWebhook(ctx, WebhookInput{Name: " Discord ", URL: "https://discord.example/api/webhooks/1/clavesecreta"})
	must(t, err)
	list, err := f.Webhooks(ctx)
	must(t, err)
	data, _ := json.Marshal([]any{w, list})
	if strings.Contains(string(data), "clavesecreta") || len(list) != 1 || w.Host != "discord.example" || w.Name != "Discord" {
		t.Errorf("%s", data)
	}
	for _, in := range []WebhookInput{
		{Name: "", URL: "https://a.example"}, {Name: "x", URL: "http://a.example"}, {Name: "x", URL: "https://127.0.0.1/x"}, {Name: "x", URL: "https://192.168.1.1/x"},
		{Name: "x", URL: "https://169.254.169.254", AllowPrivate: true}, {Name: "x", URL: "file:///x"}, {Name: "x", URL: "https://a.example/" + strings.Repeat("a", maxURL)},
	} {
		if _, err := f.CreateWebhook(ctx, in); !fault.Is(err, fault.KindInvalid) {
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
	private, err := f.CreateWebhook(ctx, WebhookInput{Name: "Local", URL: srv.URL + "/clavesecreta", AllowPrivate: true})
	must(t, err)
	// «localhost» pasa la revisión al crearlo; lo que lo para es la IP al conectar.
	public, err := f.CreateWebhook(ctx, WebhookInput{Name: "Trampa", URL: strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/clavesecreta"})
	must(t, err)
	n := Notifier{Store: f.db}
	if err := n.Send(ctx, public.ID, Notice{}); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "no está permitida") || got != nil {
		t.Errorf("%v", err)
	}
	trusting := Notifier{Store: f.db, client: func(p netguard.Policy) *http.Client {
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
