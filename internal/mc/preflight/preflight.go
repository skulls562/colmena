// Package preflight mira si un servidor de Minecraft va a arrancar bien y si se va a poder entrar, y propone
// para cada problema un arreglo del catálogo cerrado de acciones. Amplía la comprobación de mc/server. No
// cambia nada, no pregunta a ningún servicio de fuera cuál es la dirección pública y no la adivina.
package preflight

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/worlds"
)

const (
	// reachWait es lo que se espera a que el propio equipo conteste en su dirección de red.
	reachWait = 500 * time.Millisecond
	// portSearch son los puertos que se prueban para proponer otro.
	portSearch = 50
	// maxNamed son los ajustes que se nombran en un aviso.
	maxNamed = 5
)

// Input es la situación de una instancia.
type Input struct {
	server.Situation
	// Phase es la de players (PhaseStopped…): decide qué arreglos se pueden hacer ya.
	Phase string
	// Tunnel es el túnel de la instancia.
	Tunnel Tunnel
	// Taken son los puertos de las demás instancias.
	Taken []int
}

// Tunnel es cómo está publicado un servidor.
type Tunnel struct {
	// Published indica que se eligió publicarlo y Open, que ahora mismo se llega por ahí.
	Published, Open bool
	Address         string
	Error           string
}

// Check es una comprobación con sus arreglos.
type Check struct {
	server.Check
	Fixes []doctor.Fix
}

// Checker hace las comprobaciones.
type Checker struct {
	Inspector *server.Inspector
	// Address es la dirección de este equipo en su red; nil la averigua sin enviar nada.
	Address func() string
	// Dial comprueba que algo escucha; nil lo intenta de verdad. Solo se usa con direcciones de este equipo.
	Dial func(ctx context.Context, address string) error
}

func (c *Checker) memory() (total, free int) {
	if c.Inspector.Memory != nil {
		return c.Inspector.Memory()
	}
	return isolate.TotalRAMMB(), isolate.FreeRAMMB()
}

func (c *Checker) address() string {
	if c.Address != nil {
		return c.Address()
	}
	return server.LocalAddress()
}

// isLocal indica si host es una IP loopback o pertenece a una interfaz local de este equipo.
func (c *Checker) isLocal(host string) bool {
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	if ip.IsLoopback() {
		return true
	}
	if c.Address != nil {
		if addr, err := netip.ParseAddr(c.Address()); err == nil && addr.Unmap() == ip {
			return true
		}
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		var nip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			nip = v.IP
		case *net.IPAddr:
			nip = v.IP
		}
		if local, ok := netip.AddrFromSlice(nip); ok && local.Unmap() == ip {
			return true
		}
	}
	return false
}

