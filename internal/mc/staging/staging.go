// Package staging hace copias de prueba de un servidor de Minecraft: otra instancia con el mismo mundo,
// plugins y ajustes, en otro puerto, donde ensayar una actualización o un mod. Lo que funcione se lleva a la
// original (Plan) y la copia se tira (Discard).
//
// Una copia nace callada: escucha solo en este equipo salvo que se pida lo contrario, sin portería, túnel ni
// arranque automático y sin abrir más puertos que el del juego.
package staging

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/updates"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

const (
	// MaxCopies es cuántas copias de prueba puede tener un servidor a la vez.
	MaxCopies = 2
	// TaskKind es la clase de la tarea que hace la copia. Es de la instancia original.
	TaskKind = "minecraft.staging"

	tag    = "pruebas"
	suffix = " (pruebas)"
	// maxName es el de los nombres de instancia.
	maxName = 60
	// spare es lo que tiene que quedar libre después de copiar.
	spare        = 2 << 30
	stopTimeout  = 2 * time.Minute
	storeTimeout = 10 * time.Second
	copying      = "se está copiando a una instancia de pruebas"
)

// State es la situación de una copia.
type State string

// Situaciones.
const (
	Creating State = "creating"
	Ready    State = "ready"
	Failed   State = "failed"
)

// WarningCode identifica un aviso de un plugin externo para mostrarlo en otro idioma.
type WarningCode struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
}

// Copy es una instancia de pruebas. Su JSON es parte del contrato de la API.
type Copy struct {
	// ID es el de la instancia de pruebas, que se usa como cualquier otra.
	ID     string `json:"id"`
	Name   string `json:"name"`
	State  State  `json:"state"`
	Error  string `json:"error"`
	Online bool   `json:"online"`
	Port   int    `json:"port"`
	// Network indica que se puede entrar desde otros equipos; si no, solo desde este.
	Network   bool   `json:"network"`
	Software  string `json:"software"`
	MCVersion string `json:"mc_version"`
	Build     string `json:"build"`
	// Warnings son los plugins que pueden actuar fuera de la copia, como un bot de Discord.
	Warnings     []string      `json:"warnings"`
	WarningCodes []WarningCode `json:"warning_codes,omitempty"`
	User         string        `json:"user"`
	CreatedAt    time.Time     `json:"created_at"`
	// Promoted es cuándo se llevaron sus cambios a la original por última vez.
	Promoted *time.Time `json:"promoted_at"`
}

// note es lo que se guarda de una copia.
type note struct {
	Source       string        `json:"source"`
	Network      bool          `json:"network"`
	Warnings     []string      `json:"warnings"`
	WarningCodes []WarningCode `json:"warning_codes,omitempty"`
	User         string        `json:"user"`
	CreatedAt    time.Time     `json:"created_at"`
	Promoted     *time.Time    `json:"promoted_at"`
	// Base es lo que había al copiar: con ello se sabe qué cambió después en cada lado.
	Base      []content.Mark `json:"base"`
	MCVersion string         `json:"mc_version"`
	Build     string         `json:"build"`

	id string
}

// Options configura un Service.
type Options struct {
	Store   *store.Store
	Manager *instance.Manager
	Backups *backup.Service
	Tasks   *task.Runner
	Content *content.Service
	Updates *updates.Engine
	Audit   func(user, action, target, detail string, err error)
	Log     *slog.Logger
}

// Service lleva las copias de prueba.
type Service struct{ Options }

// New crea un Service.
func New(o Options) *Service {
	if o.Audit == nil {
		o.Audit = func(string, string, string, string, error) {}
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{o}
}

func (s *Service) save(ctx context.Context, n note) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	data, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return s.Store.PutDoc(ctx, store.MinecraftStaging, store.Doc{ID: n.id, InstanceID: n.id, Data: data, CreatedAt: n.CreatedAt})
}

