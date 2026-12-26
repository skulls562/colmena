// Package updates cambia de versión un servidor de Minecraft, sus plugins o sus mods con marcha atrás.
//
// Todo cambio sigue los mismos pasos, en una sola tarea: apagar, copia entera, cambiar, encender y comprobar
// que llega a «listo» sin avisos graves nuevos del doctor. Si no llega, se vuelve a la copia: sola, si así se
// pidió, o con una orden. Antes se puede pedir la vista previa, con lo que cambia y sus riesgos: los que
// necesitan confirmación se aceptan uno a uno y los que estropearían el mundo no se pueden aceptar.
//
// Lo usan también las recetas y las instancias de pruebas, que aportan su propio Plan.
package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/modpack"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// Kind es una clase de cambio.
type Kind string

// Clases.
const (
	Content Kind = "content" // plugins y mods
	Server  Kind = "server"  // versión de Minecraft o del cargador
	Modpack Kind = "modpack" // un modpack encima
	Recipe  Kind = "recipe"
	Promote Kind = "promote" // lo que se probó en una copia
)

// Status es la situación de un cambio.
type Status string

// Situaciones.
const (
	Running   Status = "running"
	Done      Status = "done"
	Failed    Status = "failed"
	Reverting Status = "reverting"
	Reverted  Status = "reverted"
)

// Phase es por dónde va.
type Phase string

// Fases.
const (
	PhaseCopy   Phase = "copy"
	PhaseApply  Phase = "apply"
	PhaseCheck  Phase = "check"
	PhaseRevert Phase = "revert"
	PhaseEnd    Phase = ""
)

// Qué le pasa a algo.
const (
	ActionUpdate = "update"
	ActionAdd    = "add"
	ActionRemove = "remove"
)

