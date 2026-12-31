// Package backup crea, comprueba y restaura copias de seguridad de las instancias.
package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/glob"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// Status es la situación de una copia.
type Status string

// Situaciones.
const (
	StatusRunning Status = "running"
	StatusReady   Status = "ready"
	StatusFailed  Status = "failed"
)

// Reason es por qué se hizo una copia.
type Reason string

// Motivos.
const (
	ReasonManual     Reason = "manual"
	ReasonScheduled  Reason = "scheduled"
	ReasonPreRestore Reason = "pre_restore"
	// ReasonPreUpdate es la que se hace antes de actualizar un servidor (ver Take).
	ReasonPreUpdate Reason = "pre_update"
	// ReasonStaging es la de paso con la que se crea una instancia de pruebas.
	ReasonStaging Reason = "staging"
	// ReasonCloud es una traída de la nube.
	ReasonCloud Reason = "cloud"
	// ReasonSync es una de paso, traída de otro equipo; se borra en cuanto se coloca.
	ReasonSync Reason = "sync"
	// ReasonPreSync es lo que había antes de poner lo de otro equipo.
	ReasonPreSync Reason = "pre_sync"
)

const (
	maxName       = 60
	maxKeep       = 1000
	maxMinFreeMB  = 10 << 20
	defaultKeep   = 10
	defaultFreeMB = 1024
	keepFailed    = 5
	// keepPreUpdate acota las previas a actualizar, que son del servidor entero y se hacen solas.
	keepPreUpdate = 5
	// keepPreSync: lo que guardan ya está también en la nube o en una copia aparte.
	keepPreSync  = 2
	maxWarnings  = 100
	storeTimeout = 10 * time.Second
	systemUser   = "(colmena)"
)

// CodedText guarda una clave de traducción y sus parámetros opcionales.
type CodedText struct {
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

// Verification es el resultado de la última comprobación de una copia.
type Verification struct {
	At          time.Time         `json:"at"`
	OK          bool              `json:"ok"`
	Error       string            `json:"error"`
	ErrorCode   string            `json:"error_code,omitempty"`
	ErrorParams map[string]string `json:"error_params,omitempty"`
}

// Backup es una copia. Su JSON es parte del contrato de la API.
type Backup struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Status       Status            `json:"status"`
	Reason       Reason            `json:"reason"`
	Format       archive.Format    `json:"format"`
	Hot          bool              `json:"hot"`
	Pinned       bool              `json:"pinned"`
	Size         int64             `json:"size"`
	ContentSize  int64             `json:"content_size"`
	Files        int               `json:"files"`
	SHA256       string            `json:"sha256"`
	Warnings     []string          `json:"warnings"`
	WarningCodes []CodedText       `json:"warning_codes,omitempty"`
	Error        string            `json:"error"`
	ErrorCode    string            `json:"error_code,omitempty"`
	ErrorParams  map[string]string `json:"error_params,omitempty"`
	User         string            `json:"user"`
	CreatedAt    time.Time         `json:"created_at"`
	FinishedAt   *time.Time        `json:"finished_at"`
	Verified     *Verification     `json:"verified"`
}

// record añade lo que no se enseña: dónde está el archivo.
type record struct {
	Backup
	Dir string `json:"dir"`
	Key string `json:"key"`

	instance string
}

// Settings son los ajustes de copias de una instancia.
type Settings struct {
	// Dir es la carpeta donde se guardan; vacía usa la de Colmena.
	Dir string `json:"dir"`
	// Keep es cuántas copias sin fijar se conservan; 0 las conserva todas.
	Keep int `json:"keep"`
	// Exclude se suma a lo que ya excluye la plantilla.
	Exclude []string `json:"exclude"`
	// MinFreeMB es el espacio que debe quedar libre en el disco de destino.
	MinFreeMB int `json:"min_free_mb"`
}

func defaults() Settings {
	return Settings{Keep: defaultKeep, Exclude: []string{}, MinFreeMB: defaultFreeMB}
}

// Options configura el servicio.
type Options struct {
	Store   *store.Store
	Manager *instance.Manager
	Tasks   *task.Runner
	Log     *slog.Logger
	// Dir es la carpeta de copias por defecto.
	Dir string
	// Audit anota lo que pasa sin una petición delante.
	Audit func(user, action, target, detail string, err error)
	// Failed avisa de que una copia de esa instancia no se hizo; no cuenta las canceladas. Puede ser nil.
	Failed func(instanceID string)
	// HookSecond es la unidad de los tiempos de los hooks; solo se cambia en pruebas.
	HookSecond time.Duration
}

