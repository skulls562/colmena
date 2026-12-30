package instance

import (
	"context"
	"fmt"
	"io"
	"math"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
)

const (
	commandQueue = 32
	maxPlayers   = 2000
	drainTimeout = 3 * time.Second
	// stableAfter es el tiempo en marcha que borra la cuenta de reintentos.
	stableAfter = 5 * time.Minute
)

// run es una ejecución de una instancia, desde que se lanza hasta que termina.
type run struct {
	proc     isolate.Process
	parser   *console.Parser
	stop     template.Stop
	commands chan string
	done     chan struct{} // se cierra cuando la instancia ya reflejó el final
	gate     Gate          // con la que se encendió
	release  func()        // cierra el paso de los jugadores; nunca nil

	// Protegidos por Instance.mu.
	stopRequested bool
	restart       bool // volver a encender al terminar
	players       []string
	reported      *int // jugadores según el propio juego, si lo dice
	playersMax    int
	emptySince    time.Time // desde cuándo no hay nadie, para apagar por inactividad
	metrics       *console.Metrics
	question      *question // pregunta callada en marcha (ver Ask), nil si no hay
}

// start enciende la instancia. manual distingue a una persona de un reintento.
func (i *Instance) start(manual bool) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.startLocked(manual)
}

func (i *Instance) startLocked(manual bool) error {
	switch {
	case i.deleted:
		return errNotFound
	case i.m.closing.Load():
		return conflict("Colmena se está cerrando")
	case i.run != nil:
		return conflict("la instancia ya está encendida")
	case i.cfg.Install.Status != InstallReady:
		return conflict("la instalación no está lista")
	case i.broken != "":
		return conflict("%s", i.broken)
	case i.exclusive != "":
		return conflict("%s", i.exclusive)
	}
	if err := i.reachable(); err != nil {
		return err
	}
	if asked, err := i.waiting(manual); asked {
		return err
	}
	i.cancelRetry()
	if manual {
		i.attempt = 0
		i.setOff(false)
	}
	return i.launch()
}

// launch lanza el proceso. Llamar con mu y sin proceso en marcha.
func (i *Instance) launch() error {
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if _, err := i.m.account(ctx, i.owner); err != nil {
		return err // no llegó a intentarse: sigue como estaba
	}
	i.asking, i.refused = false, nil
	i.unsleep() // el puerto tiene que quedar libre
	i.lastError, i.lastErrorCode, i.lastErrorParams, i.exitCode, i.warnings = "", "", nil, nil, nil
	i.setState(StateStarting)
	r, err := i.spawn()
	if err != nil {
		rawErr := i.redactor.Replace(err.Error())
		i.lastError = i.redactor.Replace("no se pudo encender: " + err.Error())
		i.lastErrorCode, i.lastErrorParams = "instance.err.start_failed", map[string]string{"error": rawErr}
		i.system(i.lastError)
		i.setState(StateCrashed)
		i.m.notify(Event{Instance: i.id, Kind: EventCrashed, Text: i.lastError})
		i.scheduleRetry()
		return conflict("%s", i.lastError)
	}
	now := time.Now().UTC()
	i.run, i.startedAt, i.warnings = r, &now, r.proc.Warnings()
	for _, w := range i.warnings {
		i.system(w)
	}
	if i.tpl.Patterns().Ready == nil {
		i.ready()
	}
	i.m.running.Go(func() { i.supervise(r) })
	return nil
}

func (i *Instance) spawn() (*run, error) {
	start, ok := i.tpl.StartFor(runtime.GOOS)
	if !ok {
		return nil, fmt.Errorf("la plantilla no funciona en %s", runtime.GOOS)
	}
	ctx := i.launchContext()
	if err := install.WriteOnStart(i.dir, i.tpl, ctx); err != nil {
		return nil, err
	}
	spec, command, err := i.launchSpec(ctx, start)
	if err != nil {
		return nil, err
	}
	if command.Listen != i.cfg.Listen {
		cfg := i.cfg
		cfg.Listen = command.Listen
		saving, cancel := context.WithTimeout(context.Background(), storeTimeout)
		defer cancel()
		if err := i.m.save(saving, i, cfg, i.updatedAt); err != nil {
			return nil, err
		}
		i.cfg = cfg
	}
	release, err := i.openDoor(command)
	if err != nil {
		return nil, err
	}
	proc, err := i.m.opts.Isolator.Start(spec)
	if err != nil {
		release()
		return nil, err
	}
	r := &run{
		gate: Gate{On: i.cfg.Gate.On, Port: i.cfg.Gate.Port, RealIP: command.RealIP}, release: release,
		proc: proc, parser: console.NewParser(i.tpl.Patterns()), stop: i.tpl.Stop,
		commands: make(chan string, commandQueue), done: make(chan struct{}),
	}
	if text, err := i.tpl.Expand(i.tpl.Console.MaxPlayers, ctx); err == nil {
		_, _ = fmt.Sscan(text, &r.playersMax) // vacío o no numérico: se queda en 0
	}
	return r, nil
}

