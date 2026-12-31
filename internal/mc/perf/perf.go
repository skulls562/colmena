// Package perf mide cómo va un servidor de Minecraft con spark y lo resume en español: TPS, lo que tarda cada
// ciclo, CPU, memoria y pausas de Java. Sin spark da lo que Colmena ya sabe por su cuenta.
//
// Todo se queda en el equipo: el perfil se guarda en un archivo de la instancia. Subirlo a la web de spark,
// que lo hace público para quien tenga el enlace, solo pasa si alguien lo pide y acepta el aviso (UploadNotice).
package perf

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/tick"
	"github.com/skulls562/colmena/internal/mc/updates"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/task"
)

const (
	// TaskKind es la clase de la tarea que mide.
	TaskKind = "minecraft.profile"
	// MinSeconds, MaxSeconds y DefaultSeconds acotan lo que dura una medida.
	MinSeconds, MaxSeconds, DefaultSeconds = 10, 120, 30

	sparkID   = "l6YH9Als" // en Modrinth
	sparkName = "spark"
	// bundledSince es la versión desde la que Paper y sus derivados llevan spark dentro.
	bundledSince = "1.21"
	keepReports  = 5

	// UploadNotice es lo que hay que aceptar para subir un perfil.
	UploadNotice = "El perfil se sube a spark.lucko.me, un servicio ajeno a Colmena. Lleva la lista de plugins o mods, la versión, la memoria y el sistema del equipo, los ajustes del servidor y en qué gasta el tiempo; lo ve cualquiera que tenga el enlace y Colmena no puede borrarlo."
)

// Cómo está spark en un servidor.
const (
	SparkBundled     = "bundled"     // viene dentro
	SparkInstalled   = "installed"   // está puesto
	SparkMissing     = "missing"     // se puede instalar
	SparkUnavailable = "unavailable" // no hay para este servidor
)

// CodedText identifica un aviso o consejo para mostrarlo en otro idioma.
type CodedText struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
}

// Report es una medida terminada. Su JSON es parte del contrato de la API.
type Report struct {
	ID string `json:"id"`
	// Source es spark o colmena, si se midió sin él.
	Source  string    `json:"source"`
	At      time.Time `json:"at"`
	Seconds int       `json:"seconds"`
	User    string    `json:"user"`
	Numbers
	Players int `json:"players"`
	// State es ok, warn o bad.
	State       string            `json:"state"`
	Title       string            `json:"title"`
	TitleCode   string            `json:"title_code,omitempty"`
	TitleParams map[string]string `json:"title_params,omitempty"`
	Advice      []string          `json:"advice"`
	AdviceCodes []CodedText       `json:"advice_codes,omitempty"`
	// Incidents son los avisos de rendimiento del doctor durante la medida.
	Incidents     []string `json:"incidents"`
	IncidentRules []string `json:"incident_rules,omitempty"`
	// File es el perfil guardado en la instancia y Link, dónde se subió, si se pidió.
	File string `json:"file"`
	Link string `json:"link"`
}

// Status es lo que se sabe del rendimiento de un servidor.
type Status struct {
	Spark string `json:"spark"`
	// Note explica Spark.
	Note       string            `json:"note"`
	NoteCode   string            `json:"note_code,omitempty"`
	NoteParams map[string]string `json:"note_params,omitempty"`
	Online     bool              `json:"online"`
	TPS        *float64          `json:"tps"`
	MSPT       *float64          `json:"mspt"`
	Reports    []Report          `json:"reports"`
	// UploadNotice hay que enseñarlo antes de pedir una medida con share.
	UploadNotice string `json:"upload_notice"`
}

