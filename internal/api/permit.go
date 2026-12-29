package api

import (
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/staging"
	"github.com/skulls562/colmena/internal/mc/updates"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
)

// Aquí están las reglas de las áreas por servidor. Nadie más mira las filas de una cuenta.

// area es lo que toca una ruta. El valor cero es no haberlo dicho, y eso se niega.
type area uint8

const (
	unclassified area = 0
	// Las seis áreas de un servidor, combinables.
	inView         = area(store.CapView)
	inPower        = area(store.CapPower)
	inConsole      = area(store.CapConsole)
	inFiles        = area(store.CapFiles)
	inBackups      = area(store.CapBackups)
	inPlayers      = area(store.CapPlayers)
	global    area = 64  // no toca ningún servidor
	filtered  area = 128 // la función de la ruta filtra
)

func (a area) onServer() bool { return a != unclassified && a <= area(store.CapsAll) }

const instancePath = "/api/instances/{id}"

func isInstanceRoute(path string) bool {
	return path == instancePath || strings.HasPrefix(path, instancePath+"/")
}

// checkRoutes exige que cada ruta diga lo que toca: las de una instancia, un área, y las demás, ninguna.
func checkRoutes(list []route) error {
	for _, r := range list {
		ok := r.area == global || r.area == filtered
		if isInstanceRoute(r.path) {
			ok = r.area.onServer()
		}
		if !ok {
			return fmt.Errorf("la ruta %s %s no está bien clasificada", r.method, r.path)
		}
	}
	return nil
}

var errNoArea = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "tu cuenta no tiene permiso para esto en este servidor; un administrador puede dártelo en «Usuarios»", MessageCode: "api.no_area"}

// checkArea dice si la cuenta alcanza esas áreas en ese servidor. Sin view, el servidor no existe para ella.
func checkArea(user store.User, instanceID string, need store.Caps) error {
	have := user.CapsOn(instanceID)
	if have&store.CapView == 0 {
		return instance.ErrNotFound
	}
	if have&need != need {
		return errNoArea
	}
	return nil
}

// require es checkArea con la cuenta de la petición.
func (s *Server) require(r *http.Request, instanceID string, need store.Caps) error {
	return checkArea(currentUser(r), instanceID, need)
}

func (s *Server) sees(user store.User, instanceID string, need store.Caps) bool {
	return checkArea(user, instanceID, need) == nil
}

// ---- tareas, acciones y avisos ----

// taskArea es el área de cada clase de tarea; una desconocida las pide todas.
func taskArea(kind string) store.Caps {
	switch {
	case strings.HasPrefix(kind, "backup"):
		return store.CapBackups
	case strings.HasPrefix(kind, "file."), strings.HasPrefix(kind, "content."),
		kind == updates.TaskKind, kind == staging.TaskKind, kind == "minecraft.plan", kind == "modpack.install", kind == taskMove:
		return store.CapFiles
	case kind == "minecraft.profile":
		return store.CapConsole
	}
	return store.CapsAll
}

// actionArea es el área de cada acción del catálogo de Minecraft.
func actionArea(a players.Action) store.Caps {
	switch {
	case a.ID == "op" || a.ID == "deop": // un operador del juego tiene toda la consola
		return store.CapConsole
	case a.Group == "players" || a.ID == "whitelist_toggle":
		return store.CapPlayers
	case a.ID == "start" || a.ID == "stop" || a.ID == "restart":
		return store.CapPower
	case a.Group == "settings":
		return store.CapFiles
	case a.Group == "world" || a.Group == "server":
		return store.CapConsole
	}
	return store.CapsAll
}

// stepsArea junta las áreas de lo que hace una tarea programada.
func stepsArea(steps []schedule.Step) store.Caps {
	var need store.Caps
	for _, step := range steps {
		switch step.Action {
		case schedule.ActionWait:
		case schedule.ActionCommand:
			need |= store.CapConsole
		case schedule.ActionBackup:
			need |= store.CapBackups
		case schedule.ActionStart, schedule.ActionStop, schedule.ActionRestart, schedule.ActionSmart:
			need |= store.CapPower
		default:
			need |= store.CapsAll
		}
	}
	return need
}

// eventArea es el área de cada cosa que llega por el WebSocket.
func eventArea(e console.Event) store.Caps {
	switch e.Type {
	case console.EventLine:
		return store.CapConsole
	case console.EventAccess:
		return store.CapPlayers
	case console.EventTask:
		if e.Task != nil {
			return taskArea(e.Task.Kind)
		}
	case console.EventState, console.EventMetrics, console.EventRestart:
		return store.CapView
	}
	return store.CapsAll
}

// ---- lo que se recorta dentro de una ruta ----

// scheduleFor quita los comandos a quien no tiene la consola y los avisos a quien no es administrador.
func (s *Server) scheduleFor(user store.User, instanceID string, v schedule.Schedule) schedule.Schedule {
	console, isAdmin := s.sees(user, instanceID, store.CapConsole), user.Role.AtLeast(store.RoleAdmin)
	v.Steps = slices.Clone(v.Steps)
	for i := range v.Steps {
		if !console {
			v.Steps[i].Command, v.Steps[i].Args = "", nil
		}
		if !isAdmin {
			v.Steps[i].Webhook = ""
		}
	}
	return v
}

// incidentsWithoutConsole deja de cada incidente lo que no sale de la consola ni de un informe de caída.
func incidentsWithoutConsole(list []doctor.Incident) []doctor.Incident {
	out := []doctor.Incident{}
	for _, i := range list {
		if len(i.Params) > 0 { // el título se rellenó con ellos
			i.Title = "Hay un problema; sus detalles están en la consola"
		}
		i.Detail, i.Params, i.Examples, i.Fixes = "", nil, []string{}, []doctor.Fix{}
		out = append(out, i)
	}
	return out
}

// externalAddress indica si una dirección sirve desde fuera de la red de casa.
func externalAddress(address string) bool {
	a, err := netip.ParseAddrPort(address)
	if err != nil {
		return false
	}
	ip := a.Addr().Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate()
}

// checksFor deja a cada cuenta las comprobaciones de un servidor que puede ver: las de server.properties piden
// files, y la de alcance, que dice direcciones, además players.
func (s *Server) checksFor(user store.User, instanceID string, checks []checkView) []checkView {
	files, people := s.sees(user, instanceID, store.CapFiles), s.sees(user, instanceID, store.CapPlayers)
	out := []checkView{}
	for _, c := range checks {
		switch {
		case c.ID == "eula" || c.ID == "version" || c.ID == "java" || c.ID == "port" || c.ID == "ram":
		case !files || (c.ID == "reach" && !people):
			continue
		}
		out = append(out, c)
	}
	return out
}
