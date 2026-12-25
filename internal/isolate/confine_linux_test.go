package isolate

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/testgame"
)

// house es una carpeta de datos como la de Colmena, con dos instancias.
type house struct{ data, root, other string }

func newHouse(t *testing.T) house {
	t.Helper()
	data := t.TempDir()
	h := house{data, filepath.Join(data, "instances", "uno"), filepath.Join(data, "instances", "dos")}
	for _, dir := range []string{h.root, h.other} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"session.key", "colmena.db", "instances/dos/server.properties"} {
		writeFile(t, filepath.Join(data, name), "secreto")
	}
	return h
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (h house) isolator(t *testing.T) Isolator {
	t.Helper()
	iso, err := New(Options{Confine: true, Hidden: []string{h.data}, Secrets: []string{filepath.Join(h.data, "session.key"), filepath.Join(h.data, "colmena.db")}})
	if err != nil {
		t.Fatal(err)
	}
	if !iso.Confinement().Active() {
		t.Skipf("sin Landlock aquí: %+v", iso.Confinement())
	}
	return iso
}

func (h house) spec(command string, args ...string) Spec {
	return Spec{ID: "confina001", Command: command, Args: args, Env: append(BaseEnv(), "DATOS="+h.data), Dir: h.root, Root: h.root}
}

// output ejecuta algo hasta el final y devuelve lo que escribió.
func output(t *testing.T, iso Isolator, spec Spec) (string, int) {
	t.Helper()
	p, err := iso.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(4*patience, func() { _ = p.Kill() })
	defer timer.Stop()
	text, _ := io.ReadAll(p.Output())
	code := p.Wait()
	p.Output().Close()
	if err := p.Close(); err != nil {
		t.Error(err)
	}
	return string(text), code
}

func TestConfinedGameOnlyReachesItsFolder(t *testing.T) {
	h := newHouse(t)
	iso := h.isolator(t)
	denied := map[string]string{
		"leer session.key":             `cat "$DATOS/session.key"`,
		"leer colmena.db":              `cat "$DATOS/colmena.db"`,
		"leer otra instancia":          `cat "$DATOS/instances/dos/server.properties"`,
		"leerla con una ruta relativa": `cat ../dos/server.properties`,
		"listar los datos":             `ls "$DATOS"`,
		"crear fuera":                  `: > "$DATOS/nuevo"`,
		"añadir a la base":             `echo x >> "$DATOS/colmena.db"`,
		"borrar otra instancia":        `rm -f "$DATOS/instances/dos/server.properties"`,
		"enlace duro a la clave":       `ln "$DATOS/session.key" clave`,
		"enlace simbólico a la clave":  `ln -s "$DATOS/session.key" atajo; cat atajo`,
		"desde un proceso hijo":        `sh -c 'cat "$DATOS/session.key"; exit $?'`,
		"desde uno suelto":             `(setsid cat "$DATOS/session.key")`,
		"leer el entorno de Colmena":   `cat /proc/` + strconv.Itoa(os.Getpid()) + `/environ`,
		"entrar por /proc/root":        `cat /proc/` + strconv.Itoa(os.Getpid()) + `/root/"$DATOS"/session.key`,
		"escribir en /tmp":             `: > /tmp/colmena-prueba-confinada`,
		"escribir en su cgroup":        `echo max > /sys/fs/cgroup$(sed -n 's/^0:://p' /proc/self/cgroup)/pids.max`,
	}
	if iso.(*linuxIsolator).abi >= abiTruncate {
		denied["vaciar la clave"] = `truncate -s 0 "$DATOS/session.key"`
	}
	if iso.(*linuxIsolator).abi >= abiSignals {
		denied["señales a Colmena"] = `kill -0 ` + strconv.Itoa(os.Getpid())
	}
	for name, script := range denied {
		if text, code := output(t, iso, h.spec("sh", "-c", script)); code == 0 || strings.Contains(text, "secreto") {
			t.Errorf("%s: pudo (código %d)\n%s", name, code, text)
		}
	}
	allowed := map[string]string{
		"escribir y mover entre carpetas": `mkdir -p a b && echo hola > a/f && mv a/f b/f && grep -q hola b/f && rm -r a b`,
		"su casa y su temporal":           `echo x > "$HOME/f" && echo x > "$TMPDIR/f" && case "$HOME$TMPDIR" in *instances/uno*instances/uno*) ;; *) exit 9;; esac`,
		"ejecutar algo suyo":              `printf '#!/bin/sh\nexit 0\n' > p && chmod +x p && ./p`,
		"los nombres de Internet":         `cat /etc/resolv.conf /etc/hosts /etc/passwd > copia`,
		"dispositivos":                    `head -c 8 /dev/urandom > /dev/null && head -c 1 /dev/zero > cero`,
		"mirarse en /proc":                `cat /proc/self/status /proc/meminfo > /dev/null`,
		"señales a los suyos":             `sleep 30 & kill $!`,
	}
	for name, script := range allowed {
		if text, code := output(t, iso, h.spec("sh", "-c", script)); code != 0 {
			t.Errorf("%s: no pudo (código %d)\n%s", name, code, text)
		}
	}
	for _, name := range []string{"session.key", "colmena.db", "instances/dos/server.properties"} {
		if data, err := os.ReadFile(filepath.Join(h.data, name)); err != nil || string(data) != "secreto" {
			t.Errorf("%s cambió: %q %v", name, data, err)
		}
	}
}

