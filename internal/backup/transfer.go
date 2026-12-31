package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/disk"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/glob"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/safepath"
	"github.com/skulls562/colmena/internal/task"
)

// Un servidor entero en un solo archivo, para descargarlo y llevarlo a otra Colmena. Es un zip con sus archivos y,
// en serverManifest, lo necesario para volver a crearlo. Al salir se le quitan las claves como a las copias de la
// nube; lo que entra lo pudo hacer cualquiera.

const (
	serverFormat      = "colmena-servidor"
	serverSchema      = 1
	serverManifest    = "colmena-servidor.json"
	maxServerManifest = 64 << 10
	incomingDir       = "importar"
	importedKind      = "backup_import" // el prefijo «backup» dice qué permiso pide ver la tarea
)

// Los topes de lo que se importa; las pruebas los bajan. maxServerContent además nunca pasa de lo que cabe en disco.
var (
	maxServerEntries       = 200_000
	maxServerContent int64 = math.MaxInt64
)

// notTravelling son elementos de la raíz que ni salen ni entran: el código del propio servidor, que Colmena vuelve
// a descargar y comprobar, lo que cambia qué se arranca y lo que se rehace solo.
var notTravelling = []string{
	"libraries", "versions", "bundler", ".paper-remapped", ".fabric", ".quilt", ".mixin.out", "cache", "logs", "crash-reports", "eula.txt",
	"user_jvm_args.txt", "fabric-server-launcher.properties", "quilt-server-launcher.properties",
	"colmena.lock.json", "colmena-log4j2.xml",
}

// notTravellingExt son, solo en la raíz, programas y bibliotecas: el servidor arranca desde ahí.
var notTravellingExt = []string{".jar", ".sh", ".bat", ".cmd", ".ps1", ".vbs", ".exe", ".com", ".dll", ".so", ".dylib", ".jnilib"}

func travels(name string) bool {
	lower := strings.ReplaceAll(strings.ToLower(name), "ſ", "s") // macOS las confunde
	first, _, nested := strings.Cut(lower, "/")
	return !slices.Contains(notTravelling, first) && (nested || !slices.Contains(notTravellingExt, path.Ext(lower)))
}

// ServerFile es lo que dice serverManifest.
type ServerFile struct {
	Format    string            `json:"format"`
	Schema    int               `json:"schema"`
	Name      string            `json:"name"`
	CreatedAt time.Time         `json:"created_at"`
	Server    instance.Portable `json:"server"`
}

// Export es la descarga de un servidor, reservado hasta Close.
type Export struct {
	Name    string // el del archivo
	inst    *instance.Instance
	release func()
}

// PrepareExport reserva un servidor apagado para descargarlo.
func (s *Service) PrepareExport(instanceID string) (*Export, error) {
	inst, err := s.Manager.Get(instanceID)
	if err != nil {
		return nil, err
	}
	release, err := inst.Seize("se está descargando el servidor")
	if err != nil {
		return nil, err
	}
	if inst.Online() {
		release()
		return nil, fault.WithCode(fault.Conflict("apaga el servidor antes de descargarlo"), "server.stop_first", nil)
	}
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < ' ' {
			return '-'
		}
		return r
	}, inst.View().Name)
	return &Export{Name: name + ".colmena.zip", inst: inst, release: release}, nil
}

// Close suelta el servidor.
func (e *Export) Close() { e.release() }

