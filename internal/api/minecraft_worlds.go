package api

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/preflight"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/restart"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/tick"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/mc/worlds"
	"github.com/skulls562/colmena/internal/mc/worlds/mapa"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

const (
	// worldTimeout acota un cambio de mundo con su copia previa, que es de la instancia entera.
	worldTimeout = 2 * time.Hour
	// reasonWorld son las copias que se hacen solas antes de reiniciar o sustituir un mundo.
	reasonWorld backup.Reason = "pre_world"
)

// worldDefaults prepara lo que miran las rutas de Minecraft y completa lo que falte.
func (s *Server) worldDefaults() {
	s.worlds, s.ticks = worlds.New(), tick.New(s.Log)
	s.maps = mapa.New(cmp.Or(s.Context, context.Background()), s.Log)
	if s.Minecraft != nil {
		s.preflight = &preflight.Checker{Inspector: s.Minecraft.Inspector}
	}
	if s.Restarts == nil {
		s.Restarts = NewRestarts(s.Manager, schedule.Live{Manager: s.Manager, Backups: s.Backups}, restart.Config{Log: s.Log,
			Audit: func(user, action, target, detail string, err error) {
				Audit(s.Store, s.Log, "", user, action, target, detail, err)
			}})
	}
}

// NewRestarts une los reinicios con aviso a las instancias.
func NewRestarts(m *instance.Manager, live schedule.Live, c restart.Config) *restart.Service {
	c.Servers = restart.Live{Manager: m, Cycle: live}
	c.Publish = func(id string, o restart.Operation) { m.PublishRestart(id, o) }
	return restart.New(c)
}

// ---- mundos ----

type dimensionView struct {
	ID   string `json:"id"`
	Size int64  `json:"size_bytes"`
}

type datapackView struct {
	File        string `json:"file"`
	Folder      bool   `json:"folder"`
	Description string `json:"description"`
	Format      int    `json:"format"`
	Size        int64  `json:"size_bytes"`
	// Enabled falta si el servidor aún no lo conoce.
	Enabled *bool  `json:"enabled,omitempty"`
	Problem string `json:"problem,omitempty"`
}

type savedWorldView struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
	// Exists es false si el servidor lo creará al encenderse.
	Exists     bool            `json:"exists"`
	Size       int64           `json:"size_bytes"`
	ModifiedAt *time.Time      `json:"modified_at"`
	Seed       string          `json:"seed,omitempty"`
	MCVersion  string          `json:"mc_version,omitempty"`
	Folders    []string        `json:"folders"`
	Dimensions []dimensionView `json:"dimensions"`
	// Datapacks son los nombres y Packs, sus detalles.
	Datapacks []string       `json:"datapacks"`
	Packs     []datapackView `json:"packs"`
	// Problem explica por qué no se pudo leer el mundo del todo; falta si está bien.
	Problem string `json:"problem,omitempty"`
}

func viewDatapack(p worlds.Datapack) datapackView { return datapackView(p) }

func viewWorld(w worlds.World) savedWorldView {
	v := savedWorldView{Name: w.Name, Active: w.Active, Exists: w.Exists, Size: w.Size, Seed: w.Seed, MCVersion: w.MCVersion,
		Folders: append([]string{}, w.Folders...), Dimensions: []dimensionView{}, Datapacks: []string{}, Packs: []datapackView{}, Problem: w.Problem}
	if !w.ModifiedAt.IsZero() {
		v.ModifiedAt = &w.ModifiedAt
	}
	for _, d := range w.Dimensions {
		v.Dimensions = append(v.Dimensions, dimensionView(d))
	}
	for _, p := range w.Datapacks {
		v.Datapacks = append(v.Datapacks, p.File)
		v.Packs = append(v.Packs, viewDatapack(p))
	}
	return v
}

type worldsView struct {
	Worlds []savedWorldView `json:"worlds"`
	// NextSeed es la semilla del próximo mundo nuevo, vacía si será al azar.
	NextSeed string `json:"next_seed"`
}

func (s *Server) listWorlds(w http.ResponseWriter, r *http.Request) error {
	_, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	return s.use(r, false, func(_ *instance.Instance, folder *files.Folder) error {
		v, err := s.viewWorlds(r.Context(), folder, now)
		if err != nil {
			return err
		}
		s.writeJSON(w, http.StatusOK, v)
		return nil
	})
}

func (s *Server) viewWorlds(ctx context.Context, folder *files.Folder, now server.Situation) (worldsView, error) {
	list, err := s.worlds.List(ctx, folder.Root(), now.Version)
	v := worldsView{Worlds: []savedWorldView{}, NextSeed: list.NextSeed}
	for _, x := range list.Worlds {
		v.Worlds = append(v.Worlds, viewWorld(x))
	}
	return v, err
}

