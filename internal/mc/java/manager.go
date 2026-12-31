package java

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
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
	// githubReleases es el respaldo oficial en los lanzamientos de GitHub de Temurin.
	githubReleases = "https://api.github.com/repos/adoptium/temurin%d-binaries/releases/latest"
	// downloads es de donde se bajan sus archivos.
	downloads = "https://github.com/adoptium/"

	adoptiumHost  = "api.adoptium.net"
	githubAPIHost = "api.github.com"

	maxDownload      = 1 << 30
	maxUnpacked      = 4 << 30
	maxChecksumBytes = 4 << 10
	assetTTL         = 24 * time.Hour
	renameWait       = 5 * time.Second
	dirPerm          = 0o750
	folder           = "temurin-"
	tmpPrefix        = ".tmp-"
)

// downloadHosts son los únicos servidores permitidos para bajar binarios de Temurin y su huella.
var downloadHosts = []string{
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
}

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

// find pide la última compilación a Adoptium (JRE o, si no hay, JDK) y, solo si esa consulta
// falla, usa como respaldo los lanzamientos de GitHub de Eclipse Temurin.
func (m *Manager) find(ctx context.Context, major int) (asset, error) {
	goos, arch, err := platform()
	if err != nil {
		return asset{}, err
	}
	a, ok, adoptiumErr := m.findAdoptium(ctx, major, goos, arch)
	if ok {
		return a, nil
	}
	if errors.Is(adoptiumErr, context.Canceled) {
		return asset{}, adoptiumErr
	}
	if adoptiumErr == nil {
		return asset{}, notPublished(major, goos, arch)
	}
	a, githubErr := m.findGitHub(ctx, major, goos, arch)
	if githubErr == nil {
		return a, nil
	}
	if errors.Is(githubErr, context.Canceled) {
		return asset{}, githubErr
	}
	return asset{}, fault.Unavailable(
		"no se pudo descargar Java %d desde Adoptium ni desde los lanzamientos de GitHub; instala Java %d a mano o define su carpeta en JAVA_HOME (%v; respaldo GitHub: %v)",
		major, major, adoptiumErr, githubErr,
	)
}

// notPublished explica que no hay Java que descargar. Pasa con Java 8 y 16 en los Mac con Apple Silicon.
func notPublished(major int, goos, arch string) error {
	if goos == "mac" && arch == "aarch64" {
		return fault.Unavailable("Temurin no publica Java %d para Mac con Apple Silicon; instala a mano un Java %d para arm64 "+
			"(por ejemplo, Azul Zulu) o usa una versión de Minecraft más nueva", major, major)
	}
	return fault.Unavailable("Temurin no publica Java %d para este equipo; instálalo a mano o define su carpeta en JAVA_HOME", major)
}

func (m *Manager) findAdoptium(ctx context.Context, major int, goos, arch string) (asset, bool, error) {
	var lastErr error
	for _, kind := range []string{"jre", "jdk"} {
		u := fmt.Sprintf("%s%d/hotspot?architecture=%s&image_type=%s&os=%s&vendor=eclipse", adoptium, major, arch, kind, goos)
		list, _, err := feed.JSON[[]asset](ctx, m.Feed, feed.Request{
			URL:          u,
			TTL:          assetTTL,
			AllowedHosts: []string{adoptiumHost},
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return asset{}, false, err
			}
			lastErr = err
			if !errors.Is(err, feed.ErrMissing) {
				return asset{}, false, err
			}
			continue
		}
		for _, a := range list {
			if allowedDownloadURL(a.Binary.Package.Link) {
				return a, true, nil
			}
		}
		lastErr = nil
	}
	return asset{}, false, lastErr
}

