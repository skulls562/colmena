package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	prepareTimeout = 30 * time.Minute
	packStage      = "paquetes-"
)

// platform es lo que el ayudante le pide al sistema (service_linux.go).
type platform interface {
	// running es la versión que atiende ahora mismo, o "".
	running() string
	stop(ctx context.Context) error
	start(ctx context.Context) error
	// healthy espera a que esa versión atienda y siga atendiendo.
	healthy(ctx context.Context, version string) error
	// saveDatabase y restoreDatabase trabajan con la cuenta del servicio: su carpeta de datos es suya, y root no abre
	// nada ahí dentro.
	saveDatabase(ctx context.Context) error
	restoreDatabase(ctx context.Context) error
	// lockPackages reserva el gestor de paquetes, o devuelve ErrBusy.
	lockPackages() (release func(), err error)
	unpack(ctx context.Context, pack, dir string) error
	installPackage(ctx context.Context, pack string) error
}

// helper es el ayudante privilegiado. No recibe nada de quien lo pide.
type helper struct {
	*Updater
	platform
	request string
}

// change es una actualización preparada y comprobada: a partir de aquí ya no hace falta la red.
type change struct {
	install, undo func(context.Context) error
	release       func()
}

func (h *helper) run(ctx context.Context) error {
	p := Progress{State: StateRunning, From: h.Version}
	// Primero el estado y luego la petición: cuando el panel ve que se recogió, ya hay algo que leer.
	if err := h.report(p); err != nil {
		return err
	}
	if err := removeRequest(h.request); err != nil {
		p.State = StateFailed
		return errors.Join(fmt.Errorf("recoger la petición: %w", err), h.report(p))
	}
	version, state, err := h.update(ctx)
	if err != nil {
		h.say("%s: %v", state, err)
	}
	p.Version, p.State = version, state
	return errors.Join(err, h.report(p))
}