func (s *Service) notes(ctx context.Context) ([]note, error) {
	docs, err := s.Store.Docs(ctx, store.MinecraftStaging, "")
	if err != nil {
		return nil, err
	}
	out := []note{}
	for _, d := range docs {
		n := note{id: d.ID}
		if err := json.Unmarshal(d.Data, &n); err != nil {
			return nil, fmt.Errorf("la ficha de la copia de pruebas %s está dañada: %w", d.ID, err)
		}
		out = append(out, n)
	}
	return out, nil
}

// SourceOf dice de qué instancia es copia otra, o «» si no lo es.
func (s *Service) SourceOf(ctx context.Context, id string) (string, error) {
	list, err := s.notes(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(list, func(n note) bool { return n.id == id })
	if i < 0 {
		return "", nil
	}
	if _, err := s.Manager.Get(list[i].Source); err != nil {
		return "", nil // la original se borró: la copia ya es una instancia más
	}
	return list[i].Source, nil
}

// List devuelve las copias de una instancia, la más vieja primero.
func (s *Service) List(ctx context.Context, source string) ([]Copy, error) {
	list, err := s.notes(ctx)
	if err != nil {
		return nil, err
	}
	out := []Copy{}
	for _, n := range list {
		if n.Source != source {
			continue
		}
		if inst, err := s.Manager.Get(n.id); err == nil {
			out = append(out, view(inst, n))
		}
	}
	return out, nil
}

func view(inst *instance.Instance, n note) Copy {
	v := inst.View()
	c := Copy{
		ID: v.ID, Name: v.Name, State: Ready, Online: inst.Online(), Network: n.Network,
		Warnings: append([]string{}, n.Warnings...), WarningCodes: slices.Clone(n.WarningCodes),
		User: n.User, CreatedAt: n.CreatedAt, Promoted: n.Promoted,
	}
	for _, p := range v.Ports {
		if p.Key == "game" {
			c.Port = p.Port
		}
	}
	switch v.Install.Status {
	case instance.InstallReady:
	case instance.InstallFailed:
		c.State, c.Error = Failed, v.Install.Error
	case instance.InstallPending, instance.InstallInstalling:
		c.State = Creating
	}
	if now, err := server.Installation(inst.Dir()); err == nil {
		c.Software, c.MCVersion, c.Build = now.Software, now.MCVersion, now.Build
	}
	return c
}

// Input es una copia pedida. Name y Port vacíos los elige Colmena.
type Input struct {
	Name    string
	Port    int
	Network bool
	User    string
}

// Create copia un servidor en segundo plano, encendido o apagado, a una instancia nueva. La tarea es de la
// instancia original y su Ref, el id de la copia.
func (s *Service) Create(ctx context.Context, src *instance.Instance, in Input) (Copy, task.Task, error) {
	none := func(err error) (Copy, task.Task, error) { return Copy{}, task.Task{}, err }
	if src.View().Install.Status != instance.InstallReady {
		return none(fault.Conflict("espera a que termine la instalación"))
	}
	if _, err := server.Installation(src.Dir()); err != nil {
		return none(fault.Conflict("%v", err))
	}
	if from, err := s.SourceOf(ctx, src.ID()); err != nil || from != "" {
		return none(cmp.Or(err, fault.Conflict("esta ya es una instancia de pruebas: haz la copia desde la original")))
	}
	have, err := s.List(ctx, src.ID())
	if err != nil {
		return none(err)
	}
	if len(have) >= MaxCopies {
		return none(fault.Conflict("este servidor ya tiene %d copias de prueba: descarta una antes", MaxCopies))
	}
	name := in.Name
	if strings.TrimSpace(name) == "" {
		name = src.View().Name
		if r := []rune(name); len(r)+len([]rune(suffix)) > maxName {
			name = string(r[:maxName-len([]rune(suffix))])
		}
		name += suffix
	}
	input := instance.Input{Name: &name, Tags: &[]string{tag}}
	if in.Port != 0 {
		input.Ports = map[string]int{"game": in.Port}
	}
	release, err := src.Use()
	if err != nil {
		return none(err)
	}
	inst, done, err := s.Manager.Duplicate(ctx, src.ID(), input)
	if err != nil {
		release()
		return none(err)
	}
	n := note{id: inst.ID(), Source: src.ID(), Network: in.Network, Warnings: []string{}, User: in.User, CreatedAt: time.Now().UTC().Truncate(time.Millisecond)}
	drop := func(err error) {
		done(err)
		if perr := s.Manager.Purge(context.WithoutCancel(ctx), inst.ID()); perr != nil {
			s.Log.Error("borrar una copia de pruebas a medias", "instance", inst.ID(), "error", perr)
		}
	}
	if err := s.save(ctx, n); err != nil {
		drop(err)
		release()
		return none(err)
	}
	t, err := s.Tasks.Start(task.Spec{Instance: src.ID(), Kind: TaskKind, User: in.User, Ref: inst.ID(),
		Run: func(ctx context.Context, p *task.Progress) error { return s.fill(ctx, src, inst, n, p) },
		After: func(err error) {
			release()
			if err != nil {
				drop(err)
			} else {
				done(nil)
			}
			detail := name
			if err != nil {
				detail += ": " + fault.Text(err)
			}
			s.Audit(in.User, "minecraft.staging.create", src.ID(), detail, err)
		}})
	if err != nil {
		drop(err)
		release()
		return none(err)
	}
	return view(inst, n), t, nil
}

// fill llena la carpeta de la copia. Pasa por una copia de seguridad de paso: es la que sabe pedir al juego que
// guarde y comprobar que cada archivo llega entero.
func (s *Service) fill(ctx context.Context, src, inst *instance.Instance, n note, p *task.Progress) error {
	p.Step("Calculando el tamaño", 0)
	size, err := folderSize(ctx, src.Dir())
	if err != nil {
		return err
	}
	// Mientras dura hay dos copias más: la comprimida y la extraída.
	if err := files.Room(inst.Dir(), 2*size, spare); err != nil {
		return err
	}
	b, err := s.Backups.Take(ctx, src, backup.Request{Name: "Para la instancia de pruebas", Reason: backup.ReasonStaging, User: n.User}, p)
	if err != nil {
		return err
	}
	defer func() {
		if _, err := s.Backups.Delete(context.WithoutCancel(ctx), src.ID(), b.ID); err != nil {
			s.Log.Error("borrar la copia de paso", "instance", src.ID(), "backup", b.ID, "error", err)
		}
	}()
	if err := s.Backups.Unpack(ctx, src.ID(), b.ID, inst.Dir(), p); err != nil {
		return err
	}
	p.Step("Separándola de la original", 0)
	if err := server.Detach(inst.Dir(), n.Network); err != nil {
		return files.Explain(err)
	}
	now, err := server.Installation(inst.Dir())
	if err != nil {
		return fault.Conflict("%v", err)
	}
	n.MCVersion, n.Build = now.MCVersion, now.Build
	if _, err := content.TargetFor(now.Software, now.MCVersion); err == nil { // vanilla no tiene plugins ni mods
		if n.Base, err = s.Content.Marks(ctx, inst.Dir()); err != nil {
			return err
		}
	}
	n.Warnings, n.WarningCodes = outsiders(n.Base)
	p.Message("La instancia de pruebas está lista. Enciéndela cuando quieras.")
	return s.save(ctx, n)
}

func folderSize(ctx context.Context, dir string) (int64, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	var total int64
	err = archive.Walk(ctx, root, ".", func(name string, info fs.FileInfo) error {
		if strings.EqualFold(name, files.Private) {
			return fs.SkipDir
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total, files.Explain(err)
}

// known son plugins y mods que actúan fuera del servidor: en una copia harían lo mismo que en la original.
var known = []struct{ name, does, code string }{
	{"DiscordSRV", "escribe en tu Discord con el mismo bot", "outsider.discord"},
	{"Votifier", "recibe votos en un puerto propio", "outsider.votifier"},
	{"NuVotifier", "recibe votos en un puerto propio", "outsider.votifier"},
	{"Geyser", "abre el puerto de Bedrock, que ya usa la original", "outsider.geyser"},
	{"Dynmap", "abre su página web en el mismo puerto", "outsider.webmap"},
	{"BlueMap", "abre su página web en el mismo puerto", "outsider.webmap"},
	{"squaremap", "abre su página web en el mismo puerto", "outsider.webmap"},
	{"Pl3xMap", "abre su página web en el mismo puerto", "outsider.webmap"},
	{"Plan", "abre su página web y puede compartir base de datos", "outsider.plan"},
	{"Simple Voice Chat", "abre un puerto de voz propio", "outsider.voice"},
	{"LuckPerms", "si usa MySQL u otra base de datos externa, cambia la de verdad", "outsider.luckperms"},
	{"CoreProtect", "si usa MySQL, escribe en la base de datos de verdad", "outsider.coreprotect"},
}

func outsiders(list []content.Mark) ([]string, []WarningCode) {
	out := []string{}
	var codes []WarningCode
	for _, k := range known {
		if slices.ContainsFunc(list, func(m content.Mark) bool { return content.Same(m.Name, k.name) }) {
			out = append(out, "«"+k.name+"» "+k.does+".")
			codes = append(codes, WarningCode{Code: k.code, Params: map[string]string{"name": k.name}})
		}
	}
	return out, codes
}

// find busca una copia de una instancia.
func (s *Service) find(ctx context.Context, source, id string) (*instance.Instance, note, error) {
	list, err := s.notes(ctx)
	if err != nil {
		return nil, note{}, err
	}
	i := slices.IndexFunc(list, func(n note) bool { return n.id == id && n.Source == source })
	if i < 0 {
		return nil, note{}, fault.NotFound("esa instancia de pruebas no existe")
	}
	inst, err := s.Manager.Get(id)
	return inst, list[i], err
}

// Discard apaga una copia y la borra para siempre, con sus propias copias de seguridad.
func (s *Service) Discard(ctx context.Context, source, id string) (string, error) {
	inst, n, err := s.find(ctx, source, id)
	if err != nil {
		return "", err
	}
	c := view(inst, n)
	name := c.Name
	if c.State != Ready && c.State != Failed {
		return name, fault.Conflict("la instancia de pruebas todavía se está creando; espera a que termine")
	}
	stopping, cancel := context.WithTimeout(ctx, stopTimeout)
	defer cancel()
	if err := inst.Drain(stopping); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = fault.Conflict("la instancia de pruebas no terminó de apagarse")
		}
		return name, err
	}
	// Reservarla comprueba que nadie la esté usando antes de borrar nada suyo.
	release, err := inst.Seize("se está descartando")
	if err != nil {
		return name, err
	}
	err = s.Backups.Forget(ctx, id)
	release()
	if err != nil {
		return name, err
	}
	if err := s.Manager.Purge(ctx, id); err != nil {
		return name, err
	}
	s.Tasks.Forget(id)
	return name, nil
}

// Recover borra las copias que un corte dejó a medias. Se llama antes de encender nada.
func (s *Service) Recover(ctx context.Context) {
	list, err := s.notes(ctx)
	if err != nil {
		s.Log.Error("leer las copias de pruebas", "error", err)
		return
	}
	for _, n := range list {
		if n.MCVersion != "" {
			continue // terminó
		}
		if err := s.Manager.Purge(ctx, n.id); err != nil {
			s.Log.Error("borrar una copia de pruebas a medias", "instance", n.id, "error", err)
		}
	}
}
