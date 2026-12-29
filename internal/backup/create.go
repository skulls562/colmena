package backup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/glob"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
)

const (
	manifestSchema = 1
	manifestName   = files.Private + "/copia.json"
	maxManifest    = 256 << 20
)

// Manifest describe una copia y va dentro de ella, al final: con él se puede recuperar
// aunque se pierda la base de datos de Colmena.
type Manifest struct {
	Schema          int       `json:"schema"`
	ID              string    `json:"id"`
	Instance        string    `json:"instance"`
	InstanceName    string    `json:"instance_name"`
	Template        string    `json:"template"`
	TemplateVersion string    `json:"template_version"`
	CreatedAt       time.Time `json:"created_at"`
	Hot             bool      `json:"hot"`
	Exclude         []string  `json:"exclude"`
	// Skipped son rutas que existían y no se pudieron copiar.
	Skipped []string       `json:"skipped"`
	Files   []ManifestFile `json:"files"`
	// Redacted y Server solo van en las copias en la nube: a qué archivos se les vaciaron claves y con qué
	// volver a crear el servidor.
	Redacted []string           `json:"redacted,omitempty"`
	Server   *instance.Portable `json:"server,omitempty"`
}

// ManifestFile es un archivo copiado y su huella.
type ManifestFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Request es una copia pedida.
type Request struct {
	Name   string
	Pinned bool
	Reason Reason
	User   string
}

// Create empieza una copia en segundo plano. El Ref de la tarea es el id de la copia.
func (s *Service) Create(ctx context.Context, instanceID string, req Request) (_ task.Task, err error) {
	if req.Reason == ReasonScheduled { // nadie mira: si ni siquiera empieza, también hay que avisar
		defer func() {
			if err != nil {
				s.failed(instanceID)
			}
		}()
	}
	inst, err := s.Manager.Get(instanceID)
	if err != nil {
		return task.Task{}, err
	}
	name, err := cleanName(req.Name)
	if err != nil {
		return task.Task{}, err
	}
	set, err := s.Settings(ctx, instanceID)
	if err != nil {
		return task.Task{}, err
	}
	release, err := inst.Use()
	if err != nil {
		return task.Task{}, err
	}
	r := s.newRecord(inst, set, name, req.Pinned, req.Reason, req.User)
	if err := s.save(ctx, r, true); err != nil {
		release()
		return task.Task{}, err
	}
	t, err := s.Tasks.Start(task.Spec{
		Instance: instanceID, Kind: "backup", User: req.User, Ref: r.ID,
		Run: func(ctx context.Context, p *task.Progress) error {
			err := s.produce(ctx, inst, set, exclusions(inst, set), &r, p)
			if err == nil {
				s.prune(ctx, instanceID, set.Keep, r.ID)
			}
			return err
		},
		After: func(err error) {
			release()
			s.finish(&r, err)
			if err != nil {
				s.Audit(req.User, "backup.create", instanceID, r.ID+": "+fault.Text(err), err)
			}
		},
	})
	if err != nil {
		release()
		return task.Task{}, errors.Join(err, s.Store.DeleteDoc(ctx, store.Backups, r.ID))
	}
	return t, nil
}

// finish anota en la ficha un final con error; produce ya anota los buenos.
func (s *Service) finish(r *record, err error) {
	if err == nil {
		return
	}
	at := now()
	r.Status, r.Error, r.ErrorCode, r.ErrorParams, r.FinishedAt = StatusFailed, fault.Text(err), "", nil, &at
	if errors.Is(err, context.Canceled) {
		r.Error, r.ErrorCode = "cancelada", "task.canceled"
	} else {
		if _, ok := fault.As(err); !ok {
			r.ErrorCode = "task.internal"
		}
		s.failed(r.instance)
	}
	if err := s.save(context.Background(), *r, false); err != nil {
		s.Log.Error("guardar la ficha de una copia", "backup", r.ID, "error", err)
	}
	s.prune(context.Background(), r.instance, 0)
}

func (s *Service) failed(instanceID string) {
	if s.Failed != nil {
		s.Failed(instanceID)
	}
}

// exclusions suma los patrones de la plantilla y los de la instancia.
func exclusions(inst *instance.Instance, set Settings) []string {
	return append(append([]string{}, inst.Template().Backup.Exclude...), set.Exclude...)
}