// supervise acompaña al proceso hasta el final. Es la única goroutine que cierra r.done.
func (i *Instance) supervise(r *run) {
	exited := make(chan struct{})
	drained := make(chan struct{})
	var helpers sync.WaitGroup
	go func() {
		defer close(drained)
		defer r.proc.Output().Close()
		if err := console.ReadLines(r.proc.Output(), func(line string, whole bool) { i.onLine(r, line, whole) }); err != nil {
			i.m.log.Debug("salida de consola cortada", "instance", i.id, "error", err)
		}
	}()
	go writeCommands(r, exited)
	helpers.Go(func() { i.sample(r, exited) })

	code := r.proc.Wait()
	close(exited)
	if err := r.proc.Close(); err != nil {
		i.m.log.Error("cerrar el árbol de procesos", "instance", i.id, "error", err)
	}
	select {
	case <-drained:
	case <-time.After(drainTimeout):
		i.m.log.Warn("la consola no terminó a tiempo", "instance", i.id)
	}
	helpers.Wait()
	i.onExit(r, code)
	close(r.done)
}

func writeCommands(r *run, exited <-chan struct{}) {
	for {
		select {
		case <-exited:
			return
		case text := <-r.commands:
			if _, err := io.WriteString(r.proc.Stdin(), text+"\n"); err != nil {
				return
			}
		}
	}
}

func (i *Instance) onLine(r *run, text string, whole bool) {
	facts := r.parser.Parse(text, whole)
	i.mu.Lock()
	defer i.mu.Unlock()
	if whole && facts.Level != console.LevelChat && r.question.answered(text) {
		return // es para Colmena: enseñarla llenaría la consola de respuestas que nadie pidió
	}
	line := i.redactor.Replace(text)
	i.hub.PublishLine(console.Line{TS: time.Now().UnixMilli(), Level: facts.Level, Text: line, Whole: whole})
	if facts.Level != console.LevelChat && whole {
		// Lo que escribe un jugador no puede disparar tareas.
		i.m.notify(Event{Instance: i.id, Kind: EventLine, Text: line})
	}
	if facts.Ready && i.state == StateStarting {
		i.ready()
	}
	if facts.Join != "" {
		i.m.notify(Event{Instance: i.id, Kind: EventJoin, Player: facts.Join, Text: line})
	}
	if facts.Leave != "" {
		i.m.notify(Event{Instance: i.id, Kind: EventLeave, Player: facts.Leave, Text: line})
	}
	if facts.Join != "" && !slices.Contains(r.players, facts.Join) && len(r.players) < maxPlayers {
		r.players = append(slices.Clone(r.players), facts.Join)
		r.reported = nil
	}
	if facts.Leave != "" {
		r.players = slices.DeleteFunc(slices.Clone(r.players), func(p string) bool { return p == facts.Leave })
		r.reported = nil
	}
	if facts.Players != nil {
		r.reported = facts.Players
	}
	if facts.PlayersMax != nil {
		r.playersMax = *facts.PlayersMax
	}
}

// sample mide el consumo mientras el proceso vive, lo publica y guarda una media por
// periodo.
func (i *Instance) sample(r *run, exited <-chan struct{}) {
	tick := time.NewTicker(i.m.opts.SampleEvery)
	defer tick.Stop()
	acc := accumulator{every: i.m.opts.StoreEvery, save: func(p store.MetricPoint) { i.m.saveMetric(i.id, p) }}
	defer acc.flush()
	last, lastAt := isolate.Usage{}, time.Now()
	for {
		select {
		case <-exited:
			return
		case <-tick.C:
		}
		usage, err := r.proc.Usage()
		if err != nil {
			continue // el proceso está terminando
		}
		now := time.Now()
		m := i.publishMetrics(r, cpuPercent(usage.CPUTime-last.CPUTime, now.Sub(lastAt)), usage.RAMMB)
		last, lastAt = usage, now
		acc.add(now, m)
	}
}

