package restart

import (
	"context"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/template"
)

// sayCommand es la clave del comando de anunciar en las plantillas. Lo que se escribe en la consola sale
// siempre de esa lista cerrada.
const sayCommand = "say"

// Supported indica si los servidores de una plantilla se pueden avisar.
func Supported(tpl *template.Template) bool { _, ok := tpl.Command(sayCommand); return ok }

// Live son los servidores de verdad.
type Live struct {
	Manager *instance.Manager
	// Cycle apaga y enciende esperando a que termine. La cumple schedule.Live.
	Cycle interface {
		Start(ctx context.Context, id string) error
		Stop(ctx context.Context, id string) error
	}
}

// State implementa Servers.
func (l Live) State(id string) (instance.State, error) {
	i, err := l.Manager.Get(id)
	if err != nil {
		return "", err
	}
	return i.View().State, nil
}

// Stop implementa Servers.
func (l Live) Stop(ctx context.Context, id string) error { return l.Cycle.Stop(ctx, id) }

// Start implementa Servers.
func (l Live) Start(ctx context.Context, id string) error { return l.Cycle.Start(ctx, id) }

// Players cuenta los que dice la consola y los que dice el propio servidor, y se queda con el mayor: ante
// la duda, hay alguien.
func (l Live) Players(ctx context.Context, id string) int {
	i, err := l.Manager.Get(id)
	if err != nil {
		return 0
	}
	view := i.View()
	n := len(view.Players)
	port, ok := i.Template().GatePort()
	if !ok {
		return n
	}
	address, proxied := 0, false
	for _, p := range view.Ports {
		if p.Key == port.Key {
			address = p.Port
		}
	}
	if gate, running := i.ActiveGate(); running && gate.On {
		address, proxied = gate.Port, gate.RealIP
	}
	if status, err := players.Ping(ctx, "127.0.0.1", address, proxied); err == nil {
		n = max(n, status.Online)
	}
	return n
}

// Announce implementa Servers.
func (l Live) Announce(id, text string) error {
	i, err := l.Manager.Get(id)
	if err != nil {
		return err
	}
	command, ok := i.Template().Command(sayCommand)
	if !ok {
		return fault.Conflict("la plantilla no sabe anunciar en el chat")
	}
	line, err := command.Render(map[string]any{"text": text})
	if err != nil {
		return err
	}
	return l.Manager.Command(id, line)
}
