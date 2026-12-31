package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	serviceUnit = "colmena.service"
	serviceUser = "colmena"
	serviceRun  = "/run/colmena" // RuntimeDirectory de colmena.service
	dpkgLock    = "/var/lib/dpkg/lock-frontend"
	dpkgDBLock  = "/var/lib/dpkg/lock"
	serviceLock = ".colmena-service.lock"

	commandTimeout = 10 * time.Minute
	healthTimeout  = 5 * time.Minute
	healthSettle   = 10 * time.Second
	healthPoll     = 500 * time.Millisecond
	// maxRestarts: si systemd ya la levantó tantas veces, no arranca.
	maxRestarts = 2
)

// RunService es «colmena update --service»: lo ejecuta colmena-update.service, como root. Actualiza el programa, reinicia
// el servicio y vuelve atrás si la versión nueva no atiende.
func (u *Updater) RunService(ctx context.Context, dataDir string) error {
	if os.Geteuid() != 0 {
		return errors.New("esto lo ejecuta el sistema: sudo systemctl start colmena-update")
	}
	if u.exe == "" {
		return errors.New("no se sabe dónde está el programa")
	}
	if !filepath.IsAbs(dataDir) {
		return fmt.Errorf("la carpeta de datos debe ser una ruta absoluta: %q", dataDir)
	}
	account, err := serviceAccount()
	if err != nil {
		return err
	}
	if err := checkRootOwned(u.exe, false); err != nil {
		return err
	}
	if err := checkRootOwned(filepath.Dir(u.exe), true); err != nil {
		return err
	}
	if err := os.MkdirAll(u.state, 0o755); err != nil { //nolint:gosec // la lee el servicio
		return err
	}
	if err := checkRootOwned(u.state, true); err != nil {
		return err
	}
	unlock, err := lockUpdate(filepath.Join(u.state, serviceLock))
	if err != nil {
		return err
	}
	defer unlock()
	u.as = func(cmd *exec.Cmd) { asAccount(cmd, account) }
	h := &helper{Updater: u, request: filepath.Join(serviceRun, requestName),
		platform: &systemd{exe: u.exe, data: dataDir, out: u.Out, account: account}}
	return h.run(ctx)
}

func checkRootOwned(path string, wantDir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("no se pudo comprobar el dueño de %s", path)
	}
	return checkRootOwnedMode(path, info.Mode(), st.Uid, st.Gid, wantDir)
}

func checkRootOwnedMode(path string, mode os.FileMode, uid, gid uint32, wantDir bool) error {
	if mode&os.ModeSymlink != 0 {
		return fmt.Errorf("%s no puede ser un enlace simbólico", path)
	}
	if wantDir && !mode.IsDir() {
		return fmt.Errorf("%s no es una carpeta", path)
	}
	if !wantDir && !mode.IsRegular() {
		return fmt.Errorf("%s no es un archivo normal", path)
	}
	if uid != 0 {
		return fmt.Errorf("%s debe pertenecer a root", path)
	}
	perm := mode.Perm()
	if perm&0o002 != 0 || (perm&0o020 != 0 && gid != 0) {
		return fmt.Errorf("%s no puede ser escribible por otras cuentas", path)
	}
	return nil
}

func serviceAccount() (*syscall.Credential, error) {
	u, err := user.Lookup(serviceUser)
	if err != nil {
		return nil, err
	}
	uid, errU := strconv.ParseUint(u.Uid, 10, 32)
	gid, errG := strconv.ParseUint(u.Gid, 10, 32)
	if err := errors.Join(errU, errG); err != nil {
		return nil, err
	}
	if uid == 0 {
		return nil, fmt.Errorf("la cuenta %s no puede ser root", serviceUser)
	}
	return &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}, nil
}

// asAccount deja el proceso sin privilegios, sin más grupos y sin nada del entorno de root.
func asAccount(cmd *exec.Cmd, account *syscall.Credential) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: account, Setsid: true}
	cmd.Env, cmd.Dir = plainEnv, "/"
}

var (
	plainEnv   = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C.UTF-8", "HOME=/", "DEBIAN_FRONTEND=noninteractive"}
	systemDirs = []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}
)

func systemBin(name string) (string, error) {
	for _, dir := range systemDirs {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return path, nil
		}
	}
	return "", fmt.Errorf("no se encontró %s en las carpetas del sistema", name)
}

// systemd es el equipo de verdad.
type systemd struct {
	exe, data string
	out       io.Writer
	account   *syscall.Credential
}

func (s *systemd) command(ctx context.Context, account *syscall.Credential, extraEnv []string, name string, args ...string) error {
	bin := name
	if !filepath.IsAbs(name) {
		var err error
		if bin, err = systemBin(name); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = append(slices.Clone(plainEnv), extraEnv...), "/", s.out, s.out, 5*time.Second
	if account != nil {
		asAccount(cmd, account)
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", filepath.Base(name), strings.Join(args, " "), err)
	}
	return nil
}

func (s *systemd) stop(ctx context.Context) error {
	return s.command(ctx, nil, nil, "systemctl", "stop", serviceUnit)
}

func (s *systemd) start(ctx context.Context) error {
	s.resetFailed(ctx)
	return s.command(ctx, nil, nil, "systemctl", "start", serviceUnit)
}

// resetFailed limpia un posible bloqueo por demasiados reinicios antes de levantar el servicio (p. ej. al volver atrás).
func (s *systemd) resetFailed(ctx context.Context) {
	bin, err := systemBin("systemctl")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "reset-failed", serviceUnit)
	cmd.Env, cmd.Dir, cmd.WaitDelay = plainEnv, "/", 5*time.Second
	_ = cmd.Run()
}

