package doctor

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/props"
)

// watcher vigila una instancia. Una sola goroutine lo mueve; los métodos públicos que lee la API
// toman mu.
type watcher struct {
	d      *Doctor
	id     string
	inst   Instance
	parser *console.Parser

	mu    sync.Mutex
	book  *book
	phase string
	// ready indica que ya se suscribió a la consola (lo usan las pruebas).
	ready bool

	// Solo los toca la goroutine de run.
	lastTS      int64
	seenReports map[string]bool
	// loading es el mod que se estaba cargando, si lo último fue un error suyo.
	loading string
	// quietUntil es hasta cuándo no se apuntan errores sin regla: justo después de uno que sí se conoce
	// vienen sus volcados y trazas, que son lo mismo y no deben llenar la lista.
	quietUntil time.Time

	// Autoencendido, bajo mu.
	attempts   []time.Time
	gaveUp     bool
	lastAt     *time.Time
	restarting bool // hay un intento en marcha: dos caídas seguidas no lo repiten
}

func newWatcher(d *Doctor, inst Instance) *watcher {
	return &watcher{
		d: d, id: inst.ID(), inst: inst, parser: console.NewParser(inst.Template().Patterns()),
		book: newBook(nil), phase: players.PhaseStopped, seenReports: map[string]bool{},
	}
}

func (w *watcher) now() time.Time { return w.d.opts.Now() }

func (w *watcher) run(ctx context.Context) {
	defer w.d.forget(w.id, w)
	w.loadDismissed(ctx)
	tick := time.NewTicker(w.d.opts.Poll)
	defer tick.Stop()
	for first := true; ctx.Err() == nil; first = false {
		events, sub := w.inst.Subscribe(backlog)
		w.replay(events, first)
		w.mu.Lock()
		w.ready = true
		w.mu.Unlock()
		if !w.consume(ctx, sub, tick.C) {
			sub.Cancel()
			return
		}
		sub.Cancel()
	}
}

// consume atiende eventos hasta que se acabe la vigilancia (false) o la consola corte la suscripción
// por ir lenta (true: hay que volver a suscribirse).
func (w *watcher) consume(ctx context.Context, sub *console.Subscription, poll <-chan time.Time) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-poll:
			w.poll()
		case e, ok := <-sub.C:
			if !ok {
				return !sub.Removed()
			}
			w.handle(e, false)
		}
	}
}

// replay procesa lo que la consola ya tenía al suscribirse. Al volver a suscribirse, las líneas que
// ya se vieron no se cuentan otra vez, y el estado de ahora no se trata como una caída que acaba de pasar.
func (w *watcher) replay(events []console.Event, first bool) {
	game := 0
	for _, e := range events {
		switch e.Type {
		case console.EventState:
			w.setPhase(e.State)
		case console.EventLine:
			if e.Line == nil || (w.lastTS != 0 && e.TS <= w.lastTS) {
				continue
			}
			if gameLevel(e.Level) {
				game++
			}
			w.handle(e, true)
		}
	}
	if first && game == 0 {
		w.scanPastRun()
	}
}

func gameLevel(level string) bool {
	return level != console.LevelCommand && level != console.LevelSystem && level != console.LevelChat
}

func (w *watcher) setPhase(state string) {
	w.mu.Lock()
	w.phase = state
	w.mu.Unlock()
}

// handle procesa un evento de la consola. replayed es true si viene de lo que ya había.
func (w *watcher) handle(e console.Event, replayed bool) {
	switch {
	case e.Type == console.EventLine && e.Line != nil:
		w.lastTS = max(w.lastTS, e.TS)
		w.onLine(*e.Line)
	case e.Type == console.EventState:
		w.onState(e.State, replayed)
	}
}

func (w *watcher) onLine(l console.Line) {
	// Una línea a la que le falta el principio (muy larga, o reescrita) no se interpreta: un jugador
	// podría fabricar así algo que parezca del servidor.
	if !l.Whole {
		return
	}
	at := time.UnixMilli(l.TS)
	if gameLevel(l.Level) {
		facts := w.parser.Parse(l.Text, true)
		if facts.Join != "" || facts.Leave != "" {
			for _, s := range w.d.opts.Sinks {
				s.Observe(w.id, at, facts)
			}
		}
	}
	if line, ok := classify(l.Level, l.Text); ok {
		w.feed(line, at, SourceConsole)
	}
}