// produce escribe la copia entera, menos exclude, y deja su ficha terminada.
func (s *Service) produce(ctx context.Context, inst *instance.Instance, set Settings, exclude []string, r *record, p *task.Progress) error {
	tpl := inst.Template()
	matcher, err := glob.Parse(exclude)
	if err != nil {
		return err
	}
	folder, err := files.Open(inst.Dir())
	if err != nil {
		return err
	}
	defer folder.Close()
	dest, err := s.open(r.Dir)
	if err != nil {
		return err
	}
	defer dest.Close()

	view := inst.View()
	c := &copier{ctx: ctx, inst: inst, root: folder.Root(), exclude: matcher, hot: inst.Online(), p: p, manifest: Manifest{
		Schema: manifestSchema, ID: r.ID, Instance: inst.ID(), InstanceName: view.Name, Template: tpl.ID,
		TemplateVersion: view.Template.Version, CreatedAt: r.CreatedAt, Exclude: exclude, Skipped: []string{}, Files: []ManifestFile{},
	}}
	c.manifest.Hot = c.hot
	if c.hot {
		defer s.afterHooks(inst, tpl.Backup)
		p.StepCoded("Pidiendo al juego que guarde", "backup.step.save_game", nil, 0)
		if err := s.beforeHooks(ctx, inst, tpl.Backup, c); err != nil {
			return err
		}
	}
	p.StepCoded("Calculando el tamaño", "backup.step.measure", nil, 0)
	need, err := c.measure()
	if err != nil {
		return files.Explain(err)
	}
	free, err := dest.Free(ctx)
	if err != nil {
		return err
	}
	if margin := int64(set.MinFreeMB) << 20; free-margin < need {
		return fault.NoSpace("no hay espacio en el disco de copias: hacen falta hasta %d MB y quedan %d MB", (need+margin)>>20, free>>20)
	}
	p.StepCoded("Copiando", "backup.step.copy", nil, need)
	out, err := dest.Create(ctx, r.Key)
	if err != nil {
		return files.Explain(err)
	}
	defer out.Abort()
	h := sha256.New()
	counted := &counter{w: io.MultiWriter(out, h)}
	if err := c.write(r.Format, counted); err != nil {
		return files.Explain(err)
	}
	if err := out.Commit(); err != nil {
		return files.Explain(err)
	}
	at := now()
	r.Status, r.Hot, r.Size, r.SHA256, r.FinishedAt = StatusReady, c.hot, counted.n, hex.EncodeToString(h.Sum(nil)), &at
	r.Files, r.ContentSize, r.Warnings = len(c.manifest.Files), c.copied, append(r.Warnings, c.warnings...)
	if len(c.warningCodes) > 0 {
		r.WarningCodes = append(r.WarningCodes, c.warningCodes...)
	}
	if len(r.Warnings) > 0 {
		p.MessageCoded(fmt.Sprintf("La copia terminó con %d avisos", len(r.Warnings)), "backup.msg.warnings", map[string]string{"n": strconv.Itoa(len(r.Warnings))})
	}
	if err := s.save(ctx, *r, false); err != nil {
		return errors.Join(err, dest.Delete(context.WithoutCancel(ctx), r.Key))
	}
	return nil
}

type counter struct {
	w io.Writer
	n int64
}

func (c *counter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n += int64(n)
	return n, err
}

// Frozen ejecuta do mientras el juego no guarda, para leer un mundo encendido sin que cambie a mitad.
// Si el juego no confirma que guardó, no se ejecuta nada.
func (s *Service) Frozen(ctx context.Context, inst *instance.Instance, b template.Backup, do func() error) error {
	if len(b.Before) == 0 {
		return fault.Conflict("este servidor no sabe pausar el guardado: apágalo para descargar el mundo")
	}
	defer s.afterHooks(inst, b)
	for _, h := range b.Before {
		if err := s.hook(ctx, inst, h); err != nil {
			return fault.Conflict("el juego no confirmó que guardó; inténtalo otra vez o apágalo")
		}
	}
	return do()
}

// beforeHooks pide al juego que guarde. Si no contesta, la copia sigue con un aviso: mejor
// una copia dudosa y señalada que ninguna.
func (s *Service) beforeHooks(ctx context.Context, inst *instance.Instance, b template.Backup, c *copier) error {
	if len(b.Before) == 0 {
		c.warnCoded("se copió con el juego encendido y la plantilla no sabe pedirle que guarde", "backup.warn.hot_no_hook", nil)
	}
	for _, h := range b.Before {
		if err := s.hook(ctx, inst, h); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			c.warnCoded("el juego no confirmó «"+h.Command+"»; la copia puede tener datos a medias", "backup.warn.hook_unconfirmed", map[string]string{"command": h.Command})
		}
	}
	return nil
}

func (s *Service) hook(ctx context.Context, inst *instance.Instance, h template.Hook) error {
	_, sub := inst.Subscribe(0)
	defer sub.Cancel()
	if err := s.Manager.Command(inst.ID(), h.Command); err != nil {
		return err
	}
	if h.Wait == "" {
		return nil
	}
	timeout := time.NewTimer(time.Duration(h.TimeoutS) * s.HookSecond)
	defer timeout.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout.C:
			return errors.New("sin respuesta")
		case e, ok := <-sub.C:
			if !ok {
				return errors.New("consola cortada")
			}
			// Un jugador no puede confirmar por el juego escribiendo en el chat.
			if e.Line == nil || e.Line.Level == console.LevelChat || e.Line.Level == console.LevelCommand || e.Line.Level == console.LevelSystem {
				continue
			}
			if h.Confirms(e.Line.Text) {
				return nil
			}
			if h.Rejects(e.Line.Text) {
				return errors.New("el juego no conoce ese comando")
			}
		}
	}
}

