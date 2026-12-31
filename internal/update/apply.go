package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/install"
)

const (
	stagePrefix  = ".colmena-nueva-"
	lockName     = ".colmena-update.lock"
	maxProgram   = 512 << 20
	checkTimeout = 2 * time.Minute
)

// VersionLine es lo que escribe «colmena version». La versión nueva se reconoce por esta línea exacta.
func VersionLine(version string) string {
	return fmt.Sprintf("colmena %s %s/%s", version, runtime.GOOS, runtime.GOARCH)
}

func (u *Updater) say(format string, args ...any) { fmt.Fprintf(u.Out, format+"\n", args...) }

// Run instala la versión más nueva, si la hay.
func (u *Updater) Run(ctx context.Context) error {
	_, err := u.run(ctx)
	if err == nil {
		u.warnUnits()
	}
	return err
}

// warnUnits avisa a una instalación de install.sh a la que le faltan las unidades del actualizador (las de antes de la
// 1.1 no las traían). Solo ellas: un programa suelto sin servicio no las necesita.
func (u *Updater) warnUnits() {
	const units = "/etc/systemd/system/" // donde las deja install.sh
	if u.goos != "linux" || u.exe != "/usr/local/bin/colmena" || !u.exists(units+"colmena.service") {
		return
	}
	if u.exists(units+"colmena-update.service") && u.exists(units+"colmena-update.path") {
		return
	}
	u.say("Aviso: faltan las unidades de systemd que permiten actualizar desde el panel. Repite el instalador, que conserva tus datos:\n\n"+
		"  curl -fsSL https://github.com/%s/releases/latest/download/install.sh | sudo sh\n", repo)
}

func (u *Updater) run(ctx context.Context) (string, error) {
	if _, err := parseKey(u.key); err != nil {
		return "", err
	}
	if u.exe == "" {
		return "", errors.New("no se sabe dónde está el programa")
	}
	version, err := u.Latest(ctx)
	if err != nil {
		return "", err
	}
	if version == "" {
		u.say("Ya tienes la última versión (%s).", u.Version)
		return "", nil
	}
	pack, order, err := u.pack(version)
	if err != nil {
		return "", err
	}
	u.say("Hay una versión nueva: %s (tienes la %s). Notas: %s", version, u.Version, PageURL(version))
	sums, err := u.verified(ctx, version)
	if err != nil {
		return "", err
	}
	if pack != "" {
		return "", u.fetchPackage(ctx, version, pack, order, sums)
	}
	if err := u.replace(ctx, version, sums); err != nil {
		return "", err
	}
	return version, nil
}

// verified descarga las huellas de una versión y comprueba que las firmó el dueño del proyecto para esa versión.
func (u *Updater) verified(ctx context.Context, version string) ([]byte, error) {
	key, err := parseKey(u.key)
	if err != nil {
		return nil, err
	}
	sums, err := u.get(ctx, download(version, sumsFile), maxSums)
	if err != nil {
		return nil, fmt.Errorf("descargar %s: %w", sumsFile, err)
	}
	signature, err := u.get(ctx, download(version, signatureFile), maxSignature)
	if errors.Is(err, errMissing) {
		return nil, fmt.Errorf("la versión %s no está firmada; no se instala nada", version)
	}
	if err != nil {
		return nil, fmt.Errorf("descargar la firma: %w", err)
	}
	if err := verifySums(key, version, sums, signature); err != nil {
		return nil, err
	}
	return sums, nil
}

// asset es el programa suelto para este equipo.
func (u *Updater) asset() string {
	name := "colmena-" + u.goos + "-" + u.goarch
	if u.goos == "windows" {
		name += ".exe"
	}
	return name
}