// feed aplica las reglas a una línea y anota el incidente que corresponda.
func (w *watcher) feed(l Line, at time.Time, source string) {
	w.loading = loadingMod(l, w.loading)
	for i := range rules {
		r := &rules[i]
		vars, ok := r.match(l)
		if !ok {
			continue
		}
		if r.id == "client_mod" && w.loading != "" {
			vars["who"] = ": " + w.loading
		}
		key := r.id
		if r.keyVar != "" {
			key += ":" + strings.ToLower(vars[r.keyVar])
		}
		w.mu.Lock()
		w.book.add(r.id, key, vars, evidence(l.Text), at, source, false)
		w.mu.Unlock()
		w.quietUntil = at.Add(quietFor)
		return
	}
	if l.Framed && l.Level == console.LevelError && at.After(w.quietUntil) && !decoration(l.Body) {
		w.mu.Lock()
		w.book.add(generic.id, generic.id+":"+normalize(l.Body), nil, evidence(l.Text), at, source, false)
		w.mu.Unlock()
	}
}

// maxSeen es cuántos informes se recuerdan haber leído.
const maxSeen = 1000

// quietFor es lo que dura el silencio de errores sin regla tras uno conocido.
const quietFor = 10 * time.Second

// decoration es una línea que solo adorna (separadores, o continuación con sangría de otra anterior).
func decoration(body string) bool {
	return body == "" || body[0] == ' ' || body[0] == '\t' || strings.Trim(body, "-=*#_ ") == ""
}

func (w *watcher) onState(state string, replayed bool) {
	now := w.now()
	w.setPhase(state)
	switch state {
	case string(instance.StateStopped), string(instance.StateCrashed):
		for _, s := range w.d.opts.Sinks {
			s.Closed(w.id, now)
		}
	}
	if state == string(instance.StateCrashed) && !replayed {
		w.crashed(now)
	}
}

// crashed anota la caída y, si la persona lo pidió, prepara el autoencendido. Se llama por el
// estado de la instancia que Colmena mide, nunca por el texto de la consola.
func (w *watcher) crashed(now time.Time) {
	reason := players.Sanitize(w.inst.View().LastError, 120)
	if reason == "" {
		reason = "sin motivo conocido"
	}
	w.mu.Lock()
	w.book.add("crashed", "crashed", map[string]string{"reason": reason}, "", now, SourceState, false)
	w.mu.Unlock()
	w.scheduleRestart(now)
}

// poll mira lo que no llega por la consola: informes de fallo, archivos de gente y el registro.
func (w *watcher) poll() {
	if len(w.seenReports) > maxSeen {
		w.seenReports = map[string]bool{} // un juego que reescribe sus informes no debe hacer crecer esto sin fin
	}
	root, err := os.OpenRoot(w.inst.Dir())
	if err != nil {
		return
	}
	defer root.Close()
	now := w.now()
	for _, r := range readCrashReports(root, w.seenReports, now) {
		// Lo que dice un informe puede llevar direcciones (una conexión que falló): se quitan como en los ejemplos.
		vars := map[string]string{"file": r.file, "description": evidence(r.description), "exception": evidence(r.exception)}
		w.mu.Lock()
		w.book.add("crash_report", "crash_report:"+r.file, vars, evidence(strings.TrimSpace(r.description+" "+r.exception)), r.modified, SourceCrashReport, false)
		w.mu.Unlock()
	}
	for _, r := range readHsErr(root, w.seenReports, now) {
		w.mu.Lock()
		w.book.add("jvm_crash", "jvm_crash:"+r.file, map[string]string{"file": r.file}, "", r.modified, SourceCrashReport, false)
		w.mu.Unlock()
	}
	w.checkWhitelist(root)
}

