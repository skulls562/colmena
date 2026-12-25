package isolate

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// helperArg activa el modo auxiliar que envía Ctrl+C a la consola de otro proceso. Tras «colmena update», la que
	// sigue abierta se lo pide al programa nuevo: no cambies ni el nombre ni lo que espera.
	helperArg     = "__colmena-ctrl-c"
	helperTimeout = 5 * time.Second

	cpuRateEnable  = 0x1
	cpuRateHardCap = 0x4
	maxTrackedPIDs = 1024
	// maxProcesses frena a un juego o un plugin que lanza procesos sin fin. Aquí no cuentan los hilos.
	maxProcesses = 512

	// Mensajes que el Job envía a su puerto de finalización.
	msgMemoryLimit = 10
	msgClosing     = ^uint32(0) // propio: despierta al vigilante para que termine

	// Al agotar la memoria, algunos programas se quedan congelados en vez de cerrarse.
	// Si en este plazo el árbol no usa CPU, se da por muerto.
	frozenGrace  = 5 * time.Second
	frozenMaxCPU = 20 * time.Millisecond
)

var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procAttachConsole        = kernel32.NewProc("AttachConsole")
	procFreeConsole          = kernel32.NewProc("FreeConsole")
	procSetCtrlHandler       = kernel32.NewProc("SetConsoleCtrlHandler")
	procGetProcessMemoryInfo = kernel32.NewProc("K32GetProcessMemoryInfo")
	procGlobalMemoryStatus   = kernel32.NewProc("GlobalMemoryStatusEx")
)

type jobIsolator struct {
	exe  string
	opts Options
}

// New crea el aislador del sistema: Job Objects.
func New(o Options) (Isolator, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("localizar el ejecutable: %w", err)
	}
	// Los hijos heredan si Ctrl+C está desactivado; si Colmena se lanzó así, los juegos
	// nunca recibirían el cierre limpio. Se reactiva y se ignora el fallo.
	_, _, _ = procSetCtrlHandler.Call(0, 0)
	return &jobIsolator{exe: exe, opts: o}, nil
}

func (*jobIsolator) Name() string { return "windows-job" }

// Confinement: un Job Object limita recursos, no archivos.
func (*jobIsolator) Confinement() Confinement { return Confinement{Level: LevelUnsupported} }

type jobProcess struct {
	*base
	exe string

	mu  sync.Mutex
	job windows.Handle // 0 tras Close

	port     windows.Handle // avisos del Job
	watching chan struct{}  // se cierra cuando el vigilante termina
	oom      atomic.Bool
}

func (i *jobIsolator) Start(spec Spec) (Process, error) {
	if err := i.opts.admit(i.Confinement()); err != nil {
		return nil, err
	}
	job, warnings, err := createJob(spec.Limits)
	if err != nil {
		return nil, err
	}
	// Se crea suspendido para meterlo en el Job antes de que pueda lanzar hijos que
	// escaparían. CREATE_NO_WINDOW le da una consola propia e invisible.
	b, err := launch(spec, &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW,
	})
	if err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	b.warnings = warnings
	port, err := notifyPort(job)
	if err == nil {
		err = adopt(job, b.cmd.Process)
	}
	if err != nil {
		_ = b.cmd.Process.Kill()
		b.reap()
		b.stdin.Close()
		b.output.Close()
		windows.CloseHandle(port)
		windows.CloseHandle(job)
		return nil, err
	}
	p := &jobProcess{base: b, exe: i.exe, job: job, port: port, watching: make(chan struct{})}
	go b.reap()
	go p.watch()
	return p, nil
}

