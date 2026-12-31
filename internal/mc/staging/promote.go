package staging

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/updates"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/safepath"
	"github.com/skulls562/colmena/internal/task"
)

// Promotion es lo que se lleva a la original. Los plugins, mods y la versión van siempre; el mundo, solo si se
// pide: el de la original tiene lo que han jugado los demás.
type Promotion struct{ World bool }

// Plan prepara llevar a dst lo que cambió en su copia. Se hace con updates.Engine, así que lleva copia previa,
// comprobación y marcha atrás.
func (s *Service) Plan(ctx context.Context, dst *instance.Instance, id string, in Promotion) (*updates.Plan, error) {
	copied, n, err := s.find(ctx, dst.ID(), id)
	if err != nil {
		return nil, err
	}
	switch {
	case dst.View().Install.Status != instance.InstallReady:
		return nil, fault.Conflict("espera a que termine la instalación")
	case copied.View().Install.Status != instance.InstallReady:
		return nil, fault.Conflict("la instancia de pruebas no está lista")
	case copied.Online():
		return nil, fault.Conflict("apaga la instancia de pruebas antes de pasar sus cambios")
	}
	theirs, err := server.Installation(copied.Dir())
	if err != nil {
		return nil, fault.Conflict("la instancia de pruebas: %v", err)
	}
	mine, err := server.Installation(dst.Dir())
	if err != nil {
		return nil, fault.Conflict("%v", err)
	}
	if theirs.Software != mine.Software {
		return nil, fault.Conflict("la instancia de pruebas usa otro software que esta")
	}
	p := &updates.Plan{Partial: true, Preview: updates.Preview{
		Kind: updates.Promote, Title: "Pasar lo probado en «" + copied.View().Name + "»",
		TitleCode: "staging.promote", TitleParams: map[string]string{"name": copied.View().Name},
	}}
	if !wasStarted(copied.Dir()) {
		p.Risks = append(p.Risks, updates.Risk{ID: "never_started", Level: updates.Confirm, Title: "La copia no se ha encendido nunca",
			Detail: "No se sabe si lo que cambiaste en ella funciona. Enciéndela y entra antes de pasarlo."})
	}
	sw, _ := versions.Find(mine.Software)
	var rel *versions.Release
	if theirs.MCVersion != n.MCVersion || theirs.Build != n.Build { // en la copia se cambió de versión
		if rel, err = s.release(ctx, sw, theirs, mine); err != nil {
			return nil, err
		}
	}
	if rel != nil {
		p.Risks = append(p.Risks, updates.ServerRisks(dst.Dir(), mine, *rel)...)
		p.Changes = append(p.Changes, updates.Change{Action: updates.ActionUpdate, Name: sw.Name, From: updates.Label(mine.MCVersion, mine.Build), To: updates.Label(rel.MCVersion, rel.Build)})
	} else if theirs.MCVersion != mine.MCVersion {
		return nil, fault.Conflict("esta instancia pasó a Minecraft %s después de hacer la copia, que sigue en %s: haz una copia nueva", mine.MCVersion, theirs.MCVersion)
	}
	plugins := sw.Kind != versions.KindVanilla
	if plugins {
		if err := s.delta(ctx, dst, copied, n, p); err != nil {
			return nil, err
		}
	}
	if in.World {
		at := n.CreatedAt.Format("2006-01-02 15:04")
		p.Changes = append(p.Changes, updates.Change{Action: updates.ActionUpdate, Name: "Mundo", Detail: "el de la copia sustituye al de aquí"})
		p.Risks = append(p.Risks, updates.Risk{ID: "world_replaced", Level: updates.Confirm, Title: "Se pierde lo que se jugó desde la copia",
			Detail: "El mundo de este servidor se cambia por el de la instancia de pruebas, hecha el " + at + " UTC. Lo construido desde entonces solo quedará en la copia previa.",
			Params: map[string]string{"at": at}})
	}
	p.AddNote("Los ajustes que cambiaste en la copia (server.properties y la configuración de los plugins) no se pasan.", "note.staging_settings", nil)
	p.Apply = func(ctx context.Context, w *updates.Work) ([]updates.Change, error) {
		return p.Changes, s.carry(ctx, w, copied, n, rel, plugins, in.World)
	}
	return p, nil
}