func (i *Instance) publishMetrics(r *run, cpu float64, ramMB int) console.Metrics {
	i.mu.Lock()
	defer i.mu.Unlock()
	m := console.Metrics{CPU: cpu, RAMMB: ramMB, RAMMaxMB: i.cfg.Limits.RAMMB, Players: len(r.players), PlayersMax: r.playersMax}
	if m.RAMMaxMB == 0 {
		m.RAMMaxMB = i.m.totalRAM
	}
	if r.reported != nil {
		m.Players = *r.reported
	}
	r.metrics = &m
	i.stopIfEmpty(r, m.Players, time.Now())
	i.hub.PublishMetrics(&m)
	return m
}

// cpuPercent expresa el tiempo de CPU usado como porcentaje del equipo entero.
func cpuPercent(used, elapsed time.Duration) float64 {
	if elapsed <= 0 || used <= 0 {
		return 0
	}
	percent := 100 * float64(used) / float64(elapsed) / float64(runtime.NumCPU())
	return math.Round(min(percent, 100)*10) / 10
}

// accumulator promedia muestras en periodos alineados al reloj.
type accumulator struct {
	every  time.Duration
	save   func(store.MetricPoint)
	bucket time.Time
	n      int
	cpu    float64
	ram    int
	people int
}

func (a *accumulator) add(now time.Time, m console.Metrics) {
	bucket := now.Truncate(a.every)
	if !bucket.Equal(a.bucket) {
		a.flush()
		a.bucket = bucket
	}
	a.n++
	a.cpu += m.CPU
	a.ram += m.RAMMB
	a.people = max(a.people, m.Players)
}

func (a *accumulator) flush() {
	if a.n == 0 {
		return
	}
	a.save(store.MetricPoint{
		TS: a.bucket.UnixMilli(), CPU: math.Round(a.cpu/float64(a.n)*10) / 10, RAMMB: a.ram / a.n, Players: a.people,
	})
	a.n, a.cpu, a.ram, a.people = 0, 0, 0, 0
}

// onExit refleja el final del proceso y decide si se vuelve a encender.
func (i *Instance) onExit(r *run, code int) {
	i.mu.Lock()
	defer i.mu.Unlock()
	r.release()
	i.run, i.exitCode = nil, &code
	i.hub.PublishMetrics(nil)
	if time.Since(*i.startedAt) >= stableAfter {
		i.attempt = 0
	}
	i.startedAt = nil
	switch {
	case r.stopRequested:
		i.setState(StateStopped)
	case r.proc.OutOfMemory():
		i.crashCoded("se cerró porque agotó su límite de memoria", "instance.err.oom", nil)
	case code != 0:
		i.crashCoded(fmt.Sprintf("se cerró de forma inesperada (código %d)", code), "instance.err.unexpected_exit", map[string]string{"code": strconv.Itoa(code)})
	default:
		i.system("El servidor se cerró solo")
		i.setState(StateStopped)
	}
	if r.restart && !i.m.closing.Load() && i.exclusive == "" {
		if err := i.launch(); err != nil {
			i.m.log.Warn("reinicio fallido", "instance", i.id, "error", err)
		}
		return
	}
	if i.state == StateCrashed {
		i.m.notify(Event{Instance: i.id, Kind: EventCrashed, Text: i.lastError})
		i.scheduleRetry()
		return
	}
	i.m.notify(Event{Instance: i.id, Kind: EventStopped})
	i.resleep()
}

// ready marca que el juego ya acepta jugadores. Llamar con mu.
func (i *Instance) ready() {
	i.setState(StateRunning)
	i.m.notify(Event{Instance: i.id, Kind: EventReady})
}

func (i *Instance) crash(reason string) { i.crashCoded(reason, "", nil) }

