package instance

import "context"

// Keeper decide si un servidor que se sincroniza con otros equipos se puede encender aquí (paquete tandem).
type Keeper interface {
	// Holds dice, sin red ni esperas, si se puede encender ya. Se le llama con la instancia bloqueada: no puede usarla
	// ni llamar al Manager.
	Holds(id string) bool
	// Ask pide en segundo plano el turno de encenderla y, cuando lo tenga, la enciende. Mismas reglas que Holds.
	Ask(id string) error
	// Take consigue el turno y espera; quien llama ya tiene la instancia reservada. No le cambia los archivos.
	Take(ctx context.Context, id string) error
}

// SetKeeper pone a quien decide si se puede encender. Sin él se puede siempre.
func (m *Manager) SetKeeper(k Keeper) { m.keeper.Store(&k) }

// waiting pasa el encendido a quien reparte el turno si esta instancia no lo tiene aquí. Todos los caminos que
// encienden una instancia apagada pasan por aquí (startLocked); el reinicio tras una caída conserva el turno. Llamar con mu.
func (i *Instance) waiting(manual bool) (asked bool, err error) {
	k := i.m.keeper.Load()
	if k == nil || (*k).Holds(i.id) {
		return false, nil
	}
	if i.cancelRetry() && i.state != StateCrashed {
		i.setState(StateStopped)
	}
	if manual {
		i.attempt = 0
		i.setOff(false)
	}
	err = (*k).Ask(i.id)
	i.asking, i.refused = err == nil, nil
	return true, err
}

// Refuse avisa a quien espera (AwaitReady) de que no se consiguió el turno pedido con Ask.
func (i *Instance) Refuse(err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.asking, i.refused = false, err
}

// Claim consigue el turno de encender una instancia que ya reservó quien llama, para los trabajos que van a
// encenderla y esperar a que arranque.
func (m *Manager) Claim(ctx context.Context, id string) error {
	k := m.keeper.Load()
	if k == nil || (*k).Holds(id) {
		return nil
	}
	return (*k).Take(ctx, id)
}

// Quiet indica que está apagada del todo: sin proceso, sin reintento pendiente y sin que nadie la tenga reservada.
func (i *Instance) Quiet() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.idle() && i.exclusive == "" && i.writers == 0 && !i.deleted
}

// Say escribe un aviso de Colmena en la consola de la instancia.
func (i *Instance) Say(text string) { i.system(i.Redact(text)) }