func (s *Service) afterHooks(inst *instance.Instance, b template.Backup) {
	for _, command := range b.After {
		if err := s.Manager.Command(inst.ID(), command); err != nil {
			s.Log.Warn("comando posterior a la copia", "instance", inst.ID(), "error", err)
		}
	}
}

// copier recorre la instancia y la mete en el archivo.
type copier struct {
	ctx          context.Context
	inst         *instance.Instance
	root         *os.Root
	exclude      glob.Set
	hot          bool
	started      bool
	copied       int64
	p            *task.Progress
	manifest     Manifest
	warnings     []string
	warningCodes []CodedText
}

func (c *copier) warn(text string) { c.warnCoded(text, "", nil) }

func (c *copier) warnCoded(text, code string, params map[string]string) {
	if len(c.warnings) < maxWarnings {
		c.warnings = append(c.warnings, text)
		c.warningCodes = append(c.warningCodes, CodedText{Code: code, Params: params})
	}
}

func (c *copier) skip(name, why, code string) {
	c.manifest.Skipped = append(c.manifest.Skipped, name)
	shown := shownPath(name)
	c.warnCoded(shown+": "+why, code, map[string]string{"path": shown})
}

func shownPath(name string) string { return strings.ToValidUTF8(name, "?") }

// walk visita lo que entra en la copia.
func (c *copier) walk(fn func(name string, info fs.FileInfo) error) error {
	return archive.Walk(c.ctx, c.root, ".", func(name string, info fs.FileInfo) error {
		switch {
		case name == ".":
			return nil
		case strings.EqualFold(name, files.Private) || c.exclude.Match(name):
			if info.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		return fn(name, info)
	})
}

func (c *copier) measure() (int64, error) {
	var total int64
	err := c.walk(func(_ string, info fs.FileInfo) error {
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func (c *copier) write(format archive.Format, w io.Writer) error {
	out, err := archive.NewWriter(format, w)
	if err != nil {
		return err
	}
	err = c.walk(func(name string, info fs.FileInfo) error {
		switch {
		case !utf8.ValidString(name):
			c.skip(name, "el nombre no es UTF-8 y no se copió", "backup.warn.skip_utf8")
			if info.IsDir() {
				return fs.SkipDir
			}
			return nil
		case info.IsDir():
			return out.Dir(name, info.ModTime())
		case !info.Mode().IsRegular():
			c.skip(name, "es un enlace o un archivo especial y no se copió", "backup.warn.skip_special")
			return nil
		}
		return c.file(out, name)
	})
	if err != nil {
		return err
	}
	data, err := json.Marshal(c.manifest)
	if err != nil {
		return err
	}
	if err := out.File(manifestName, int64(len(data)), false, c.manifest.CreatedAt, bytes.NewReader(data)); err != nil {
		return err
	}
	return out.Close()
}

// file añade un archivo. Con el juego apagado cualquier fallo de lectura detiene la copia;
// encendido, el archivo se omite y queda señalado.
func (c *copier) file(out *archive.Writer, name string) error {
	if !c.hot && !c.started && c.inst.Online() {
		c.started = true
		c.warnCoded("la instancia se encendió mientras se copiaba; la copia puede tener datos a medias", "backup.warn.started_during", nil)
	}
	in, info, err := archive.OpenRegular(c.root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // se borró mientras tanto
	}
	if err != nil {
		return c.unreadable(name, err)
	}
	defer in.Close()
	source := &tolerant{r: bufio.NewReaderSize(in, 128<<10), c: c}
	if _, err := source.r.Peek(1); err != nil && !errors.Is(err, io.EOF) {
		return c.unreadable(name, err) // en Windows un archivo bloqueado se abre, pero no se lee
	}
	h := sha256.New()
	size := info.Size()
	exec := info.Mode().Perm()&0o100 != 0
	if err := out.File(name, size, exec, info.ModTime(), io.TeeReader(files.Exactly(source, size), h)); err != nil {
		return err
	}
	if source.err != nil && !c.live() {
		return source.err
	}
	if source.n < size {
		c.warnCoded(name+": cambió mientras se copiaba", "backup.warn.changed", map[string]string{"path": name})
	}
	c.copied += size
	c.manifest.Files = append(c.manifest.Files, ManifestFile{name, size, hex.EncodeToString(h.Sum(nil))})
	return nil
}

func (c *copier) live() bool { return c.hot || c.started }

func (c *copier) unreadable(name string, err error) error {
	if !c.live() {
		return err
	}
	c.skip(name, "el juego lo tiene bloqueado y no se copió", "backup.warn.skip_locked")
	return nil
}

// tolerant convierte un fallo de lectura en final de archivo y lo recuerda: el tamaño ya se
// anunció en el archivo comprimido y hay que respetarlo.
type tolerant struct {
	r   *bufio.Reader
	c   *copier
	n   int64
	err error
}

func (t *tolerant) Read(b []byte) (int, error) {
	if err := t.c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := t.r.Read(b)
	t.n += int64(n)
	t.c.p.Add(int64(n))
	if err != nil && !errors.Is(err, io.EOF) {
		t.err, err = err, io.EOF
	}
	return n, err
}