// checkWhitelist avisa mientras la lista blanca esté encendida y vacía.
func (w *watcher) checkWhitelist(root *os.Root) {
	w.mu.Lock()
	running := w.phase == players.PhaseRunning
	w.mu.Unlock()
	if !running {
		return
	}
	lists := players.ReadLists(root)
	w.mu.Lock()
	defer w.mu.Unlock()
	if lists.WhitelistEnabled && len(lists.Whitelist) == 0 {
		if w.book.recs[incidentID("whitelist_empty", "whitelist_empty")] == nil {
			w.book.add("whitelist_empty", "whitelist_empty", nil, "", w.now(), SourceState, true)
		}
		return
	}
	w.book.resolve("whitelist_empty", "whitelist_empty")
}

// scanPastRun lee lo que dejó la vez anterior: el registro del juego y sus informes de fallo.
func (w *watcher) scanPastRun() {
	root, err := os.OpenRoot(w.inst.Dir())
	if err != nil {
		return
	}
	defer root.Close()
	lines, modified, err := readLatestLog(root, w.inst.Template().Patterns())
	if err != nil {
		return
	}
	for _, l := range lines {
		if line, ok := classify(l.level, l.text); ok {
			w.feed(line, modified, SourceLog)
		}
	}
	w.poll()
}

// fixEnv reúne lo que hace falta para proponer arreglos con números buenos.
func (w *watcher) fixEnv() FixEnv {
	view := w.inst.View()
	env := FixEnv{Phase: string(view.State)}
	if params, err := w.inst.ProviderParams(); err == nil {
		env.RAMMB, _ = strconv.Atoi(params["ram_mb"])
		env.Port, _ = strconv.Atoi(params["port"])
	}
	if w.d.opts.HostRAMMB != nil {
		env.HostRAMMB = w.d.opts.HostRAMMB()
	} else {
		env.HostRAMMB = isolate.TotalRAMMB()
	}
	if root, err := os.OpenRoot(w.inst.Dir()); err == nil {
		defer root.Close()
		lists := players.ReadLists(root)
		env.OfflineMode = lists.OfflineMode
		if data, err := readHead(root, props.FileName, 1<<20); err == nil {
			if v, ok := props.Parse(data).Get("view-distance"); ok {
				env.ViewDistance, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
	}
	return env
}

func (w *watcher) snapshot() []Incident {
	env := w.fixEnv()
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.book.snapshot(env)
}

func (w *watcher) evidence(incident string) (Evidence, error) {
	env := w.fixEnv()
	w.mu.Lock()
	r := w.book.recs[incident]
	var inc Incident
	file := ""
	if r != nil {
		inc = render(r, env)
		file = r.vars["file"]
	}
	w.mu.Unlock()
	if r == nil {
		return Evidence{}, ErrNoIncident
	}
	ev := Evidence{Instance: w.id, Incident: inc, Lines: inc.Examples}
	if inc.Rule == "crash_report" {
		ev.Report = w.excerpt(file)
	}
	if params, err := w.inst.ProviderParams(); err == nil {
		ev.Software, ev.Version = params["software"], params["mc_version"]
	}
	return ev, nil
}

func dismissedKey(id string) string { return "mc.incidents." + id }

func (w *watcher) loadDismissed(ctx context.Context) {
	if w.d.opts.Settings == nil {
		return
	}
	text, err := w.d.opts.Settings.Setting(ctx, dismissedKey(w.id))
	if err != nil || text == "" {
		return
	}
	var m map[string]int64
	if json.Unmarshal([]byte(text), &m) == nil {
		w.mu.Lock()
		w.book = newBook(m)
		w.mu.Unlock()
	}
}

func (w *watcher) dismiss(ctx context.Context, incident string) error {
	w.mu.Lock()
	if !w.book.dismiss(incident) {
		w.mu.Unlock()
		return ErrNoIncident
	}
	data, err := json.Marshal(w.book.dismissed)
	w.mu.Unlock()
	if err != nil || w.d.opts.Settings == nil {
		return err
	}
	return w.d.opts.Settings.SetSetting(ctx, dismissedKey(w.id), string(data))
}