// Write escribe el archivo en w. Lo que no se podría importar (enlaces, nombres raros) se queda fuera.
func (e *Export) Write(ctx context.Context, w io.Writer) error {
	exclude, err := glob.Parse(e.inst.Template().Backup.Exclude)
	if err != nil {
		return err
	}
	folder, err := files.Open(e.inst.Dir())
	if err != nil {
		return err
	}
	defer folder.Close()
	root := folder.Root()
	server, secrets := e.inst.Portable()
	out, err := archive.NewWriter(archive.Zip, w)
	if err != nil {
		return err
	}
	err = archive.Walk(ctx, root, ".", func(name string, info fs.FileInfo) error {
		if name == "." {
			return nil
		}
		clean, err := safepath.Clean(name)
		if err != nil || clean != name || strings.EqualFold(name, files.Private) || strings.EqualFold(name, serverManifest) ||
			exclude.Match(name) || !travels(name) {
			if info.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case info.IsDir():
			return out.Dir(name, info.ModTime())
		case !info.Mode().IsRegular() || secretFile(name):
			return nil
		}
		return exportFile(ctx, root, out, name, secrets)
	})
	if err != nil {
		return err
	}
	data, err := json.Marshal(ServerFile{Format: serverFormat, Schema: serverSchema, Name: e.inst.View().Name, CreatedAt: now(), Server: server})
	if err != nil {
		return err
	}
	if err := out.File(serverManifest, int64(len(data)), false, now(), bytes.NewReader(data)); err != nil {
		return err
	}
	return out.Close()
}

func exportFile(ctx context.Context, root *os.Root, out *archive.Writer, name string, secrets []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	in, info, err := archive.OpenRegular(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer in.Close()
	size, body := info.Size(), io.Reader(in)
	if size <= maxRedacted {
		data, err := io.ReadAll(io.LimitReader(in, maxRedacted))
		if err != nil {
			return err
		}
		clean, _ := redact(name, data, secrets)
		size, body = int64(len(clean)), bytes.NewReader(clean)
	}
	return out.File(name, size, false, info.ModTime(), files.Exactly(body, size))
}

var (
	errNotServerFile = fault.WithCode(fault.Invalid("file", "ese archivo no es un servidor descargado de Colmena"), "server.invalid_file", nil)
	errImportBusy    = fault.WithCode(fault.Conflict("ya se está importando un servidor; espera a que termine"), "server.import_busy", nil)
	errImportBig     = fault.WithCode(fault.TooLarge("el servidor no cabe en el disco o es demasiado grande"), "server.import_too_large", nil)
)

// Incoming es un archivo que se está recibiendo para importarlo. Solo hay uno a la vez.
type Incoming struct {
	dir, file string
	done      func()
	// handed indica que ya lo cierra la tarea que lo importa.
	handed bool
}

// ReceiveServer prepara la llegada de un archivo. Hay que llamar a Close.
func (s *Service) ReceiveServer() (*Incoming, error) {
	if !s.importing.TryLock() {
		return nil, errImportBusy
	}
	in := &Incoming{dir: filepath.Join(s.Dir, incomingDir)}
	in.done = sync.OnceFunc(func() {
		if err := os.RemoveAll(in.dir); err != nil {
			s.Log.Warn("borrar un archivo importado", "error", err)
		}
		s.importing.Unlock()
	})
	// Puede quedar el de una Colmena que se cerró a mitad.
	if err := errors.Join(os.RemoveAll(in.dir), os.MkdirAll(in.dir, backupDirPerm)); err != nil {
		in.done()
		return nil, err
	}
	return in, nil
}

// Close borra lo recibido, salvo que ya lo tenga la tarea que lo importa.
func (in *Incoming) Close() {
	if !in.handed {
		in.done()
	}
}

// File es lo recibido; vacío si no llegó nada. Está en una carpeta de paso que se borra entera.
func (in *Incoming) File() string { return in.file }

// Hand deja el borrado a quien llama: Close ya no hace nada.
func (in *Incoming) Hand() (done func()) {
	in.handed = true
	return in.done
}

// room es lo que aún se puede escribir en dir.
func room(dir string) (int64, error) {
	free, err := disk.Free(dir)
	return max(free-files.MinFree, 0), err
}

// Add recibe el archivo, de limit bytes como mucho. Los errores de r llegan tal cual.
func (in *Incoming) Add(ctx context.Context, r io.Reader, limit int64) error {
	if in.file != "" {
		return fault.Invalid("file", "sube un solo archivo cada vez")
	}
	free, err := room(in.dir)
	if err != nil {
		return err
	}
	name := filepath.Join(in.dir, "servidor.zip")
	out, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, backupFilePerm)
	if err != nil {
		return files.Explain(err)
	}
	n, err := io.Copy(out, io.LimitReader(r, min(limit, free)+1))
	if err = errors.Join(err, out.Close(), ctx.Err()); err != nil {
		return err
	}
	switch {
	case n > limit:
		return fault.TooLarge("el archivo supera el máximo de %d MB", limit>>20)
	case n > free:
		return fault.NoSpace("no queda espacio en el disco")
	}
	in.file = name
	return nil
}

