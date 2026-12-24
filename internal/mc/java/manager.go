package java

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/safepath"
)

const (
	// adoptium es la API oficial de Eclipse Temurin.
	adoptium = "https://api.adoptium.net/v3/assets/latest/"
	// downloads es de donde se bajan sus archivos.
	downloads = "https://github.com/adoptium/"

	maxDownload = 1 << 30
	maxUnpacked = 4 << 30
	assetTTL    = 24 * time.Hour
	renameWait  = 5 * time.Second
	dirPerm     = 0o750
	folder      = "temurin-"
	tmpPrefix   = ".tmp-"
)

// Options configura un Manager.
type Options struct {
	// Dir guarda los Java que descarga Colmena.
	Dir  string
	Feed *feed.Client
	// Installer hace las descargas.
	Installer *install.Installer
	// Homes devuelve las carpetas donde buscar los ya instalados; nil mira en el sistema.
	Homes func() []string
}

// Manager encuentra y descarga versiones de Java. No necesita permisos de administrador: todo
// va a una carpeta de Colmena y no toca el Java del sistema.
type Manager struct {
	Options
	mu sync.Mutex // una descarga a la vez: dos instancias pueden pedir el mismo
}

// New crea un Manager.
func New(o Options) *Manager {
	if o.Homes == nil {
		o.Homes = systemHomes
	}
	return &Manager{Options: o}
}

func (m *Manager) managed(major int) string { return filepath.Join(m.Dir, folder+strconv.Itoa(major)) }

// Find busca un Java de exactamente esa versión: los servidores antiguos no arrancan con uno más
// nuevo. Prefiere el de Colmena.
func (m *Manager) Find(major int) (Runtime, bool) {
	if r, ok := inspect(m.managed(major)); ok && r.Major == major {
		r.Managed = true
		return r, true
	}
	for _, home := range m.Homes() {
		if r, ok := inspect(home); ok && r.Major == major {
			return r, true
		}
	}
	return Runtime{}, false
}

// asset es una descarga publicada por Adoptium.
type asset struct {
	Binary struct {
		Package struct {
			Checksum string `json:"checksum"`
			Link     string `json:"link"`
			Name     string `json:"name"`
			Size     int64  `json:"size"`
		} `json:"package"`
	} `json:"binary"`
}

// Available indica si Temurin publica esa versión para este equipo.
func (m *Manager) Available(ctx context.Context, major int) error {
	_, err := m.find(ctx, major)
	return err
}

func platform() (goos, arch string, err error) {
	goos, ok := map[string]string{"windows": "windows", "linux": "linux", "darwin": "mac"}[runtime.GOOS]
	arch, known := map[string]string{"amd64": "x64", "arm64": "aarch64"}[runtime.GOARCH]
	if !ok || !known {
		return "", "", errors.New("no hay descargas de Java para este sistema; instálalo a mano")
	}
	return goos, arch, nil
}

// find pide la última compilación. Prefiere el JRE, que pesa mucho menos; de las versiones sin
// JRE, como la 16, vale el JDK.
func (m *Manager) find(ctx context.Context, major int) (asset, error) {
	goos, arch, err := platform()
	if err != nil {
		return asset{}, err
	}
	for _, kind := range []string{"jre", "jdk"} {
		url := fmt.Sprintf("%s%d/hotspot?architecture=%s&image_type=%s&os=%s&vendor=eclipse", adoptium, major, arch, kind, goos)
		list, _, err := feed.JSON[[]asset](ctx, m.Feed, feed.Request{URL: url, TTL: assetTTL})
		if err != nil && !errors.Is(err, feed.ErrMissing) {
			return asset{}, err
		}
		for _, a := range list {
			if strings.HasPrefix(a.Binary.Package.Link, downloads) && !strings.Contains(a.Binary.Package.Link, "..") {
				return a, nil
			}
		}
	}
	return asset{}, fault.Unavailable("Temurin no publica Java %d para este equipo; instálalo a mano", major)
}

// Ensure devuelve un Java de esa versión y, si no hay, descarga el de Temurin.
func (m *Manager) Ensure(ctx context.Context, major int, step func(string)) (Runtime, error) {
	if r, ok := m.Find(major); ok {
		return r, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.Find(major); ok { // otra instancia lo descargó mientras se esperaba
		return r, nil
	}
	step(fmt.Sprintf("Descargando Java %d", major))
	a, err := m.find(ctx, major)
	if err != nil {
		return Runtime{}, err
	}
	if err := m.download(ctx, major, a, step); err != nil {
		return Runtime{}, fmt.Errorf("instalar Java %d: %w", major, err)
	}
	r, ok := m.Find(major)
	if !ok {
		return Runtime{}, fmt.Errorf("el Java %d descargado no funciona en este equipo", major)
	}
	return r, nil
}

func (m *Manager) download(ctx context.Context, major int, a asset, step func(string)) error {
	pkg := a.Binary.Package
	format, ok := archive.FormatOf(pkg.Name)
	if !ok {
		return errors.New("Temurin cambió el formato de sus descargas")
	}
	if err := os.MkdirAll(m.Dir, dirPerm); err != nil {
		return err
	}
	root, err := os.OpenRoot(m.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tmp := tmpPrefix + strconv.Itoa(major)
	if err := root.RemoveAll(tmp); err != nil { // restos de un corte
		return err
	}
	defer root.RemoveAll(tmp) //nolint:errcheck // si queda algo, se borra en el siguiente intento
	packed := tmp + "/descarga"
	err = m.Installer.Fetch(ctx, root, install.File{URL: pkg.Link, Algorithm: "sha256", Sum: pkg.Checksum, Dest: packed, Max: maxDownload})
	if err != nil {
		return err
	}
	step(fmt.Sprintf("Instalando Java %d", major))
	if err := unpack(ctx, root, packed, tmp+"/java", format); err != nil {
		return err
	}
	home, err := onlyFolder(root, tmp+"/java")
	if err != nil {
		return err
	}
	target := folder + strconv.Itoa(major)
	if err := root.RemoveAll(target); err != nil { // una instalación estropeada
		return err
	}
	return renameSoon(root, home, target)
}

func unpack(ctx context.Context, root *os.Root, src, dir string, format archive.Format) error {
	f, err := root.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	// Los únicos enlaces de Temurin son copias de licencias: que se omitan no afecta.
	_, err = archive.Extract(ctx, root, dir, format, f, info.Size(), archive.Limits{Bytes: maxUnpacked},
		safepath.Clean, func(int64) {}, nil)
	return err
}

// onlyFolder devuelve la carpeta que envuelve todo el contenido (jdk-21.0.13+2-jre).
func onlyFolder(root *os.Root, dir string) (string, error) {
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return "", err
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		return "", errors.New("la descarga no tiene el contenido esperado")
	}
	return dir + "/" + entries[0].Name(), nil
}

// renameSoon insiste un poco: en Windows el antivirus suele abrir los programas recién escritos.
func renameSoon(root *os.Root, from, to string) error {
	for deadline := time.Now().Add(renameWait); ; time.Sleep(100 * time.Millisecond) {
		err := root.Rename(from, to)
		if err == nil || time.Now().After(deadline) {
			return err
		}
	}
}