// pack dice qué paquete y qué orden actualizan una Colmena puesta por el gestor de paquetes, o "" si no lo es. En
// /usr, menos /usr/local, mandan ellos: cambiar ahí un archivo por debajo rompería sus comprobaciones y se perdería.
func (u *Updater) pack(version string) (name, order string, err error) {
	if u.goos != "linux" || !strings.HasPrefix(u.exe, "/usr/") || strings.HasPrefix(u.exe, "/usr/local/") {
		return "", "", nil
	}
	if u.exists("/var/lib/dpkg/info/colmena.list") {
		return "colmena_" + version + "_" + u.goarch + ".deb", "sudo apt install", nil
	}
	if u.exists("/usr/lib/sysimage/rpm") || u.exists("/var/lib/rpm") {
		arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[u.goarch]
		return "colmena-" + version + "." + arch + ".rpm", "sudo dnf install", nil
	}
	return "", "", fmt.Errorf("a Colmena la instaló el gestor de paquetes de tu sistema (%s); actualízala con él", u.exe)
}

// fetchPackage deja el paquete comprobado en una carpeta que solo abre quien ejecuta esto y dice cómo instalarlo.
func (u *Updater) fetchPackage(ctx context.Context, version, name, order string, sums []byte) error {
	dir, err := os.MkdirTemp("", "colmena-")
	if err != nil {
		return err
	}
	if err := u.fetch(ctx, version, name, dir, sums); err != nil {
		return errors.Join(err, os.RemoveAll(dir))
	}
	u.say("Colmena se instaló con un paquete, así que lo cambia tu sistema. El nuevo ya está descargado, con la firma y la huella comprobadas.\n"+
		"Instálalo con esta orden; el servicio se reinicia y antes cierra bien los servidores de juego:\n\n  %s %s\n", order, filepath.Join(dir, name))
	return nil
}

// fetch descarga un archivo de la versión en dir y comprueba su huella.
func (u *Updater) fetch(ctx context.Context, version, name, dir string, sums []byte) error {
	sum, err := sumOf(sums, name)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	u.say("Descargando %s...", name)
	return install.New(u.http, u.agent()).Fetch(ctx, root, install.File{
		URL: download(version, name), Algorithm: "sha256", Sum: sum, Dest: name, Max: maxProgram,
	})
}

func updateLockPath(exe string) string {
	return filepath.Join(filepath.Dir(exe), lockName)
}

// replace cambia el programa. La versión nueva se prepara al lado, en el mismo disco, y tiene que arrancar dos veces:
// antes de ponerla y ya en su sitio.
func (u *Updater) replace(ctx context.Context, version string, sums []byte) error {
	fresh, release, err := u.stage(ctx, version, sums)
	if err != nil {
		return err
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return err
	}
	previous := previousPath(u.exe)
	if err := u.swap(ctx, previous, fresh, version); err != nil {
		return err
	}
	u.say("Colmena %s instalada. La anterior queda en %s por si quieres volver.\n"+
		"La que esté abierta sigue siendo la vieja hasta que la reinicies, y al cerrarse apaga los servidores de juego.", version, previous)
	if u.goos == "linux" {
		u.say("Con el servicio: sudo systemctl restart colmena")
	}
	return nil
}

// stage deja la versión nueva al lado del programa, comprobada y probada, y lo reserva hasta que se llame a release.
func (u *Updater) stage(ctx context.Context, version string, sums []byte) (fresh string, release func(), err error) {
	unlock, err := lockUpdate(updateLockPath(u.exe))
	if errors.Is(err, ErrBusy) {
		return "", nil, err
	}
	if err != nil {
		return "", nil, fmt.Errorf("no se puede escribir en la carpeta del programa; repite la orden como administrador: %w", err)
	}
	clean := unlock // aparte de release, que un «return "", nil, err» deja en nil
	defer func() {
		if err != nil {
			clean()
		}
	}()
	dir, err := os.MkdirTemp(filepath.Dir(u.exe), stagePrefix)
	if err != nil {
		return "", nil, fmt.Errorf("no se puede escribir en la carpeta del programa; repite la orden como administrador: %w", err)
	}
	clean = func() { _ = os.RemoveAll(dir); unlock() }
	if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // un programa público, que prueba la cuenta del servicio
		return "", nil, err
	}
	if err := u.fetch(ctx, version, u.asset(), dir, sums); err != nil {
		return "", nil, err
	}
	fresh = filepath.Join(dir, u.asset())
	if err := settle(fresh); err != nil {
		return "", nil, err
	}
	u.say("Firma y huella correctas. Probando que arranca...")
	if err := u.starts(ctx, fresh, version); err != nil {
		return "", nil, fmt.Errorf("la versión %s no arranca en este equipo; no se cambió nada: %w", version, err)
	}
	return fresh, clean, nil
}