// changedWorldView es la respuesta a un cambio de mundo.
type changedWorldView struct {
	worldsView
	// Backup es la copia que se hizo antes.
	Backup string   `json:"backup"`
	Notes  []string `json:"notes"`
}

// worldChange es un cambio de mundo. check mira si se puede y do lo hace, con la copia ya guardada.
type worldChange struct {
	action, detail, reason, backup string
	check                          func(context.Context, *files.Folder, *task.Progress) error
	do                             func(context.Context, *files.Folder) error
}

// changeWorld hace un cambio de mundo como una tarea de la instancia, que tiene que estar apagada y queda
// reservada: comprueba, guarda una copia de la instancia entera y solo entonces toca nada. Espera a que
// termine y, si quien lo pidió se va, sigue hasta el final.
func (s *Server) changeWorld(w http.ResponseWriter, r *http.Request, inst *instance.Instance, c worldChange) (copied string, err error) {
	defer func() { s.audited(r, c.action, inst.ID(), shorten(c.detail), err) }()
	release, err := inst.Seize(c.reason)
	if err != nil {
		return "", err
	}
	if inst.Online() { // ya reservada: nadie puede encenderla después de mirar
		release()
		return "", errWorldInUse
	}
	user := currentUser(r).Username
	patient(w, worldTimeout+time.Minute)
	t, err := s.Tasks.Start(task.Spec{Instance: inst.ID(), Kind: c.action, User: user,
		Run: func(ctx context.Context, p *task.Progress) error {
			ctx, cancel := context.WithTimeout(ctx, worldTimeout)
			defer cancel()
			folder, err := files.Open(inst.Dir())
			if err != nil {
				return err
			}
			defer folder.Close()
			if err := c.check(ctx, folder, p); err != nil {
				return err
			}
			b, err := s.Backups.Take(ctx, inst, backup.Request{Name: c.backup, Reason: reasonWorld, User: user}, p)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return fault.Conflict("no se cambió nada porque falló la copia previa: %s", fault.Text(files.Explain(err)))
			}
			copied = b.ID
			if err := ctx.Err(); err != nil {
				return err
			}
			p.Step("Cambiando el mundo", 0)
			return c.do(ctx, folder)
		},
		After: func(error) { release() }})
	if err != nil {
		release()
		return "", err
	}
	err = s.Tasks.Wait(context.WithoutCancel(r.Context()), inst.ID(), t.ID)
	if errors.Is(err, context.Canceled) {
		err = fault.Conflict("se canceló; no se cambió nada")
	}
	return copied, err
}

var errWorldInUse = fault.Conflict("apaga el servidor antes de cambiar sus mundos")

// stoppedMinecraft busca una instancia de Minecraft ya instalada y apagada.
func (s *Server) stoppedMinecraft(r *http.Request) (*instance.Instance, server.Situation, error) {
	inst, now, err := s.minecraft(r)
	switch {
	case err != nil:
		return nil, now, err
	case inst.View().Install.Status != instance.InstallReady:
		return nil, now, fault.Conflict("espera a que termine la instalación")
	case now.Online:
		return nil, now, errWorldInUse
	}
	return inst, now, nil
}

func (s *Server) changedWorlds(w http.ResponseWriter, r *http.Request, status int, now server.Situation, copied string, notes []string) error {
	return s.use(r, false, func(_ *instance.Instance, folder *files.Folder) error {
		v, err := s.viewWorlds(r.Context(), folder, now)
		if err != nil {
			return err
		}
		s.writeJSON(w, status, changedWorldView{v, copied, append([]string{}, notes...)})
		return nil
	})
}

