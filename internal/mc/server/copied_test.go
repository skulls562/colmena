package server

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetachSeparatesTheCopy(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Detach(dir, false); err == nil {
		t.Error("sin servidor no")
	}
	write(LockFile, `{"schema":1,"minecraft":{"software":"paper","mc_version":"26.3","build":"1","java_major":25,"launch":{"jar":"server.jar"},"applied":{"server-ip":"","motd":"x"}},"content":[]}`)
	write("server.properties", "server-ip=127.0.0.1\nenable-rcon=true\nrcon.port=25575\nmotd=x\n")
	check := func(key, want string) {
		t.Helper()
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		_, file, err := Properties(root, "26.3")
		if got, _ := file.Get(key); err != nil || got != want {
			t.Errorf("%s=%q, %v; quería %q", key, got, err, want)
		}
	}
	if err := Detach(dir, false); err != nil {
		t.Fatal(err)
	}
	check("server-ip", "127.0.0.1")
	check("enable-rcon", "false")
	check("motd", "x")
	check("enable-query", "") // lo que no estaba no se añade
	now, err := Installation(dir)
	if _, gated := now.Applied["server-ip"]; err != nil || gated || now.Applied["motd"] != "x" {
		t.Errorf("%+v %v", now, err)
	}
	if err := Detach(dir, true); err != nil {
		t.Fatal(err)
	}
	check("server-ip", "")
	if HasWorld(dir) || HasWorld(filepath.Join(dir, "nada")) {
		t.Error("aún no hay mundo")
	}
	write("world/level.dat", "x")
	if !HasWorld(dir) {
		t.Error("ya lo hay")
	}
	if _, err := Installation(filepath.Join(dir, "nada")); err == nil {
		t.Error("no existe")
	}
}
