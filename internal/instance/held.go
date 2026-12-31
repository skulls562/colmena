package instance

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/template"
)

// Lo de este archivo lo usan los trabajos que reservan la instancia (Seize) y hacen varias cosas
// seguidas con ella: actualizarla con marcha atrás o copiarla a otra de pruebas.

// InstallHeld repite la instalación de una instancia apagada que ya reservó quien llama, y espera a que
// termine. Si falla o se cancela queda como fallida, que no se puede encender; ver SetInstalled.
func (i *Instance) InstallHeld(ctx context.Context, onStep func(string)) error {
	i.mu.Lock()
	dir, tpl, c, broken := i.dir, i.tpl, i.context(), i.broken
	idle, held := i.idle(), i.exclusive != ""
	i.mu.Unlock()
	switch {
	case !held:
		return errors.New("instalar sin haber reservado la instancia")
	case broken != "":
		return conflict("%s", broken)
	case !idle:
		return conflict("apaga la instancia antes de reinstalar")
	}
	if !i.setInstall(Install{Status: InstallInstalling}) {
		return errNotFound
	}
	err := i.m.opts.Installer.Run(ctx, dir, tpl, c, func(step string) {
		i.system(step)
		i.setInstall(Install{Status: InstallInstalling, Step: step})
		onStep(step)
	})
	if err != nil {
		text := i.Redact(err.Error())
		i.system("La instalación falló: " + text)
		i.setInstall(Install{Status: InstallFailed, Error: text})
		return err
	}
	i.setInstall(Install{Status: InstallReady})
	return nil
}

// SetInstalled dice si la instancia quedó en condiciones de encenderse: why vacío es que sí. Lo usa
// quien acaba de poner o de estropear sus archivos por otro camino que la instalación.
func (i *Instance) SetInstalled(why string) {
	if why == "" {
		i.setInstall(Install{Status: InstallReady})
		return
	}
	i.setInstall(Install{Status: InstallFailed, Error: why})
}

// StartHeld suelta la reserva de Seize y enciende la instancia sin hueco entre medias para que no
// se cuele un encendido al entrar.
func (i *Instance) StartHeld() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.exclusive == "" {
		return errors.New("encender sin haber reservado la instancia")
	}
	i.seizeGen++
	i.exclusive = ""
	return i.startLocked(true)
}

// halfCopied es lo que se lee si Colmena se cierra a mitad de una copia.
const halfCopied = "la copia no llegó a terminar; borra esta instancia y crea otra"

// Duplicate crea una instancia con los ajustes de otra, pero con la carpeta vacía, puertos libres propios
// y sin portería, arranque automático ni reintentos. Quien llama la llena y avisa con done; hasta entonces
// no se puede encender ni borrar. Es del mismo dueño y la ven los mismos. in.Name es obligatorio; in.Ports elige puertos concretos.
func (m *Manager) Duplicate(ctx context.Context, from string, in Input) (copied *Instance, done func(error), err error) {
	return m.duplicate(ctx, from, in, true)
}

// DuplicatePrivate es Duplicate sin copiar los permisos compartidos: la copia es solo de su dueño.
func (m *Manager) DuplicatePrivate(ctx context.Context, from string, in Input) (copied *Instance, done func(error), err error) {
	return m.duplicate(ctx, from, in, false)
}

func (m *Manager) duplicate(ctx context.Context, from string, in Input, copyShares bool) (copied *Instance, done func(error), err error) {
	if m.closing.Load() {
		return nil, nil, conflict("Colmena se está cerrando")
	}
	if in.Name == nil {
		return nil, nil, invalid("name", "el nombre es obligatorio")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	src, ok := m.instances[from]
	if !ok {
		return nil, nil, errNotFound
	}
	src.mu.Lock()
	base, t, broken := src.cfg, src.tpl, src.broken
	src.mu.Unlock()
	if broken != "" {
		return nil, nil, conflict("%s", broken)
	}
	base.Variables, base.Tags = maps.Clone(base.Variables), slices.Clone(base.Tags)
	base.Autostart, base.Gate, base.Wake, base.Restart.Enabled = false, Gate{}, Wake{}, false
	base.Install = Install{Status: InstallFailed, Error: halfCopied}
	base.Dir, base.Move = "", Move{}
	ports, err := m.sparePorts(t, base.Ports, in.Ports)
	if err != nil {
		return nil, nil, err
	}
	base.Ports = nil
	cfg, err := m.apply(base, t, Input{Name: in.Name, Tags: in.Tags, Ports: ports}, "", src.owner)
	if err != nil {
		return nil, nil, err
	}
	i, undo, err := m.settle(ctx, src.owner, cfg, nil)
	if err != nil {
		return nil, nil, err
	}
	if copyShares {
		// Antes de que se vea: la siguen viendo los mismos que la original.
		if err := m.opts.Store.CopyShares(ctx, from, i.id); err != nil {
			return nil, nil, errors.Join(fmt.Errorf("copiar los permisos: %w", err), m.opts.Store.DeleteInstance(context.WithoutCancel(ctx), i.id), undo())
		}
	}
	// Solo en memoria: si Colmena se cierra ahora, lo guardado dice que no terminó y no se instala encima.
	i.cfg.Install = Install{Status: InstallInstalling, Step: "Copiando «" + base.Name + "»"}
	m.instances[i.id] = i
	return i, func(err error) {
		if err != nil {
			i.SetInstalled(halfCopied)
			return
		}
		i.SetInstalled("")
	}, nil
}

// sparePorts busca para cada puerto sin elegir uno que no use ninguna instancia ni otro programa, a partir
// del siguiente al de la original.
func (m *Manager) sparePorts(t *template.Template, original, chosen map[string]int) (map[string]int, error) {
	out, used := maps.Clone(chosen), m.usedPorts("", "")
	if out == nil {
		out = map[string]int{}
	}
	for _, p := range t.Ports {
		if out[p.Key] != 0 {
			continue
		}
		port := original[p.Key] + 1
		for ; port < original[p.Key]+portSearch && port <= template.MaxPort; port++ {
			busy := slices.ContainsFunc(used, func(u portUse) bool { return u.clashes(port, p.Protocol) })
			if !busy && (p.Protocol == template.ProtocolUDP || portFree(port)) {
				break
			}
		}
		if port >= original[p.Key]+portSearch || port > template.MaxPort {
			return nil, &fault.Error{Kind: fault.KindConflict, Field: "ports." + p.Key, Message: "no hay puertos libres cerca del habitual; elige uno"}
		}
		out[p.Key] = port
		used = append(used, portUse{port, p.Protocol, ""})
	}
	return out, nil
}

// Purge borra una instancia apagada con sus archivos, para siempre: no pasa por la papelera.
func (m *Manager) Purge(ctx context.Context, id string) error {
	trash, err := m.discard(ctx, id)
	if err != nil {
		return err
	}
	return os.RemoveAll(trash)
}

// PurgeHeld borra una instancia apagada que ya reservó quien llama, sin soltar la reserva entre medias.
func (m *Manager) PurgeHeld(ctx context.Context, id string) error {
	trash, err := m.discardInstance(ctx, id, true)
	if err != nil {
		return err
	}
	return os.RemoveAll(trash)
}