func (i *Instance) crashCoded(reason, code string, params map[string]string) {
	i.lastError, i.lastErrorCode, i.lastErrorParams = reason, code, params
	i.system("El servidor " + reason)
	i.setState(StateCrashed)
}

// scheduleRetry programa un reintento si la política lo permite. Llamar con mu.
func (i *Instance) scheduleRetry() {
	policy := i.cfg.Restart
	if !policy.Enabled || i.m.closing.Load() {
		return
	}
	if i.attempt >= policy.MaxAttempts {
		i.system(fmt.Sprintf("Se agotaron los %d reintentos", policy.MaxAttempts))
		return
	}
	i.attempt++
	delay := time.Duration(policy.DelayS) * i.m.opts.Second
	i.system(fmt.Sprintf("Reintento %d de %d en %d s", i.attempt, policy.MaxAttempts, policy.DelayS))
	var timer Timer
	timer = i.m.opts.AfterFunc(delay, func() {
		i.mu.Lock()
		defer i.mu.Unlock()
		if i.retry != timer {
			return // se canceló cuando el temporizador ya había saltado
		}
		if err := i.startLocked(false); err != nil {
			i.m.log.Info("reintento no realizado", "instance", i.id, "error", err)
		}
	})
	i.retry = timer
}

func (i *Instance) cancelRetry() bool {
	if i.retry == nil {
		return false
	}
	i.retry.Stop()
	i.retry = nil
	return true
}

// requestStop pide la parada limpia; si no llega a tiempo, fuerza el cierre.
func (i *Instance) requestStop(restart bool) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.requestStopLocked(restart)
}

func (i *Instance) requestStopLocked(restart bool) error {
	if i.deleted {
		return errNotFound
	}
	r := i.run
	if r == nil {
		if i.cancelRetry() {
			i.setState(StateStopped)
			i.resleep()
			return nil
		}
		return conflict("la instancia ya está apagada")
	}
	if i.state == StateStopping {
		// Ya se está apagando: solo cambia lo que pasará después.
		r.restart = restart
		return nil
	}
	r.stopRequested, r.restart = true, restart
	i.setState(StateStopping)
	i.m.running.Go(func() { i.stopOrKill(r) })
	return nil
}

func (i *Instance) stopOrKill(r *run) {
	if r.stop.Signal != "" {
		if err := r.proc.Interrupt(); err != nil {
			i.m.log.Warn("no se pudo enviar la señal de cierre", "instance", i.id, "error", err)
		}
	} else {
		select {
		case r.commands <- r.stop.Command:
		default: // el juego no lee su consola: solo queda esperar y forzar
		}
	}
	select {
	case <-r.done:
		return
	case <-time.After(time.Duration(r.stop.TimeoutS) * i.m.opts.Second):
	}
	i.system("No se cerró a tiempo; se fuerza el cierre")
	i.forceKill(r)
}

func (i *Instance) forceKill(r *run) {
	select {
	case <-r.done:
		return
	default:
	}
	if err := r.proc.Kill(); err != nil {
		i.m.log.Warn("forzar el cierre", "instance", i.id, "error", err)
	}
}

func (i *Instance) kill() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.deleted {
		return errNotFound
	}
	r := i.run
	if r == nil {
		if i.cancelRetry() {
			i.setOff(true)
			i.setState(StateStopped)
			i.resleep()
			return nil
		}
		return conflict("la instancia ya está apagada")
	}
	i.setOff(true)
	r.stopRequested, r.restart = true, false
	if i.state != StateStopping {
		i.setState(StateStopping)
	}
	i.system("Cierre forzado")
	i.m.running.Go(func() { i.forceKill(r) })
	return nil
}

func (i *Instance) restart() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.run != nil {
		return i.requestStopLocked(true)
	}
	return i.startLocked(true)
}

// command envía una línea a la consola del juego.
func (i *Instance) command(text string) error {
	text, err := cleanCommand(text)
	if err != nil {
		return err
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.run == nil || (i.state != StateRunning && i.state != StateStarting) {
		return conflict("la instancia no está encendida")
	}
	select {
	case i.run.commands <- text:
	default:
		return conflict("el juego no está atendiendo su consola")
	}
	i.hub.PublishLine(console.Line{TS: time.Now().UnixMilli(), Level: console.LevelCommand, Text: i.redactor.Replace(text)})
	return nil
}