// notifyPort crea el puerto donde el Job avisa, entre otras cosas, de que se agotó la
// memoria permitida.
func notifyPort(job windows.Handle) (windows.Handle, error) {
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
	if err != nil {
		return 0, fmt.Errorf("crear el puerto de avisos: %w", err)
	}
	info := struct{ key, port windows.Handle }{0, port}
	_, err = windows.SetInformationJobObject(job, windows.JobObjectAssociateCompletionPortInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err != nil {
		return port, fmt.Errorf("escuchar los avisos del Job Object: %w", err)
	}
	return port, nil
}

// watch atiende los avisos del Job hasta que Close lo despierta.
func (p *jobProcess) watch() {
	defer close(p.watching)
	for {
		var message uint32
		var key uintptr
		var overlapped *windows.Overlapped // en los avisos del Job es solo un número (el PID)
		err := windows.GetQueuedCompletionStatus(p.port, &message, &key, &overlapped, windows.INFINITE)
		if err != nil || message == msgClosing {
			return
		}
		if message == msgMemoryLimit && !p.oom.Swap(true) {
			go p.killIfFrozen()
		}
	}
}

func (p *jobProcess) killIfFrozen() {
	before, err := p.Usage()
	if err != nil {
		return
	}
	select {
	case <-p.done:
		return
	case <-time.After(frozenGrace):
	}
	after, err := p.Usage()
	if err == nil && after.CPUTime-before.CPUTime < frozenMaxCPU {
		_ = p.Kill()
		return
	}
	p.oom.Store(false) // sigue vivo: se vuelve a vigilar el próximo aviso
}

func (p *jobProcess) OutOfMemory() bool { return p.oom.Load() }

func createJob(limits Limits) (windows.Handle, []string, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("crear el Job Object: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	// Si Colmena muere, Windows cierra el Job y con él todos los procesos del juego.
	// Y si el juego falla, termina sin quedarse esperando en un cuadro de error.
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE |
		windows.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	info.BasicLimitInformation.ActiveProcessLimit = maxProcesses
	if limits.RAMMB > 0 {
		info.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		info.JobMemoryLimit = uintptr(limits.RAMMB) << 20
	}
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err != nil {
		windows.CloseHandle(job)
		return 0, nil, fmt.Errorf("aplicar los límites del Job Object: %w", err)
	}
	if limits.CPUPercent <= 0 || limits.CPUPercent >= 100 {
		return job, nil, nil
	}
	// CpuRate va en centésimas de punto porcentual del equipo entero.
	rate := struct{ flags, rate uint32 }{cpuRateEnable | cpuRateHardCap, uint32(limits.CPUPercent) * 100}
	_, err = windows.SetInformationJobObject(job, windows.JobObjectCpuRateControlInformation,
		uintptr(unsafe.Pointer(&rate)), uint32(unsafe.Sizeof(rate)))
	if err != nil {
		return job, []string{"Windows no permitió limitar la CPU de esta instancia: " + err.Error()}, nil
	}
	return job, nil, nil
}

// adopt mete el proceso suspendido en el Job y lo reanuda.
func adopt(job windows.Handle, p *os.Process) error {
	var assignErr error
	if err := p.WithHandle(func(h uintptr) {
		assignErr = windows.AssignProcessToJobObject(job, windows.Handle(h))
	}); err != nil {
		return fmt.Errorf("abrir el proceso: %w", err)
	}
	if assignErr != nil {
		return fmt.Errorf("asignar el proceso al Job Object: %w", assignErr)
	}
	return resume(uint32(p.Pid))
}

// resume reanuda los hilos de un proceso creado en suspensión (solo tiene uno).
func resume(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("listar hilos: %w", err)
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	resumed := false
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		if err := resumeThread(entry.ThreadID); err != nil {
			return err
		}
		resumed = true
	}
	if !resumed {
		return errors.New("no se encontró el hilo principal del proceso")
	}
	return nil
}

func resumeThread(id uint32) error {
	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, id)
	if err != nil {
		return fmt.Errorf("abrir el hilo principal: %w", err)
	}
	defer windows.CloseHandle(thread)
	if _, err := windows.ResumeThread(thread); err != nil {
		return fmt.Errorf("reanudar el proceso: %w", err)
	}
	return nil
}

// withJob ejecuta fn con el Job abierto, sin que Close lo cierre a la vez.
func (p *jobProcess) withJob(fn func(windows.Handle) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job == 0 {
		return errClosed
	}
	return fn(p.job)
}

// Interrupt envía Ctrl+C. Windows solo deja hacerlo a la consola propia, así que un
// proceso auxiliar (este mismo ejecutable) se conecta a la del juego y lo envía.
func (p *jobProcess) Interrupt() error {
	select {
	case <-p.done:
		return errClosed
	default:
	}
	cmd := exec.Command(p.exe, helperArg, strconv.Itoa(p.PID()))
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("lanzar el auxiliar de cierre: %w", err)
	}
	timer := time.AfterFunc(helperTimeout, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("enviar Ctrl+C: %w", err)
	}
	return nil
}

func (p *jobProcess) Kill() error {
	return p.withJob(func(job windows.Handle) error {
		return windows.TerminateJobObject(job, 1)
	})
}

type jobAccounting struct {
	TotalUserTime, TotalKernelTime           int64 // en unidades de 100 ns
	PeriodUserTime, PeriodKernelTime         int64
	PageFaults, Total, Active, TerminatedCnt uint32
}

func queryAccounting(job windows.Handle) (jobAccounting, error) {
	var info jobAccounting
	err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	return info, err
}

