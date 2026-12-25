package playit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/isolate"
)

type memory struct {
	mu sync.Mutex
	v  map[string]string
}

func (s *memory) Setting(_ context.Context, k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.v[k], nil
}

func (s *memory) SetSetting(_ context.Context, k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.v[k] = v
	return nil
}

type reverse struct{}

func (reverse) SealSecret(_, secret string) string     { return "sellado:" + secret }
func (reverse) OpenSecret(_, s string) (string, error) { return strings.TrimPrefix(s, "sellado:"), nil }

// sinDescarga hace fallar el arranque del agente: las pruebas no bajan ni ejecutan nada.
type sinDescarga struct{}

func (sinDescarga) Fetch(context.Context, *os.Root, install.File) error { return os.ErrNotExist }

const key = "0123456789abcdef0123456789abcdef"

func TestClaimSealsTheKeyAndDisconnectForgetsIt(t *testing.T) {
	if !Supported() {
		t.Skip("sin agente para este sistema")
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/claim/setup" {
			_, _ = w.Write([]byte(`{"status":"success","data":"UserAccepted"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"secret_key":"` + key + `"}}`))
	}))
	defer api.Close()
	db := &memory{v: map[string]string{}}
	var iso isolate.Isolator
	m := New(Options{Store: db, Sealer: reverse{}, Fetcher: sinDescarga{}, Isolator: iso, Dir: t.TempDir(), API: api.URL, ClaimPoll: time.Millisecond})
	defer m.Shutdown()
	if err := m.Connect(t.Context(), "abc123"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for m.State("abc123").Error != ErrorDownload {
		if time.Now().After(deadline) {
			t.Fatalf("estado: %+v", m.State("abc123"))
		}
		time.Sleep(time.Millisecond)
	}
	if got, _ := db.Setting(t.Context(), secretSetting+"abc123"); got != "sellado:"+key {
		t.Fatalf("la clave no se guardó sellada: %q", got)
	}
	if err := m.Disconnect(t.Context(), "abc123"); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.Setting(t.Context(), secretSetting+"abc123"); got != "" || m.State("abc123").Status != StatusOff {
		t.Fatalf("quedó algo: %q %+v", got, m.State("abc123"))
	}
}

func TestPickPrefersMinecraft(t *testing.T) {
	got, ok := pick([]tunnel{
		{DisplayAddress: "apagado:1", TunnelType: "minecraft-java", DisabledReason: "x"},
		{DisplayAddress: "otro:2"},
		{DisplayAddress: "mc.joinmc.link", TunnelType: "minecraft-java"},
	})
	if !ok || got.DisplayAddress != "mc.joinmc.link" {
		t.Fatalf("%v %+v", ok, got)
	}
}