func (s *systemd) saveDatabase(ctx context.Context) error {
	return s.command(ctx, s.account, nil, s.exe, "database", "--save", "--data", s.data)
}

func (s *systemd) restoreDatabase(ctx context.Context) error {
	return s.command(ctx, s.account, nil, s.exe, "database", "--restore", "--data", s.data)
}

func (s *systemd) unpack(ctx context.Context, pack, dir string) error {
	return s.command(ctx, nil, nil, "dpkg-deb", "--extract", "--", pack, dir)
}

// installPackage conserva los ajustes de /etc que se hayan cambiado: nadie puede contestar la pregunta de dpkg.
func (s *systemd) installPackage(ctx context.Context, pack string) error {
	return s.command(ctx, nil, []string{"DPKG_FRONTEND_LOCKED=1"}, "dpkg", "--force-confdef", "--force-confold", "--install", "--", pack)
}

// lockPackages toma el cerrojo de apt mientras dura el cambio, como hace el propio apt: que otra instalación no se cuele
// entre poner la versión nueva y poder volver a la de antes. DPKG_FRONTEND_LOCKED le dice a dpkg que ya está tomado.
func (s *systemd) lockPackages() (func(), error) {
	f, err := os.OpenFile(dpkgLock, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o640)
	if err != nil {
		return nil, err
	}
	err = syscall.FcntlFlock(f.Fd(), syscall.F_SETLK, &syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart})
	if err != nil {
		f.Close()
		if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES) {
			return nil, fmt.Errorf("el sistema está instalando otros paquetes: %w", ErrBusy)
		}
		return nil, err
	}
	// También se comprueba el cerrojo propio de dpkg, por si alguien lo lanzó sin apt. Se suelta enseguida porque dpkg
	// tendrá que tomarlo al instalar.
	if db, err := os.OpenFile(dpkgDBLock, os.O_RDWR|syscall.O_NOFOLLOW, 0); err == nil {
		lockErr := syscall.FcntlFlock(db.Fd(), syscall.F_SETLK, &syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart})
		db.Close()
		if lockErr != nil {
			f.Close()
			if errors.Is(lockErr, syscall.EAGAIN) || errors.Is(lockErr, syscall.EACCES) {
				return nil, fmt.Errorf("el sistema está instalando otros paquetes: %w", ErrBusy)
			}
			return nil, lockErr
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func (s *systemd) running() string {
	info, err := os.Lstat(serviceRun)
	if err != nil || !info.IsDir() {
		return ""
	}
	return readReady(filepath.Join(serviceRun, readyName))
}

// readReady lee lo que escribió el servicio, que podría no ser de fiar: ni enlaces, ni tuberías, ni más de unas letras.
func readReady(path string) string {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(f, 64))
	if err != nil {
		return ""
	}
	return string(data)
}

// healthy espera a que la versión lleve un rato atendiendo. Al pararse el servicio, systemd borra la carpeta con la señal.
func (s *systemd) healthy(ctx context.Context, version string) error {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	tick := time.NewTicker(healthPoll)
	defer tick.Stop()
	var since time.Time
	for {
		active, err := s.unitState(ctx)
		if err != nil {
			return err
		}
		switch {
		case !active || s.running() != version:
			since = time.Time{}
		case since.IsZero():
			since = time.Now()
		case time.Since(since) >= healthSettle:
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("la versión %s no llegó a atender en %s", version, healthTimeout)
		case <-tick.C:
		}
	}
}

// unitState dice si el servicio está activo y si systemd ya lo dio por perdido o lo levanta una y otra vez.
func (s *systemd) unitState(ctx context.Context) (active bool, err error) {
	bin, err := systemBin("systemctl")
	if err != nil {
		return true, nil //nolint:nilerr // no saberlo no es un fallo de Colmena: decide el plazo
	}
	cmd := exec.CommandContext(ctx, bin, "show", serviceUnit, "--property=ActiveState", "--property=NRestarts")
	cmd.Env, cmd.Dir, cmd.WaitDelay = plainEnv, "/", 5*time.Second
	out, err := cmd.Output()
	if err != nil {
		return true, nil //nolint:nilerr // no saberlo no es un fallo de Colmena: decide el plazo
	}
	active = true
	for line := range strings.Lines(string(out)) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		if key == "ActiveState" {
			if value == "failed" || value == "inactive" {
				return false, fmt.Errorf("el servicio se paró (%s)", value)
			}
			active = value == "active"
		}
		if n, err := strconv.Atoi(value); key == "NRestarts" && err == nil && n >= maxRestarts {
			return false, errors.New("el servicio se cierra nada más arrancar")
		}
	}
	return active, nil
}
