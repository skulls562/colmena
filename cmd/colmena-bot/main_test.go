package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/discord"
)

// Aquí no se arranca «serve» con un token: se conectaría a Discord de verdad. Eso lo prueba internal/discord/hub.

const secret = "MTIz.token-secreto.abc"

func do(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out strings.Builder
	err := run(context.Background(), args, &out, &out)
	return out.String(), err
}

func TestInitAndManage(t *testing.T) {
	t.Setenv(credentialsEnv, "")
	dir := filepath.Join(t.TempDir(), "bot")
	data := "--data=" + dir
	out, err := do(t, "init", data, "--address", "wss://Central.red.ts.net/colmena", "--listen", "127.0.0.1:0")
	if err != nil || !strings.Contains(out, "wss://central.red.ts.net/colmena") || !strings.Contains(out, "Clave pública: ") {
		t.Fatal(out, err)
	}
	if again, err := do(t, "info", data); err != nil || strings.Count(again, "\n") != 2 || !strings.Contains(again, "wss://central.red.ts.net/colmena") {
		t.Error(again, err)
	}
	if out, err := do(t, "accounts", data); err != nil || !strings.Contains(out, "Todavía no hay") {
		t.Error(out, err)
	}
	if out, err := do(t, "block", "123", data); err != nil || !strings.Contains(out, "Hecho") {
		t.Error(out, err)
	}
	if out, err := do(t, "unblock", "123", data); err != nil {
		t.Error(out, err)
	}
	for _, bad := range [][]string{
		{"init", data, "--address", "wss://otra.ts.net/colmena"}, // no pisa la clave
		{"init", "--data", t.TempDir(), "--address", "ws://central.ts.net/colmena"},
		{"init", "--data", t.TempDir(), "--address", "wss://a.ts.net/colmena", "--listen", ":7480"},
		{"init", "--data", t.TempDir(), "--address", "wss://a.ts.net/colmena", "--listen", "0.0.0.0:7480"},
		{"accounts", "disable", "nada", data}, {"accounts", "enable", "nada", data}, {"accounts", "remove", "nada", data},
		{"unlink", "123", data}, {"unlink", "ana", data}, {"unblock", "123", data}, {"accounts", "--data", t.TempDir()},
		{"serve", data}, {"serve", "--data", t.TempDir()},
	} {
		if out, err := do(t, bad...); err == nil || errors.Is(err, errUsage) {
			t.Errorf("%v: %v %s", bad, err, out)
		}
	}
}

func TestUsage(t *testing.T) {
	t.Setenv(dataEnv, filepath.Join(t.TempDir(), "nada"))
	for _, args := range [][]string{{}, {"nada"}, {"init"}, {"init", "--raro"}, {"serve", "algo"}, {"serve", "--token", secret}, {"accounts", "raro", "x"},
		{"accounts", "disable"}, {"block"}, {"unlink", "--data", "x"}} {
		if _, err := do(t, args...); !errors.Is(err, errUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, err := do(t, "serve", "-h"); !errors.Is(err, flag.ErrHelp) {
		t.Error(err)
	}
	for _, args := range []string{"help", "version"} {
		if out, err := do(t, args); err != nil || !strings.Contains(out, "colmena-bot") {
			t.Error(out, err)
		}
	}
	for err, want := range map[error]int{nil: 0, flag.ErrHelp: 0, errUsage: 2, errors.New("x"): 1, discord.ErrToken: exitConfig, fmt.Errorf("x: %w", discord.ErrRefused): exitConfig} {
		if got := exitCode(err); got != want {
			t.Errorf("%v: %d", err, got)
		}
	}
}

func TestTokenComesFromAProtectedFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(credentialsEnv, "")
	name := tokenFile(dir)
	write := func(name, text string, mode os.FileMode) {
		t.Helper()
		// Uno de solo lectura no se puede reescribir en Linux ni en Mac.
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(name, mode); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(what, name string) {
		t.Helper()
		if _, err := readToken(name); err == nil || strings.Contains(err.Error(), "secreto") {
			t.Errorf("%s: %v", what, err)
		}
	}
	refused("sin archivo", name)
	refused("una carpeta", dir)
	write(name, secret+"\n", 0o600)
	token, err := readToken(name)
	if err != nil {
		t.Fatal(err)
	}
	if text := fmt.Sprintf("%v %+v %#v %s", token, token, token, token); strings.Contains(text, "secreto") {
		t.Error("el token se puede imprimir")
	}
	// El que se lee vale para conectarse, sin el salto de línea.
	if _, err := discord.NewCentral(token, "1", nil, nil); err != nil {
		t.Error(err)
	}
	write(name, strings.Repeat(secret, 100), 0o600)
	refused("demasiado grande", name)
	if runtime.GOOS == "windows" {
		return // sin permisos de Unix
	}
	for _, mode := range []os.FileMode{0o640, 0o604, 0o620} {
		write(name, secret, mode)
		refused(mode.String(), name)
	}
	// systemd enseña el permiso de grupo en sus credenciales; el de todos, nunca vale.
	t.Setenv(credentialsEnv, dir)
	write(name, secret, 0o440)
	if _, err := readToken(tokenFile("otra")); err != nil {
		t.Error(err)
	}
	write(name, secret, 0o444)
	refused("credencial abierta", tokenFile("otra"))
}
