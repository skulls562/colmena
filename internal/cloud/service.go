package cloud

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/cloudauth"
	"github.com/skulls562/colmena/internal/disk"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// Entry es un archivo de la nube, ya descifrado su nombre.
type Entry struct {
	Path string
	Size int64
	// At es cuándo se guardó, según la nube y no según el equipo que lo subió. Solo la da Folder; cero si no se sabe.
	At time.Time
}

// Remote es la nube cifrada de una cuenta.
type Remote interface {
	// List da lo que la clave sabe descifrar; lo demás lo salta.
	List(ctx context.Context) ([]Entry, error)
	// Stored cuenta los archivos guardados, los abra la clave o no.
	Stored(ctx context.Context) (int, error)
	Put(ctx context.Context, file, name string) error
	Get(ctx context.Context, name string, w io.Writer) error

	// Lo que sigue es para la sincronización entre equipos (paquete tandem).

	// Folder da lo que hay dentro de una carpeta y sus subcarpetas, con la fecha que puso la nube. Puede traer nombres
	// repetidos y tardar en enseñar lo recién subido por otro equipo.
	Folder(ctx context.Context, dir string) ([]Entry, error)
	// Send es Put sin pasar de rate bytes por segundo; 0, sin límite.
	Send(ctx context.Context, file, name string, rate int64) error
	// Delete borra archivos; con trash van a la papelera de la nube. Que alguno ya no esté no es un error.
	Delete(ctx context.Context, names []string, trash bool) error
	// Free es el sitio que queda en la nube; known es false si no lo dice.
	Free(ctx context.Context) (free int64, known bool, err error)
}

// BytesPutter es un Remote que sube datos desde memoria sin escribir un archivo temporal en claro en disco.
type BytesPutter interface {
	PutBytes(ctx context.Context, name string, data []byte) error
}