func (s *Server) resetWorld(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		// Name es la confirmación: el nombre exacto del mundo, escrito por la persona.
		Name          string  `json:"name"`
		Dimension     string  `json:"dimension"`
		Seed          *string `json:"seed"`
		DropDatapacks bool    `json:"drop_datapacks"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Name == "" {
		return badRequest("name", "escribe el nombre del mundo para confirmar")
	}
	inst, now, err := s.stoppedMinecraft(r)
	if err != nil {
		return err
	}
	what := worlds.Reset{World: in.Name, Dimension: in.Dimension, Seed: in.Seed, DropDatapacks: in.DropDatapacks}
	detail := in.Name
	if in.Dimension != "" {
		detail += " (" + in.Dimension + ")"
	}
	copied, err := s.changeWorld(w, r, inst, worldChange{action: "world.reset", detail: detail, reason: "se está reiniciando un mundo", backup: "Antes de reiniciar el mundo",
		check: func(ctx context.Context, f *files.Folder, _ *task.Progress) error {
			return s.worlds.Check(ctx, f.Root(), now.Version, what)
		},
		do: func(ctx context.Context, f *files.Folder) error {
			return s.worlds.Reset(ctx, f.Root(), now.Version, what)
		}})
	if err != nil {
		return err
	}
	return s.changedWorlds(w, r, http.StatusOK, now, copied, nil)
}

func (s *Server) uploadWorld(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query()
	inst, now, err := s.stoppedMinecraft(r)
	if err != nil {
		discardBody(w, r, s.MaxUpload+maxBody)
		return err
	}
	target := worlds.Target{Name: query.Get("name"), Replace: query.Get("replace") == "true", Keep: query.Get("activate") == "false", Wanted: now.Version}
	// Antes de guardar gigas en disco; si hay error, se descarta el cuerpo para que el cliente
	// reciba el 409/400 sin corte de conexión (RST).
	if err := s.use(r, false, func(_ *instance.Instance, f *files.Folder) error {
		target.Name, err = s.worlds.Resolve(f.Root(), target)
		return err
	}); err != nil {
		discardBody(w, r, s.MaxUpload+maxBody)
		return err
	}
	up, err := s.receive(w, r, inst, s.MaxUpload)
	if err != nil {
		return err
	}
	defer up.Close()
	var staged *worlds.Staged
	copied, err := s.changeWorld(w, r, inst, worldChange{action: "world.upload", detail: target.Name, reason: "se está subiendo un mundo", backup: "Antes de subir un mundo",
		check: func(ctx context.Context, _ *files.Folder, p *task.Progress) (err error) {
			staged, err = up.Open(ctx, now.Version, p)
			return err
		},
		do: func(context.Context, *files.Folder) error {
			_, err := s.worlds.Place(staged, target)
			return err
		}})
	if err != nil {
		return err
	}
	return s.changedWorlds(w, r, http.StatusCreated, now, copied, staged.Notes)
}

// discardBody descarta un cuerpo aún sin leer hasta limit antes de contestar un error, evitando
// que Go cierre el socket con RST cuando queda más de 256 KiB por leer.
func discardBody(w http.ResponseWriter, r *http.Request, limit int64) {
	if r.Body == nil || r.Body == http.NoBody || limit <= 0 {
		return
	}
	if r.ContentLength > limit {
		w.Header().Set("Connection", "close")
		return
	}
	reader := &steadyReader{ReadCloser: http.MaxBytesReader(w, r.Body, limit), rc: http.NewResponseController(w)}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		w.Header().Set("Connection", "close")
	}
}

// receive recibe un único archivo de un formulario sin reservar la instancia: un envío lento no la bloquea.
func (s *Server) receive(w http.ResponseWriter, r *http.Request, inst *instance.Instance, limit int64) (*worlds.Upload, error) {
	if r.ContentLength > limit+maxBody {
		w.Header().Set("Connection", "close")
		return nil, fault.TooLarge("el archivo supera el máximo de %d MB", limit>>20)
	}
	up, err := worlds.Receive(inst.Dir())
	if err != nil {
		return nil, err
	}
	if err := s.eachPart(w, r, limit+maxBody, func(_ string, part io.Reader) error { return up.Add(r.Context(), part, limit) }); err != nil {
		up.Close()
		return nil, err
	}
	return up, nil
}

func (s *Server) putSeed(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Seed *string `json:"seed"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Seed == nil {
		return badRequest("seed", "es obligatoria; vacía elige una al azar")
	}
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	err = s.use(r, true, func(_ *instance.Instance, f *files.Folder) error {
		return worlds.SetSeed(f.Root(), now.Version, *in.Seed)
	})
	s.audited(r, "world.seed", inst.ID(), shorten(*in.Seed), err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"next_seed": *in.Seed})
	return nil
}

func (s *Server) downloadWorld(w http.ResponseWriter, r *http.Request) error {
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	// Encendido, el juego deja de guardar mientras se lee; a medio arrancar o apagar no se puede.
	hot := now.Online
	if hot && (s.Backups == nil || inst.View().State != instance.StateRunning) {
		return fault.Conflict("espera a que el servidor termine de arrancar o de apagarse")
	}
	return s.use(r, true, func(_ *instance.Instance, f *files.Folder) error {
		world, err := s.worlds.Find(r.Context(), f.Root(), now.Version, r.PathValue("world"))
		if err != nil {
			return err
		}
		if !world.Exists {
			return fault.Conflict("ese mundo todavía no se ha creado")
		}
		attach(w, world.Name+".zip")
		if r.Method == http.MethodHead {
			return nil
		}
		out := &steadyWriter{ResponseWriter: w, rc: http.NewResponseController(w)}
		write := func() error {
			return world.WriteZip(r.Context(), f.Root(), out, func() error {
				if !hot && inst.Online() {
					return fault.Conflict("el servidor se encendió a mitad de la descarga")
				}
				return nil
			})
		}
		if hot {
			tpl, ok := s.Catalog.Get(inst.View().Template.ID)
			if !ok {
				return fault.Conflict("falta la plantilla de este servidor")
			}
			err = s.Backups.Frozen(r.Context(), inst, tpl.Backup, write)
			if err != nil && out.last.IsZero() {
				w.Header().Del("Content-Disposition")
				return err // no se llegó a enviar nada
			}
		} else {
			err = write()
		}
		s.audited(r, "world.download", inst.ID(), world.Name, err)
		if err != nil {
			s.Log.Warn("descarga de un mundo cortada", "instance", inst.ID(), "error", err)
			panic(http.ErrAbortHandler) // ya se envió una parte: que el navegador vea que está incompleta
		}
		return nil
	})
}

