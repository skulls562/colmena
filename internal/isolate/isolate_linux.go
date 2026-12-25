package isolate

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	cgroupRoot   = "/sys/fs/cgroup"
	cgroupPrefix = "colmena-"
	cgroupPanel  = "colmena-panel"
	// markerEnv marca cada proceso del juego para encontrarlo aunque cambie de grupo.
	markerEnv   = "COLMENA_INSTANCE"
	cpuPeriodUS = 100_000
	// maxTasks frena a un juego o un plugin que lanza procesos sin fin. Cuenta hilos, y Java usa
	// cientos: un servidor sano no se acerca.
	maxTasks  = 4096
	clockTick = time.Second / 100 // USER_HZ es 100 en todas las arquitecturas que compilamos
)

type linuxIsolator struct {
	cgroup  string // carpeta delegada, vacía si no hay
	warning string
	opts    Options
	level   Confinement
	abi     int // versión de Landlock con la que se confina
}

// New crea el aislador del sistema: grupo de procesos y, si hay permisos, cgroups v2.
// Sin permisos sigue funcionando, sin límites de recursos y con un aviso. Con Confine, además, Landlock.
func New(o Options) (Isolator, error) {
	i := &linuxIsolator{opts: o}
	i.level, i.abi = confinement(o)
	dir, err := prepareCgroup()
	if err != nil {
		i.warning = "sin cgroups v2, los límites de RAM y CPU no se aplican: " + err.Error()
	}
	i.cgroup = dir
	return i, nil
}

func (i *linuxIsolator) Confinement() Confinement { return i.level }

func (i *linuxIsolator) Name() string {
	if i.cgroup != "" {
		return "linux-cgroup2"
	}
	return "linux-pgroup"
}

// prepareCgroup consigue una carpeta donde crear un cgroup por instancia. Un cgroup
// con procesos no puede repartir controladores, así que Colmena se mueve a un hijo.
func prepareCgroup() (string, error) {
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", err
	}
	rel, ok := cgroupPath(string(data))
	if !ok {
		return "", errors.New("el sistema no usa cgroups v2")
	}
	parent := filepath.Join(cgroupRoot, rel)
	if filepath.Base(parent) == cgroupPanel { // ya se movió en un arranque anterior
		parent = filepath.Dir(parent)
	}
	panel := filepath.Join(parent, cgroupPanel)
	if err := os.Mkdir(panel, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	self := []byte(strconv.Itoa(os.Getpid()))
	if err := os.WriteFile(filepath.Join(panel, "cgroup.procs"), self, 0); err != nil {
		_ = os.Remove(panel)
		return "", err
	}
	// Por separado: es habitual que solo alguno esté delegado.
	control := filepath.Join(parent, "cgroup.subtree_control")
	memErr := os.WriteFile(control, []byte("+memory"), 0)
	cpuErr := os.WriteFile(control, []byte("+cpu"), 0)
	// Si falla, lo dice cada instancia al no poder poner su tope.
	_ = os.WriteFile(control, []byte("+pids"), 0)
	if memErr != nil && cpuErr != nil {
		// Deja todo como estaba: hay otros procesos en el cgroup o falta el permiso.
		_ = os.WriteFile(filepath.Join(parent, "cgroup.procs"), self, 0)
		_ = os.Remove(panel)
		return "", memErr
	}
	return parent, nil
}

// cgroupPath extrae la ruta v2 ("0::/ruta") de /proc/self/cgroup.
func cgroupPath(data string) (string, bool) {
	for line := range strings.Lines(data) {
		if rel, ok := strings.CutPrefix(strings.TrimSpace(line), "0::"); ok {
			return rel, true
		}
	}
	return "", false
}

type linuxProcess struct {
	*base
	pgid   int
	marker string
	cgroup string
	oom    atomic.Bool
	closed atomic.Bool // tras Close el número de grupo puede ser de otro programa
}

