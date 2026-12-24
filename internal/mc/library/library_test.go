package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/mctest"
)

var ctx = context.Background()

const key = "$2a$10$una-clave-de-prueba"

type settings map[string]string

func (s settings) Setting(_ context.Context, name string) (string, error) { return s[name], nil }
func (s settings) SetSetting(_ context.Context, name, value string) error {
	s[name] = value
	return nil
}

type sealer struct{ broken bool }

func (sealer) SealSecret(_, secret string) string { return "x" + secret }
func (s sealer) OpenSecret(_, sealed string) (string, error) {
	if s.broken {
		return "", errors.New("ilegible")
	}
	return strings.TrimPrefix(sealed, "x"), nil
}

func open(t *testing.T, saved settings, broken bool) (*Library, *mctest.Fake, error) {
	t.Helper()
	fake := mctest.New(t)
	l, err := New(ctx, Options{DataDir: t.TempDir(), UserAgent: "Colmena/prueba", Fetcher: install.New(fake.Client(), ""), Settings: saved, Sealer: sealer{broken}, HTTP: fake.Client()})
	return l, fake, err
}

func TestCurseForgeKey(t *testing.T) {
	saved := settings{}
	l, fake, err := open(t, saved, false)
	if err != nil || l.CurseForgeKeySet() || len(l.Content.Sources()) != 3 {
		t.Fatalf("%v", err)
	}
	if _, err := l.SetCurseForgeKey(ctx, "corta"); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("%v", err)
	}
	fake.Fail(403)
	if _, err := l.SetCurseForgeKey(ctx, key); !fault.Is(err, fault.KindInvalid) || l.CurseForgeKeySet() {
		t.Errorf("rechazada: %v", err)
	}
	fake.Fail(500)
	if verified, err := l.SetCurseForgeKey(ctx, key); err != nil || verified || !l.CurseForgeKeySet() {
		t.Errorf("sin poder preguntar se guarda y se avisa: %v, %v", verified, err)
	}
	if again, _, err := open(t, saved, false); err != nil || !again.CurseForgeKeySet() {
		t.Errorf("%v", err)
	}
	if broken, _, err := open(t, saved, true); err == nil || broken == nil || broken.CurseForgeKeySet() {
		t.Errorf("una clave ilegible no impide abrir Colmena: %v", err)
	}
	if _, err := l.SetCurseForgeKey(ctx, ""); err != nil || l.CurseForgeKeySet() {
		t.Errorf("%v", err)
	}
}

func TestNewNeedsItsFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "archivo")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := New(ctx, Options{DataDir: file, Settings: settings{}, Sealer: sealer{}}); err == nil || l != nil {
		t.Error("debía fallar")
	}
}