// Service gestiona las copias de todas las instancias.
type Service struct {
	Options
	open func(dir string) (Destination, error)

	mu sync.Mutex
	// importing deja un solo archivo de servidor en marcha.
	importing sync.Mutex
	// holds cuenta quién necesita cada copia: mientras, ni se borra ni caduca (ver Hold).
	holds map[string]int
}

// New prepara el servicio y su carpeta por defecto.
func New(o Options) (*Service, error) {
	if err := os.MkdirAll(o.Dir, backupDirPerm); err != nil {
		return nil, fmt.Errorf("crear la carpeta de copias: %w", err)
	}
	if o.HookSecond == 0 {
		o.HookSecond = time.Second
	}
	return &Service{Options: o, open: openLocal, holds: map[string]int{}}, nil
}

func now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

func (s *Service) records(ctx context.Context, instanceID string) ([]record, error) {
	docs, err := s.Store.Docs(ctx, store.Backups, instanceID)
	if err != nil {
		return nil, err
	}
	out := make([]record, 0, len(docs))
	for _, d := range slices.Backward(docs) {
		r, err := decode(d)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func decode(d store.Doc) (record, error) {
	r := record{instance: d.InstanceID}
	if err := json.Unmarshal(d.Data, &r); err != nil {
		return record{}, fmt.Errorf("la ficha de la copia %s está dañada: %w", d.ID, err)
	}
	return r, nil
}

func (s *Service) find(ctx context.Context, instanceID, id string) (record, error) {
	d, err := s.Store.Doc(ctx, store.Backups, id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && d.InstanceID != instanceID) {
		return record{}, fault.NotFound("la copia no existe")
	}
	if err != nil {
		return record{}, err
	}
	return decode(d)
}

// ready busca una copia terminada.
func (s *Service) ready(ctx context.Context, instanceID, id string) (record, error) {
	r, err := s.find(ctx, instanceID, id)
	if err == nil && r.Status != StatusReady {
		return record{}, fault.Conflict("esa copia no está terminada")
	}
	return r, err
}

// save guarda la ficha aunque se haya cancelado el trabajo que la cambia.
func (s *Service) save(ctx context.Context, r record, create bool) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if create {
		return s.Store.PutDoc(ctx, store.Backups, store.Doc{ID: r.ID, InstanceID: r.instance, Data: data, CreatedAt: r.CreatedAt})
	}
	return s.Store.UpdateDoc(ctx, store.Backups, r.ID, data)
}

// List devuelve las copias de una instancia, la más nueva primero.
func (s *Service) List(ctx context.Context, instanceID string) ([]Backup, error) {
	if _, err := s.Manager.Get(instanceID); err != nil {
		return nil, err
	}
	records, err := s.records(ctx, instanceID)
	out := make([]Backup, 0, len(records))
	for _, r := range records {
		out = append(out, r.Backup)
	}
	return out, err
}

// Get busca una copia.
func (s *Service) Get(ctx context.Context, instanceID, id string) (Backup, error) {
	r, err := s.find(ctx, instanceID, id)
	return r.Backup, err
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxName || strings.ContainsFunc(name, unicode.IsControl) {
		return "", fault.Invalid("name", "el nombre debe tener como máximo %d caracteres normales", maxName)
	}
	return name, nil
}

// Change son los cambios de una copia. nil deja lo que hay.
type Change struct {
	Name   *string `json:"name"`
	Pinned *bool   `json:"pinned"`
}

// Update renombra o fija una copia.
func (s *Service) Update(ctx context.Context, instanceID, id string, c Change) (Backup, error) {
	r, err := s.ready(ctx, instanceID, id)
	if err != nil {
		return Backup{}, err
	}
	if c.Name != nil {
		if r.Name, err = cleanName(*c.Name); err != nil {
			return Backup{}, err
		}
	}
	if c.Pinned != nil {
		r.Pinned = *c.Pinned
	}
	return r.Backup, s.save(ctx, r, false)
}

// Delete borra una copia y su archivo.
func (s *Service) Delete(ctx context.Context, instanceID, id string) (Backup, error) {
	r, err := s.find(ctx, instanceID, id)
	if err != nil {
		return Backup{}, err
	}
	if s.inUse(instanceID, id) {
		return Backup{}, fault.Conflict("esa copia se está usando; espera a que termine la tarea")
	}
	return r.Backup, s.remove(ctx, r)
}

func (s *Service) inUse(instanceID, id string) bool {
	return s.held(id) || slices.ContainsFunc(s.Tasks.List(instanceID), func(t task.Task) bool { return t.Ref == id && !t.Finished() })
}

func (s *Service) remove(ctx context.Context, r record) error {
	dest, err := s.open(r.Dir)
	if err != nil {
		return err
	}
	defer dest.Close()
	if err := dest.Delete(ctx, r.Key); err != nil {
		return files.Explain(err)
	}
	return s.Store.DeleteDoc(ctx, store.Backups, r.ID)
}

// Open abre el archivo de una copia para descargarlo.
func (s *Service) Open(ctx context.Context, instanceID, id string) (io.ReadSeekCloser, Backup, string, error) {
	r, err := s.ready(ctx, instanceID, id)
	if err != nil {
		return nil, Backup{}, "", err
	}
	dest, err := s.open(r.Dir)
	if err != nil {
		return nil, Backup{}, "", err
	}
	defer dest.Close()
	obj, err := dest.Open(ctx, r.Key)
	return obj, r.Backup, filepath.Base(filepath.FromSlash(r.Key)), err
}

// Settings lee los ajustes de una instancia.
func (s *Service) Settings(ctx context.Context, instanceID string) (Settings, error) {
	if _, err := s.Manager.Get(instanceID); err != nil {
		return Settings{}, err
	}
	out := defaults()
	d, err := s.Store.Doc(ctx, store.BackupSettings, instanceID)
	if errors.Is(err, store.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return Settings{}, err
	}
	return out, json.Unmarshal(d.Data, &out)
}

// SetSettings valida y guarda los ajustes. Las copias que ya existen se quedan donde están.
func (s *Service) SetSettings(ctx context.Context, instanceID string, in Settings) (Settings, error) {
	if _, err := s.Manager.Get(instanceID); err != nil {
		return Settings{}, err
	}
	if in.Keep < 0 || in.Keep > maxKeep {
		return Settings{}, fault.Invalid("keep", "debe estar entre 0 (todas) y %d", maxKeep)
	}
	if in.MinFreeMB < 0 || in.MinFreeMB > maxMinFreeMB {
		return Settings{}, fault.Invalid("min_free_mb", "debe estar entre 0 y %d", maxMinFreeMB)
	}
	if in.Exclude == nil {
		in.Exclude = []string{}
	}
	if _, err := glob.Parse(in.Exclude); err != nil {
		return Settings{}, fault.Invalid("exclude", "%v", err)
	}
	if in.Dir != "" {
		dir, err := s.checkDir(in.Dir)
		if err != nil {
			return Settings{}, err
		}
		in.Dir = dir
	}
	data, err := json.Marshal(in)
	if err != nil {
		return Settings{}, err
	}
	return in, s.Store.PutDoc(ctx, store.BackupSettings, store.Doc{ID: instanceID, InstanceID: instanceID, Data: data, CreatedAt: now()})
}

// checkDir valida una carpeta de destino elegida por la dueña del equipo.
func (s *Service) checkDir(dir string) (string, error) {
	// Una ruta de red haría que Windows envíe las credenciales del usuario a ese servidor. Se
	// limpia antes de mirar: «/\servidor» también lo es.
	clean := filepath.Clean(dir)
	if !filepath.IsAbs(clean) || strings.HasPrefix(clean, `\\`) || strings.HasPrefix(dir, "//") || strings.ContainsFunc(dir, unicode.IsControl) {
		return "", fault.Invalid("dir", "debe ser una ruta completa de este equipo; para un disco de red usa su letra o su punto de montaje")
	}
	real, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", fault.Invalid("dir", "la carpeta no existe; créala antes")
	}
	if runtime.GOOS == "windows" && strings.HasPrefix(real, `\\`) {
		return "", fault.Invalid("dir", "la carpeta apunta a una ruta de red")
	}
	if info, err := os.Stat(real); err != nil || !info.IsDir() {
		return "", fault.Invalid("dir", "eso no es una carpeta")
	}
	if s.Manager.Contains(real) {
		return "", fault.Invalid("dir", "no puede estar dentro de las instancias: las copias se copiarían a sí mismas")
	}
	probe, err := os.CreateTemp(real, ".colmena-prueba-*")
	if err != nil {
		return "", fault.Invalid("dir", "no se puede escribir en esa carpeta")
	}
	if err := errors.Join(probe.Close(), os.Remove(probe.Name())); err != nil {
		return "", fault.Invalid("dir", "no se puede escribir en esa carpeta")
	}
	return real, nil
}