func (i *linuxIsolator) Start(spec Spec) (Process, error) {
	if err := i.opts.admit(i.level); err != nil {
		return nil, err
	}
	prefix := fmt.Sprintf("%s=%s-", markerEnv, spec.ID)
	if err := killStale(prefix); err != nil {
		return nil, err
	}
	marker := prefix + strconv.FormatInt(time.Now().UnixNano(), 10)
	spec.Env = append(slices.Clone(spec.Env), marker)
	var warnings []string
	if text := confinementWarning(i.level); text != "" {
		warnings = append(warnings, text)
	}
	if i.level.Active() {
		confined, warns, err := i.confine(spec)
		if err != nil {
			return nil, fmt.Errorf("lanzar el proceso: %w", err)
		}
		spec, warnings = confined, append(warnings, warns...)
	}
	if i.warning != "" && spec.Limits != (Limits{}) {
		warnings = append(warnings, i.warning)
	}
	cgroup := ""
	if i.cgroup != "" {
		dir, warns, err := createCgroup(filepath.Join(i.cgroup, cgroupPrefix+spec.ID), spec.Limits)
		if err != nil {
			warnings = append(warnings, "no se pudo crear el cgroup de la instancia: "+err.Error())
		}
		cgroup, warnings = dir, append(warnings, warns...)
	}
	b, err := startGroup(spec, cgroup, i.level.Active())
	if err != nil && cgroup != "" {
		// Núcleos anteriores a 5.7 no saben crear el proceso dentro del cgroup.
		var retryErr error
		if b, retryErr = startGroup(spec, "", i.level.Active()); retryErr == nil {
			warnings = append(warnings, "la instancia corre fuera de su cgroup: "+err.Error())
			_ = os.Remove(cgroup)
			cgroup, err = "", nil
		}
	}
	if err != nil {
		if cgroup != "" {
			_ = os.Remove(cgroup)
		}
		return nil, err
	}
	b.warnings = warnings
	return &linuxProcess{base: b, pgid: b.PID(), marker: marker, cgroup: cgroup}, nil
}

// killStale cierra lo que quedara de esta instancia si Colmena murió de golpe: dos
// servidores sobre el mismo mundo lo dañarían.
func killStale(prefix string) error {
	stale := func() []member {
		return findMembers(func(_ int, env string) bool { return strings.HasPrefix(env, prefix) })
	}
	gone := waitUntil(treeExitTimeout, func() bool {
		found := stale()
		for _, proc := range found {
			_ = syscall.Kill(proc.pid, syscall.SIGKILL)
		}
		return len(found) == 0
	})
	if !gone {
		return errors.New("sigue vivo un proceso anterior de esta instancia y no se pudo cerrar")
	}
	return nil
}

// startGroup lanza el proceso en su propio grupo. Pdeathsig lo cierra si Colmena muere,
// pero está atado al hilo que lo creó: por eso ese hilo queda fijo hasta que termine. helper indica que spec
// pasa por el ayudante que confina.
func startGroup(spec Spec, cgroup string, helper bool) (*base, error) {
	attr := &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if cgroup != "" {
		dir, err := os.Open(cgroup)
		if err != nil {
			return nil, err
		}
		defer dir.Close()
		attr.UseCgroupFD, attr.CgroupFD = true, int(dir.Fd())
	}
	type result struct {
		b   *base
		err error
	}
	started := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		b, err := launchGame(spec, attr, helper)
		started <- result{b, err}
		if err == nil {
			b.reap()
		}
	}()
	r := <-started
	return r.b, r.err
}

// launchGame arranca el proceso y, si pasa por el ayudante, espera a que ya sea el juego.
func launchGame(spec Spec, attr *syscall.SysProcAttr, helper bool) (*base, error) {
	if !helper {
		return launch(spec, attr)
	}
	read, write, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("crear el informe del ayudante: %w", err)
	}
	b, err := launch(spec, attr, write)
	write.Close()
	if err != nil {
		read.Close()
		return nil, err
	}
	if err := helperFailure(read); err != nil {
		_ = b.cmd.Process.Kill()
		b.reap()
		b.stdin.Close()
		b.output.Close()
		return nil, fmt.Errorf("lanzar el proceso: %w", err)
	}
	return b, nil
}

