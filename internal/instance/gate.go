package instance

import (
	"context"
	"errors"
	"maps"
	"net"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/template"
)

const (
	loopback = "127.0.0.1"
	// gateBase es donde se empieza a buscar el puerto que usa el juego detrás de la portería.
	gateBase  = 35565
	probeWait = 200 * time.Millisecond
)

// Door es una instancia que se está encendiendo y a la que van a entrar jugadores.
type Door struct {
	Instance string
	// Gated indica que Public lo tiene que abrir la portería; si no, lo abre el juego.
	Gated bool
	// Public es el puerto de los jugadores y Backend, el del juego en este equipo.
	Public, Backend int
	// Host es la dirección de este equipo elegida para los jugadores; vacía, todas.
	Host string
	// RealIP indica que el juego exige una cabecera PROXY con la dirección real de cada jugador. Solo con Gated:
	// así nadie de la red llega a su puerto a inventarla.
	RealIP bool
	// Dir es la carpeta de la instancia.
	Dir string
}

// launchContext son los valores para encender: detrás de la portería, el juego recibe su puerto
// de este equipo en lugar del de los jugadores. Llamar con mu.
func (i *Instance) launchContext() template.Context {
	c := i.context()
	if port, ok := i.tpl.GatePort(); ok && i.cfg.Gate.On {
		c.Ports = maps.Clone(c.Ports)
		c.Ports[port.Key] = i.cfg.Gate.Port
		c.Loopback, c.RealIP = true, i.cfg.Gate.RealIP
	}
	return c
}

// openDoor abre el paso de los jugadores al juego que se va a lanzar con command. Llamar con mu.
func (i *Instance) openDoor(command install.Command) (release func(), err error) {
	port, ok := i.tpl.GatePort()
	switch {
	case !ok || (i.m.opts.Doors == nil && !i.cfg.Gate.On):
		return func() {}, nil
	case i.m.opts.Doors == nil:
		return nil, errors.New("esta instancia usa la portería y este Colmena no la tiene")
	}
	d := Door{Instance: i.id, Gated: i.cfg.Gate.On, Public: i.cfg.Ports[port.Key], Host: command.Listen, RealIP: command.RealIP, Dir: i.dir}
	d.Backend = d.Public
	if d.Gated {
		if d.Backend = i.cfg.Gate.Port; !portFree(d.Backend) {
			return nil, fault.Conflict("otro programa usa el puerto %d de este equipo; vuelve a elegir la portería en el acceso y Colmena busca otro", d.Backend)
		}
	}
	return i.m.opts.Doors(d)
}

// Gate es la portería elegida, que se aplica al encender.
func (i *Instance) Gate() Gate {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.cfg.Gate
}

// ActiveGate es la portería con la que está funcionando ahora; running es false si está apagada.
func (i *Instance) ActiveGate() (g Gate, running bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.run == nil {
		return Gate{}, false
	}
	return i.run.gate, true
}

// SetGate pone o quita la portería. Con la instancia en marcha, vale desde el próximo encendido.
func (m *Manager) SetGate(ctx context.Context, id string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.instances[id]
	if !ok {
		return errNotFound
	}
	used := m.usedPorts(id)
	i.mu.Lock()
	defer i.mu.Unlock()
	port, ok := i.tpl.GatePort()
	if !ok {
		return conflict("esta instancia no admite la portería")
	}
	next := Gate{}
	if on {
		// Repetir la orden con la instancia apagada busca otro puerto si el suyo ya no está libre.
		if next = i.cfg.Gate; !next.On || (i.idle() && !portFree(next.Port)) {
			for _, p := range i.tpl.Ports {
				used = append(used, portUse{i.cfg.Ports[p.Key], p.Protocol, ""})
			}
			if next.Port = freeGatePort(used, i.cfg.Ports[port.Key]); next.Port == 0 {
				return conflict("no hay puertos libres para la portería")
			}
			next.On = true
		}
	}
	return m.saveGate(ctx, i, next)
}

// SetRealIP elige si el juego ve la dirección real de los jugadores. Va con la portería: quitarla también la
// quita. Con la instancia en marcha, vale desde el próximo encendido.
func (m *Manager) SetRealIP(ctx context.Context, id string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.instances[id]
	if !ok {
		return errNotFound
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	next := i.cfg.Gate
	if on && !next.On {
		return conflict("la IP real solo se puede pasar con la portería encendida")
	}
	next.RealIP = on
	return m.saveGate(ctx, i, next)
}

// saveGate guarda la portería elegida. Llamar con i.mu.
func (m *Manager) saveGate(ctx context.Context, i *Instance, next Gate) error {
	if next == i.cfg.Gate {
		return nil
	}
	cfg := i.cfg
	cfg.Gate = next
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := m.save(ctx, i.id, cfg, i.createdAt, now); err != nil {
		return err
	}
	i.cfg, i.updatedAt = cfg, now
	i.resleep()
	return nil
}

// freeGatePort busca un puerto que no use ninguna instancia ni otro programa; 0 si no hay.
func freeGatePort(used []portUse, public int) int {
	for port := gateBase; port < gateBase+portSearch; port++ {
		taken := port == public
		for _, u := range used {
			taken = taken || u.clashes(port, template.ProtocolTCP)
		}
		if !taken && portFree(port) {
			return port
		}
	}
	return 0
}

// portFree comprueba que nadie escucha en un puerto de este equipo. Windows deja abrirlo aunque
// otro programa lo tenga en todas las redes, así que además se intenta llamar.
func portFree(port int) bool {
	address := net.JoinHostPort(loopback, strconv.Itoa(port))
	l, err := net.Listen("tcp", address)
	if err != nil {
		return false
	}
	l.Close()
	c, err := net.DialTimeout("tcp", address, probeWait)
	if err != nil {
		return true
	}
	c.Close()
	return false
}

// PublishAccess avisa a quien mira la instancia de que alguien quiere entrar.
func (m *Manager) PublishAccess(id string, a console.Access) {
	if i, err := m.Get(id); err == nil {
		i.hub.PublishAccess(a)
	}
}