var unsafeName = regexp.MustCompile(`[^a-z0-9]+`)

// newRecord prepara la ficha y el nombre del archivo.
func (s *Service) newRecord(inst *instance.Instance, set Settings, name string, pinned bool, reason Reason, user string) record {
	format := archive.TarZst
	if f, ok := archive.FormatOf("x." + inst.Template().Backup.Format); ok {
		format = f
	}
	r := record{instance: inst.ID(), Dir: set.Dir, Backup: Backup{
		ID: task.NewID(), Name: name, Status: StatusRunning, Reason: reason, Format: format, Pinned: pinned,
		Warnings: []string{}, User: user, CreatedAt: now(),
	}}
	if r.Dir == "" {
		r.Dir = s.Dir
	}
	label := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(inst.View().Name), "-"), "-")
	r.Key = fmt.Sprintf("%s/%s-%s-%s.%s", r.instance, strings.TrimLeft(label[:min(len(label), 40)], "-"), r.CreatedAt.Format("20060102-150405"), r.ID, format)
	return r
}

// prune borra las copias que sobran según la retención, que se cuenta aparte por motivo: ni las
// copias a mano ni las previas a restaurar empujan fuera a las programadas. protect no se toca.
func (s *Service) prune(ctx context.Context, instanceID string, keep int, protect ...string) {
	records, err := s.records(ctx, instanceID)
	if err != nil {
		s.Log.Error("leer las copias para la retención", "instance", instanceID, "error", err)
		return
	}
	ready, failed := map[Reason]int{}, 0
	for _, r := range records {
		switch {
		case r.Status == StatusFailed:
			if failed++; failed <= keepFailed {
				continue
			}
		case r.Status != StatusReady || r.Pinned || (keep == 0 && r.Reason != ReasonPreSync):
			continue
		default:
			limit := keep
			if r.Reason == ReasonPreUpdate {
				limit = min(keep, keepPreUpdate)
			} else if r.Reason == ReasonPreSync {
				limit = keepPreSync
			}
			if ready[r.Reason]++; ready[r.Reason] <= limit {
				continue
			}
		}
		if slices.Contains(protect, r.ID) || s.held(r.ID) {
			continue
		}
		err := s.remove(ctx, r)
		if err != nil {
			s.Log.Error("borrar una copia antigua", "instance", instanceID, "backup", r.ID, "error", err)
		}
		if r.Status == StatusReady {
			s.Audit(systemUser, "backup.prune", instanceID, r.ID, err)
		}
	}
}