func createCgroup(dir string, limits Limits) (string, []string, error) {
	// Restos de una ejecución anterior que no terminó bien.
	if _, err := os.Stat(dir); err == nil {
		removeCgroup(dir)
	}
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", nil, err
	}
	var warnings []string
	set := func(file, value string) {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(value), 0); err != nil {
			warnings = append(warnings, fmt.Sprintf("no se pudo aplicar el límite %s: %v", file, err))
		}
	}
	set("pids.max", strconv.Itoa(maxTasks))
	if limits.RAMMB > 0 {
		set("memory.max", strconv.Itoa(limits.RAMMB<<20))
		// Al agotarla se cierra el juego entero, no un subproceso suelto.
		_ = os.WriteFile(filepath.Join(dir, "memory.oom.group"), []byte("1"), 0)
		// Sin esto el exceso iría al intercambio. No todos los núcleos lo tienen.
		_ = os.WriteFile(filepath.Join(dir, "memory.swap.max"), []byte("0"), 0)
	}
	if limits.CPUPercent > 0 && limits.CPUPercent < 100 {
		set("cpu.max", fmt.Sprintf("%d %d", cpuQuota(limits.CPUPercent, runtime.NumCPU()), cpuPeriodUS))
	}
	return dir, warnings, nil
}

// cpuQuota convierte un porcentaje del equipo en microsegundos de CPU por periodo.
func cpuQuota(percent, cpus int) int {
	return max(percent*cpus*cpuPeriodUS/100, 1000)
}

// removeCgroup cierra lo que quede dentro y borra la carpeta.
func removeCgroup(dir string) bool {
	_ = os.WriteFile(filepath.Join(dir, "cgroup.kill"), []byte("1"), 0)
	return waitUntil(treeExitTimeout, func() bool {
		err := os.Remove(dir)
		return err == nil || errors.Is(err, os.ErrNotExist)
	})
}

func (p *linuxProcess) Interrupt() error {
	select {
	case <-p.done:
		return errClosed
	default:
	}
	return ignoreGone(syscall.Kill(-p.pgid, syscall.SIGINT))
}

func (p *linuxProcess) Kill() error {
	if p.closed.Load() {
		return errClosed
	}
	if p.cgroup != "" {
		_ = os.WriteFile(filepath.Join(p.cgroup, "cgroup.kill"), []byte("1"), 0)
	}
	err := ignoreGone(syscall.Kill(-p.pgid, syscall.SIGKILL))
	for _, proc := range p.members() {
		_ = syscall.Kill(proc.pid, syscall.SIGKILL)
	}
	return err
}