// settle da permiso de ejecución y espera a que el archivo esté de verdad en el disco: un apagón justo después no
// puede dejar un programa vacío.
func settle(path string) error {
	if err := os.Chmod(path, 0o755); err != nil { //nolint:gosec // es un programa
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// swap pone fresh en el sitio del programa y guarda el de antes en previous. Si algo falla, vuelve el de antes.
func (u *Updater) swap(ctx context.Context, previous, fresh, version string) error {
	exe := u.exe
	if err := keep(exe, previous, filepath.Join(filepath.Dir(fresh), "anterior")); err != nil {
		return fmt.Errorf("no se pudo apartar el programa como %s; si es una Colmena que sigue abierta, ciérrala y repite: %w", previous, err)
	}
	err := os.Rename(fresh, exe)
	if err == nil {
		err = u.starts(ctx, exe, version)
	}
	if err == nil {
		return nil
	}
	if back := restore(exe, previous); back != nil {
		return fmt.Errorf("%w; renombra a mano %s como %s: %w", ErrRestoreFailed, previous, exe, errors.Join(err, back))
	}
	return fmt.Errorf("falló la versión %s ya instalada y se dejó la anterior: %w", version, err)
}

// keep guarda exe como previous. Fuera de Windows le da un segundo nombre al mismo archivo, así que exe no falta en ningún
// momento, ni con un apagón: el cambio de después lo reemplaza de una vez. spare es un nombre libre en el mismo disco.
//
// Windows no deja escribir encima de un programa abierto, pero sí cambiarle el nombre; lo mismo se hace en los discos
// sin enlaces (exFAT). Ahí queda un instante sin exe.
func keep(exe, previous, spare string) error {
	if runtime.GOOS != "windows" && os.Link(exe, spare) == nil {
		return os.Rename(spare, previous)
	}
	return os.Rename(exe, previous)
}

// restore devuelve previous a su sitio.
func restore(exe, previous string) error {
	a, errA := os.Stat(exe)
	b, errB := os.Stat(previous)
	if errA == nil && errB == nil && os.SameFile(a, b) {
		return os.Remove(previous) // exe no llegó a cambiar, y renombrar dos nombres del mismo archivo no hace nada
	}
	return os.Rename(previous, exe)
}

func previousPath(exe string) string {
	ext := ""
	if strings.EqualFold(filepath.Ext(exe), ".exe") {
		ext = filepath.Ext(exe)
	}
	return strings.TrimSuffix(exe, ext) + "-anterior" + ext
}

// starts ejecuta «version --check», que enciende una Colmena vacía y la apaga, y comprueba que es la que se esperaba.
func (u *Updater) starts(ctx context.Context, exe, version string) error {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "version", "--check")
	cmd.WaitDelay = 5 * time.Second
	if u.as != nil {
		u.as(cmd)
	}
	stdout, stderr := &cappedWriter{max: 8 << 10}, &cappedWriter{max: 8 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w %s", err, strings.TrimSpace(string(stderr.buf)))
	}
	if stdout.overflow {
		return errors.New("la salida de comprobación es demasiado larga")
	}
	if got := strings.TrimSpace(string(stdout.buf)); got != VersionLine(version) {
		return fmt.Errorf("dice ser %q y se esperaba %q", got, VersionLine(version))
	}
	return nil
}

// cappedWriter guarda como mucho max bytes y descarta el resto, sin cortar al proceso hijo.
type cappedWriter struct {
	buf      []byte
	max      int
	overflow bool
}

func (w *cappedWriter) Write(p []byte) (int, error) {
	if rem := w.max - len(w.buf); rem > 0 {
		if len(p) > rem {
			w.buf = append(w.buf, p[:rem]...)
			w.overflow = true
		} else {
			w.buf = append(w.buf, p...)
		}
	} else if len(p) > 0 {
		w.overflow = true
	}
	return len(p), nil
}