// TestConfinementIsWhatStopsIt: sin confinar, lo mismo sí se puede. Si no, la prueba de arriba no diría nada.
func TestConfinementIsWhatStopsIt(t *testing.T) {
	h := newHouse(t)
	iso, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if text, code := output(t, iso, h.spec("sh", "-c", `cat "$DATOS/session.key" "$DATOS/instances/dos/server.properties"`)); code != 0 || text != "secretosecreto" {
		t.Errorf("código %d, %q", code, text)
	}
	if iso.Confinement().Level != LevelOff {
		t.Errorf("nivel %+v", iso.Confinement())
	}
}

func TestMissingLandlockWarns(t *testing.T) {
	h := newHouse(t)
	h.isolator(t) // hace falta un equipo donde lo demás funcione
	iso := &linuxIsolator{level: Confinement{LevelMissing, "motivo"}}
	p, err := iso.Start(h.spec("true"))
	if err != nil {
		t.Fatal(err)
	}
	p.Output().Close()
	p.Wait()
	defer p.Close()
	if w := p.Warnings(); len(w) != 1 || !strings.Contains(w[0], "no corre confinado") || !strings.Contains(w[0], "motivo") {
		t.Errorf("%q", w)
	}
}

func TestTemporaryFolderStartsEmpty(t *testing.T) {
	h := newHouse(t)
	iso := h.isolator(t)
	outside := filepath.Join(h.data, "fuera")
	writeFile(t, outside, "x")
	if _, code := output(t, iso, h.spec("sh", "-c", `echo x > "$TMPDIR/f"; echo x > "$HOME/f"; ln -s "$DATOS" "$TMPDIR/salida"`)); code != 0 {
		t.Fatal(code)
	}
	if text, code := output(t, iso, h.spec("sh", "-c", `ls -A "$TMPDIR"; cat "$HOME/f"`)); code != 0 || strings.TrimSpace(text) != "x" {
		t.Errorf("código %d, %q", code, text)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("vaciar el temporal salió de la carpeta: %v", err)
	}
	// Un enlace puesto en lugar de la carpeta tampoco lleva fuera.
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.RemoveAll(filepath.Join(h.root, ".colmena")))
	must(os.Symlink(h.data, filepath.Join(h.root, ".colmena")))
	if _, err := iso.Start(h.spec("true")); err == nil {
		t.Error("aceptó una carpeta .colmena que es un enlace hacia fuera")
	}
}

