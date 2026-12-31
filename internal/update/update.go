// Package update avisa de versiones nuevas de Colmena y cambia el programa por una de ellas.
//
// Falla cerrado: sin clave pública, sin firma, con la firma de otra versión, con otra huella o si la versión nueva no
// arranca, no se toca nada. Nunca instala una versión igual o anterior.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"

	"github.com/skulls562/colmena/internal/netguard"
)

const (
	repo        = "skulls562/colmena"
	releasesURL = "https://api.github.com/repos/" + repo + "/releases?per_page=30"

	requestTimeout = 20 * time.Second
	maxList        = 8 << 20
	maxSums        = 1 << 20
	maxSignature   = 64 << 10

	// checkEvery es cada cuánto se vuelve a preguntar si hay versión nueva; retryEvery, tras un fallo.
	checkEvery = 6 * time.Hour
	retryEvery = 15 * time.Minute
)

// ErrNotReleased indica que esta Colmena se compiló a mano y no se puede comparar con las publicadas.
var ErrNotReleased = errors.New("esta Colmena no es una versión publicada (se compiló a mano); instala una desde https://github.com/" + repo + "/releases")

// ErrBusy indica que ya hay una actualización en marcha.
var ErrBusy = errors.New("ya hay una actualización en marcha")

// ErrRestoreFailed indica que falló la actualización y tampoco se pudo devolver el programa anterior a su sitio.
var ErrRestoreFailed = errors.New("falló la actualización y no se pudo volver atrás")

var errMissing = errors.New("no existe")

// Updater busca versiones nuevas y las instala.
type Updater struct {
	// Version es la que está corriendo.
	Version string
	// Out recibe el avance de Run.
	Out io.Writer

	http         *http.Client
	key          string
	exe          string
	goos, goarch string
	exists       func(path string) bool
	// as cambia la cuenta con la que se prueba un programa; nil es la de este proceso.
	as func(*exec.Cmd)
	// runtime es la carpeta de ejecución que da systemd, vacía fuera del servicio; state, la del ayudante (handoff.go).
	runtime, state string
	pickup         time.Duration
}

// New prepara un Updater para este programa.
func New(version string) *Updater {
	u := &Updater{
		Version: version, Out: io.Discard, key: embeddedKey, goos: runtime.GOOS, goarch: runtime.GOARCH,
		http:    netguard.Policy{HTTPSOnly: true}.Client(0),
		exists:  func(path string) bool { _, err := os.Stat(path); return err == nil },
		runtime: runtimeDir(), state: StateDir, pickup: pickupTimeout,
	}
	if exe, err := os.Executable(); err == nil {
		// Si es un enlace, se cambia el programa y no el enlace.
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			u.exe = real
		}
	}
	return u
}

// canonical devuelve la versión como «vX.Y.Z[-etiqueta]», o "" si no es la de una publicación.
func canonical(version string) string {
	v := "v" + strings.TrimPrefix(version, "v")
	if semver.Canonical(v) != v || semver.Prerelease(v) == "-dev" {
		return ""
	}
	return v
}

// Latest es la versión publicada más nueva que esta, sin la «v», o "" si no hay. Desde una estable solo cuentan las
// estables; desde una de prueba, también las de prueba.
func (u *Updater) Latest(ctx context.Context) (string, error) {
	current := canonical(u.Version)
	if current == "" {
		return "", ErrNotReleased
	}
	data, err := u.get(ctx, releasesURL, maxList)
	if errors.Is(err, errMissing) {
		return "", nil // todavía no hay nada publicado
	}
	if err != nil {
		return "", fmt.Errorf("preguntar por versiones nuevas: %w", err)
	}
	var list []struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return "", fmt.Errorf("leer la lista de versiones: %w", err)
	}
	best := current
	for _, r := range list {
		v := canonical(r.Tag)
		if v == "" || v != r.Tag || r.Draft {
			continue
		}
		if semver.Prerelease(current) == "" && (r.Prerelease || semver.Prerelease(v) != "") {
			continue
		}
		if semver.Compare(v, best) > 0 {
			best = v
		}
	}
	if best == current {
		return "", nil
	}
	return strings.TrimPrefix(best, "v"), nil
}

// PageURL es la página de una versión, con sus notas.
func PageURL(version string) string {
	return "https://github.com/" + repo + "/releases/tag/v" + version
}

