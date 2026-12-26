package worlds

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/disk"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/safepath"
	"github.com/skulls562/colmena/internal/task"
)

const (
	// maxFiles son los archivos que puede tener un mundo subido; uno enorme tiene decenas de miles.
	maxFiles = 300_000
	// maxDeep es a cuántas carpetas de profundidad se busca el mundo dentro del archivo.
	maxDeep = 4
	// maxLevels acota los level.dat que se tienen en cuenta.
	maxLevels = 200
)

// Upload es un archivo que se está recibiendo. Hay que cerrarlo.
type Upload struct {
	root   *os.Root
	dir    string
	tmp    string
	remove func()
	size   int64
	keep   bool
}

// Receive empieza un envío. Recibir no toca nada de la instancia, así que no hace falta reservarla.
func Receive(dir string) (*Upload, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	tmp, remove, err := content.TempDir(root)
	if err != nil {
		root.Close()
		return nil, err
	}
	return &Upload{root: root, dir: dir, tmp: tmp, remove: remove}, nil
}

// Close borra lo que no se colocó, salvo que un fallo al deshacer haya dejado un mundo apartado.
func (u *Upload) Close() {
	if !u.keep {
		u.remove()
	}
	u.root.Close()
}

func (u *Upload) file() string { return path.Join(u.tmp, "envio") }