func (s *Server) addDatapack(w http.ResponseWriter, r *http.Request) error {
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	up, err := worlds.Receive(inst.Dir())
	if err != nil {
		return err
	}
	defer up.Close()
	name := ""
	if err := s.eachPart(w, r, worlds.MaxPack+maxBody, func(file string, part io.Reader) (err error) {
		if name, err = worlds.PackName(file); err != nil {
			return err
		}
		return up.Add(r.Context(), part, worlds.MaxPack)
	}); err != nil {
		return err
	}
	var pack worlds.Datapack
	err = s.use(r, true, func(_ *instance.Instance, f *files.Folder) error {
		world, err := s.worlds.Find(r.Context(), f.Root(), now.Version, r.PathValue("world"))
		if err != nil {
			return err
		}
		pack, err = up.AddPack(r.Context(), world, name, r.URL.Query().Get("replace") == "true")
		return err
	})
	s.audited(r, "world.datapack_add", inst.ID(), shorten(r.PathValue("world")+": "+name), err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusCreated, struct {
		datapackView
		RestartRequired bool `json:"restart_required"`
	}{viewDatapack(pack), inst.Online()})
	return nil
}

func (s *Server) removeDatapack(w http.ResponseWriter, r *http.Request) error {
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	pack := r.PathValue("pack")
	err = s.use(r, true, func(_ *instance.Instance, f *files.Folder) error {
		world, err := s.worlds.Find(r.Context(), f.Root(), now.Version, r.PathValue("world"))
		if err != nil {
			return err
		}
		return worlds.RemovePack(f.Root(), world, pack, currentUser(r).Username)
	})
	s.audited(r, "world.datapack_remove", inst.ID(), shorten(r.PathValue("world")+": "+pack), err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// dropUnread quita de server.properties lo que esa versión ya no lee.
func (s *Server) dropUnread(r *http.Request) error {
	_, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	return s.use(r, true, func(_ *instance.Instance, folder *files.Folder) error {
		mc, file, err := server.Properties(folder.Root(), now.Version)
		if err != nil {
			return err
		}
		if _, err := server.ReadLock(folder.Root()); err != nil {
			return fault.Conflict("%s", server.ErrNotInstalled)
		}
		var keys []string
		for _, x := range props.Unread(mc, file) {
			keys = append(keys, x.Key)
		}
		if len(keys) == 0 {
			return nil
		}
		_, err = folder.WriteText(r.Context(), props.FileName, string(file.Without(keys...).Bytes()), "")
		return err
	})
}

// ---- reinicio con aviso ----

type restartView struct {
	// Operation es la que está en marcha o la última, y null si no hubo ninguna.
	Operation *restart.Operation `json:"operation"`
}

func (s *Server) getRestart(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	var v restartView
	if o, ok := s.Restarts.Current(inst.ID()); ok {
		v.Operation = &o
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) beginRestart(w http.ResponseWriter, r *http.Request) error {
	var in restart.Options
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if in, err = in.Clean(); err != nil {
		return err
	}
	if in.Action == restart.ActionUpdate && !currentUser(r).Role.AtLeast(store.RoleAdmin) {
		return errForbidden // actualizar cambia los archivos del servidor, como reinstalarlo
	}
	o, err := s.Restarts.Begin(inst.ID(), currentUser(r).Username, in)
	s.audited(r, "minecraft.restart", inst.ID(), in.Action+", "+in.Mode, err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusAccepted, restartView{&o})
	return nil
}

func (s *Server) cancelRestart(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	o, err := s.Restarts.Cancel(inst.ID())
	s.audited(r, "minecraft.restart_cancel", inst.ID(), "", err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, restartView{&o})
	return nil
}

// isModded dice si los jugadores tienen que instalar también un cargador de mods, y cuál.
func isModded(software string) (loader string, ok bool) {
	sw, found := versions.Find(software)
	return sw.Name, found && sw.Kind == versions.KindMods
}
