package main

import (
	"context"
	"errors"
	"flag"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/tunnel/link"
)

// output es una salida que se puede leer mientras otro escribe.
type output struct {
	mu sync.Mutex
	b  strings.Builder
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

func do(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out output
	err := run(context.Background(), args, &out, &out)
	return out.String(), err
}

func must(t *testing.T, args ...string) string {
	t.Helper()
	out, err := do(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

func TestWholeLife(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "relay")
	data := "--data=" + dir
	if out := must(t, "init", data, "--domain", "Juegos.Ejemplo.com.", "--public", "127.0.0.1:7443", "--control", "127.0.0.1:0", "--game", "127.0.0.1:0"); !strings.Contains(out, "<nombre>.juegos.ejemplo.com") {
		t.Error(out)
	}
	if _, err := do(t, "init", data, "--domain", "juegos.ejemplo.com"); err == nil {
		t.Error("creó un relay encima de otro")
	}
	if out := must(t, "accounts", data); !strings.Contains(out, "no hay cuentas") {
		t.Error(out)
	}
	out := must(t, "code", "create", "--data", dir, "--label", "Casa", "--conns", "7")
	n := strings.Index(out, "colmena-")
	code, _, _ := strings.Cut(out[n:], "\n")
	if p, err := link.ParsePairing(code); err != nil || p.Address != "127.0.0.1:7443" {
		t.Errorf("%+v %v", p, err)
	}
	for _, bad := range [][]string{{"code", "create", data, "--conns", "0"}, {"code", "create", data, "--expires", "1s"}, {"code", "create", data, "--label", "a\nb"},
		{"accounts", "disable", "nada", data}, {"accounts", "remove", "nada", data}, {"accounts", "set", "nada", data, "--conns", "3"},
		{"accounts", "list", "--data", t.TempDir()}, {"accounts", "set", "x", "--data", t.TempDir()}, {"serve", "--data", t.TempDir()}} {
		if out, err := do(t, bad...); err == nil {
			t.Errorf("%v debía fallar: %s", bad, out)
		}
	}
	c, cancel := context.WithCancel(context.Background())
	var log output
	done := make(chan error, 1)
	go func() { done <- run(c, []string{"serve", data}, &log, &log) }()
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(log.String(), "listo") && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil || !strings.Contains(log.String(), "*.juegos.ejemplo.com") {
		t.Errorf("%v %s", err, log.String())
	}
}

func TestUsage(t *testing.T) {
	t.Setenv(dataEnv, filepath.Join(t.TempDir(), "nada"))
	for _, args := range [][]string{{}, {"nada"}, {"code"}, {"init"}, {"init", "--raro"}, {"serve", "algo"}, {"accounts", "raro", "x"}, {"accounts", "disable"}} {
		if _, err := do(t, args...); !errors.Is(err, errUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, err := do(t, "serve", "-h"); !errors.Is(err, flag.ErrHelp) {
		t.Error(err)
	}
	if out := must(t, "help"); !strings.Contains(out, "code create") {
		t.Error(out)
	}
	if out := must(t, "version"); !strings.Contains(out, "colmena-relay") {
		t.Error(out)
	}
	for want, args := range map[string][]string{"a": {"--data", "a"}, "b": {"-x", "-data=b"}, defaultDir(): {"data", "c"}} {
		if got := configured(args); got != want {
			t.Errorf("%v = %q", args, got)
		}
	}
}
