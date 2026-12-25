package isolate

import (
	"bufio"
	"io"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/testgame"
)

func TestMain(m *testing.M) {
	MaybeRunHelper()
	testgame.MaybeRun()
	os.Exit(m.Run())
}

const patience = 15 * time.Second

type running struct {
	Process
	t     *testing.T
	lines chan string
}

// start lanza el juego falso como lo hace Colmena: confinado, donde se pueda.
func start(t *testing.T, limits Limits, args ...string) *running {
	t.Helper()
	iso, err := New(Options{Confine: true})
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p, err := iso.Start(Spec{
		ID: "prueba0001", Command: exe, Args: append([]string{testgame.Subcommand, "--startup=1ms"}, args...),
		Env: os.Environ(), Dir: dir, Root: dir, Limits: limits,
	})
	if err != nil {
		t.Fatal(err)
	}
	r := &running{Process: p, t: t, lines: make(chan string, 1000)}
	go func() {
		defer close(r.lines)
		sc := bufio.NewScanner(p.Output())
		for sc.Scan() {
			r.lines <- sc.Text()
		}
	}()
	t.Cleanup(func() { _ = p.Close() })
	return r
}

func (r *running) expect(pattern string) []string {
	r.t.Helper()
	re := regexp.MustCompile(pattern)
	timeout := time.After(patience)
	for {
		select {
		case line, ok := <-r.lines:
			if !ok {
				r.t.Fatalf("la salida terminó sin %q", pattern)
			}
			if m := re.FindStringSubmatch(line); m != nil {
				return m
			}
		case <-timeout:
			r.t.Fatalf("no apareció %q", pattern)
		}
	}
}

func (r *running) send(command string) {
	r.t.Helper()
	if _, err := io.WriteString(r.Stdin(), command+"\n"); err != nil {
		r.t.Fatal(err)
	}
}

func (r *running) exit() int {
	r.t.Helper()
	code := make(chan int, 1)
	go func() { code <- r.Wait() }()
	select {
	case c := <-code:
		return c
	case <-time.After(patience):
		r.t.Fatal("el proceso no terminó")
		return 0
	}
}

func (r *running) child() int {
	r.t.Helper()
	r.send("child")
	pid, err := strconv.Atoi(r.expect(`Proceso hijo (\d+)`)[1])
	if err != nil {
		r.t.Fatal(err)
	}
	if !alive(pid) {
		r.t.Fatal("el hijo debería estar vivo")
	}
	return pid
}

func TestCleanStopByCommand(t *testing.T) {
	r := start(t, Limits{})
	r.expect("Servidor listo")
	r.send("stop")
	r.expect("Servidor cerrado")
	if code := r.exit(); code != 0 {
		t.Errorf("código %d", code)
	}
	if err := r.Close(); err != nil {
		t.Error(err)
	}
}

func TestInterruptIsACleanStop(t *testing.T) {
	r := start(t, Limits{})
	r.expect("Servidor listo")
	if err := r.Interrupt(); err != nil {
		t.Fatal(err)
	}
	r.expect("Señal de cierre recibida")
	if code := r.exit(); code != 0 {
		t.Errorf("código %d", code)
	}
}

func TestExitCodeOfACrash(t *testing.T) {
	r := start(t, Limits{})
	r.expect("Servidor listo")
	r.send("crash")
	if code := r.exit(); code != testgame.ExitCrash {
		t.Errorf("código %d", code)
	}
}

func TestKillClosesTheWholeTree(t *testing.T) {
	r := start(t, Limits{}, "--hang")
	r.expect("Servidor listo")
	child := r.child()
	if err := r.Kill(); err != nil {
		t.Fatal(err)
	}
	if code := r.exit(); code == 0 {
		t.Error("un cierre forzado no puede dar código 0")
	}
	if err := r.Close(); err != nil {
		t.Error(err)
	}
	if alive(child) || alive(r.PID()) {
		t.Error("quedaron procesos huérfanos")
	}
}

func TestCloseRemovesOrphansOfACleanExit(t *testing.T) {
	r := start(t, Limits{})
	r.expect("Servidor listo")
	child := r.child()
	r.send("stop")
	r.exit()
	if err := r.Close(); err != nil {
		t.Error(err)
	}
	if alive(child) {
		t.Error("el hijo sobrevivió al padre")
	}
	if err := r.Close(); err != nil {
		t.Errorf("cerrar dos veces debe ser inofensivo: %v", err)
	}
}