// serverName valida una ruta de un archivo importado.
func serverName(name string) (string, error) {
	name, err := ownName(name)
	if err != nil || name == manifestName {
		return "", errors.New("la ruta no está permitida")
	}
	if clean, err := safepath.Clean(name); err != nil || clean != name {
		return "", errors.New("la ruta no está permitida")
	}
	return name, nil
}

// inspectServer recorre el archivo sin escribir nada: comprueba todas las rutas y lee su descripción.
func inspectServer(ctx context.Context, dir string, f *os.File, size int64) (ServerFile, int64, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ServerFile{}, 0, err
	}
	defer root.Close()
	var found *ServerFile
	var total int64
	seen := map[string]bool{} // true si ya se vio como carpeta
	limit := min(maxServerContent, archive.MaxBytes(size))
	limits := archive.Limits{Entries: maxServerEntries, Bytes: math.MaxInt64}
	_, err = archive.Extract(ctx, root, ".", archive.Zip, f, size, limits, serverName, nil, func(e archive.Entry, name string, r io.Reader) (io.Reader, bool, error) {
		if total += max(e.Size, 0); total < 0 || total > limit {
			return nil, true, errImportBig
		}
		if strings.EqualFold(name, serverManifest) {
			if e.Dir || found != nil {
				return nil, true, errNotServerFile
			}
			data, err := io.ReadAll(io.LimitReader(r, maxServerManifest+1))
			if err != nil {
				return nil, true, err
			}
			var m ServerFile
			if len(data) > maxServerManifest || json.Unmarshal(data, &m) != nil || m.Format != serverFormat {
				return nil, true, errNotServerFile
			}
			if m.Schema != serverSchema {
				return nil, true, fault.WithCode(fault.Invalid("file", "ese archivo lo hizo otra versión de Colmena; actualiza esta"), "server.other_version", nil)
			}
			found = &m
			return nil, true, nil
		}
		if e.Dir && strings.EqualFold(name, props.FileName) {
			return nil, true, errNotServerFile
		}
		if wasDir, dup := seen[name]; dup && (!wasDir || !e.Dir) {
			return nil, true, fault.Invalid("path", "el archivo comprimido tiene elementos repetidos")
		}
		seen[name] = e.Dir
		return nil, true, nil
	})
	switch {
	case err != nil:
		return ServerFile{}, 0, err
	case found == nil:
		return ServerFile{}, 0, errNotServerFile
	}
	return *found, total, nil
}

// Imported es el servidor que se está creando con un archivo.
type Imported struct {
	Instance string    `json:"instance"`
	Task     task.Task `json:"task"`
}