func (c *Checker) dial(ctx context.Context, address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil || !c.isLocal(host) {
		return errors.New("dirección fuera de este equipo")
	}
	ctx, cancel := context.WithTimeout(ctx, reachWait)
	defer cancel()
	if c.Dial != nil {
		return c.Dial(ctx, address)
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	return conn.Close()
}

// Run hace las comprobaciones. full pregunta además a las fuentes oficiales por la versión y por Java, y
// mira si el servidor contesta en la red; sin él es barata y se puede llamar a menudo.
func (c *Checker) Run(ctx context.Context, in Input, full bool) ([]Check, error) {
	base, err := c.Inspector.Preflight(ctx, in.Situation, full)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(in.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	mc, file, err := server.Properties(root, in.Version)
	if err != nil {
		return nil, err
	}
	now, err := server.ReadLock(root)
	r := &run{c: c, in: in, mc: mc, file: file, installed: err == nil, gatedHost: now.Applied[props.ServerIP]}
	r.total, r.free = c.memory()
	r.env = doctor.FixEnv{Phase: in.Phase, RAMMB: in.RAMMB, HostRAMMB: r.total, Port: in.Port, OfflineMode: file.Value(mc, "online-mode") == "false"}
	out := make([]Check, 0, len(base)+4)
	for _, b := range base {
		out = append(out, r.improve(b))
	}
	out = append(out, r.world(root)...)
	out = append(out, r.unread()...)
	out = append(out, r.exposed()...)
	if full {
		out = append(out, r.reach(ctx))
	}
	for i := range out {
		if out[i].Fixes == nil {
			out[i].Fixes = []doctor.Fix{}
		}
	}
	return out, nil
}

// run es una pasada.
type run struct {
	c           *Checker
	in          Input
	env         doctor.FixEnv
	mc          string
	file        props.File
	installed   bool
	gatedHost   string // la dirección elegida para los jugadores con la portería puesta
	total, free int
}

func (r *run) fix(action, title, detail string, params map[string]string) doctor.Fix {
	return doctor.Propose(r.env, action, title, detail, params)
}

// improve añade a una comprobación básica sus arreglos y lo que se sabe de más.
func (r *run) improve(b server.Check) Check {
	c := Check{Check: b}
	if b.State == server.OK {
		return c
	}
	switch b.ID {
	case "eula":
		c.Fixes = append(c.Fixes, r.fix("accept_eula", "Aceptar el EULA de Minecraft", "Solo si has leído https://aka.ms/MinecraftEULA y estás de acuerdo.", nil))
	case "version", "java":
		if r.installed {
			c.Fixes = append(c.Fixes, r.fix("reinstall", "Reinstalar el servidor", "Descarga lo que falta, también su Java. El mundo no se toca.", nil))
		}
	case "port":
		if port := r.freePort(); port != 0 {
			c.Fixes = append(c.Fixes, r.fix("set_port", fmt.Sprintf("Usar el puerto %d", port), "Está libre. Tus amigos tendrán que ponerlo en la dirección.", map[string]string{"port": strconv.Itoa(port)}))
		}
	case "ram":
		r.memory(&c)
	case "online_mode":
		if r.file.Value(r.mc, "white-list") == "true" {
			c.Detail += " La lista blanca no lo evita: solo mira el nombre."
		}
		c.Fix = "Enciende «Comprobar cuentas de Minecraft» o usa la portería, que además mira desde dónde se conecta cada uno."
		c.Fixes = append(c.Fixes, r.fix(players.RepairAccounts, "Comprobar cuentas de Minecraft", "Se aplica al reiniciar. Quien juegue sin una cuenta comprada dejará de poder entrar.", nil))
	case "gate":
		if b.State == server.Bad {
			c.Fixes = append(c.Fixes, r.fix(players.RepairProxies, "Admitir las conexiones de la portería", "", nil))
		}
	case "whitelist":
		if r.in.Phase == players.PhaseRunning {
			c.Fixes = append(c.Fixes, r.fix("whitelist_add", "Añadir a alguien a la lista blanca", "Escribe el nombre de quien debe entrar.", nil),
				r.fix("whitelist_toggle", "Apagar la lista blanca", "Cualquiera que conozca la dirección podrá entrar.", map[string]string{"state": "off"}))
		} else {
			c.Fixes = append(c.Fixes, r.fix(players.RepairWhitelist, "Apagar la lista blanca", "Cualquiera que conozca la dirección podrá entrar.", nil))
		}
	}
	return c
}

// freePort busca un puerto que no use otro programa ni otra instancia; 0 si no hay cerca.
func (r *run) freePort() int { return FreePort(r.in.Port+1, r.in.Taken) }

// FreePort es el primer puerto desde from que no está en taken ni lo usa otro programa de este equipo; 0 si no
// hay entre los cercanos.
func FreePort(from int, taken []int) int {
	for port := from; port < min(from+portSearch, 65536); port++ {
		if slices.Contains(taken, port) {
			continue
		}
		if server.PortFree(port) {
			return port
		}
	}
	return 0
}

// memory distingue ir justo de no poder arrancar y propone lo que sí cabe.
func (r *run) memory(c *Check) {
	if r.in.LimitMB > 0 && java.HeapFor(r.in.LimitMB) < r.in.RAMMB {
		return // el problema es el límite de la instancia, que no se cambia con una acción
	}
	room := r.total * 3 / 4
	if r.free > 0 {
		room = min(room, r.free)
	}
	need := java.Footprint(r.in.RAMMB)
	if r.free > 0 && r.free < need/2 && c.State != server.Bad {
		c.State = server.Bad
		c.Title = "No hay RAM libre para encenderlo"
		c.Detail = fmt.Sprintf("Hacen falta unos %d MB y ahora quedan %d de los %d del equipo: no llegaría a encenderse o dejaría el equipo inservible.", need, r.free, r.total)
	}
	if mb, ok := doctor.LessRAM(r.in.RAMMB, java.HeapFor(room)); ok {
		c.Fixes = append(c.Fixes, r.fix("set_ram", fmt.Sprintf("Bajar la memoria del juego a %d MB", mb), "Es lo que cabe ahora mismo.", map[string]string{"mb": strconv.Itoa(mb)}))
	}
}

// world avisa de un mundo que este servidor no puede abrir sin estropearlo.
func (r *run) world(root *os.Root) []Check {
	name := server.LevelName(r.file)
	version := worlds.VersionOf(root, name)
	if !r.installed || !worlds.Newer(version, r.mc) {
		return nil
	}
	return []Check{{Check: server.Check{ID: "world", State: server.Bad, Title: "El mundo es de una versión más nueva",
		Detail: fmt.Sprintf("«%s» se guardó con Minecraft %s y este servidor es %s: abrirlo lo estropearía.", name, version, r.mc),
		Fix:    "No lo enciendas: actualiza el servidor, restaura una copia anterior o empieza un mundo nuevo."}}}
}

// unread avisa de los ajustes que se quedaron de una versión anterior.
func (r *run) unread() []Check {
	list := props.Unread(r.mc, r.file)
	if !r.installed || len(list) == 0 {
		return nil
	}
	var names []string
	for _, s := range list[:min(len(list), maxNamed)] {
		names = append(names, s.Key)
	}
	text := strings.Join(names, ", ")
	if more := len(list) - len(names); more > 0 {
		text += fmt.Sprintf(" y %d más", more)
	}
	return []Check{{Check: server.Check{ID: "settings", State: server.Warn, Title: "Hay ajustes que ya no hacen nada",
		Detail: fmt.Sprintf("Minecraft %s no lee %s en server.properties. Algunos son ahora reglas del mundo (gamerule).", r.mc, text), Fix: "Quítalos para no confundirte; el servidor funciona igual."},
		Fixes: []doctor.Fix{r.fix(players.RepairUnread, "Quitar los ajustes que ya no se leen", "", nil)}}}
}

// exposed avisa de un servidor publicado en Internet en el que entra cualquiera.
func (r *run) exposed() []Check {
	if !r.in.Tunnel.Published || r.in.Gated || r.file.Value(r.mc, "white-list") == "true" {
		return nil
	}
	return []Check{{Check: server.Check{ID: "access", State: server.Warn, Title: "Está en Internet sin filtro",
		Detail: "Entra cualquiera que sepa la dirección del túnel.", Fix: "Elige la portería o la lista blanca en Red y túnel."}}}
}

const router = "Para entrar desde Internet sin el túnel hay que reenviar ese puerto en el router, y Colmena no puede comprobarlo desde dentro."

// reach dice hasta dónde se sabe que se llega. Es informativo: la dirección pública no se pregunta a nadie.
func (r *run) reach(ctx context.Context) Check {
	check := func(state server.State, title, detail, fix string) Check {
		return Check{Check: server.Check{ID: "reach", State: state, Title: title, Detail: detail, Fix: fix}}
	}
	host := r.file.Value(r.mc, props.ServerIP)
	if r.in.Gated {
		host = r.gatedHost
	}
	port := strconv.Itoa(r.in.Port)
	if t := r.in.Tunnel; t.Published && t.Open {
		return check(server.OK, "Se llega desde Internet por el túnel", "Tus amigos entran con "+t.Address+".", "")
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.IsLoopback() {
		return check(server.Warn, "Solo se puede entrar desde este equipo", "El servidor escucha en "+host+".", "Deja vacía la «Dirección en la que escucha» en los ajustes avanzados.")
	}
	if host == "" {
		host = r.c.address()
	}
	if !r.c.isLocal(host) {
		return check(server.OK, "Alcance en red no comprobado", "La dirección configurada ("+host+") no pertenece a este equipo, así que no se intenta conectar. "+router, "")
	}
	where := net.JoinHostPort(host, port)
	if r.in.Phase != players.PhaseRunning {
		detail := "Con el servidor encendido se mira si contesta en " + where + ". " + router
		if r.in.Tunnel.Published {
			detail = "El túnel se abre al encender el servidor. " + detail
		}
		return check(server.OK, "Se sabrá al encenderlo", detail, "")
	}
	if err := r.c.dial(ctx, where); err != nil {
		if ctx.Err() != nil {
			return check(server.OK, "No dio tiempo a comprobar la red", router, "")
		}
		who := "El servidor"
		if r.in.Gated {
			who = "La portería"
		}
		return check(server.Warn, "No contesta en la red de casa", who+" está en marcha, pero no se llega a "+where+".", "Revisa el cortafuegos de este equipo y la «Dirección en la que escucha».")
	}
	if r.in.Tunnel.Published {
		detail := "Contesta en " + where + ", pero no por la dirección pública."
		if r.in.Tunnel.Error != "" {
			detail += " " + r.in.Tunnel.Error
		}
		return check(server.Warn, "El túnel no está abierto", detail, "Mira el estado del túnel en Red y túnel.")
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && !shared.Contains(ip) {
		return check(server.OK, "Este equipo está directamente en Internet", "Contesta en "+where+", que es una dirección pública. Si tu proveedor o un cortafuegos cierran ese puerto, desde aquí no se nota.", "")
	}
	return check(server.OK, "Se llega desde tu red; desde Internet, sin comprobar", "Contesta en "+where+". "+router, "")
}

// shared es el rango que las operadoras comparten entre clientes (CG-NAT): no es una dirección pública.
var shared = netip.MustParsePrefix("100.64.0.0/10")
