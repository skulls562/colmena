package update

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

// En Linux el servicio corre sin permiso sobre su propio programa, y así se queda: lo cambia colmena-update.service, que
// es root y no recibe nada de la web, ni versión, ni dirección, ni orden. El panel solo crea un archivo vacío en la
// carpeta de ejecución del servicio; colmena-update.path lo ve y enciende esa unidad (service.go), que decide por su
// cuenta. Quien se hiciera con el servicio podría, como mucho, instalar la última versión firmada.
const (
	requestName = "actualizar" // en la carpeta de ejecución del servicio: alguien pidió actualizar
	readyName   = "listo"      // ahí mismo: la versión que ya está atendiendo

	// StateDir es la carpeta del ayudante. Solo escribe root; el servicio la lee.
	StateDir  = "/var/lib/colmena-update"
	stateFile = "estado.json"
	maxState  = 4 << 10
	// watchUnit existe mientras el vigilante está activado: «systemctl disable colmena-update.path» quita el botón.
	watchUnit = "/etc/systemd/system/multi-user.target.wants/colmena-update.path"

	pickupTimeout = 20 * time.Second
	pickupPoll    = 100 * time.Millisecond
	// staleRun es cuándo una actualización en marcha se da por muerta; showOutcome, cuánto se cuenta cómo acabó.
	staleRun    = time.Hour
	showOutcome = 24 * time.Hour
)

// ErrNoHelper indica que el ayudante del sistema no recogió la petición.
var ErrNoHelper = errors.New("el ayudante que actualiza Colmena no respondió")

// Cómo va o cómo acabó una actualización pedida desde el panel.
const (
	StateRunning  = "running"
	StateOK       = "ok"
	StateNone     = "none"     // no había ninguna más nueva
	StateBusy     = "busy"     // el sistema estaba instalando otra cosa; no se cambió nada
	StateFailed   = "failed"   // no se cambió nada
	StateReverted = "reverted" // la nueva no funcionó y volvió la de antes, con su base de datos
	StateBroken   = "broken"   // se quedó a medias: hay que mirarlo en el equipo
)

// Progress es lo que el ayudante cuenta al panel. Los motivos van a su registro (journalctl -u colmena-update).
type Progress struct {
	State   string    `json:"state"`
	From    string    `json:"from"`
	Version string    `json:"version,omitempty"`
	At      time.Time `json:"at"`
}

func runtimeDir() string {
	if dir := os.Getenv("RUNTIME_DIRECTORY"); filepath.IsAbs(dir) && !strings.Contains(dir, ":") {
		return dir
	}
	return ""
}

// MarkReady anota que esta versión ya atiende, para que el ayudante sepa que funciona. Fuera del servicio no hace nada.
func MarkReady(version string) error {
	dir := runtimeDir()
	if dir == "" {
		return nil
	}
	f, err := os.CreateTemp(dir, ".listo-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.WriteString(version); err != nil {
		return errors.Join(err, f.Close(), os.Remove(tmp))
	}
	if err := f.Close(); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	if err := os.Rename(tmp, filepath.Join(dir, readyName)); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	return nil
}

// HandsOver indica si aquí actualiza el ayudante del sistema, que además reinicia Colmena.
func (c *Checker) HandsOver() bool {
	if c.goos != "linux" || c.runtime == "" || c.Command() == "" || !c.exists(watchUnit) {
		return false
	}
	pack, _, err := c.pack(c.Version)
	return err == nil && (pack == "" || strings.HasSuffix(pack, ".deb"))
}

// Progress es cómo va lo último que se pidió, o nil si no hay nada que contar.
func (c *Checker) Progress() *Progress {
	if !c.HandsOver() {
		return nil
	}
	p, err := readProgress(filepath.Join(c.state, stateFile))
	if err != nil {
		return nil // no hay, o no se entiende: es lo mismo que no haber pedido nada
	}
	age := time.Since(p.At)
	arrived := p.Version != "" && semver.Compare(canonical(c.Version), canonical(p.Version)) >= 0
	switch {
	case p.State == StateRunning && age < staleRun:
		return p // también con la nueva ya puesta: todavía puede volver atrás
	case arrived, p.State == StateOK, age > showOutcome:
		return nil
	case p.State == StateRunning:
		p.State = StateBroken // el ayudante murió por el camino
	}
	return p
}

func readProgress(path string) (*Progress, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxState))
	if err != nil {
		return nil, err
	}
	p := new(Progress)
	if err := json.Unmarshal(data, p); err != nil {
		return nil, err
	}
	return p, nil
}

// handOver pide la actualización y espera a que el ayudante la recoja. Devuelve la versión que el panel espera ver, o ""
// si no hay ninguna nueva.
func (c *Checker) handOver(ctx context.Context) (string, error) {
	if p := c.Progress(); p != nil && p.State == StateRunning {
		return "", ErrBusy
	}
	version, err := c.Latest(ctx)
	if err != nil || version == "" {
		return "", err
	}
	request := filepath.Join(c.runtime, requestName)
	if err := os.WriteFile(request, nil, 0o600); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, c.pickup)
	defer cancel()
	tick := time.NewTicker(pickupPoll)
	defer tick.Stop()
	for {
		if _, err := os.Lstat(request); errors.Is(err, os.ErrNotExist) {
			return version, nil
		}
		select {
		case <-ctx.Done():
			err := os.Remove(request)
			if errors.Is(err, os.ErrNotExist) {
				return version, nil // la recogió justo ahora
			}
			return "", errors.Join(ErrNoHelper, err)
		case <-tick.C:
		}
	}
}