// ImportServer crea un servidor de owner con lo recibido. accepted es que quien importa acepta las condiciones del
// juego. Comprueba el archivo antes de crear nada; los archivos y la instalación van en segundo plano.
func (s *Service) ImportServer(ctx context.Context, in *Incoming, owner, name string, accepted bool, user string) (Imported, error) {
	if in.file == "" {
		return Imported{}, errNotServerFile
	}
	f, err := os.Open(in.file)
	if err != nil {
		return Imported{}, err
	}
	// Hasta que la tarea lo tenga, se cierra aquí: Windows no deja borrar un archivo abierto.
	defer func() {
		if !in.handed {
			f.Close()
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return Imported{}, err
	}
	m, content, err := inspectServer(ctx, in.dir, f, info.Size())
	if err != nil {
		return Imported{}, err
	}
	if name = strings.TrimSpace(name); name == "" {
		name = m.Name
	}
	inst, release, err := s.Manager.Import(ctx, owner, name, m.Server, accepted)
	if err != nil {
		return Imported{}, err
	}
	discard := func() {
		if err := s.Manager.PurgeHeld(context.Background(), inst.ID()); err != nil {
			s.Log.Error("borrar un servidor que no se pudo importar", "instance", inst.ID(), "error", err)
			inst.Block("no se pudo terminar ni limpiar la importación; cierra los programas que usen su carpeta y reinicia Colmena")
			return
		}
		release()
	}
	free, err := room(inst.Dir())
	if err == nil && content > free {
		err = errImportBig
	}
	if err != nil {
		discard()
		return Imported{}, err
	}
	placed := false
	in.handed = true
	t, err := s.Tasks.Start(task.Spec{Instance: inst.ID(), Kind: importedKind, User: user,
		Run: func(ctx context.Context, p *task.Progress) error {
			p.StepCoded("Extrayendo", "backup.step.extract", nil, info.Size())
			if err := placeServer(ctx, inst.Dir(), f, info.Size(), min(free, maxServerContent), p.Add); err != nil {
				return files.Explain(err)
			}
			placed = true
			return inst.InstallHeld(ctx, func(step string) { p.Step(step, 0) })
		},
		After: func(err error) {
			f.Close()
			in.done()
			switch {
			case err == nil:
				release()
			case placed:
				inst.SetInstalled("no se pudo terminar de instalar; usa «Reinstalar»")
				release()
			default:
				discard()
			}
			s.Audit(user, "server.import_end", inst.ID(), "", err)
		}})
	if err != nil {
		in.handed = false
		discard()
		return Imported{}, err
	}
	return Imported{inst.ID(), t}, nil
}

// placeServer extrae en la carpeta del servidor nuevo, que solo tiene lo de Colmena.
func placeServer(ctx context.Context, dir string, f *os.File, size, limit int64, progress func(int64)) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(files.Private, dirPerm); err != nil {
		return err
	}
	limits := archive.Limits{Entries: maxServerEntries, Bytes: max(limit, 1), NoExec: true}
	_, err = archive.Extract(ctx, root, ".", archive.Zip, f, size, limits, serverName, progress, func(e archive.Entry, name string, r io.Reader) (io.Reader, bool, error) {
		first, _, _ := strings.Cut(name, "/")
		if files.IsPrivateAlias(root, first) {
			return nil, true, errNotServerFile
		}
		if strings.EqualFold(name, serverManifest) || !travels(name) {
			return nil, true, nil
		}
		if strings.EqualFold(name, props.FileName) {
			if e.Dir {
				return nil, true, errNotServerFile
			}
			data, err := io.ReadAll(io.LimitReader(r, maxRedacted+1))
			if err != nil {
				return nil, true, err
			}
			if len(data) > maxRedacted {
				return nil, true, errNotServerFile
			}
			return bytes.NewReader(harmless(root, data)), false, nil
		}
		return r, false, nil
	})
	return err
}

// harmless apaga en server.properties lo que abre puertos de control, filtra datos fuera o sacaría el mundo de su sitio.
func harmless(root *os.Root, data []byte) []byte {
	file := props.Parse(data)
	changes := map[string]string{
		"enable-rcon": "false", "rcon.password": "", "enable-query": "false", "enable-jmx-monitoring": "false",
		"management-server-enabled": "false", props.ServerIP: "",
	}
	for key, reset := range map[string]string{
		"management-server-secret":                "",
		"management-server-tls-keystore":          "",
		"management-server-tls-keystore-password": "",
		"management-server-host":                  "localhost",
		"management-server-allowed-origins":       "",
		"text-filtering-config":                   "",
	} {
		if _, ok := file.Get(key); ok {
			changes[key] = reset
		}
	}
	if level, ok := file.Get("level-name"); ok && level != "" {
		if clean, err := safepath.Clean(level); err != nil || clean != level || clean == "." ||
			strings.Contains(clean, "/") || strings.EqualFold(clean, files.Private) || files.IsPrivateAlias(root, clean) {
			changes["level-name"] = "world"
		}
	}
	return file.With(changes).Bytes()
}
