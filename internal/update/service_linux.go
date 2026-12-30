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
	account, err := serviceAccount()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(u.state, 0o755); err != nil { //nolint:gosec // la lee el servicio
		return err
	}
	u.as = func(cmd *exec.Cmd) { asAccount(cmd, account) }
	h := &helper{Updater: u, request: filepath.Join(serviceRun, requestName),
		platform: &systemd{exe: u.exe, data: dataDir, out: u.Out, account: account}}
	return h.run(ctx)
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

var plainEnv = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C.UTF-8", "HOME=/", "DEBIAN_FRONTEND=noninteractive"}

// systemd es el equipo de verdad.
type systemd struct {
	exe, data string
	out       io.Writer
	account   *syscall.Credential
}

func (s *systemd) command(ctx context.Context, account *syscall.Credential, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = plainEnv, "/", s.out, s.out, 5*time.Second
	if account != nil {
		asAccount(cmd, account)
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", filepath.Base(name), strings.Join(args, " "), err)
	}
	return nil
}

func (s *systemd) stop(ctx context.Context) error {
	return s.command(ctx, nil, "systemctl", "stop", serviceUnit)
}

func (s *systemd) start(ctx context.Context) error {
	return s.command(ctx, nil, "systemctl", "start", serviceUnit)
}

func (s *systemd) saveDatabase(ctx context.Context) error {
	return s.command(ctx, s.account, s.exe, "database", "--save", "--data", s.data)
}

func (s *systemd) restoreDatabase(ctx context.Context) error {
	return s.command(ctx, s.account, s.exe, "database", "--restore", "--data", s.data)
}

func (s *systemd) unpack(ctx context.Context, pack, dir string) error {
	return s.command(ctx, nil, "dpkg-deb", "--extract", pack, dir)
}

// installPackage conserva los ajustes de /etc que se hayan cambiado: nadie puede contestar la pregunta de dpkg.
func (s *systemd) installPackage(ctx context.Context, pack string) error {
	return s.command(ctx, nil, "env", "DPKG_FRONTEND_LOCKED=1", "dpkg", "--force-confdef", "--force-confold", "--install", pack)
}

// lockPackages toma el cerrojo de apt mientras dura el cambio, como hace el propio apt: que otra instalación no se cuele
// entre poner la versión nueva y poder volver a la de antes. DPKG_FRONTEND_LOCKED le dice a dpkg que ya está tomado.
func (s *systemd) lockPackages() (func(), error) {
	f, err := os.OpenFile(dpkgLock, os.O_CREATE|os.O_RDWR, 0o640)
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
	return func() { f.Close() }, nil
}

func (s *systemd) running() string { return readReady(filepath.Join(serviceRun, readyName)) }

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
		switch {
		case s.running() != version:
			since = time.Time{}
		case since.IsZero():
			since = time.Now()
		case time.Since(since) >= healthSettle:
			return nil
		}
		if err := s.failing(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("la versión %s no llegó a atender en %s", version, healthTimeout)
		case <-tick.C:
		}
	}
}

// failing dice si systemd ya la dio por perdida o la está levantando una y otra vez.
func (s *systemd) failing(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "systemctl", "show", serviceUnit, "--property=ActiveState", "--property=NRestarts")
	cmd.Env = plainEnv
	out, err := cmd.Output()
	if err != nil {
		return nil //nolint:nilerr // no saberlo no es un fallo de Colmena: decide el plazo
	}
	for line := range strings.Lines(string(out)) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		if key == "ActiveState" && (value == "failed" || value == "inactive") {
			return fmt.Errorf("el servicio se paró (%s)", value)
		}
		if n, err := strconv.Atoi(value); key == "NRestarts" && err == nil && n >= maxRestarts {
			return errors.New("el servicio se cierra nada más arrancar")
		}
	}
	return nil
}