// wasStarted mira si la copia llegó a encenderse: su registro no viene de la original.
func wasStarted(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "logs", "latest.log"))
	return err == nil
}

// release busca la versión que se probó; nil si la original ya la tiene.
func (s *Service) release(ctx context.Context, sw versions.Software, theirs, mine server.Installed) (*versions.Release, error) {
	loader := ""
	if sw.Loader != "" {
		loader = theirs.Build
	}
	rel, err := s.Updates.Releases.ResolveBuild(ctx, theirs.Software, theirs.MCVersion, loader)
	if err != nil {
		return nil, err
	}
	if rel.MCVersion == mine.MCVersion && rel.Build == mine.Build {
		return nil, nil
	}
	return &rel, nil
}

func (s *Service) delta(ctx context.Context, dst, copied *instance.Instance, n note, p *updates.Plan) error {
	d, err := s.Content.Compare(ctx, n.Base, copied.Dir(), dst.Dir())
	if err != nil {
		return err
	}
	for _, x := range d.Put {
		c := updates.Change{Action: updates.ActionAdd, Name: x.To.Name, To: x.To.Version}
		if x.From.File != "" {
			c.Action, c.From = updates.ActionUpdate, x.From.Version
		}
		switch {
		case x.To.Disabled() && !x.From.Disabled():
			c.Detail = "queda desactivado"
		case x.From.Disabled() && !x.To.Disabled():
			c.Detail = "se activa"
		}
		p.Changes = append(p.Changes, c)
	}
	for _, m := range d.Remove {
		p.Changes = append(p.Changes, updates.Change{Action: updates.ActionRemove, Name: m.Name, From: m.Version})
	}
	if len(d.Clash) > 0 {
		p.Risks = append(p.Risks, updates.Risk{ID: "changed_here_too", Level: updates.Confirm, Title: "También cambiaron aquí después de la copia", Items: d.Clash,
			Detail: "Se quedará la versión de la instancia de pruebas."})
	}
	if len(d.Kept) > 0 {
		p.Risks = append(p.Risks, updates.Risk{ID: "kept_here", Level: updates.Info, Title: "Los quitaste en la copia, pero aquí se actualizaron", Items: d.Kept,
			Detail: "Se quedan: si ya no los quieres, quítalos a mano."})
	}
	return nil
}