func TestUsageCountsMemoryAndCPU(t *testing.T) {
	if raceEnabled {
		t.Skip("el detector de carreras multiplica la memoria del proceso")
	}
	r := start(t, Limits{})
	r.expect("Servidor listo")
	before, err := r.Usage()
	if err != nil {
		t.Fatal(err)
	}
	r.send("mem 100")
	r.expect("Reservados 100 MB")
	r.send("burn")
	r.expect("Quemando CPU")
	time.Sleep(500 * time.Millisecond)
	after, err := r.Usage()
	if err != nil {
		t.Fatal(err)
	}
	if grown := after.RAMMB - before.RAMMB; grown < 80 || grown > 200 {
		t.Errorf("la RAM creció %d MB, esperaba unos 100", grown)
	}
	if after.CPUTime-before.CPUTime < 200*time.Millisecond {
		t.Errorf("CPU: antes %v, después %v", before.CPUTime, after.CPUTime)
	}
}

func TestMemoryLimit(t *testing.T) {
	if raceEnabled {
		t.Skip("el detector de carreras multiplica la memoria del proceso")
	}
	r := start(t, Limits{RAMMB: 128})
	r.expect("Servidor listo")
	if len(r.Warnings()) > 0 {
		t.Skipf("sin límites aquí: %v", r.Warnings())
	}
	r.send("mem 400")
	if code := r.exit(); code == 0 {
		t.Error("debía caer al superar su límite de memoria")
	}
	if err := r.Close(); err != nil {
		t.Error(err)
	}
	if !r.OutOfMemory() {
		t.Error("debía informar de que se agotó la memoria")
	}
}

func TestCPULimit(t *testing.T) {
	const percent = 10
	r := start(t, Limits{CPUPercent: percent})
	r.expect("Servidor listo")
	if len(r.Warnings()) > 0 {
		t.Skipf("sin límites aquí: %v", r.Warnings())
	}
	r.send("burn")
	r.expect("Quemando CPU")
	time.Sleep(500 * time.Millisecond)
	first, _ := r.Usage()
	began := time.Now()
	time.Sleep(2 * time.Second)
	last, _ := r.Usage()
	used := 100 * float64(last.CPUTime-first.CPUTime) / float64(time.Since(began)) / float64(runtime.NumCPU())
	t.Logf("uso medido: %.1f %%", used)
	if used > 2*percent {
		t.Errorf("usó %.1f %% del equipo con un límite de %d %%", used, percent)
	}
}

// TestServiceUnitKeepsTheLimits: con estas opciones de systemd los juegos correrían sin límites. La
// primera anula clone3(), que es como nacen dentro de su cgroup; las otras lo dejan de solo lectura.
func TestServiceUnitKeepsTheLimits(t *testing.T) {
	unit, err := os.ReadFile("../../packaging/linux/colmena.service")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^Delegate=yes\r?$`).Match(unit) {
		t.Error("falta Delegate=yes")
	}
	if bad := regexp.MustCompile(`(?m)^(RestrictNamespaces|ProtectControlGroups|ProtectKernelTunables|MemoryDenyWriteExecute)=.*$`).Find(unit); bad != nil {
		t.Errorf("sobra %s", bad)
	}
}

func TestStartErrors(t *testing.T) {
	iso, err := New(Options{Confine: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := iso.Start(Spec{ID: "x", Command: "no-existe-este-programa"}); err == nil ||
		!strings.Contains(err.Error(), "lanzar el proceso") {
		t.Errorf("error poco claro: %v", err)
	}
	if free := FreeRAMMB(); free < 0 || free > TotalRAMMB() || (free == 0 && (runtime.GOOS == "windows" || runtime.GOOS == "linux")) {
		t.Errorf("memoria libre: %d MB", free)
	}
	if iso.Name() == "" || TotalRAMMB() < 256 {
		t.Error("faltan datos del equipo")
	}
}

func TestUsageAfterCloseDoesNotPanic(t *testing.T) {
	r := start(t, Limits{})
	r.expect("Servidor listo")
	_ = r.Kill()
	r.exit()
	_ = r.Close()
	if u, err := r.Usage(); err == nil && u.RAMMB != 0 {
		t.Errorf("uso de un proceso cerrado: %+v", u)
	}
	_ = r.Interrupt()
	_ = r.Kill()
}
