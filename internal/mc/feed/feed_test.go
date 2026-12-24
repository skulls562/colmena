package feed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/mctest"
)

const (
	address = "https://fuente.example/a"
	ttl     = time.Hour
)

var ctx = context.Background()

type fixture struct {
	*Client
	fake  *mctest.Fake
	dir   string
	clock time.Time
	slept []time.Duration
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{fake: mctest.New(t), dir: t.TempDir(), clock: time.Now()}
	f.fake.Set(address, []byte(`{"n":1}`))
	f.Client = New(Options{
		CacheDir: f.dir, HTTP: f.fake.Client(), Now: func() time.Time { return f.clock },
		Sleep: func(_ context.Context, d time.Duration) error { f.slept = append(f.slept, d); return nil },
	})
	return f
}

type reply struct {
	N int `json:"n"`
}

func (f *fixture) ask() (int, Origin, error) {
	r, o, err := JSON[reply](ctx, f.Client, Request{URL: address, TTL: ttl})
	if err == nil && r.N == 0 {
		err = errors.New("vacía")
	}
	return r.N, o, err
}

func TestCacheAndOffline(t *testing.T) {
	f := setup(t)
	if n, o, err := f.ask(); n != 1 || o.Offline || err != nil {
		t.Fatalf("%d %+v %v", n, o, err)
	}
	f.fake.Set(address, []byte(`{"n":2}`))
	if n, _, err := f.ask(); n != 1 || err != nil || len(f.fake.Hits()) != 1 {
		t.Errorf("lo reciente no se vuelve a pedir: %d, %v", n, err)
	}
	f.clock = f.clock.Add(2 * ttl)
	f.fake.Cut(true)
	if n, o, err := f.ask(); n != 1 || !o.Offline || f.clock.Sub(o.At) < ttl || err != nil {
		t.Errorf("sin red vale lo guardado: %d %+v %v", n, o, err)
	}
	hits := len(f.fake.Hits())
	if _, o, err := f.ask(); err != nil || !o.Offline || len(f.fake.Hits()) != hits {
		t.Error("tras un fallo no se insiste enseguida si hay copia")
	}
	f.fake.Cut(false)
	f.clock = f.clock.Add(2 * downFor)
	if n, o, err := f.ask(); n != 2 || o.Offline || err != nil {
		t.Errorf("al volver la red: %d %+v %v", n, o, err)
	}
	// Que algo ya no exista es una respuesta, no un corte.
	f.clock = f.clock.Add(2 * ttl)
	f.fake.Set(address, nil)
	if _, _, err := f.ask(); !errors.Is(err, ErrMissing) {
		t.Errorf("404: %v", err)
	}
}

func TestRetries(t *testing.T) {
	f := setup(t)
	f.fake.Fail(http.StatusServiceUnavailable)
	if _, _, err := f.ask(); !fault.Is(err, fault.KindUnavailable) || !strings.Contains(err.Error(), "fuente.example") {
		t.Errorf("%v", err)
	}
	if len(f.fake.Hits()) != maxAttempts || len(f.slept) != maxAttempts-1 || f.slept[1] <= f.slept[0] {
		t.Errorf("%d intentos, esperas %v", len(f.fake.Hits()), f.slept)
	}
	// Un rechazo no se arregla insistiendo.
	f = setup(t)
	f.fake.Fail(http.StatusForbidden)
	if _, _, err := f.ask(); err == nil || len(f.fake.Hits()) != 1 {
		t.Errorf("%v, %d intentos", err, len(f.fake.Hits()))
	}
}

func TestCancel(t *testing.T) {
	f := setup(t)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := JSON[reply](canceled, f.Client, Request{URL: address}); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	late, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	if _, _, err := JSON[reply](late, f.Client, Request{URL: address}); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("sin tiempo ni copia: %v", err)
	}
	if _, _, err := f.ask(); err != nil {
		f.clock = f.clock.Add(2 * downFor)
		if _, _, err = f.ask(); err != nil {
			t.Fatal(err)
		}
	}
	if r, o, err := JSON[reply](late, f.Client, Request{URL: address}); r.N != 1 || !o.Offline || err != nil {
		t.Errorf("sin tiempo vale lo guardado: %+v %+v %v", r, o, err)
	}
	if err := pause(canceled, time.Hour); err == nil {
		t.Error("la espera debe cortarse")
	}
	if err := pause(ctx, time.Nanosecond); err != nil {
		t.Error(err)
	}
}

// Una respuesta rota ni se guarda ni tapa la copia buena.
func TestBadRepliesAreNotCached(t *testing.T) {
	f := setup(t)
	if _, _, err := f.ask(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`<html>`, "", strings.Repeat(" ", maxBody+1)} {
		f.clock = f.clock.Add(2 * ttl)
		f.fake.Set(address, []byte(bad))
		if n, o, err := f.ask(); n != 1 || !o.Offline || err != nil {
			t.Errorf("%.10q: %d %+v %v", bad, n, o, err)
		}
	}
	// Una copia dañada en el disco se ignora.
	files, _ := filepath.Glob(filepath.Join(f.dir, "*"))
	if len(files) != 1 {
		t.Errorf("sobran archivos: %v", files)
	}
	for _, name := range files {
		if err := os.WriteFile(name, []byte("roto"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.clock = time.Now()
	if _, _, err := f.ask(); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("%v", err)
	}
}

func TestSHA1(t *testing.T) {
	f := setup(t)
	_, _, bad := JSON[reply](ctx, f.Client, Request{URL: address, SHA1: strings.Repeat("0", 40)})
	if !fault.Is(bad, fault.KindUnavailable) || !strings.Contains(bad.Error(), "huella") {
		t.Errorf("%v", bad)
	}
	good := Request{URL: address, SHA1: "b815378c8f0d4d345199c2ee5a18f93c9366b718"}
	if _, _, err := JSON[reply](ctx, f.Client, good); err != nil {
		t.Error(err)
	}
}

func TestOrigin(t *testing.T) {
	old, recent := time.Unix(1, 0), time.Unix(2, 0)
	if o := (Origin{At: recent}).And(Origin{At: old, Offline: true}); !o.At.Equal(old) || !o.Offline {
		t.Errorf("%+v", o)
	}
	if o := (Origin{At: old}).And(Origin{}); !o.At.Equal(old) || o.Offline {
		t.Errorf("%+v", o)
	}
	if New(Options{}).client == nil {
		t.Error("falta el cliente por defecto")
	}
}

func TestOldAnswersArePruned(t *testing.T) {
	f := setup(t)
	f.maxFiles = 5
	for i := range pruneEvery + 1 {
		url := fmt.Sprintf("%s%d", address, i)
		f.fake.Set(url, []byte(`{"n":1}`))
		if _, _, err := JSON[reply](ctx, f.Client, Request{URL: url, TTL: ttl}); err != nil {
			t.Fatal(err)
		}
	}
	if left, _ := os.ReadDir(f.dir); len(left) != f.maxFiles {
		t.Errorf("quedan %d respuestas", len(left))
	}
}