func (p *jobProcess) Usage() (Usage, error) {
	var u Usage
	err := p.withJob(func(job windows.Handle) error {
		info, err := queryAccounting(job)
		if err != nil {
			return err
		}
		u.CPUTime = time.Duration(info.TotalUserTime+info.TotalKernelTime) * 100
		pids, err := jobPIDs(job)
		if err != nil {
			return err
		}
		var bytes uint64
		for _, pid := range pids {
			bytes += workingSet(pid)
		}
		u.RAMMB = int(bytes >> 20)
		return nil
	})
	return u, err
}

func jobPIDs(job windows.Handle) ([]uint32, error) {
	var list struct {
		Assigned, Count uint32
		PIDs            [maxTrackedPIDs]uintptr
	}
	err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList,
		uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil)
	if err != nil && !errors.Is(err, windows.ERROR_MORE_DATA) {
		return nil, err
	}
	pids := make([]uint32, 0, list.Count)
	for _, pid := range list.PIDs[:min(list.Count, maxTrackedPIDs)] {
		pids = append(pids, uint32(pid))
	}
	return pids, nil
}

type processMemoryCounters struct {
	Size, PageFaults                                 uint32
	PeakWorkingSet, WorkingSet                       uintptr
	PeakPagedPool, PagedPool, PeakNonPaged, NonPaged uintptr
	PagefileUsage, PeakPagefileUsage                 uintptr
}

// workingSet devuelve la memoria física de un proceso, o 0 si ya terminó.
func workingSet(pid uint32) uint64 {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(h)
	c := processMemoryCounters{Size: uint32(unsafe.Sizeof(processMemoryCounters{}))}
	if ok, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.Size)); ok == 0 {
		return 0
	}
	return uint64(c.WorkingSet)
}

func (p *jobProcess) Close() error {
	var err error
	p.closeOnce.Do(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		err = windows.TerminateJobObject(p.job, 1)
		gone := waitUntil(treeExitTimeout, func() bool {
			info, qerr := queryAccounting(p.job)
			return qerr != nil || info.Active == 0
		})
		if !gone {
			err = errors.Join(err, errors.New("quedaron procesos sin cerrar"))
		}
		err = errors.Join(err, windows.PostQueuedCompletionStatus(p.port, msgClosing, 0, nil))
		<-p.watching
		err = errors.Join(err, windows.CloseHandle(p.port), windows.CloseHandle(p.job), p.stdin.Close())
		p.job = 0
	})
	return err
}

func exitCode(state *os.ProcessState) int { return state.ExitCode() }

// MaybeRunHelper atiende el modo auxiliar de Ctrl+C y termina el proceso. Debe
// llamarse al principio de main (y de TestMain en las pruebas).
func MaybeRunHelper() {
	if len(os.Args) != 3 || os.Args[1] != helperArg {
		return
	}
	pid, err := strconv.ParseUint(os.Args[2], 10, 32)
	if err != nil {
		os.Exit(2)
	}
	if err := sendCtrlC(uint32(pid)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func sendCtrlC(pid uint32) error {
	runtime.LockOSThread()
	_, _, _ = procFreeConsole.Call() // falla si no hay consola: es lo esperado
	if ok, _, err := procAttachConsole.Call(uintptr(pid)); ok == 0 {
		return fmt.Errorf("conectar a la consola del juego: %w", err)
	}
	// El auxiliar comparte la consola: debe ignorar el Ctrl+C que él mismo envía.
	if ok, _, err := procSetCtrlHandler.Call(0, 1); ok == 0 {
		return fmt.Errorf("ignorar Ctrl+C en el auxiliar: %w", err)
	}
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_C_EVENT, 0); err != nil {
		return fmt.Errorf("enviar Ctrl+C: %w", err)
	}
	return nil
}

// TotalRAMMB devuelve la memoria física del equipo.
func TotalRAMMB() int { total, _ := physicalMemory(); return total }

// FreeRAMMB devuelve la memoria que queda para programas nuevos, o 0 si no se sabe.
func FreeRAMMB() int { _, free := physicalMemory(); return free }

func physicalMemory() (total, free int) {
	status := struct {
		Length, Load                                                        uint32
		TotalPhys, AvailPhys, TotalPage, AvailPage, TotalVirt, AvailVirt, X uint64
	}{}
	status.Length = uint32(unsafe.Sizeof(status))
	if ok, _, _ := procGlobalMemoryStatus.Call(uintptr(unsafe.Pointer(&status))); ok == 0 {
		return 0, 0
	}
	return int(status.TotalPhys >> 20), int(status.AvailPhys >> 20)
}