// Recover deja en orden lo que quedó a medias si Colmena se cerró de golpe. Se llama antes de
// encender nada.
func (s *Service) Recover(ctx context.Context) {
	if err := os.RemoveAll(filepath.Join(s.Dir, incomingDir)); err != nil {
		s.Log.Warn("borrar un archivo importado a medias", "error", err)
	}
	for _, id := range s.Manager.IDs() {
		inst, err := s.Manager.Get(id)
		if err != nil {
			continue
		}
		if _, err := os.Stat(inst.Dir()); errors.Is(err, os.ErrNotExist) {
			s.Log.Warn("falta la carpeta de una instancia", "instance", id, "folder", inst.Dir())
			inst.Lost()
			continue
		}
		if err := files.Recover(inst.Dir()); err != nil {
			s.Log.Warn("borrar los archivos temporales de una instancia", "instance", id, "error", err)
		}
		if err := recoverRestore(inst.Dir()); isLeftover(err) {
			s.Log.Warn("quedan restos de una restauración", "instance", id, "error", err)
		} else if err != nil {
			s.Log.Error("terminar una restauración cortada", "instance", id, "error", err)
			inst.Block(halfRestored) // encenderla crearía un mundo nuevo encima de los datos a medias
		}
	}
	records, err := s.records(ctx, "")
	if err != nil {
		s.Log.Error("leer las copias", "error", err)
		return
	}
	for _, r := range records {
		if r.Status != StatusRunning {
			continue
		}
		at := now()
		r.Status, r.Error, r.ErrorCode, r.FinishedAt = StatusFailed, "Colmena se cerró antes de terminar la copia", "backup.err.interrupted", &at
		if dest, err := s.open(r.Dir); err == nil {
			err = dest.Delete(ctx, r.Key)
			dest.Close()
			if err != nil {
				s.Log.Warn("borrar una copia a medias", "backup", r.ID, "error", err)
			}
		}
		if err := s.save(ctx, r, false); err != nil {
			s.Log.Error("guardar la ficha de una copia", "backup", r.ID, "error", err)
		}
		s.failed(r.instance)
	}
}