// Settings guarda las medidas. Es store.Store.
type Settings interface {
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Options configura un Service.
type Options struct {
	Settings  Settings
	Tasks     *task.Runner
	Content   *content.Service
	Updates   *updates.Engine
	Ticks     *tick.Sampler
	Incidents func(id string) []doctor.Incident
	Audit     func(user, action, target, detail string, err error)
	Log       *slog.Logger

	// Second es la unidad de lo que dura una medida; solo se cambia en pruebas.
	Second time.Duration
}

// Service mide el rendimiento.
type Service struct{ Options }

// New crea un Service.
func New(o Options) *Service {
	o.Second = cmp.Or(o.Second, time.Second)
	if o.Incidents == nil {
		o.Incidents = func(string) []doctor.Incident { return nil }
	}
	if o.Audit == nil {
		o.Audit = func(string, string, string, string, error) {}
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{o}
}

func key(id string) string { return "mc.performance." + id }

func (s *Service) reports(ctx context.Context, id string) ([]Report, error) {
	text, err := s.Settings.Setting(ctx, key(id))
	if err != nil || text == "" {
		return []Report{}, err
	}
	out := []Report{}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return nil, fmt.Errorf("leer las medidas: %w", err)
	}
	return out, nil
}

// keep guarda una medida y olvida las viejas, con su archivo.
func (s *Service) keep(ctx context.Context, inst *instance.Instance, r Report) error {
	list, err := s.reports(ctx, inst.ID())
	if err != nil {
		s.Log.Warn("se descartan las medidas anteriores", "instance", inst.ID(), "error", err)
	}
	list = append([]Report{r}, list...)
	for _, old := range list[min(len(list), keepReports):] {
		s.drop(inst.Dir(), old.File)
	}
	data, err := json.Marshal(list[:min(len(list), keepReports)])
	if err != nil {
		return err
	}
	return s.Settings.SetSetting(ctx, key(inst.ID()), string(data))
}

func (s *Service) drop(dir, name string) {
	clean, ok := cleanProfile(name)
	if !ok {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	_ = root.Remove(clean) // si ya no está, mejor
}

// spark dice cómo está spark en un servidor.
func (s *Service) spark(ctx context.Context, dir string) (state, note, code string, params map[string]string, err error) {
	now, err := server.Installation(dir)
	if err != nil {
		return "", "", "", nil, fault.Conflict("%v", err)
	}
	sw, _ := versions.Find(now.Software)
	switch {
	case sw.Kind == versions.KindVanilla:
		return SparkUnavailable, "El servidor oficial no admite plugins ni mods: Colmena mide lo que puede desde fuera.", "spark.vanilla", nil, nil
	case sw.Kind == versions.KindPlugins && versions.Compare(now.MCVersion, bundledSince) >= 0:
		return SparkBundled, sw.Name + " ya lo trae: no hay que instalar nada.", "spark.bundled", map[string]string{"software": sw.Name}, nil
	}
	items, _, _, err := s.Content.List(ctx, dir, false)
	if err != nil {
		return "", "", "", nil, err
	}
	if _, ok := content.Installed(items, modrinth.ID, sparkID, sparkName); ok {
		return SparkInstalled, "Está instalado.", "spark.installed", nil, nil
	}
	if sw.Kind == versions.KindPlugins {
		return SparkUnavailable, "Para " + sw.Name + " " + now.MCVersion + " spark no está en Modrinth: descárgalo de spark.lucko.me y súbelo en Plugins.",
			"spark.plugins_manual", map[string]string{"software": sw.Name, "mc": now.MCVersion}, nil
	}
	return SparkMissing, "Se instala desde Modrinth con un clic.", "spark.missing", nil, nil
}

// Status dice cómo está spark, los últimos números y las medidas guardadas.
func (s *Service) Status(ctx context.Context, inst *instance.Instance) (Status, error) {
	out := Status{Online: inst.View().State == instance.StateRunning, UploadNotice: UploadNotice}
	var err error
	if out.Spark, out.Note, out.NoteCode, out.NoteParams, err = s.spark(ctx, inst.Dir()); err != nil {
		return Status{}, err
	}
	if now, err := server.Installation(inst.Dir()); err == nil && s.Ticks != nil {
		read := s.Ticks.Read(inst, now.Software, now.MCVersion)
		out.TPS, out.MSPT = read.TPS, read.MSPT
	}
	out.Reports, err = s.reports(ctx, inst.ID())
	return out, err
}

// Plan prepara instalar spark. Se hace con updates.Engine, como cualquier otro cambio.
func (s *Service) Plan(ctx context.Context, inst *instance.Instance) (*updates.Plan, error) {
	state, note, _, _, err := s.spark(ctx, inst.Dir())
	if err != nil {
		return nil, err
	}
	if state != SparkMissing {
		return nil, fault.Conflict("no se puede instalar spark aquí. %s", note)
	}
	t, err := content.TargetOf(inst.Dir())
	if err != nil {
		return nil, err
	}
	have, _, _, err := s.Content.List(ctx, inst.Dir(), false)
	if err != nil {
		return nil, err
	}
	seen, err := s.Content.Forecast(ctx, modrinth.ID, t, have, []string{sparkID})
	if err != nil {
		return nil, err
	}
	if len(seen.Picks) == 0 {
		if len(seen.Skipped) > 0 {
			return nil, fault.Conflict("spark no se puede instalar: %s", seen.Skipped[0].Reason)
		}
		return nil, fault.Conflict("spark no tiene ninguna versión para %s", t.Name())
	}
	p := &updates.Plan{Preview: updates.Preview{Kind: updates.Content, Title: "Instalar spark", TitleCode: "perf.install_spark", Notes: seen.Warnings}}
	for _, f := range seen.Picks {
		p.Changes = append(p.Changes, updates.Change{Action: updates.ActionAdd, Name: f.Project.Name, To: f.Version.Number})
	}
	p.Apply = func(ctx context.Context, w *updates.Work) ([]updates.Change, error) {
		done, err := s.Content.Install(ctx, w.Place, content.Install{Source: modrinth.ID, ID: sparkID, VersionID: seen.Picks[0].Version.ID}, w.Progress)
		out := []updates.Change{}
		for _, i := range done.Installed {
			out = append(out, updates.Change{Action: updates.ActionAdd, Name: i.Name, To: i.Version})
		}
		return out, err
	}
	return p, nil
}

// Request es una medida pedida.
type Request struct {
	Seconds int
	// Share sube el perfil a la web de spark; hace falta AcceptUpload.
	Share, AcceptUpload bool
	User                string
}

// ErrNotice es el error de querer subir un perfil sin aceptar el aviso.
var ErrNotice = fault.Conflict("%s", UploadNotice)

// Profile mide el servidor durante unos segundos, en segundo plano. El Ref de la tarea es el id del informe.
func (s *Service) Profile(ctx context.Context, inst *instance.Instance, r Request) (task.Task, error) {
	r.Seconds = cmp.Or(r.Seconds, DefaultSeconds)
	if r.Seconds < MinSeconds || r.Seconds > MaxSeconds {
		return task.Task{}, fault.Invalid("seconds", "debe estar entre %d y %d", MinSeconds, MaxSeconds)
	}
	if inst.View().State != instance.StateRunning {
		return task.Task{}, fault.Conflict("enciende el servidor antes: solo se puede medir en marcha")
	}
	state, _, _, _, err := s.spark(ctx, inst.Dir())
	if err != nil {
		return task.Task{}, err
	}
	with := state == SparkBundled || state == SparkInstalled
	if r.Share && !with {
		return task.Task{}, fault.Conflict("sin spark no hay ningún perfil que subir")
	}
	if r.Share && !r.AcceptUpload {
		return task.Task{}, ErrNotice
	}
	id := task.NewID()
	return s.Tasks.Start(task.Spec{Instance: inst.ID(), Kind: TaskKind, User: r.User, Ref: id, Network: true, // sobre todo espera
		Run: func(ctx context.Context, p *task.Progress) error {
			report := Report{ID: id, At: time.Now().UTC().Truncate(time.Millisecond), Seconds: r.Seconds, User: r.User, Advice: []string{}, Incidents: []string{}}
			var err error
			if with {
				err = s.withSpark(ctx, inst, r, &report, p)
			} else {
				err = s.without(ctx, inst, &report, p)
			}
			if err != nil {
				return err
			}
			report.Players = len(inst.View().Players)
			s.judge(inst.ID(), &report)
			p.Message(report.Title)
			return s.keep(ctx, inst, report)
		},
		After: func(err error) {
			detail := fmt.Sprintf("%d s", r.Seconds)
			if r.Share {
				detail += ", subido a spark.lucko.me"
			}
			s.Audit(r.User, TaskKind, inst.ID(), detail, err)
		}})
}

const (
	answerTimeout = 8 * time.Second
	saveTimeout   = 90 * time.Second
	busyWait      = 15 * time.Second
	busyPoll      = 200 * time.Millisecond
)

// ask pregunta algo a spark. mine dice qué líneas son de la respuesta y last, cuál es la última. Si se acaba el
// plazo devuelve lo que haya llegado. Espera si Colmena está preguntando otra cosa.
func ask(ctx context.Context, inst *instance.Instance, limit time.Duration, command string, mine, last func(text string, framed bool) bool) ([]string, error) {
	var got []string
	missing := false
	take := func(line string) (bool, bool) {
		text, ok := body(line)
		if here := strings.HasSuffix(text, "<--[HERE]"); here || ok && unknown.MatchString(text) {
			missing = true
			return true, here
		}
		if !mine(text, ok) {
			return false, false
		}
		got = append(got, line)
		return true, last(text, ok)
	}
	for deadline := time.Now().Add(busyWait); ; {
		limited, cancel := context.WithTimeout(ctx, limit)
		err := inst.Ask(limited, command, take)
		cancel()
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case missing:
			return nil, fault.Conflict("el servidor no conoce spark: revisa que se haya cargado en la consola")
		case err == nil || errors.Is(err, context.DeadlineExceeded) && len(got) > 0:
			return got, nil
		case errors.Is(err, context.DeadlineExceeded):
			return nil, fault.Conflict("spark no contestó a tiempo; el servidor puede estar muy cargado")
		case inst.View().State != instance.StateRunning || time.Now().After(deadline):
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(busyPoll):
		}
	}
}

// health pide los números a spark.
func health(ctx context.Context, inst *instance.Instance) ([]string, error) {
	disk, open := false, false
	lines, err := ask(ctx, inst, answerTimeout, "spark health", func(text string, framed bool) bool {
		if framed {
			open = open || text == "Generating server health report..."
			return open && (text == "" || text == "Generating server health report...")
		}
		return open
	}, func(text string, _ bool) bool {
		disk = disk || diskTitle.MatchString(text)
		return disk && bar.MatchString(text)
	})
	if err != nil {
		return nil, err
	}
	open = false
	groups := 0
	gc, err := ask(ctx, inst, answerTimeout, "spark gc", func(text string, framed bool) bool {
		if framed {
			open = open || text == "Calculating GC statistics..."
			return open && (text == "" || text == "Calculating GC statistics...")
		}
		return open
	}, func(text string, _ bool) bool {
		if gcName.MatchString(text) {
			groups++
		}
		// G1, el recolector de siempre, tiene tres; con otro se espera a que venza el plazo.
		return groups == 3 && (text == "0 collections" || gcEvery.MatchString(text))
	})
	if err != nil {
		return lines, nil //nolint:nilerr // sin las pausas de Java el informe también sirve
	}
	return append(lines, gc...), nil
}

// withSpark perfila unos segundos y lee los números al final.
func (s *Service) withSpark(ctx context.Context, inst *instance.Instance, r Request, out *Report, p *task.Progress) error {
	out.Source = sparkName
	p.Step("Empezando", 0)
	busy := false
	if _, err := ask(ctx, inst, answerTimeout, "spark profiler start", sparkLine, func(text string, _ bool) bool {
		busy = busy || profileBusy.MatchString(text)
		return busy || profileRunning.MatchString(text)
	}); err != nil {
		return err
	}
	if busy {
		return fault.Conflict("ya hay un perfil de spark en marcha que empezó otra persona; espera a que termine")
	}
	stopped := false
	defer func() {
		if !stopped { // que no se quede midiendo para siempre
			done, cancel := context.WithTimeout(context.WithoutCancel(ctx), answerTimeout)
			defer cancel()
			if _, err := ask(done, inst, answerTimeout, "spark profiler cancel", sparkLine, func(string, bool) bool { return true }); err != nil {
				s.Log.Warn("cancelar un perfil de spark", "instance", inst.ID(), "error", err)
			}
		}
	}()
	if err := s.wait(ctx, inst, r.Seconds, p, nil); err != nil {
		return err
	}
	p.Step("Leyendo los resultados", 0)
	lines, err := health(ctx, inst)
	if err != nil {
		return err
	}
	out.Numbers = parseNumbers(lines)
	command, wanted := "spark profiler stop --save-to-file", profileFile
	if r.Share {
		p.Step("Subiendo a spark.lucko.me", 0)
		command, wanted = "spark profiler stop", profileLink
	}
	found := ""
	_, err = ask(ctx, inst, saveTimeout, command, func(text string, framed bool) bool {
		return sparkLine(text, framed) || profileLink.MatchString(text)
	}, func(text string, _ bool) bool {
		if m := wanted.FindStringSubmatch(text); m != nil {
			found = m[1]
		}
		return found != ""
	})
	if err != nil {
		return err
	}
	stopped = true
	if r.Share {
		if found != "" {
			out.Link = "https://spark.lucko.me/" + found
		}
		return nil
	}
	if name, ok := cleanProfile(found); ok {
		out.File = name
	}
	return nil
}

// sparkLine son las líneas de spark que se quitan de la consola mientras se le pregunta.
func sparkLine(text string, framed bool) bool {
	return framed && slices.ContainsFunc(sparkSays, func(p string) bool { return len(text) >= len(p) && text[:len(p)] == p })
}

var sparkSays = []string{
	"Stopping the ", "Starting a new profiler", "Profiler is ", "Profiler stopped", "Profiler has been", "It will run ", "It was started ", "So far, it has", "To stop the profiler", "To view the profiler",
	"To cancel the profiler", "/spark profiler", "Data has been written", "You can view the profile", "Restarted the background", "There isn't an active profiler", "https://spark.lucko.me/", "Profiler results",
}

// wait deja pasar el tiempo de la medida. each se llama una vez por segundo.
func (s *Service) wait(ctx context.Context, inst *instance.Instance, seconds int, p *task.Progress, each func()) error {
	p.Step("Midiendo", int64(seconds))
	tick := time.NewTicker(s.Second)
	defer tick.Stop()
	for range seconds {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		if inst.View().State != instance.StateRunning {
			return fault.Conflict("el servidor se apagó mientras se medía")
		}
		if each != nil {
			each()
		}
		p.Add(1)
	}
	return nil
}

// without mide lo que Colmena puede ver sin spark.
func (s *Service) without(ctx context.Context, inst *instance.Instance, out *Report, p *task.Progress) error {
	out.Source = "colmena"
	now, err := server.Installation(inst.Dir())
	if err != nil {
		return fault.Conflict("%v", err)
	}
	read := func() tick.Reading {
		if s.Ticks == nil {
			return tick.Reading{}
		}
		return s.Ticks.Read(inst, now.Software, now.MCVersion)
	}
	read() // pide una medida nueva, que se recoge al final
	var cpu float64
	n, ram, limit := 0, 0, 0
	if err := s.wait(ctx, inst, out.Seconds, p, func() {
		if m := inst.View().Metrics; m != nil {
			n, cpu, ram, limit = n+1, cpu+m.CPU, max(ram, m.RAMMB), m.RAMMaxMB
		}
	}); err != nil {
		return err
	}
	out.Numbers = Numbers{Collector: []Collector{}}
	if n > 0 {
		out.CPU = &CPU{Process1m: math.Round(cpu/float64(n)*10) / 10}
		out.Memory = &Memory{UsedMB: ram, MaxMB: limit}
	}
	last := read()
	if last.TPS != nil {
		out.TPS = &TPS{Last1m: *last.TPS}
	}
	if last.MSPT != nil {
		out.Ticks1m = &Ticks{Median: *last.MSPT}
	}
	return nil
}

// Niveles a partir de los que algo va justo o mal.
const (
	tpsFine, tpsPoor   = 19.5, 17
	tickFull           = 50 // un ciclo no puede durar más sin retraso
	tickTight          = 40
	spike              = 250
	memoryHigh         = 90
	pauseLong          = 100
	stateOK, stateWarn = "ok", "warn"
	stateBad           = "bad"
)

// slowRules son los avisos del doctor que tienen que ver con el rendimiento.
var slowRules = []string{"lag", "oom", "watchdog"}

// judge pone la medida en palabras.
func (s *Service) judge(id string, r *Report) {
	for _, i := range s.Incidents(id) {
		if slices.Contains(slowRules, i.Rule) && !i.LastAt.Before(r.At) {
			r.Incidents = append(r.Incidents, i.Title)
			r.IncidentRules = append(r.IncidentRules, i.Rule)
		}
	}
	r.State, r.Title, r.TitleCode = stateOK, "El servidor va fluido", "perf.ok"
	worse := func(state, title, code string, params map[string]string) { // manda lo peor y, a igualdad, lo primero
		if r.State == stateOK || r.State == stateWarn && state == stateBad {
			r.State, r.Title, r.TitleCode, r.TitleParams = state, title, code, params
		}
	}
	advise := func(code string, params map[string]string, format string, args ...any) {
		r.Advice = append(r.Advice, fmt.Sprintf(format, args...))
		r.AdviceCodes = append(r.AdviceCodes, CodedText{Code: code, Params: params})
	}
	ticks := r.Ticks1m
	if r.TPS == nil && ticks == nil {
		worse(stateWarn, "No se pudo medir la fluidez", "perf.no_tps", nil)
		advise("advice.no_tps", nil, "Este servidor no dice sus TPS: solo se midieron la CPU y la memoria.")
	}
	if t := r.TPS; t != nil && t.Last1m < tpsFine {
		tps := fmt.Sprintf("%.1f", t.Last1m)
		if t.Last1m < tpsPoor {
			worse(stateBad, fmt.Sprintf("Va con retraso: %.1f TPS de 20", t.Last1m), "perf.tps_bad", map[string]string{"tps": tps})
		} else {
			worse(stateWarn, fmt.Sprintf("Va algo justo: %.1f TPS de 20", t.Last1m), "perf.tps_warn", map[string]string{"tps": tps})
		}
		advise("advice.lower_distance", nil, "Baja la distancia de simulación y de vista en Ajustes: es lo que más se nota.")
	}
	if ticks != nil && max(ticks.Median, ticks.P95) >= tickTight {
		worst := max(ticks.Median, ticks.P95)
		if worst >= tickFull {
			ms := fmt.Sprintf("%.0f", worst)
			worse(stateBad, fmt.Sprintf("Le cuesta seguir el ritmo: hay ciclos de %.0f ms", worst), "perf.tick_bad", map[string]string{"ms": ms})
		} else {
			worse(stateWarn, "Queda poco margen antes de ir con retraso", "perf.tick_warn", nil)
		}
	}
	if ticks != nil && ticks.Max >= spike {
		ms := fmt.Sprintf("%.0f", ticks.Max)
		advise("advice.spike", map[string]string{"ms": ms}, "Hubo un tirón de %.0f ms. Si se repite al explorar, genera el mapa por adelantado con Chunky; si no, abre el perfil para ver qué lo causó.", ticks.Max)
		worse(stateWarn, "Va bien, pero con algún tirón", "perf.spike", nil)
	}
	if m := r.Memory; m != nil && m.Percent >= memoryHigh {
		worse(stateWarn, "Queda poca memoria libre", "perf.memory", nil)
		advise("advice.memory", map[string]string{"used": strconv.Itoa(m.UsedMB), "max": strconv.Itoa(m.MaxMB)}, "El juego usa %d de %d MB. Si no baja sola en unos minutos, súbele la memoria en Ajustes.", m.UsedMB, m.MaxMB)
	}
	for _, c := range r.Collector {
		if c.AvgMS >= pauseLong && c.Collections > 0 && c.Name != "G1 Concurrent GC" { // esa no para el juego
			worse(stateWarn, "Java para el juego para limpiar memoria", "perf.gc", nil)
			advise("advice.gc", map[string]string{"ms": fmt.Sprintf("%.0f", c.AvgMS), "name": c.Name}, "Cada limpieza de memoria dura %.0f ms de media (%s). Suele faltar memoria, o sobrar demasiada.", c.AvgMS, c.Name)
		}
	}
	if r.File != "" {
		advise("advice.open_profile", nil, "Para ver qué plugin o mod gasta más, descarga el perfil y ábrelo en la web de spark (spark.lucko.me).")
	}
}