type githubRelease struct {
	Assets []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func (m *Manager) findGitHub(ctx context.Context, major int, goos, arch string) (asset, error) {
	u := fmt.Sprintf(githubReleases, major)
	rel, _, err := feed.JSON[githubRelease](ctx, m.Feed, feed.Request{
		URL:          u,
		TTL:          assetTTL,
		AllowedHosts: []string{githubAPIHost},
	})
	if err != nil {
		return asset{}, err
	}
	var jdk *githubAsset
	for i := range rel.Assets {
		if matchGitHubJDK(rel.Assets[i].Name, goos, arch) {
			jdk = &rel.Assets[i]
			break
		}
	}
	if jdk == nil {
		return asset{}, fmt.Errorf("el lanzamiento de GitHub no tiene un JDK de Java %d para %s/%s", major, goos, arch)
	}
	if !allowedDownloadURL(jdk.BrowserDownloadURL) {
		return asset{}, fmt.Errorf("la descarga de GitHub para %s apunta a un servidor no permitido", jdk.Name)
	}
	sum, err := m.githubSHA256(ctx, rel.Assets, *jdk)
	if err != nil {
		return asset{}, err
	}
	var a asset
	a.Binary.Package.Name = jdk.Name
	a.Binary.Package.Link = jdk.BrowserDownloadURL
	a.Binary.Package.Size = jdk.Size
	a.Binary.Package.Checksum = sum
	return a, nil
}

func (m *Manager) githubSHA256(ctx context.Context, assets []githubAsset, jdk githubAsset) (string, error) {
	want := jdk.Name + ".sha256.txt"
	for _, a := range assets {
		if !strings.EqualFold(a.Name, want) {
			continue
		}
		if !allowedDownloadURL(a.BrowserDownloadURL) {
			return "", fmt.Errorf("la huella de GitHub para %s apunta a un servidor no permitido", jdk.Name)
		}
		var sum string
		_, err := m.Feed.Get(ctx, feed.Request{
			URL:          a.BrowserDownloadURL,
			TTL:          assetTTL,
			AllowedHosts: downloadHosts,
		}, func(body []byte) error {
			if len(body) > maxChecksumBytes {
				return errors.New("el archivo de huella SHA-256 es demasiado grande")
			}
			parsed, ok := parseSHA256File(body, jdk.Name)
			if !ok {
				return errors.New("la huella SHA-256 de GitHub no tiene el formato esperado")
			}
			sum = parsed
			return nil
		})
		if err != nil {
			return "", err
		}
		return sum, nil
	}
	if sum, ok := parseDigestSHA256(jdk.Digest); ok {
		return sum, nil
	}
	return "", fmt.Errorf("el lanzamiento de GitHub no incluye huella SHA-256 para %s", jdk.Name)
}

func matchGitHubJDK(name, goos, arch string) bool {
	low := strings.ToLower(name)
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	if !strings.HasSuffix(low, ext) {
		return false
	}
	for _, skip := range []string{"jre", "debugimage", "testimage", "sources", "static-libs", "jmods", "sbom", "alpine", "openj9", ".sig", ".json"} {
		if strings.Contains(low, skip) {
			return false
		}
	}
	return strings.Contains(low, fmt.Sprintf("-jdk_%s_%s_", arch, goos)) && strings.Contains(low, "_hotspot_")
}

func allowedDownloadURL(raw string) bool {
	if strings.Contains(raw, "..") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return false
	}
	if port := u.Port(); port != "" && port != "443" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "github.com":
		return strings.HasPrefix(u.Path, "/adoptium/")
	case "objects.githubusercontent.com", "release-assets.githubusercontent.com":
		return u.Path != "" && u.Path != "/"
	default:
		return false
	}
}

func parseSHA256File(body []byte, wantName string) (string, bool) {
	for line := range strings.SplitSeq(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		sum := strings.ToLower(fields[0])
		if !isSHA256(sum) {
			return "", false
		}
		if len(fields) >= 2 {
			file := path.Base(strings.TrimPrefix(strings.ReplaceAll(fields[1], "\\", "/"), "*"))
			if file != wantName {
				return "", false
			}
		}
		return sum, true
	}
	return "", false
}

func parseDigestSHA256(digest string) (string, bool) {
	sum, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(digest)), "sha256:")
	if !ok || !isSHA256(sum) {
		return "", false
	}
	return sum, true
}

func isSHA256(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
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
	if !isSHA256(pkg.Checksum) {
		return errors.New("la descarga de Java no trae una huella SHA-256 válida")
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
	err = m.Installer.Fetch(ctx, root, install.File{
		URL:          pkg.Link,
		Algorithm:    "sha256",
		Sum:          pkg.Checksum,
		Dest:         packed,
		Max:          maxDownload,
		AllowedHosts: downloadHosts,
	})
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