// carry hace el cambio en la original, con las dos instancias reservadas.
func (s *Service) carry(ctx context.Context, w *updates.Work, copied *instance.Instance, n note, rel *versions.Release, plugins, world bool) error {
	if copied.Online() {
		return fault.Conflict("la instancia de pruebas se encendió mientras tanto; apágala y vuelve a empezar")
	}
	release, err := copied.Seize("se están pasando sus cambios a la original")
	if err != nil {
		return err
	}
	defer release()
	if rel != nil {
		loader := ""
		if sw, _ := versions.Find(rel.Software); sw.Loader != "" {
			loader = rel.Build
		}
		if err := w.InstallServer(ctx, rel.MCVersion, loader); err != nil {
			return err
		}
	}
	if plugins {
		if _, err := s.Content.Merge(ctx, w.Place, copied.Dir(), n.Base, w.Progress); err != nil {
			return err
		}
		if theirs, mine := content.PackOf(copied.Dir()), content.PackOf(w.Place.Dir); theirs != nil && (mine == nil || mine.VersionID != theirs.VersionID || mine.Version != theirs.Version) {
			if err := content.SetPack(w.Place.Dir, theirs); err != nil {
				return files.Explain(err)
			}
		}
	}
	if world {
		if err := moveWorld(ctx, copied.Dir(), w.Place.Dir, w.Progress); err != nil {
			return err
		}
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	n.Promoted = &at
	return s.save(ctx, n)
}

// moveWorld cambia el mundo de una instancia por el de otra. Lo copia entero aparte antes de quitar el que hay.
func moveWorld(ctx context.Context, from, to string, p *task.Progress) error {
	src, err := os.OpenRoot(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer dst.Close()
	theirs, err := worldName(src)
	if err != nil {
		return err
	}
	mine, err := worldName(dst)
	if err != nil {
		return err
	}
	var size int64
	var dims []string
	for _, dim := range dimensions {
		n, err := treeSize(ctx, src, theirs+dim)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return files.Explain(err)
		}
		size, dims = size+n, append(dims, dim)
	}
	if !slices.Contains(dims, "") {
		return fault.Conflict("la instancia de pruebas no tiene ningún mundo")
	}
	if err := files.Room(to, size, files.MinFree); err != nil {
		return err
	}
	tmp, clean, err := content.TempDir(dst)
	if err != nil {
		return err
	}
	defer clean()
	p.Step("Copiando el mundo", size)
	for i, dim := range dims {
		if err := copyTree(ctx, src, theirs+dim, dst, path.Join(tmp, "nuevo"+strconv.Itoa(i)), p); err != nil {
			return files.Explain(err)
		}
	}
	for i, dim := range dimensions {
		if err := dst.Rename(mine+dim, path.Join(tmp, "viejo"+strconv.Itoa(i))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return files.Explain(err)
		}
	}
	for i, dim := range dims {
		if err := dst.Rename(path.Join(tmp, "nuevo"+strconv.Itoa(i)), mine+dim); err != nil {
			return files.Explain(err)
		}
	}
	return nil
}

// dimensions son las carpetas de un mundo: Paper guardó durante años el Nether y el End aparte.
var dimensions = []string{"", "_nether", "_the_end"}

// worldName es la carpeta del mundo. Lo dice un archivo que el juego puede escribir: solo vale una carpeta
// de la propia instancia que no sea la de Colmena.
func worldName(root *os.Root) (string, error) {
	_, file, err := server.Properties(root, "")
	if err != nil {
		return "", err
	}
	name := server.LevelName(file)
	clean, err := safepath.Clean(name)
	if err != nil || clean != name || name == "." || strings.Contains(name, "/") || strings.EqualFold(name, files.Private) {
		return "", fault.Conflict("el nombre del mundo no es válido: revisa level-name en los ajustes")
	}
	if _, err := root.Lstat(name + "/level.dat"); err != nil {
		if _, err := root.Lstat(name); err == nil {
			return "", fault.Conflict("la carpeta «%s» no parece un mundo: no tiene level.dat", name)
		}
	}
	return name, nil
}

func treeSize(ctx context.Context, root *os.Root, name string) (int64, error) {
	if _, err := root.Lstat(name); err != nil {
		return 0, err
	}
	var total int64
	err := archive.Walk(ctx, root, name, func(_ string, info fs.FileInfo) error {
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

const (
	dirPerm  = 0o750
	filePerm = 0o640
	lockName = "session.lock"
)

// copyTree copia una carpeta entre dos instancias. Los enlaces no se siguen ni se copian.
func copyTree(ctx context.Context, src *os.Root, from string, dst *os.Root, to string, p *task.Progress) error {
	return archive.Walk(ctx, src, from, func(name string, info fs.FileInfo) error {
		target := path.Join(to, strings.TrimPrefix(name, from))
		switch {
		case info.IsDir():
			return dst.MkdirAll(target, dirPerm)
		case !info.Mode().IsRegular() || path.Base(name) == lockName:
			return nil
		}
		in, _, err := archive.OpenRegular(src, name)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := dst.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, in)
		p.Add(n)
		return errors.Join(err, out.Close(), ctx.Err())
	})
}
