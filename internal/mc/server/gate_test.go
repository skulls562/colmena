package server

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/mc/props"
)

// TestLoopbackIsTakenAndGivenBack cubre poner y quitar la portería: la dirección que hubiera antes
// vuelve, para no abrir a la red un servidor que estaba cerrado.
func TestLoopbackIsTakenAndGivenBack(t *testing.T) {
	for _, before := range []string{"", "server-ip=\n", "server-ip=10.0.0.5\n"} {
		root, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		write(t, filepath.Join(root.Name(), props.FileName), "motd=Hola\n"+before)
		value := func() string {
			_, f, err := Properties(root, "1.21.11")
			if err != nil {
				t.Fatal(err)
			}
			v, _ := f.Get(props.ServerIP)
			return v
		}
		original := value()
		sync := func(applied map[string]string, port string, loopback bool) map[string]string {
			next, err := syncProps(root, "1.21.11", map[string]string{props.ServerPort: port}, applied, loopback)
			if err != nil {
				t.Fatal(err)
			}
			return next
		}
		applied := sync(nil, "25565", false)
		if value() != original || !maps.Equal(applied, map[string]string{props.ServerPort: "25565"}) {
			t.Errorf("sin portería no se toca: %q %v", value(), applied)
		}
		for range 2 {
			if applied = sync(applied, "35565", true); value() != Loopback || applied[props.ServerIP] != original {
				t.Errorf("%q %v", value(), applied)
			}
		}
		write(t, filepath.Join(root.Name(), props.FileName), "server-ip=0.0.0.0\n") // cambiado a mano
		if applied = sync(applied, "35565", true); value() != Loopback {
			t.Errorf("con portería tiene que escuchar solo aquí: %q", value())
		}
		if applied = sync(applied, "25565", false); value() != original || applied[props.ServerIP] != "" || len(applied) != 1 {
			t.Errorf("%q %v", value(), applied)
		}
	}
}

func TestPreflightWithGate(t *testing.T) {
	x := inspect(t)
	x.s.Gated = true
	file := filepath.Join(x.s.Dir, props.FileName)
	write(t, file, "white-list=false\nserver-ip=127.0.0.1\n")
	if c := x.check(t, false)["gate"]; c.State != OK {
		t.Errorf("%+v", c)
	}
	if sum, err := x.Summary(ctx, x.s); err != nil || strings.HasPrefix(sum.Address, Loopback+":") {
		t.Errorf("la dirección para los amigos no es la de detrás de la portería: %q %v", sum.Address, err)
	}
	write(t, file, "white-list=false\nonline-mode=false\n")
	got := x.check(t, false)
	if c := got["gate"]; c.State != Warn || !strings.Contains(c.Detail, "falsificar") {
		t.Errorf("%+v", c)
	}
	if _, repeated := got["online_mode"]; repeated {
		t.Error("dos avisos de lo mismo")
	}
	write(t, file, "white-list=false\nprevent-proxy-connections=true\n")
	if c := x.check(t, false)["gate"]; c.State != Bad {
		t.Errorf("%+v", c)
	}
}

func TestPrepareTellsWhereThePlayersComeIn(t *testing.T) {
	f := setup(t)
	f.must(f.install())
	write(t, filepath.Join(f.dir, props.FileName), "server-ip=10.0.0.5\n")
	for _, loopback := range []bool{false, true, true, false} {
		tpl, c := f.template()
		c.Loopback = loopback
		cmd, err := f.in.Prepare(f.dir, tpl, c)
		if err != nil || cmd.Listen != "10.0.0.5" {
			t.Errorf("con portería=%v: %q %v", loopback, cmd.Listen, err)
		}
		if got := strings.Contains(f.read(props.FileName), "server-ip=127.0.0.1"); got != loopback {
			t.Errorf("con portería=%v: %s", loopback, f.read(props.FileName))
		}
	}
}

// TestHostileFileCannotUndoLoopback cubre archivos escritos por el juego o un plugin para que Java no
// vea la dirección que pone Colmena y el servidor quede abierto a la red.
func TestHostileFileCannotUndoLoopback(t *testing.T) {
	for _, before := range []string{"motd=hola\\", "motd=hola\\\n", "motd=hola\\\\\\", "a=b\\\n   \\", "motd=\\uZZZZ\n", "server-ip=0.0.0.0\nserver\\u002dip=0.0.0.0\n", "server-ip : 0.0.0.0\\", "#x\\", "\\"} {
		root, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		file := filepath.Join(root.Name(), props.FileName)
		write(t, file, before)
		if _, err := syncProps(root, "1.21.11", map[string]string{props.ServerPort: "35565"}, nil, true); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(file)
		// La clave tiene que empezar su propia línea, sin que la anterior la absorba.
		lines := strings.Split(string(data), "\n")
		n := slices.IndexFunc(lines, func(l string) bool { return l == "server-ip=127.0.0.1" || l == `server\-ip=127.0.0.1` })
		if n < 0 || (n > 0 && strings.HasSuffix(lines[n-1], `\`) && !strings.HasPrefix(lines[n-1], "#") && (len(lines[n-1])-len(strings.TrimRight(lines[n-1], `\`)))%2 == 1) || strings.Contains(string(data), "ZZZZ=") || strings.Contains(string(data), `=\uZZZZ`) {
			t.Errorf("%q quedó %q", before, data)
		}
	}
}