// Change es una línea de lo que cambia. From y To son versiones.
type Change struct {
	Action string `json:"action"`
	Name   string `json:"name"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Level es lo serio que es un riesgo.
type Level string

// Niveles.
const (
	Info    Level = "info"
	Confirm Level = "confirm" // hay que aceptarlo
	Blocked Level = "blocked" // no se puede aceptar
)

// NoteCode identifica una nota de un cambio para mostrarla en otro idioma.
type NoteCode struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
}

// Risk es algo que hay que saber antes de cambiar.
type Risk struct {
	ID     string            `json:"id"`
	Level  Level             `json:"level"`
	Title  string            `json:"title"`
	Detail string            `json:"detail"`
	Items  []string          `json:"items"`
	Params map[string]string `json:"params,omitempty"`
}

// Preview es lo que haría un cambio. Su JSON es parte del contrato de la API.
type Preview struct {
	Kind        Kind              `json:"kind"`
	Title       string            `json:"title"`
	TitleCode   string            `json:"title_code,omitempty"`
	TitleParams map[string]string `json:"title_params,omitempty"`
	Changes     []Change          `json:"changes"`
	Risks       []Risk            `json:"risks"`
	Notes       []string          `json:"notes"`
	NoteCodes   []NoteCode        `json:"note_codes,omitempty"`
	// Blocked indica que no se puede hacer: lo dice un riesgo de ese nivel.
	Blocked bool `json:"blocked"`
	// Token identifica el modpack ya descargado, para no bajarlo otra vez.
	Token string `json:"token,omitempty"`
}

// AddNote añade una nota con su código para traducción.
func (p *Preview) AddNote(text, code string, params map[string]string) {
	p.Notes = append(p.Notes, text)
	p.NoteCodes = append(p.NoteCodes, NoteCode{Code: code, Params: params})
}

// Incident es un aviso grave del doctor durante la comprobación.
type Incident struct {
	ID     string            `json:"id"`
	Rule   string            `json:"rule"`
	Title  string            `json:"title"`
	Detail string            `json:"detail"`
	Hint   string            `json:"hint,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

// Check es el resultado de encender el servidor para ver si va.
type Check struct {
	OK bool `json:"ok"`
	// Ready indica que llegó a aceptar jugadores y Seconds, cuánto tardó.
	Ready     bool       `json:"ready"`
	Seconds   int        `json:"seconds"`
	Incidents []Incident `json:"incidents"`
	// Findings es lo que la revisión de plugins y mods ve mal, si no arrancó: suele ser la causa.
	Findings    []content.Finding `json:"findings"`
	Error       string            `json:"error"`
	ErrorCode   string            `json:"error_code,omitempty"`
	ErrorParams map[string]string `json:"error_params,omitempty"`
}

// Before es cómo estaba el servidor, para poder volver.
type Before struct {
	// Variables son las de la plantilla que cambian la versión; nil es que no tenía.
	Variables map[string]any `json:"variables"`
	Software  string         `json:"software"`
	MCVersion string         `json:"mc_version"`
	Build     string         `json:"build"`
	Online    bool           `json:"online"`
}

// Update es un cambio hecho o en marcha. Su JSON es parte del contrato de la API.
type Update struct {
	ID          string            `json:"id"`
	Kind        Kind              `json:"kind"`
	Title       string            `json:"title"`
	TitleCode   string            `json:"title_code,omitempty"`
	TitleParams map[string]string `json:"title_params,omitempty"`
	Status      Status            `json:"status"`
	Phase       Phase             `json:"phase"`
	AutoRevert  bool              `json:"auto_revert"`
	Changes     []Change          `json:"changes"`
	Accepted    []string          `json:"accepted"`
	BackupID    string            `json:"backup_id"`
	Check       *Check            `json:"check"`
	Error       string            `json:"error"`
	ErrorCode   string            `json:"error_code,omitempty"`
	ErrorParams map[string]string `json:"error_params,omitempty"`
	User        string            `json:"user"`
	CreatedAt   time.Time         `json:"created_at"`
	FinishedAt  *time.Time        `json:"finished_at"`
	RevertedAt  *time.Time        `json:"reverted_at"`
	RevertedBy  string            `json:"reverted_by"`
	// RevertCheck es la comprobación después de volver atrás.
	RevertCheck *Check `json:"revert_check"`
	Before      Before `json:"before"`
	// Changed indica que llegó a tocar los archivos de la instancia.
	Changed bool `json:"changed"`
	// Task es la tarea que lo está haciendo o deshaciendo, vacía si ninguna. Se calcula al leerlo, como lo de
	// después. Revertible indica que se puede volver atrás ahora y RevertNote, qué se pierde o por qué no.
	Task         string            `json:"task"`
	Revertible   bool              `json:"revertible"`
	RevertNote   string            `json:"revert_note"`
	RevertCode   string            `json:"revert_code,omitempty"`
	RevertParams map[string]string `json:"revert_params,omitempty"`

	instance string
}

// Options configura un Engine.
type Options struct {
	Store    *store.Store
	Manager  *instance.Manager
	Backups  *backup.Service
	Tasks    *task.Runner
	Content  *content.Service
	Releases *versions.Service
	Modpacks *modpack.Service
	// Incidents son los avisos del doctor de una instancia.
	Incidents func(id string) []doctor.Incident
	Audit     func(user, action, target, detail string, err error)
	Log       *slog.Logger

	// Tiempos; cero usa los normales y solo se cambian en pruebas. Settle es lo que se observa el servidor
	// después de estar listo y Ready, lo que se le espera.
	Settle, Ready time.Duration
}

const (
	defaultSettle = 20 * time.Second
	defaultReady  = 15 * time.Minute
	// applyTimeout acota las descargas de un cambio.
	applyTimeout = time.Hour
	stopTimeout  = 5 * time.Minute
	storeTimeout = 10 * time.Second
	// keepHistory es cuántos cambios se recuerdan de cada servidor.
	keepHistory = 30
	maxItems    = 200
	maxDetail   = 160

	systemUser = "(colmena)"
	// TaskKind y RevertTask son las clases de sus tareas.
	TaskKind   = "minecraft.update"
	RevertTask = "minecraft.update.revert"
)

// Engine hace los cambios de todas las instancias.
type Engine struct{ Options }

// New crea un Engine.
func New(o Options) *Engine {
	if o.Settle == 0 {
		o.Settle = defaultSettle
	}
	if o.Ready == 0 {
		o.Ready = defaultReady
	}
	if o.Incidents == nil {
		o.Incidents = func(string) []doctor.Incident { return nil }
	}
	if o.Audit == nil {
		o.Audit = func(string, string, string, string, error) {}
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Engine{o}
}

func now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

func (e *Engine) save(ctx context.Context, u Update) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	data, err := json.Marshal(u)
	if err != nil {
		return err
	}
	return e.Store.PutDoc(ctx, store.MinecraftUpdates, store.Doc{ID: u.ID, InstanceID: u.instance, Data: data, CreatedAt: u.CreatedAt})
}

// load lee los cambios de una instancia («» de todas), el más nuevo primero.
func (e *Engine) load(ctx context.Context, id string) ([]Update, error) {
	docs, err := e.Store.Docs(ctx, store.MinecraftUpdates, id)
	if err != nil {
		return nil, err
	}
	out := []Update{}
	for _, d := range slices.Backward(docs) {
		u := Update{instance: d.InstanceID}
		if err := json.Unmarshal(d.Data, &u); err != nil {
			return nil, fmt.Errorf("la ficha de la actualización %s está dañada: %w", d.ID, err)
		}
		out = append(out, u)
	}
	return out, nil
}

// List devuelve los cambios de una instancia, el más nuevo primero.
func (e *Engine) List(ctx context.Context, id string) ([]Update, error) {
	list, err := e.load(ctx, id)
	if err != nil {
		return nil, err
	}
	copies, err := e.Backups.List(ctx, id)
	if err != nil {
		return nil, err
	}
	tasks := e.Tasks.List(id)
	newest := true // solo se deshace el último que cambió algo
	for i := range list {
		u := &list[i]
		u.Revertible, u.RevertNote, u.RevertCode, u.RevertParams = u.revertible(copies, newest)
		if u.Changed && u.Status != Reverted {
			newest = false
		}
		if k := slices.IndexFunc(tasks, func(t task.Task) bool { return t.Ref == u.ID && !t.Finished() }); k >= 0 {
			u.Task = tasks[k].ID
		}
	}
	return list, nil
}

func (u Update) revertible(copies []backup.Backup, newest bool) (bool, string, string, map[string]string) {
	switch {
	case u.Status == Running || u.Status == Reverting:
		return false, "Todavía está en marcha.", "revert.running", nil
	case u.Status == Reverted:
		return false, "Ya se volvió atrás.", "revert.already", nil
	case !u.Changed:
		return false, "No llegó a cambiar nada.", "revert.unchanged", nil
	case !newest:
		return false, "Hay cambios posteriores: deshaz antes esos, o restaura la copia desde Copias.", "revert.not_newest", nil
	}
	i := slices.IndexFunc(copies, func(b backup.Backup) bool { return b.ID == u.BackupID })
	if i < 0 || copies[i].Status != backup.StatusReady {
		return false, "La copia de antes ya no está.", "revert.no_backup", nil
	}
	at := u.CreatedAt.Format("2006-01-02 15:04")
	return true, "El servidor vuelve a como estaba el " + at + " UTC, también el mundo: se pierde lo que se haya jugado desde entonces. Antes se guarda una copia de lo que hay ahora.", "revert.ready", map[string]string{"at": at}
}

// Get busca un cambio de una instancia.
func (e *Engine) Get(ctx context.Context, instanceID, id string) (Update, error) {
	list, err := e.List(ctx, instanceID)
	if err != nil {
		return Update{}, err
	}
	i := slices.IndexFunc(list, func(u Update) bool { return u.ID == id })
	if i < 0 {
		return Update{}, fault.NotFound("esa actualización no existe")
	}
	return list[i], nil
}

// forgetOld borra los cambios que sobran del historial.
func (e *Engine) forgetOld(ctx context.Context, id string) {
	list, err := e.load(ctx, id)
	if err != nil {
		e.Log.Error("leer el historial de actualizaciones", "instance", id, "error", err)
		return
	}
	for _, u := range list[min(len(list), keepHistory):] {
		if err := e.Store.DeleteDoc(ctx, store.MinecraftUpdates, u.ID); err != nil {
			e.Log.Error("borrar una actualización antigua", "instance", id, "error", err)
		}
	}
}

// NotAccepted es el error de pedir un cambio sin aceptar sus riesgos.
type NotAccepted struct{ Risks []Risk }

func (n *NotAccepted) Error() string {
	var titles []string
	for _, r := range n.Risks {
		titles = append(titles, r.Title)
	}
	return "antes de seguir hay que aceptar: " + strings.Join(titles, "; ")
}
