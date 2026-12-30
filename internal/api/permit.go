package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/staging"
	"github.com/skulls562/colmena/internal/mc/updates"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// Aquí se decide quién entra a cada ruta, y nadie más lo decide. Un servidor lo ve su dueño y con quien lo comparta;
// para los demás no existe, tampoco para quien administra el equipo.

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

const (
	instancesPath = "/api/instances"
	instancePath  = instancesPath + "/{id}"
)

func isInstanceRoute(path string) bool {
	return path == instancePath || strings.HasPrefix(path, instancePath+"/")
}

// checkRoutes exige que cada ruta diga lo que toca y a quién se le abre: en las de una instancia, un área y hasta
// dónde hay que llegar en ella; en las demás, ninguna instancia.
func checkRoutes(list []route) error {
	for _, r := range list {
		_, onServer := minReach[r.access]
		ok := (r.area == global || r.area == filtered) && (!onServer || r.access == viewer)
		if isInstanceRoute(r.path) {
			ok = r.area.onServer() && onServer
		}
		if !ok {
			return fmt.Errorf("la ruta %s %s no está bien clasificada", r.method, r.path)
		}
	}
	return nil
}

// permit es la única regla: sesión con su segundo factor si se le exige y, en un servidor, que lo vea, que llegue
// hasta donde pide la ruta y que tenga su área. Un servidor ajeno contesta lo mismo que uno que no existe. Las rutas
// anySession se libran del segundo factor: son las que sirven para activarlo.
func permit(ctx context.Context, accounts *auth.Service, user store.User, rt route, instanceID string) error {
	if rt.access != anySession {
		if err := accounts.Enforce(ctx, user); err != nil {
			return err
		}
	}
	if rt.area.onServer() {
		if err := checkReach(user, instanceID, minReach[rt.access]); err != nil {
			return err
		}
		if rt.access == ownerAdmin && user.Role != store.RoleAdmin {
			return errOwnerAdmin
		}
		return checkArea(user, instanceID, store.Caps(rt.area))
	}
	if rt.area != global && rt.area != filtered {
		return errForbidden
	}
	switch rt.access {
	case anySession:
		return nil
	case creator:
		if !user.Creates() && len(user.Owned) == 0 {
			return errNoCreate
		}
		return nil
	case viewer:
		// Lo general (versiones, tiendas, el equipo) es para quien tiene o puede tener un servidor. Quien no, solo llega
		// a lo suyo y a una lista de servidores vacía.
		if rt.path != instancesPath && !usesPanel(user) {
			return errNoAccess
		}
		return nil
	case admin:
		if user.Role == store.RoleAdmin {
			return nil
		}
	}
	return errForbidden
}

// usesPanel indica si la cuenta tiene algún servidor que manejar o puede crearlo.
func usesPanel(user store.User) bool { return user.Creates() || user.SeesSomething() }

var (
	errNoArea     = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "tu cuenta no tiene permiso para esto en este servidor; su dueño puede dártelo", MessageCode: "api.no_area"}
	errViewOnly   = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "el dueño de este servidor solo te deja mirarlo", MessageCode: "api.view_only"}
	errOwnerOnly  = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "esto solo lo puede hacer el dueño de este servidor", MessageCode: "api.owner_only"}
	errOwnerAdmin = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "esto solo lo puede hacer quien administra este equipo", MessageCode: "api.owner_admin"}
)

// checkReach dice si la cuenta llega hasta ahí en ese servidor. Sin verlo, no existe para ella.
func checkReach(user store.User, instanceID string, need store.Reach) error {
	have := user.ReachOn(instanceID)
	switch {
	case have == store.ReachNone:
		return instance.ErrNotFound
	case have >= need:
		return nil
	case need == store.ReachOwner:
		return errOwnerOnly
	case have == store.ReachView:
		return errViewOnly
	}
	return errNoModify
}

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

// reach comprueba dentro de una ruta de una instancia que quien pide llega hasta ahí en ella.
func reach(r *http.Request, need store.Reach) error {
	return checkReach(currentUser(r), r.PathValue("id"), need)
}

// uses indica si quien pide puede usar esa instancia y no solo mirarla.
func uses(r *http.Request) bool { return reach(r, store.ReachOperate) == nil }