// Copy es una copia guardada en la nube.
type Copy struct {
	// ID es el de la copia local de la que salió.
	ID     string `json:"id"`
	Server string `json:"server"`
	// Label es el nombre del servidor, reducido, tal como era al subirla.
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"created_at"`
	Size      int64     `json:"size"`

	path string
}

// descriptor es lo que acompaña a cada copia para volver a crear el servidor en otro equipo.
type descriptor struct {
	Name   string            `json:"name"`
	Server instance.Portable `json:"server"`
}

const (
	descriptorSuffix = ".json"
	maxDescriptor    = 64 << 10
	maxName          = 60
)

// cloudName es la forma de los archivos que sube Colmena; lo demás de la carpeta se ignora.
var cloudName = regexp.MustCompile(`^([a-z0-9]{1,32})/([a-z0-9-]{0,40})-(\d{8}-\d{6})-([a-z0-9]{1,32})\.tar\.zst$`)

func parseCopy(e Entry) (Copy, bool) {
	m := cloudName.FindStringSubmatch(e.Path)
	if m == nil || e.Size < 0 {
		return Copy{}, false
	}
	at, err := time.Parse("20060102-150405", m[3])
	if err != nil {
		return Copy{}, false
	}
	return Copy{ID: m[4], Server: m[1], Label: strings.Trim(m[2], "-"), CreatedAt: at, Size: e.Size, path: e.Path}, true
}

// Sealer cifra lo que se guarda (auth.Service).
type Sealer interface {
	SealSecret(name, secret string) string
	OpenSecret(name, sealed string) (string, error)
}

// Accounts sabe de la nube de cada cuenta (auth.Service).
type Accounts interface {
	// CloudLink dice qué nube usa la cuenta («drive», «dropbox», «onedrive» o vacío), cómo está y con qué nombre.
	CloudLink(ctx context.Context, user string) (provider, state, account string, err error)
	DisconnectCloud(ctx context.Context, user string) error
}

// Options configura el servicio.
type Options struct {
	Store    *store.Store
	Sealer   Sealer
	Accounts Accounts
	Backups  *backup.Service
	Manager  *instance.Manager
	Tasks    *task.Runner
	Log      *slog.Logger
	// Dir es la carpeta de trabajo, dentro de la de datos.
	Dir string
	// Audit anota cómo acabó un trabajo.
	Audit func(user, action, target, detail string, err error)
	// Connect abre la nube cifrada de una cuenta con su clave (Rclone.Connect).
	Connect func(ctx context.Context, user string, k Key) (Remote, error)
}

// Service sube, lista y trae las copias de la nube.
type Service struct {
	Options
	mu sync.Mutex // para crear y cambiar la clave

	checkedMu sync.Mutex
	checked   map[string]checkedKey // la clave y cuenta de Drive que ya se vio que abre archivos en su nube
}

type checkedKey struct {
	key   Key
	email string
}

// New prepara el servicio, borra lo que quedara a medias y reparte la clave única de antes.
func New(o Options) (*Service, error) {
	s := &Service{Options: o}
	if err := os.RemoveAll(s.tmp()); err != nil {
		return nil, err
	}
	if err := s.moveLegacyKey(context.Background()); err != nil {
		return nil, err
	}
	return s, os.MkdirAll(s.tmp(), 0o700)
}

func (s *Service) tmp() string { return filepath.Join(s.Dir, "tmp") }

// Status es cómo está la nube de una cuenta. Drive es el estado de la conexión, sea cual sea la nube.
type Status struct {
	Drive    string   `json:"drive"`
	Email    string   `json:"email"`
	Key      KeyState `json:"key"`
	Provider string   `json:"provider,omitempty"`
}

// Ready indica si se puede subir y traer.
func (s Status) Ready() bool { return s.Drive == store.DriveOK && s.Key == KeyReady }

// Status dice cómo está la conexión y la clave de una cuenta.
func (s *Service) Status(ctx context.Context, user string) (Status, error) {
	provider, state, account, err := s.Accounts.CloudLink(ctx, user)
	if err != nil {
		return Status{}, err
	}
	_, key, err := s.key(ctx, user)
	return Status{state, account, key, provider}, err
}

// name es cómo se llama la nube de una cuenta.
func (s *Service) name(ctx context.Context, user string) string {
	if s.Accounts == nil {
		return cloudauth.Name("")
	}
	provider, _, _, err := s.Accounts.CloudLink(ctx, user)
	if err != nil {
		return cloudauth.Name("")
	}
	return cloudauth.Name(provider)
}

// Disconnect olvida el permiso de la nube de una cuenta. La clave se conserva.
func (s *Service) Disconnect(ctx context.Context, user string) error {
	s.Forget(user)
	return s.Accounts.DisconnectCloud(ctx, user)
}

// Forget olvida lo que hay en memoria de la nube de una cuenta que ya no está conectada.
func (s *Service) Forget(user string) {
	s.checkedMu.Lock()
	defer s.checkedMu.Unlock()
	delete(s.checked, user)
}

func (s *Service) connect(ctx context.Context, user string) (Remote, error) {
	k, err := s.RevealKey(ctx, user)
	if err != nil {
		return nil, err
	}
	remote, err := s.Connect(ctx, user, k)
	if err != nil {
		return nil, s.failure(ctx, err)
	}
	return remote, nil
}

// Open abre la nube de una cuenta para la sincronización. La primera vez comprueba que la clave abre lo que hay: con
// otra parecería que no hay nada, y quien sincroniza no puede confundir eso con una nube vacía.
func (s *Service) Open(ctx context.Context, user string) (Remote, error) {
	var provider, email string
	if s.Accounts != nil {
		var err error
		if provider, _, email, err = s.Accounts.CloudLink(ctx, user); err != nil {
			return nil, err
		}
	}
	// Antes que nada: sin las fechas que pone Google no se puede saber con seguridad quién tiene el turno.
	if provider == "dropbox" || provider == "onedrive" {
		return nil, errSyncProvider
	}
	k, err := s.RevealKey(ctx, user)
	if err != nil {
		return nil, err
	}
	remote, err := s.Connect(ctx, user, k)
	if err != nil {
		return nil, s.failure(ctx, err)
	}
	want := checkedKey{k, email}
	s.checkedMu.Lock()
	done := s.checked[user] == want
	s.checkedMu.Unlock()
	if done {
		return remote, nil
	}
	entries, err := s.entries(ctx, remote)
	if err != nil {
		return nil, err
	}
	if len(entries) > 0 {
		s.checkedMu.Lock()
		if s.checked == nil {
			s.checked = map[string]checkedKey{}
		}
		s.checked[user] = want
		s.checkedMu.Unlock()
	}
	return remote, nil
}

// Explain es failure para quien usa la nube por su cuenta: lo que devuelve se puede enseñar.
func (s *Service) Explain(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	return s.failure(ctx, err)
}

var errRemote = fault.WithCode(fault.Unavailable("no se pudo usar la nube; revisa la conexión y el registro de Colmena"), "cloud.unreachable", nil)

var errSyncProvider = fault.WithCode(fault.Conflict("la sincronización entre equipos solo funciona con Google Drive: Dropbox y OneDrive no dan una fecha fiable para saber qué equipo tiene el turno"), "sync.provider", nil)

// failure deja en el registro lo que pasó (sin secretos) y devuelve algo que se puede enseñar.
func (s *Service) failure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, ok := fault.As(err); ok {
		return err
	}
	s.Log.Warn("copias en la nube", "error", err)
	return errRemote
}

// List devuelve las copias de un servidor ("" las de todos) en la nube de owner, la más nueva primero.
func (s *Service) List(ctx context.Context, owner, server string) ([]Copy, error) {
	remote, err := s.connect(ctx, owner)
	if err != nil {
		return nil, err
	}
	return s.list(ctx, remote, server)
}

// entries lista lo que la clave abre. Si no abre nada y hay archivos, no es la de esas copias: crypt se salta en
// silencio lo que no descifra y parecería que no hay ninguna.
func (s *Service) entries(ctx context.Context, remote Remote) ([]Entry, error) {
	entries, err := remote.List(ctx)
	if err != nil {
		return nil, s.failure(ctx, err)
	}
	if len(entries) == 0 {
		n, err := remote.Stored(ctx)
		if err != nil {
			return nil, s.failure(ctx, err)
		}
		if n > 0 {
			return nil, errWrongKey
		}
	}
	return entries, nil
}

func (s *Service) list(ctx context.Context, remote Remote, server string) ([]Copy, error) {
	entries, err := s.entries(ctx, remote)
	if err != nil {
		return nil, err
	}
	out := []Copy{}
	for _, e := range entries {
		if c, ok := parseCopy(e); ok && (server == "" || c.Server == server) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Copy) int { return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.path, b.path)) })
	return out, nil
}

var errNoCopy = fault.WithCode(fault.NotFound("esa copia no está en la nube"), "cloud.not_found", nil)

func (s *Service) find(ctx context.Context, owner, server, id string) (Remote, Copy, error) {
	remote, err := s.connect(ctx, owner)
	if err != nil {
		return nil, Copy{}, err
	}
	list, err := s.list(ctx, remote, server)
	if err != nil {
		return nil, Copy{}, err
	}
	i := slices.IndexFunc(list, func(c Copy) bool { return c.ID == id })
	if server == "" || i < 0 {
		return nil, Copy{}, errNoCopy
	}
	return remote, list[i], nil
}

// room comprueba que quepa need en el disco de trabajo.
func (s *Service) room(need int64) error {
	free, err := disk.Free(s.tmp())
	if err != nil {
		return err
	}
	if free-files.MinFree < need {
		return fault.NoSpace("no hay espacio libre suficiente en este equipo")
	}
	return nil
}

// temp da un archivo de paso, que solo lee su dueño, y la función que lo borra.
func (s *Service) temp() (*os.File, func(), error) {
	f, err := os.CreateTemp(s.tmp(), "copia-*")
	if err != nil {
		return nil, nil, err
	}
	return f, func() {
		f.Close()
		if err := os.Remove(f.Name()); err != nil {
			s.Log.Warn("borrar un archivo de paso", "error", err)
		}
	}, nil
}

// Upload sube en segundo plano una copia terminada a la nube de la dueña del servidor, después de comprobarla.
func (s *Service) Upload(ctx context.Context, instanceID, backupID, user string) (task.Task, error) {
	b, err := s.Backups.Get(ctx, instanceID, backupID)
	if err != nil {
		return task.Task{}, err
	}
	if b.Status != backup.StatusReady {
		return task.Task{}, fault.Conflict("esa copia no está terminada")
	}
	inst, err := s.Manager.Get(instanceID)
	if err != nil {
		return task.Task{}, err
	}
	owner := inst.Owner()
	if _, err := s.connect(ctx, owner); err != nil {
		return task.Task{}, err
	}
	name := inst.View().Name
	release := s.Backups.Hold(backupID)
	t, err := s.Tasks.Start(task.Spec{Instance: instanceID, Kind: "backup_upload", User: user, Ref: backupID, Network: true,
		Run: func(ctx context.Context, p *task.Progress) error {
			return s.upload(ctx, owner, instanceID, backupID, name, p)
		},
		After: func(err error) {
			release()
			s.Audit(user, "backup.upload_end", instanceID, backupID, err)
		}})
	if err != nil {
		release()
	}
	return t, err
}

func (s *Service) upload(ctx context.Context, owner, instanceID, backupID, name string, p *task.Progress) error {
	b, err := s.Backups.Get(ctx, instanceID, backupID)
	if err != nil {
		return err
	}
	if err := s.room(b.Size); err != nil {
		return err
	}
	packed, drop, err := s.temp()
	if err != nil {
		return err
	}
	defer drop()
	out, err := s.Backups.Export(ctx, instanceID, backupID, packed, p)
	if err != nil {
		return files.Explain(err)
	}
	if err := packed.Close(); err != nil {
		return files.Explain(err)
	}
	about, dropAbout, err := s.temp()
	if err != nil {
		return err
	}
	defer dropAbout()
	if err := json.NewEncoder(about).Encode(descriptor{name, out.Server}); err != nil {
		return err
	}
	if err := about.Close(); err != nil {
		return files.Explain(err)
	}
	// Se vuelve a pedir el acceso justo antes de subir: Export tarda y mientras tanto pudo desconectarse Drive o cambiar la clave.
	remote, err := s.connect(ctx, owner)
	if err != nil {
		return err
	}
	// Con una clave que no abre lo que hay no se sube: quedarían dos mezcladas.
	if _, err := s.entries(ctx, remote); err != nil {
		return err
	}
	cloudName := s.name(ctx, owner)
	p.StepCoded("Subiendo a "+cloudName, "backup.step.cloud_upload", map[string]string{"provider": cloudName}, 0)
	// El descriptor va primero: una copia que aparece en la lista siempre tiene el suyo.
	if err := remote.Put(ctx, about.Name(), out.Name+descriptorSuffix); err != nil {
		return s.failure(ctx, err)
	}
	if err := remote.Put(ctx, packed.Name(), out.Name); err != nil {
		return s.failure(ctx, err)
	}
	return nil
}

// limit deja pasar como mucho left bytes: la nube no puede llenar el disco mandando más de lo que dijo.
type limit struct {
	w    io.Writer
	left int64
	done int64
	p    *task.Progress
}

var errTooBig = fault.WithCode(fault.TooLarge("la nube mandó más de lo que decía que ocupa la copia"), "cloud.too_big", nil)

func (l *limit) Write(b []byte) (int, error) {
	if int64(len(b)) > l.left {
		l.left = -1
		return 0, errTooBig
	}
	n, err := l.w.Write(b)
	l.left -= int64(n)
	l.done += int64(n)
	l.p.Add(int64(n))
	return n, err
}

func (l *limit) Reset() error {
	ok, err := resetWriter(l.w)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("el destino no se puede reiniciar")
	}
	if l.done > 0 {
		l.p.Add(-l.done)
	}
	l.left += l.done
	l.done = 0
	return nil
}

var _ Resetter = (*limit)(nil)

// download baja una copia a un archivo de paso. Quien llama lo borra con drop.
func (s *Service) download(ctx context.Context, remote Remote, provider string, c Copy, p *task.Progress) (file string, drop func(), err error) {
	if err := s.room(c.Size); err != nil {
		return "", nil, err
	}
	f, drop, err := s.temp()
	if err != nil {
		return "", nil, err
	}
	p.StepCoded("Bajando de "+provider, "backup.step.cloud_download", map[string]string{"provider": provider}, c.Size)
	w := &limit{w: f, left: c.Size, p: p}
	err = remote.Get(ctx, c.path, w)
	if w.left < 0 {
		err = errTooBig
	}
	if err == nil {
		err = f.Close()
	}
	if err != nil {
		drop()
		return "", nil, s.failure(ctx, err)
	}
	return f.Name(), drop, nil
}

// copyName lleva la hora en UTC y lo dice: quien la lee puede estar en otra zona que este equipo.
func copyName(provider string, c Copy) string {
	return provider + " " + c.CreatedAt.UTC().Format("2006-01-02 15:04 UTC")
}

// Fetch trae en segundo plano una copia de la nube de la dueña del servidor y la añade a las del servidor, para restaurarla como
// cualquier otra.
func (s *Service) Fetch(ctx context.Context, instanceID, id, user string) (task.Task, error) {
	inst, err := s.Manager.Get(instanceID)
	if err != nil {
		return task.Task{}, err
	}
	remote, c, err := s.find(ctx, inst.Owner(), instanceID, id)
	if err != nil {
		return task.Task{}, err
	}
	provider := s.name(ctx, inst.Owner())
	return s.Tasks.Start(task.Spec{Instance: instanceID, Kind: "backup_fetch", User: user, Ref: id, Network: true,
		Run: func(ctx context.Context, p *task.Progress) error {
			file, drop, err := s.download(ctx, remote, provider, c, p)
			if err != nil {
				return err
			}
			defer drop()
			_, err = s.Backups.Import(ctx, instanceID, file, copyName(provider, c), user, p)
			return files.Explain(err)
		},
		After: func(err error) { s.Audit(user, "backup.fetch_end", instanceID, id, err) }})
}

var errNoDescriptor = fault.WithCode(fault.Conflict("a esa copia le falta la descripción del servidor; no se puede crear uno nuevo con ella"), "cloud.no_descriptor", nil)

func (s *Service) describe(ctx context.Context, remote Remote, c Copy) (descriptor, error) {
	buf := &limited{limit: maxDescriptor}
	if err := remote.Get(ctx, c.path+descriptorSuffix, buf); err != nil {
		var exit *exitError
		if errors.As(err, &exit) && exit.code == exitNotFound {
			return descriptor{}, errNoDescriptor
		}
		return descriptor{}, s.failure(ctx, err)
	}
	var d descriptor
	if err := json.Unmarshal(buf.Bytes(), &d); err != nil {
		return descriptor{}, errNoDescriptor
	}
	return d, nil
}

// Recovering es el servidor que se está creando con una copia de la nube.
type Recovering struct {
	Instance string    `json:"instance"`
	Task     task.Task `json:"task"`
}

// Recover crea un servidor nuevo de la cuenta owner con una copia de su nube: para otro equipo o para uno que se borró.
func (s *Service) Recover(ctx context.Context, owner, server, id, name, user string) (Recovering, error) {
	remote, c, err := s.find(ctx, owner, server, id)
	if err != nil {
		return Recovering{}, err
	}
	d, err := s.describe(ctx, remote, c)
	if err != nil {
		return Recovering{}, err
	}
	provider := s.name(ctx, owner)
	inst, release, err := s.Manager.Recreate(ctx, owner, cmp.Or(strings.TrimSpace(name), truncate(d.Name, maxName)), d.Server)
	if err != nil {
		return Recovering{}, err
	}
	// Placed indica que sus archivos ya están: un fallo al instalar no borra el servidor.
	placed := false
	discard := func() {
		release()
		ctx := context.Background()
		if err := errors.Join(s.Backups.Forget(ctx, inst.ID()), s.Manager.Purge(ctx, inst.ID())); err != nil {
			s.Log.Error("borrar un servidor que no se pudo traer", "instance", inst.ID(), "error", err)
		}
	}
	t, err := s.Tasks.Start(task.Spec{Instance: inst.ID(), Kind: "backup_recover", User: user, Ref: id, Network: true,
		Run: func(ctx context.Context, p *task.Progress) error {
			file, drop, err := s.download(ctx, remote, provider, c, p)
			if err != nil {
				return err
			}
			defer drop()
			b, err := s.Backups.Import(ctx, inst.ID(), file, copyName(provider, c), user, p)
			if err != nil {
				return files.Explain(err)
			}
			if err := s.Backups.Unpack(ctx, inst.ID(), b.ID, inst.Dir(), p); err != nil {
				return files.Explain(err)
			}
			placed = true
			return inst.InstallHeld(ctx, func(step string) { p.Step(step, 0) })
		},
		After: func(err error) {
			switch {
			case err == nil:
				release()
			case placed:
				inst.SetInstalled("no se pudo terminar de instalar; usa «Reinstalar»")
				release()
			default:
				discard()
			}
			s.Audit(user, "backup.recover_end", inst.ID(), server+"/"+id, err)
		}})
	if err != nil {
		discard()
		return Recovering{}, err
	}
	return Recovering{inst.ID(), t}, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	return string(r[:min(n, len(r))])
}

// DriveBackend es la conexión base con el Google Drive de una cuenta, limitada a lo que la propia Colmena crea (drive.file).
func DriveBackend(token func(context.Context, string) (auth.DriveAccess, error)) Backend {
	return func(ctx context.Context, user string) (map[string]string, []string, error) {
		a, err := token(ctx, user)
		if err != nil {
			return nil, nil, err
		}
		data, err := json.Marshal(map[string]string{
			"access_token": a.Access, "token_type": "Bearer", "refresh_token": a.Refresh,
			"expiry": a.Expires.UTC().Format(time.RFC3339),
		})
		if err != nil {
			return nil, nil, err
		}
		env := map[string]string{
			"type": "drive", "scope": "drive.file", "client_id": a.Credential.ClientID,
			"client_secret": a.Credential.ClientSecret, "token": string(data),
		}
		return env, []string{a.Access, a.Refresh, a.Credential.ClientSecret}, nil
	}
}

// Tokens da los accesos a las nubes (auth.Service).
type Tokens interface {
	CloudLink(ctx context.Context, user string) (provider, state, account string, err error)
	DriveToken(ctx context.Context, user string) (auth.DriveAccess, error)
	CloudToken(ctx context.Context, user string) (auth.CloudAccess, error)
}

// AccountBackend es la conexión base con la nube que use cada cuenta.
func AccountBackend(t Tokens) Backend {
	drive := DriveBackend(t.DriveToken)
	return func(ctx context.Context, user string) (map[string]string, []string, error) {
		provider, _, _, err := t.CloudLink(ctx, user)
		if err != nil {
			return nil, nil, err
		}
		if provider != cloudauth.Dropbox && provider != cloudauth.OneDrive {
			return drive(ctx, user)
		}
		a, err := t.CloudToken(ctx, user)
		if err != nil {
			return nil, nil, err
		}
		data, err := json.Marshal(map[string]string{
			"access_token": a.Access, "token_type": "Bearer", "refresh_token": a.Refresh,
			"expiry": a.Expires.UTC().Format(time.RFC3339),
		})
		if err != nil {
			return nil, nil, err
		}
		// El proveedor es el del token, no el leído antes: la cuenta pudo cambiar de nube entretanto y su permiso iría a otra.
		// Sin secreto de app: son clientes públicos, y rclone quita el suyo cuando se le da otro identificador.
		env := map[string]string{"type": a.Provider, "client_id": a.ClientID, "token": string(data)}
		if a.Provider == cloudauth.OneDrive {
			// La raíz es la carpeta de la aplicación, con su disco delante: sin él, rclone direccionaría desde la raíz del
			// disco, a la que el permiso no llega.
			env["drive_id"], env["drive_type"], env["root_folder_id"] = a.DriveID, a.DriveType, a.DriveID+"#"+a.RootID
		}
		return env, []string{a.Access, a.Refresh}, nil
	}
}