func download(version, name string) string {
	return "https://github.com/" + repo + "/releases/download/v" + version + "/" + name
}

func (u *Updater) agent() string {
	return "Colmena/" + u.Version + " (+https://github.com/" + repo + ")"
}

func (u *Updater) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", u.agent())
	resp, err := u.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, errMissing
	default:
		return nil, fmt.Errorf("GitHub respondió %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("la respuesta es demasiado grande")
	}
	return data, nil
}

// Command es la orden que actualiza esta instalación, para copiarla en una terminal. Vacía si no puede funcionar.
func (u *Updater) Command() string {
	if _, err := parseKey(u.key); err != nil || u.exe == "" || canonical(u.Version) == "" {
		return ""
	}
	if u.goos == "windows" {
		return "& '" + strings.ReplaceAll(u.exe, "'", "''") + "' update"
	}
	exe := u.exe
	if strings.ContainsFunc(exe, func(r rune) bool {
		return !strings.ContainsRune("/._-", r) && (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z')
	}) {
		exe = "'" + strings.ReplaceAll(exe, "'", `'\''`) + "'"
	}
	if u.goos == "darwin" { // en Mac se instala en la carpeta del usuario: con sudo quedaría en manos de root
		return exe + " update"
	}
	return "sudo " + exe + " update"
}

// Checker recuerda la respuesta de Latest: solo se pregunta cuando alguien mira, y no cada vez.
type Checker struct {
	*Updater

	mu        sync.Mutex
	next      time.Time
	latest    string
	err       error
	installed string
	closing   bool

	// applying evita dos actualizaciones a la vez: la segunda pisaría la copia de la versión anterior.
	applying sync.Mutex
}

// Refresh pregunta ahora, sin esperar a que venza lo sabido; como mucho una vez por minuto.
func (c *Checker) Refresh(ctx context.Context) (string, error) {
	c.mu.Lock()
	wait := checkEvery
	if c.err != nil {
		wait = retryEvery
	}
	if time.Until(c.next) < wait-time.Minute {
		c.next = time.Time{}
	}
	c.mu.Unlock()
	return c.Latest(ctx)
}

// CanApply indica si se puede actualizar desde el panel: en Windows lo hace este mismo proceso; en Linux, el ayudante del
// sistema, si está. Si no, queda la orden con sudo.
func (c *Checker) CanApply() bool { return c.goos == "windows" && c.Command() != "" || c.HandsOver() }

// Installed es la versión ya puesta en disco que espera un reinicio, o "".
func (c *Checker) Installed() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.installed
}

// Apply instala la versión más nueva con una sola consulta de versión, comprobando firma, huella y arranque.
// Devuelve la versión que quedó puesta, o "" si no había ninguna. Si ya hay otra en marcha devuelve ErrBusy. Con
// HandsOver solo la deja encargada: cómo va lo dice Progress.
func (c *Checker) Apply(ctx context.Context) (string, error) {
	if !c.applying.TryLock() {
		return "", ErrBusy
	}
	defer c.applying.Unlock()
	c.mu.Lock()
	closing, done := c.closing, c.installed
	c.mu.Unlock()
	if closing {
		return "", context.Canceled
	}
	if done != "" {
		return done, nil
	}
	if c.HandsOver() {
		return c.handOver(ctx)
	}
	version, err := c.run(ctx)
	if err != nil || version == "" {
		return "", err
	}
	c.mu.Lock()
	c.installed = version
	c.mu.Unlock()
	return version, nil
}

// Shutdown impide empezar actualizaciones nuevas y espera a que termine cualquier cambio de archivos en curso.
func (c *Checker) Shutdown() {
	c.mu.Lock()
	c.closing = true
	c.mu.Unlock()
	c.applying.Lock()
	c.applying.Unlock()
}

// Latest contesta con lo último que se supo, o pregunta si ya venció.
func (c *Checker) Latest(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.next) {
		return c.latest, c.err
	}
	// Que quien miraba cierre la página no cuenta como fallo.
	c.latest, c.err = c.Updater.Latest(context.WithoutCancel(ctx))
	wait := checkEvery
	if c.err != nil {
		wait = retryEvery
	}
	c.next = time.Now().Add(wait)
	return c.latest, c.err
}