// needAdmin deja pasar solo a quien administra el equipo.
func needAdmin(r *http.Request) error {
	if currentUser(r).Role != store.RoleAdmin {
		return errOwnerAdmin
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

// scheduleFor quita los comandos a quien no tiene la consola y los avisos a quien no es su dueño.
func (s *Server) scheduleFor(user store.User, instanceID string, v schedule.Schedule) schedule.Schedule {
	console, mine := s.sees(user, instanceID, store.CapConsole), user.Owns(instanceID)
	v.Steps = slices.Clone(v.Steps)
	for i := range v.Steps {
		if !console {
			v.Steps[i].Command, v.Steps[i].Args = "", nil
		}
		if !mine {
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

// scheduleRunFor oculta el error de una ejecución programada a quien no alcanza el área del paso que falló
// (o no es su dueño, si es un aviso o la tarea cambió después).
func (s *Server) scheduleRunFor(user store.User, instanceID string, v schedule.Schedule, run schedule.Run) schedule.Run {
	if run.Error == "" {
		return run
	}
	switch run.ErrorCode {
	case "schedule.err.missed", "schedule.err.overlap", "schedule.err.interrupted", "task.canceled":
		return run
	}
	if s.canSeeRunError(user, instanceID, v, run) {
		return run
	}
	run.Error, run.ErrorCode, run.ErrorParams = "", "", nil
	return run
}

func (s *Server) canSeeRunError(user store.User, instanceID string, v schedule.Schedule, run schedule.Run) bool {
	if user.Owns(instanceID) {
		return true
	}
	if run.Step < 0 || run.Step >= len(v.Steps) || v.UpdatedAt.After(run.StartedAt) {
		return false
	}
	st := v.Steps[run.Step]
	if st.Action == schedule.ActionNotify {
		return false
	}
	return s.sees(user, instanceID, stepsArea([]schedule.Step{st}))
}

// updateFor quita de una actualización los avisos del doctor y detalles de consola a quien no tiene consola.
func (s *Server) updateFor(user store.User, instanceID string, u updates.Update) updates.Update {
	if s.sees(user, instanceID, store.CapConsole) {
		return u
	}
	var scrubbed, revertScrubbed bool
	u.Check, scrubbed = scrubUpdateCheck(u.Check)
	u.RevertCheck, revertScrubbed = scrubUpdateCheck(u.RevertCheck)
	if (scrubbed || revertScrubbed) && u.Error != "" {
		switch u.ErrorCode {
		case "update.auto_reverted":
			u.Error = "el servidor no arrancó bien y se volvió a la copia de antes; los detalles están en la consola"
		case "update.revert_check_failed":
			u.Error = "se volvió a la copia de antes, pero el servidor no arranca bien; los detalles están en la consola"
		default:
			u.Error = "el servidor no arrancó bien después del cambio; los detalles están en la consola"
		}
		u.ErrorParams = nil
	}
	return u
}

func scrubUpdateCheck(c *updates.Check) (*updates.Check, bool) {
	if c == nil {
		return nil, false
	}
	out := *c
	scrubbed := len(out.Incidents) > 0
	if scrubbed {
		out.Incidents = []updates.Incident{}
	}
	if out.ErrorCode == "check.exited" && len(out.ErrorParams) > 0 {
		out.Error, out.ErrorParams = "se cerró antes de terminar de arrancar", nil
		scrubbed = true
	}
	return &out, scrubbed
}

// taskFor recorta los detalles de una tarea que piden otro permiso: errores de comprobación de consola en
// actualizaciones y rutas locales del equipo en mudanzas.
func (s *Server) taskFor(user store.User, instanceID string, t task.Task) task.Task {
	if t.Kind == updates.TaskKind && t.Status == task.Failed && !s.sees(user, instanceID, store.CapConsole) &&
		strings.Contains(t.Error, "no arrancó bien") {
		t.Error, t.ErrorParams = "el servidor no arrancó bien después del cambio; los detalles están en la consola", nil
	}
	if t.Kind == taskMove && user.Role != store.RoleAdmin &&
		(t.MessageCode == "instance.move.msg.leftover" || t.MessageParams["dir"] != "") {
		t.Message, t.MessageCode, t.MessageParams = "El servidor ya está en su carpeta nueva, pero la de antes no se pudo borrar del todo.", "", nil
	}
	return t
}

// externalAddress indica si una dirección sirve desde fuera de la red de casa.
func externalAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return true
	}
	if strings.EqualFold(host, "localhost") {
		return false
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return true // un nombre de dominio puede apuntar fuera de la red local
	}
	ip = ip.Unmap()
	return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast()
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