// removeRequest borra la petición sin seguir enlaces simbólicos ni entrar en carpetas.
func removeRequest(path string) error {
	dir, name := filepath.Dir(path), filepath.Base(path)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s no es una carpeta", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// report deja el estado donde lo lee el panel.
func (h *helper) report(p Progress) error {
	p.At = time.Now().UTC()
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(h.state, ".estado-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		return errors.Join(err, f.Close(), os.Remove(tmp))
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	if err := os.Chmod(tmp, 0o644); err != nil { //nolint:gosec // lo lee el servicio, que es otra cuenta
		return errors.Join(err, os.Remove(tmp))
	}
	if err := os.Rename(tmp, filepath.Join(h.state, stateFile)); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	return nil
}

func (h *helper) update(ctx context.Context) (version, state string, err error) {
	prepare, cancel := context.WithTimeout(ctx, prepareTimeout)
	defer cancel()
	if version, err = h.Latest(prepare); err != nil {
		return "", StateFailed, err
	}
	if version == "" {
		h.say("Ya tienes la última versión (%s).", h.Version)
		return "", StateNone, nil
	}
	if err := h.report(Progress{State: StateRunning, From: h.Version, Version: version}); err != nil {
		return version, StateFailed, err
	}
	// Sin esto no se sabría si la nueva funciona, ni habría a qué volver.
	if now := h.running(); now != h.Version {
		return version, StateFailed, fmt.Errorf("el servicio atiende con la versión %q y el programa es la %s; reinícialo antes: sudo systemctl restart colmena", now, h.Version)
	}
	c, err := h.prepare(prepare, version)
	if errors.Is(err, ErrBusy) {
		return version, StateBusy, err
	}
	if err != nil {
		return version, StateFailed, err
	}
	defer c.release()
	if err := ctx.Err(); err != nil {
		return version, StateFailed, err
	}
	// Desde aquí no se corta a medias: o queda la nueva o vuelve la de antes.
	state, err = h.apply(context.WithoutCancel(ctx), c, version)
	return version, state, err
}

// apply para el servicio, copia la base, cambia el programa y comprueba que la nueva atiende. Si algo falla, lo deshace.
func (h *helper) apply(ctx context.Context, c *change, version string) (string, error) {
	h.say("Instalando Colmena %s: se para el servicio y con él los servidores de juego.", version)
	err := h.stop(ctx)
	if err == nil {
		err = h.saveDatabase(ctx)
	}
	if err != nil {
		if back := h.resume(ctx); back != nil {
			return StateBroken, errors.Join(err, back)
		}
		return StateFailed, err
	}
	if err = c.install(ctx); err == nil {
		if err = h.start(ctx); err == nil {
			err = h.healthy(ctx, version)
		}
	}
	if err == nil {
		h.say("Colmena %s instalada y en marcha.", version)
		return StateOK, nil
	}
	h.say("La versión %s no funciona: %v. Se vuelve a la %s.", version, err, h.Version)
	if back := h.revert(ctx, c); back != nil {
		return StateBroken, errors.Join(err, ErrRestoreFailed, back)
	}
	return StateReverted, err
}

// revert deshace la instalación en orden: si falla parar, devolver el programa o restaurar la base,
// se detiene para no tocar archivos con el servicio en marcha ni arrancar una versión con la base de otra.
func (h *helper) revert(ctx context.Context, c *change) error {
	if err := h.stop(ctx); err != nil {
		return err
	}
	if err := c.undo(ctx); err != nil {
		return err
	}
	if err := h.restoreDatabase(ctx); err != nil {
		return err
	}
	return h.resume(ctx)
}

// resume enciende la versión de antes y comprueba que atiende.
func (h *helper) resume(ctx context.Context) error {
	if err := h.start(ctx); err != nil {
		return err
	}
	return h.healthy(ctx, h.Version)
}

// prepare descarga y comprueba todo sin tocar nada de lo instalado.
func (h *helper) prepare(ctx context.Context, version string) (*change, error) {
	pack, _, err := h.pack(version)
	if err != nil {
		return nil, err
	}
	sums, err := h.verified(ctx, version)
	if err != nil {
		return nil, err
	}
	if pack == "" {
		return h.prepareProgram(ctx, version, sums)
	}
	if filepath.Ext(pack) != ".deb" {
		return nil, fmt.Errorf("los paquetes %s solo se instalan a mano", filepath.Ext(pack))
	}
	return h.preparePackage(ctx, version, pack, sums)
}

// prepareProgram es para el programa suelto de install.sh.
func (h *helper) prepareProgram(ctx context.Context, version string, sums []byte) (*change, error) {
	fresh, release, err := h.stage(ctx, version, sums)
	if err != nil {
		return nil, err
	}
	previous := previousPath(h.exe)
	needsRestore := false
	return &change{
		release: release,
		install: func(ctx context.Context) error {
			err := h.swap(ctx, previous, fresh, version)
			if err == nil || errors.Is(err, ErrRestoreFailed) {
				needsRestore = true
			}
			return err
		},
		undo: func(ctx context.Context) error {
			if !needsRestore {
				return nil // swap no llegó a cambiar el programa, o ya lo había devuelto
			}
			return restore(h.exe, previous)
		},
	}, nil
}

// preparePackage baja el paquete nuevo y también el de la versión instalada, firmado igual: es la vuelta atrás.
func (h *helper) preparePackage(ctx context.Context, version, pack string, sums []byte) (_ *change, err error) {
	old, err := filepath.Glob(filepath.Join(h.state, packStage+"*"))
	if err != nil {
		return nil, err
	}
	for _, dir := range old { // restos de un intento que murió
		if err := os.RemoveAll(dir); err != nil {
			return nil, err
		}
	}
	dir, err := os.MkdirTemp(h.state, packStage)
	if err != nil {
		return nil, err
	}
	release := func() { _ = os.RemoveAll(dir) }
	defer func() {
		if err != nil {
			release()
		}
	}()
	// La cuenta del servicio tiene que poder probar el programa; escribir aquí solo puede root.
	if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // son paquetes públicos
		return nil, err
	}
	if err := h.fetch(ctx, version, pack, dir, sums); err != nil {
		return nil, err
	}
	back, _, err := h.pack(h.Version)
	if err != nil {
		return nil, err
	}
	oldSums, err := h.verified(ctx, h.Version)
	if err == nil {
		err = h.fetch(ctx, h.Version, back, dir, oldSums)
	}
	if err != nil {
		return nil, fmt.Errorf("no se pudo preparar la vuelta atrás a la %s: %w", h.Version, err)
	}
	try := filepath.Join(dir, "prueba")
	if err := h.unpack(ctx, filepath.Join(dir, pack), try); err != nil {
		return nil, fmt.Errorf("abrir el paquete: %w", err)
	}
	h.say("Firma y huella correctas. Probando que arranca...")
	if err := h.starts(ctx, filepath.Join(try, filepath.FromSlash(h.exe)), version); err != nil {
		return nil, fmt.Errorf("la versión %s no arranca en este equipo; no se cambió nada: %w", version, err)
	}
	unlock, err := h.lockPackages()
	if err != nil {
		return nil, err
	}
	return &change{
		release: func() { unlock(); release() },
		install: func(ctx context.Context) error { return h.installPackage(ctx, filepath.Join(dir, pack)) },
		undo:    func(ctx context.Context) error { return h.installPackage(ctx, filepath.Join(dir, back)) },
	}, nil
}