// Add recibe el archivo, de limit bytes como mucho. Solo admite uno. Los errores de r llegan tal cual.
func (u *Upload) Add(ctx context.Context, r io.Reader, limit int64) error {
	if err := files.Room(u.dir, 1, files.MinFree); err != nil {
		return err
	}
	free, err := disk.Free(u.dir)
	if err != nil {
		return err
	}
	out, err := u.root.OpenFile(u.file(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if errors.Is(err, fs.ErrExist) {
		return fault.Invalid("file", "sube un solo archivo cada vez")
	}
	if err != nil {
		return files.Explain(err)
	}
	room := free - files.MinFree
	n, err := io.Copy(out, io.LimitReader(&cancelable{ctx, r}, min(limit, room)+1))
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	switch {
	case n > limit:
		return fault.TooLarge("el archivo supera el máximo de %d MB", limit>>20)
	case n > room:
		return fault.NoSpace("no queda espacio en el disco")
	}
	u.size = n
	return nil
}

// Target es dónde y cómo se coloca un mundo subido.
type Target struct {
	// Name es la carpeta que tendrá; vacía, la del mundo que usa el servidor.
	Name string
	// Replace permite sustituir uno que ya existe.
	Replace bool
	// Keep no cambia el mundo que abre el servidor.
	Keep bool
	// Wanted es la versión elegida en la instancia, por si no hay ninguna instalada.
	Wanted string
}

// Carpetas del servidor con las que un mundo se confundiría.
var reserved = []string{"plugins", "mods", "config", "libraries", "versions", "logs", "cache", "crash-reports", "defaultconfigs", "kubejs", "scripts", "bundler", "resourcepacks", "datapacks"}

// Resolve comprueba el destino y devuelve su nombre. Conviene llamarlo antes de recibir gigas en balde.
func (s *Service) Resolve(root *os.Root, t Target) (string, error) {
	_, file, err := server.Properties(root, t.Wanted)
	if err != nil {
		return "", err
	}
	name := cmp.Or(t.Name, server.LevelName(file))
	switch {
	case !folderName(root, name) || len(name) > 64 || strings.HasPrefix(name, "."):
		return "", fault.Invalid("name", "el nombre debe ser el de una carpeta normal, sin rutas y de hasta 64 letras")
	case baseOf(name) != "" || isReserved(name):
		return "", fault.Invalid("name", "ese nombre lo usa el servidor para otra cosa; elige otro")
	}
	existing := parts(root, name)
	if t.Replace {
		if others := foreign(root, name); others != "" {
			return "", fault.Conflict("ya hay una carpeta «%s» que no es un mundo; elige otro nombre", others)
		}
		if err := checkDeletable(context.Background(), root, existing); err != nil {
			return "", err
		}
		return name, nil
	}
	for _, dir := range existing {
		if dir != name || !onlyPacks(root, name) {
			return "", &fault.Error{Kind: fault.KindConflict, Field: "replace", Message: "ya hay un mundo «" + name + "»; confirma que quieres sustituirlo (antes se hace una copia)"}
		}
		if hasPacks(root, name) {
			return "", &fault.Error{Kind: fault.KindConflict, Field: "replace", Message: "el mundo «" + name + "» ya tiene paquetes de datos; confirma que quieres sustituirlo (antes se hace una copia)"}
		}
	}
	if err := checkDeletable(context.Background(), root, existing); err != nil {
		return "", err
	}
	return name, nil
}

// foreign busca, entre las carpetas que ocuparía un mundo, una que no lo sea.
func foreign(root *os.Root, name string) string {
	for _, dir := range parts(root, name) {
		if !begun(root, dir) && !(dir == name && onlyPacks(root, name)) && !isDir(root, path.Join(dir, "DIM-1")) && !isDir(root, path.Join(dir, "DIM1")) {
			return dir
		}
	}
	return ""
}

// onlyPacks indica que la carpeta de un mundo solo tiene paquetes de datos, a la espera de que el
// servidor lo cree.
func onlyPacks(root *os.Root, name string) bool {
	items, err := archive.ReadDir(root, name)
	return err == nil && !slices.ContainsFunc(items, func(i fs.FileInfo) bool { return i.Name() != packsDir || !i.IsDir() })
}

// hasPacks indica si la carpeta de paquetes de datos del mundo tiene algo que se perdería al sustituirlo.
func hasPacks(root *os.Root, name string) bool {
	items, err := archive.ReadDir(root, path.Join(name, packsDir))
	return (err == nil && len(items) > 0) || (err != nil && !errors.Is(err, fs.ErrNotExist))
}

// Staged es un mundo subido, ya extraído y comprobado, a falta de ponerlo en su sitio.
type Staged struct {
	// MCVersion es con la que se guardó, vacía si no se sabe.
	MCVersion string
	Files     int
	// Notes es lo que conviene saber.
	Notes []string

	u     *Upload
	found found
}

// Open extrae el archivo aparte y comprueba que trae un mundo que este servidor puede abrir. No toca
// nada de la instancia.
func (u *Upload) Open(ctx context.Context, wanted string, p *task.Progress) (*Staged, error) {
	f, info, err := archive.OpenRegular(u.root, u.file())
	if err != nil {
		return nil, fault.Invalid("file", "no llegó ningún archivo")
	}
	defer f.Close()
	format, ok := sniff(f)
	if !ok {
		return nil, fault.Invalid("file", "sube el mundo en un .zip, .tar.gz o .tar.zst")
	}
	free, err := disk.Free(u.dir)
	if err != nil {
		return nil, err
	}
	p.StepCoded("Extrayendo el mundo", "worlds.step.extract", nil, info.Size())
	out := path.Join(u.tmp, "x")
	if err := u.root.Mkdir(out, dirPerm); err != nil {
		return nil, files.Explain(err)
	}
	var levels []string
	limits := archive.Limits{Entries: maxFiles, Bytes: max(1, free-files.MinFree)}
	sum, err := archive.Extract(ctx, u.root, out, format, f, info.Size(), limits, safepath.Clean, p.Add, func(e archive.Entry, name string, r io.Reader) (io.Reader, bool, error) {
		if junk(name) {
			return r, true, nil
		}
		if !e.Dir && path.Base(name) == levelFile && strings.Count(name, "/") <= maxDeep && len(levels) < maxLevels {
			levels = append(levels, path.Dir(name))
		}
		return r, false, nil
	})
	if err != nil {
		return nil, asFile(files.Explain(err))
	}
	st := &Staged{Files: sum.Files, u: u, Notes: []string{}}
	if st.found, err = locate(levels); err != nil {
		return nil, err
	}
	if sum.Skipped > 0 {
		st.Notes = append(st.Notes, "Se dejaron fuera enlaces o archivos especiales que traía.")
	}
	level, err := readLevel(u.root, path.Join(out, st.found.main, levelFile))
	if err != nil {
		return nil, fault.Invalid("file", "su level.dat está dañado o no es de Minecraft Java")
	}
	st.MCVersion = level.version
	return st, st.check(server.VersionOf(u.root, wanted))
}

func (st *Staged) check(mc string) error {
	switch {
	case Newer(st.MCVersion, mc):
		return fault.Conflict("ese mundo se guardó con Minecraft %s y este servidor es %s: abrirlo lo estropearía. Actualiza antes el servidor", st.MCVersion, mc)
	case st.MCVersion == "":
		st.Notes = append(st.Notes, "No se sabe con qué versión de Minecraft se guardó; si es más nueva que la del servidor, no funcionará.")
	case !versions.IsRelease(st.MCVersion):
		st.Notes = append(st.Notes, "Se guardó con una versión de prueba ("+st.MCVersion+"): puede que este servidor no lo abra bien.")
	case versions.Compare(st.MCVersion, mc) < 0:
		st.Notes = append(st.Notes, "Se guardó con Minecraft "+st.MCVersion+"; al abrirlo se convertirá a "+mc+" y ya no se podrá usar con la anterior.")
	}
	return nil
}

// asFile señala el campo del envío en los errores del archivo comprimido.
func asFile(err error) error {
	if e, ok := fault.As(err); ok && e.Kind == fault.KindInvalid {
		return fault.Invalid("file", "%s", e.Message)
	}
	return err
}

// sniff mira por dentro qué formato es: el nombre lo pone quien lo sube.
func sniff(r io.ReaderAt) (archive.Format, bool) {
	head := make([]byte, 4)
	if n, _ := r.ReadAt(head, 0); n < len(head) {
		return "", false
	}
	for magic, format := range map[string]archive.Format{"PK\x03\x04": archive.Zip, "\x1f\x8b": archive.TarGz, "\x28\xb5\x2f\xfd": archive.TarZst} {
		if bytes.HasPrefix(head, []byte(magic)) {
			return format, true
		}
	}
	return "", false
}

// junk es lo que añaden los sistemas al comprimir, y el candado del juego.
func junk(name string) bool {
	first, _, _ := strings.Cut(name, "/")
	base := path.Base(name)
	return first == "__MACOSX" || base == ".DS_Store" || base == lockFile
}

// found dice dónde está el mundo dentro del archivo. nether y end son sus carpetas aparte, si las hay.
type found struct{ main, nether, end string }

// locate elige el mundo entre las carpetas con level.dat: las de menos profundidad.
func locate(levels []string) (found, error) {
	depth := func(dir string) int {
		if dir == "." {
			return 0
		}
		return 1 + strings.Count(dir, "/")
	}
	least := maxDeep + 1
	for _, dir := range levels {
		least = min(least, depth(dir))
	}
	var mains []string
	find := func(dir string) string {
		if slices.Contains(levels, dir) {
			return dir
		}
		for _, candidate := range levels {
			if strings.EqualFold(candidate, dir) {
				return candidate
			}
		}
		return ""
	}
	for _, dir := range levels {
		if depth(dir) != least {
			continue
		}
		if base := baseOf(path.Base(dir)); base == "" || find(path.Join(path.Dir(dir), base)) == "" {
			mains = append(mains, dir)
		}
	}
	switch {
	case len(mains) == 0:
		return found{}, fault.Invalid("file", "ese archivo no trae ningún mundo: falta level.dat")
	case len(mains) > 1:
		return found{}, fault.Invalid("file", "ese archivo trae %d mundos; sube uno cada vez", len(mains))
	}
	f := found{main: mains[0]}
	if f.main != "." {
		f.nether = find(f.main + netherSuffix)
		f.end = find(f.main + endSuffix)
	}
	return f, nil
}

// Place pone el mundo en su sitio y, salvo t.Keep, hace que el servidor lo abra. La instancia tiene que
// estar apagada y reservada, y la copia previa, hecha. Si algo falla, todo queda como estaba.
func (s *Service) Place(st *Staged, t Target) (string, error) {
	root := st.u.root
	name, err := s.Resolve(root, t)
	if err != nil {
		return "", err
	}
	defer s.forget(root)
	out := path.Join(st.u.tmp, "x")
	if err := st.arrange(root, out); err != nil {
		return "", files.Explain(err)
	}
	m := &mover{root: root}
	undo := func(err error) (string, error) {
		err = m.undo(err)
		if m.stuck {
			st.u.keep = true
		}
		return "", err
	}
	for _, dir := range parts(root, name) {
		if err := m.move(dir, path.Join(st.u.tmp, "viejo-"+dir)); err != nil {
			return undo(err)
		}
	}
	for _, step := range [][2]string{{st.found.main, name}, {st.found.nether, name + netherSuffix}, {st.found.end, name + endSuffix}} {
		if step[0] == "" {
			continue
		}
		if err := m.move(path.Join(out, step[0]), step[1]); err != nil {
			return undo(err)
		}
	}
	if !t.Keep {
		if err := activate(root, t.Wanted, name); err != nil {
			return undo(err)
		}
	}
	return name, nil
}

// arrange mete el Nether y el End que Paper guardaba aparte dentro del mundo, que es donde los busca un
// servidor sin plugins. Al revés no hace falta: los de plugins saben sacarlos.
func (st *Staged) arrange(root *os.Root, out string) error {
	now, err := server.ReadLock(root)
	if sw, ok := versions.Find(now.Software); err != nil || !ok || sw.Kind == versions.KindPlugins {
		return nil //nolint:nilerr // sin instalar no se sabe qué servidor será
	}
	joined := false
	for _, d := range []struct {
		aside *string
		dir   string
	}{{&st.found.nether, "DIM-1"}, {&st.found.end, "DIM1"}} {
		if *d.aside == "" {
			continue
		}
		from, to := path.Join(out, *d.aside, d.dir), path.Join(out, st.found.main, d.dir)
		if isDir(root, from) && !isDir(root, to) {
			if err := root.Rename(from, to); err != nil {
				return err
			}
			joined = true
		}
		*d.aside = ""
	}
	if joined {
		st.Notes = append(st.Notes, "Se juntaron las carpetas del Nether y del End, como las usa este servidor.")
	}
	return nil
}
