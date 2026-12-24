package testgame

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"
)

func run(t *testing.T, input string, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := Run(context.Background(), append([]string{"--startup=1ms"}, args...), strings.NewReader(input), &out)
	return code, out.String()
}

func TestCommandsAndCleanStop(t *testing.T) {
	code, out := run(t, "say hola\njoin Ana\njoin Leo\nleave Ana\nleave Ana\nmem 1\nmem x\ntoken\nraro\n\nstop\n",
		"--max-players=1", "--token=abc")
	if code != 0 {
		t.Fatalf("código %d", code)
	}
	for _, want := range []string{"Servidor listo en el puerto 27500", "<Servidor> hola", "Ana entró al mundo", "Jugadores: 1/1",
		"No cabe nadie más", "Ana salió del mundo", "No está conectado", "Reservados 1 MB", "Uso: mem", "El token es abc",
		"Orden desconocida: raro", "Servidor cerrado"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
}

func TestCrashAndBadFlags(t *testing.T) {
	if code, _ := run(t, "crash\n"); code != ExitCrash {
		t.Errorf("crash: código %d", code)
	}
	if code, _ := run(t, "", "--crash-after=1ms"); code != ExitCrash {
		t.Errorf("crash-after: código %d", code)
	}
	if code, _ := run(t, "", "--nada"); code != exitUsage {
		t.Errorf("opción desconocida: código %d", code)
	}
}

func TestInterruptStopsCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	in, w := io.Pipe()
	defer w.Close()
	var out bytes.Buffer
	if code := Run(ctx, []string{"--startup=1ms"}, in, &out); code != 0 || !strings.Contains(out.String(), "Servidor cerrado") {
		t.Errorf("código %d, salida %s", code, out.String())
	}
}

func TestSaveWritesTheWorld(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, out := run(t, "save uno\nstop\n"); !strings.Contains(out, "Mundo guardado") {
		t.Error(out)
	}
	if data, err := os.ReadFile("mundo/partida.txt"); err != nil || string(data) != "uno\n" {
		t.Errorf("%q %v", data, err)
	}
	t.Chdir(t.TempDir())
	_ = os.WriteFile("mundo", nil, 0o600) // ya hay un archivo donde va la carpeta
	if _, out := run(t, "save uno\nstop\n"); !strings.Contains(out, "No se pudo guardar") {
		t.Error(out)
	}
}