func TestOldHardLinkToASecretStopsTheGame(t *testing.T) {
	h := newHouse(t)
	iso := h.isolator(t)
	if err := os.Mkdir(filepath.Join(h.root, "plugins"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(h.data, "session.key"), filepath.Join(h.root, "plugins", "x.dat")); err != nil {
		t.Skip(err)
	}
	if _, err := iso.Start(h.spec("true")); err == nil || !strings.Contains(err.Error(), "plugins/x.dat") {
		t.Errorf("%v", err)
	}
}

func TestLinksThatLeaveTheFolderAreAnnounced(t *testing.T) {
	h := newHouse(t)
	iso := h.isolator(t)
	for name, target := range map[string]string{"mundo": h.other, "libreria": "/usr", "interno": h.root} {
		if err := os.Symlink(target, filepath.Join(h.root, name)); err != nil {
			t.Fatal(err)
		}
	}
	p, err := iso.Start(h.spec("true"))
	if err != nil {
		t.Fatal(err)
	}
	p.Output().Close()
	p.Wait()
	defer p.Close()
	if w := p.Warnings(); len(w) != 1 || !strings.Contains(w[0], "«mundo»") {
		t.Errorf("%q", w)
	}
}

func TestFailuresOfTheHelperAreExplained(t *testing.T) {
	h := newHouse(t)
	iso := h.isolator(t)
	broken := filepath.Join(h.root, "roto")
	if err := os.WriteFile(broken, []byte("no soy un programa"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := iso.Start(h.spec(broken)); err == nil || !strings.Contains(err.Error(), "lanzar el proceso: exec format error") {
		t.Errorf("%v", err)
	}
	if _, err := iso.Start(Spec{ID: "x", Command: "true"}); err == nil {
		t.Error("sin carpeta no se puede confinar y arrancó")
	}
}

func TestWithoutLeavesOutTheHidden(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a/clave", "a/otro", "b/x"} {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, full, "")
	}
	if err := os.Symlink("a/clave", filepath.Join(dir, "enlace")); err != nil {
		t.Fatal(err)
	}
	hidden := realPaths([]string{filepath.Join(dir, "enlace"), ""})
	got := without(dir, hidden)
	slices.Sort(got)
	if want := []string{filepath.Join(dir, "a/otro"), filepath.Join(dir, "b")}; !slices.Equal(got, want) {
		t.Errorf("%q, esperaba %q", got, want)
	}
	if got := without(dir, nil); !slices.Equal(got, []string{dir}) {
		t.Errorf("%q", got)
	}
	if got := without(filepath.Join(dir, "a"), []string{filepath.Join(dir, "a")}); len(got) > 0 {
		t.Errorf("%q", got)
	}
	if got := without(filepath.Join(dir, "nada"), nil); len(got) > 0 {
		t.Errorf("%q", got)
	}
}

// TestJavaHomeIsNotAnyFolder: un java suelto en ~/bin no abre a los juegos la casa entera.
func TestJavaHomeIsNotAnyFolder(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"bin", "lib"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	program := filepath.Join(home, "bin", "java")
	writeFile(t, program, "")
	if got, ok := javaHome(program); ok {
		t.Errorf("tomó %s por un Java", got)
	}
	writeFile(t, filepath.Join(home, "lib", "modules"), "")
	if got, ok := javaHome(program); !ok || got != home {
		t.Errorf("%q %v", got, ok)
	}
}

// TestHiddenFileInsideAllowedFolder: el certificado del dueño suele estar en /etc, que los juegos leen.
func TestHiddenFileInsideAllowedFolder(t *testing.T) {
	h := newHouse(t)
	h.isolator(t)
	iso, err := New(Options{Confine: true, Hidden: []string{"/etc/hostname"}})
	if err != nil {
		t.Fatal(err)
	}
	if text, code := output(t, iso, h.spec("sh", "-c", "cat /etc/passwd > /dev/null || exit 5; cat /etc/hostname && exit 6; exit 0")); code != 0 {
		t.Errorf("código %d: %s", code, text)
	}
}

const panelEnv = "COLMENA_TEST_PANEL"

// TestPanelProcess no es una prueba: es el Colmena de mentira que mata TestGameDiesWithColmena.
func TestPanelProcess(t *testing.T) {
	root := os.Getenv(panelEnv)
	if root == "" {
		t.Skip("solo lo usa TestGameDiesWithColmena")
	}
	iso, err := New(Options{Confine: true})
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, err := iso.Start(Spec{ID: "muerte0001", Command: exe, Args: []string{testgame.Subcommand, "--hang"}, Env: BaseEnv(), Dir: root, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("juego", p.PID())
	time.Sleep(time.Minute)
}

func TestGameDiesWithColmena(t *testing.T) {
	h := newHouse(t)
	h.isolator(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestPanelProcess$")
	cmd.Env = append(os.Environ(), panelEnv+"="+h.root)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := 0
	for sc := bufio.NewScanner(out); pid == 0 && sc.Scan(); {
		_, _ = fmt.Sscanf(sc.Text(), "juego %d", &pid)
	}
	if pid == 0 || !alive(pid) {
		_ = cmd.Process.Kill()
		t.Fatalf("no arrancó el juego (%d)", pid)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if !waitUntil(patience, func() bool { return !alive(pid) }) {
		t.Error("el juego sobrevivió a Colmena")
	}
}

const javaProbe = `
import java.io.*;
import java.nio.file.*;
public class Sonda {
    static void deny(String what, String path) {
        try { Files.readAllBytes(Paths.get(path)); System.out.println("FALLO: pudo leer " + what); }
        catch (IOException e) { System.out.println("cerrado " + what); }
    }
    public static void main(String[] args) throws Exception {
        String data = System.getenv("DATOS");
        deny("session.key", data + "/session.key");
        deny("colmena.db", data + "/colmena.db");
        deny("otra instancia", data + "/instances/dos/server.properties");
        File f = File.createTempFile("mundo", ".tmp");
        Path to = Paths.get("mundo.dat");
        Files.move(f.toPath(), to, StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE);
        new RandomAccessFile("session.lock", "rw").getChannel().lock();
        java.security.SecureRandom.getInstance("NativePRNG").nextInt();
        java.net.InetAddress.getByName("localhost");
        javax.net.ssl.SSLContext.getDefault();
        System.out.println("casa " + System.getProperty("user.home"));
        System.out.println("temporal " + f.getParent());
        Runtime.getRuntime().addShutdownHook(new Thread(() -> System.out.println("guardado")));
        System.out.println("listo");
        Thread.sleep(60000);
    }
}
`

// TestJavaRunsConfined prueba con cada Java instalado: arranca, escribe en lo suyo, no lee lo ajeno y se cierra
// limpio con la señal de siempre.
func TestJavaRunsConfined(t *testing.T) {
	compilers, _ := filepath.Glob("/usr/lib/jvm/*/bin/javac")
	if len(compilers) == 0 {
		t.Skip("no hay ningún JDK en /usr/lib/jvm")
	}
	for _, javac := range compilers {
		home := filepath.Dir(filepath.Dir(javac))
		if info, err := os.Lstat(home); err != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		t.Run(filepath.Base(home), func(t *testing.T) {
			h := newHouse(t)
			iso := h.isolator(t)
			writeFile(t, filepath.Join(h.root, "Sonda.java"), javaProbe)
			if text, code := output(t, iso, h.spec(javac, "-encoding", "UTF-8", "Sonda.java")); code != 0 {
				t.Fatalf("javac (código %d): %s", code, text)
			}
			p, err := iso.Start(h.spec(filepath.Join(home, "bin", "java"), "-Xmx128M", "-Dfile.encoding=UTF-8", "Sonda"))
			if err != nil {
				t.Fatal(err)
			}
			timer := time.AfterFunc(4*patience, func() { _ = p.Kill() })
			defer timer.Stop()
			var said []string
			for sc := bufio.NewScanner(p.Output()); sc.Scan(); {
				said = append(said, sc.Text())
				if sc.Text() == "listo" {
					if err := p.Interrupt(); err != nil {
						t.Error(err)
					}
				}
			}
			p.Wait()
			p.Output().Close()
			if err := p.Close(); err != nil {
				t.Error(err)
			}
			root, _ := filepath.EvalSymlinks(h.root)
			want := []string{
				"cerrado session.key", "cerrado colmena.db", "cerrado otra instancia",
				"casa " + filepath.Join(root, gameHome), "temporal " + filepath.Join(root, gameTemp), "listo", "guardado",
			}
			if !slices.Equal(said, want) {
				t.Errorf("dijo:\n%s", strings.Join(said, "\n"))
			}
		})
	}
}