func ignoreGone(err error) error {
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

func (p *linuxProcess) Usage() (Usage, error) {
	if p.cgroup != "" {
		if u, err := cgroupUsage(p.cgroup); err == nil {
			return u, nil
		}
	}
	var u Usage
	var pages int
	for _, proc := range p.members() {
		u.CPUTime += proc.cpu
		pages += proc.rssPages
	}
	u.RAMMB = pages * os.Getpagesize() >> 20
	return u, nil
}

func cgroupUsage(dir string) (Usage, error) {
	cpu, err := os.ReadFile(filepath.Join(dir, "cpu.stat"))
	if err != nil {
		return Usage{}, err
	}
	current, err := os.ReadFile(filepath.Join(dir, "memory.current"))
	if err != nil {
		return Usage{}, err
	}
	stat, err := os.ReadFile(filepath.Join(dir, "memory.stat"))
	if err != nil {
		return Usage{}, err
	}
	used, err := strconv.Atoi(strings.TrimSpace(string(current)))
	if err != nil {
		return Usage{}, err
	}
	// La caché de archivos inactiva se libera sola: no es memoria del juego.
	used = max(used-statField(stat, "inactive_file"), 0)
	return Usage{CPUTime: time.Duration(statField(cpu, "usage_usec")) * time.Microsecond, RAMMB: used >> 20}, nil
}

func statField(data []byte, name string) int {
	for line := range strings.Lines(string(data)) {
		if value, ok := strings.CutPrefix(line, name+" "); ok {
			n, _ := strconv.Atoi(strings.TrimSpace(value))
			return n
		}
	}
	return 0
}

type member struct {
	pid, rssPages int
	cpu           time.Duration
}

// members busca los procesos vivos del juego por su grupo o por la marca de entorno.
func (p *linuxProcess) members() []member {
	return findMembers(func(pgid int, env string) bool { return pgid == p.pgid || env == p.marker })
}

// findMembers recorre /proc. match recibe el grupo de cada proceso y su marca, si la tiene
// (solo se pueden leer las de procesos del mismo usuario).
func findMembers(match func(pgid int, marker string) bool) []member {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []member
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		pgid, m, ok := parseStat(string(stat))
		if !ok {
			continue
		}
		env, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "environ"))
		if !match(pgid, findMarker(env)) {
			continue
		}
		m.pid = pid
		out = append(out, m)
	}
	return out
}

func findMarker(environ []byte) string {
	for kv := range bytes.SplitSeq(environ, []byte{0}) {
		if bytes.HasPrefix(kv, []byte(markerEnv+"=")) {
			return string(kv)
		}
	}
	return ""
}

// parseStat lee /proc/<pid>/stat. El nombre va entre paréntesis y puede tener espacios,
// así que se cuenta desde el último ")". Los zombis no cuentan como vivos.
func parseStat(s string) (pgid int, m member, ok bool) {
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0, m, false
	}
	f := strings.Fields(s[i+1:]) // f[0] es el campo 3 (estado)
	if len(f) < 22 || f[0] == "Z" || f[0] == "X" {
		return 0, m, false
	}
	pgid, err := strconv.Atoi(f[2])
	if err != nil {
		return 0, m, false
	}
	utime, _ := strconv.Atoi(f[11])
	stime, _ := strconv.Atoi(f[12])
	m.cpu = time.Duration(utime+stime) * clockTick
	m.rssPages, _ = strconv.Atoi(f[21])
	return pgid, m, true
}

func (p *linuxProcess) OutOfMemory() bool { return p.oom.Load() }

func (p *linuxProcess) Close() error {
	var err error
	p.closeOnce.Do(func() {
		if p.cgroup != "" {
			events, _ := os.ReadFile(filepath.Join(p.cgroup, "memory.events"))
			p.oom.Store(statField(events, "oom_kill") > 0)
		}
		err = p.Kill()
		p.closed.Store(true)
		if !waitUntil(treeExitTimeout, func() bool { return len(p.members()) == 0 }) {
			err = errors.Join(err, errors.New("quedaron procesos sin cerrar"))
		}
		if p.cgroup != "" && !removeCgroup(p.cgroup) {
			err = errors.Join(err, errors.New("no se pudo borrar el cgroup de la instancia"))
		}
		err = errors.Join(err, p.stdin.Close())
	})
	return err
}

func exitCode(state *os.ProcessState) int {
	if ws, ok := state.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return state.ExitCode()
}

// TotalRAMMB devuelve la memoria física del equipo.
func TotalRAMMB() int { return meminfo("MemTotal:") }

// FreeRAMMB devuelve la memoria que queda para programas nuevos, o 0 si no se sabe.
func FreeRAMMB() int { return meminfo("MemAvailable:") }

func meminfo(field string) int {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == field {
			kb, _ := strconv.Atoi(f[1])
			return kb >> 10
		}
	}
	return 0
}
