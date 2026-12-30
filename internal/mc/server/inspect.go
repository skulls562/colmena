package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/disk"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/listen"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/template"
)

const (
	// worldTTL evita recorrer un mundo grande en cada consulta; freshTTL es para uno recién
	// creado, del que todavía falta algo.
	worldTTL = time.Minute
	freshTTL = 5 * time.Second

	lowDisk = 5 << 30
	badDisk = 1 << 30

	// portWait es lo que se espera a que conteste un puerto de este equipo.
	portWait = 200 * time.Millisecond

	// newestKnown vale por «la más nueva» cuando todavía no se sabe la versión.
	newestKnown = "99.0"
)

// Situation es lo que se sabe de una instancia desde fuera de su carpeta.
type Situation struct {
	Dir string
	// Online indica que el juego está en marcha.
	Online bool
	// Asleep indica que está apagado y Colmena atiende su puerto.
	Asleep bool
	// Software, Version y EULA son lo elegido en la instancia; lo instalado puede ser otra cosa.
	Software, Version string
	EULA              bool
	// RAMMB es la memoria del juego y LimitMB el límite de la instancia, 0 si no tiene.
	RAMMB, LimitMB int
	Port           int
	// Gated indica que el puerto lo atiende la portería, y LocalPort, dónde escucha el servidor en
	// este equipo.
	Gated     bool
	LocalPort int
	// RealIP indica que se pidió pasarle la dirección real de los jugadores, y LocalRealIP, que el que está
	// en marcha la exige en LocalPort.
	RealIP, LocalRealIP bool
}

// Describe interpreta los datos de la plantilla de una instancia. No exige que sean válidos: la
// comprobación previa sirve justo para decir qué falla.
func Describe(dir string, online bool, params map[string]string, limits template.Limits) Situation {
	number := func(key string) int { n, _ := strconv.Atoi(params[key]); return n }
	return Situation{
		Dir: dir, Online: online, Software: params["software"], Version: params["mc_version"], EULA: params["eula"] == "true",
		RAMMB: number("ram_mb"), LimitMB: limits.RAMMB, Port: number("port"), LocalPort: number("port"),
	}
}

// Properties lee server.properties y la versión con la que interpretarlo.
func Properties(root *os.Root, wanted string) (mc string, f props.File, err error) {
	mc = VersionOf(root, wanted)
	data, err := readFile(root, props.FileName)
	if errors.Is(err, fs.ErrNotExist) {
		return mc, props.File{}, nil // aún no existe: valen los de Minecraft
	}
	if err != nil {
		return "", props.File{}, fault.Conflict("no se puede leer %s: debe ser un archivo de texto normal, de menos de %d MB", props.FileName, maxFile>>20)
	}
	return mc, props.Parse(data), nil
}

// State es el resultado de una comprobación.
type State string

// Resultados.
const (
	OK   State = "ok"
	Warn State = "warn"
	Bad  State = "bad"
)

// Check es una comprobación previa al arranque.
type Check struct {
	ID     string `json:"id"`
	State  State  `json:"state"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	// Fix dice qué hacer, vacío si no hay nada que arreglar.
	Fix    string            `json:"fix,omitempty"`
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

// Summary es la foto de un servidor de Minecraft.
type Summary struct {
	Installed  Installed // vacío si aún no se instaló
	World      string
	WorldSize  int64
	Seed       string
	Difficulty string
	Gamemode   string
	Address    string
}

// Inspector mira cómo está un servidor sin tocarlo.
type Inspector struct {
	Java     *java.Manager
	Releases interface {
		Versions(ctx context.Context, software string) (versions.List, error)
	}
	// Memory devuelve la RAM total y la libre; nil pregunta al sistema.
	Memory func() (total, free int)

	mu     sync.Mutex
	worlds map[string]world
}

// world es lo que cuesta averiguar de un mundo.
type world struct {
	bytes int64
	seed  string
	until time.Time
}

// VersionOf es la versión con la que interpretar los ajustes de una instancia.
func VersionOf(root *os.Root, wanted string) string {
	if now, err := ReadLock(root); err == nil {
		return now.MCVersion
	}
	if versions.IsRelease(wanted) {
		return wanted
	}
	return newestKnown
}

// Summary reúne lo que enseña el resumen de la instancia.
func (i *Inspector) Summary(ctx context.Context, s Situation) (Summary, error) {
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return Summary{}, err
	}
	defer root.Close()
	now, _ := ReadLock(root) // sin instalar queda vacío
	mc, file, err := Properties(root, s.Version)
	if err != nil {
		return Summary{}, err
	}
	level := LevelName(file)
	host := file.Value(mc, "server-ip")
	if s.Gated {
		host = now.Applied[props.ServerIP] // lo que haya en el archivo es solo para la portería
	}
	if host == "" {
		host = LocalAddress()
	}
	w := i.world(ctx, root, s.Dir, level)
	if w.seed == "" { // aún no hay mundo: vale la elegida
		w.seed, _ = file.Get("level-seed")
	}
	return Summary{
		Installed: now, World: level, WorldSize: w.bytes, Seed: w.seed,
		Difficulty: file.Value(mc, "difficulty"), Gamemode: file.Value(mc, "gamemode"),
		Address: net.JoinHostPort(host, strconv.Itoa(s.Port)),
	}, nil
}

// LocalAddress es la dirección de este equipo en su red, la que usa para salir a Internet. No
// envía nada: conectar por UDP solo elige la ruta.
func LocalAddress() string {
	conn, err := net.Dial("udp4", "192.0.2.1:9") // dirección reservada para documentación
	if err != nil {
		return "localhost"
	}
	defer conn.Close()
	if a, ok := conn.LocalAddr().(*net.UDPAddr); ok && !a.IP.IsUnspecified() {
		return a.IP.String()
	}
	return "localhost"
}

// tailnet es el rango que Tailscale reparte a sus equipos.
var tailnet = netip.MustParsePrefix("100.64.0.0/10")

// TailscaleAddress es la IPv4 de este equipo en su red de Tailscale; "" si no tiene ninguna. No basta
// el rango: otras redes (y algunos operadores de Internet) también reparten direcciones 100.64/10.
func TailscaleAddress() string {
	list, _ := net.Interfaces() // sin la lista, como si no hubiera Tailscale
	for _, i := range list {
		if i.Flags&net.FlagUp == 0 || !tailscaleInterface(i.Name, runtime.GOOS) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				if ip, ok := netip.AddrFromSlice(n.IP); ok && tailnet.Contains(ip.Unmap()) {
					return ip.Unmap().String()
				}
			}
		}
	}
	return ""
}

// tailscaleInterface reconoce por el nombre la red de Tailscale: «tailscale0» en Linux, «Tailscale» en
// Windows y un «utunN» cualquiera en macOS.
func tailscaleInterface(name, goos string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, "tailscale") || (goos == "darwin" && strings.HasPrefix(name, "utun"))
}

// world mide el mundo y sus dimensiones (Paper las guardó durante años en carpetas aparte) y
// lee su semilla.
func (i *Inspector) world(ctx context.Context, root *os.Root, dir, level string) world {
	key := dir + "\x00" + level
	i.mu.Lock()
	known, ok := i.worlds[key]
	i.mu.Unlock()
	if ok && time.Now().Before(known.until) {
		return known
	}
	var w world
	for _, name := range []string{level, level + "_nether", level + "_the_end"} {
		// Lo que falte o cambie mientras se recorre no cuenta: es un dato orientativo.
		_ = fs.WalkDir(root.FS(), name, func(_ string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if info, err := d.Info(); err == nil {
				w.bytes += info.Size()
			}
			return nil
		})
	}
	w.seed, _ = WorldSeed(root, level)
	w.until = time.Now().Add(worldTTL)
	if w.bytes == 0 || w.seed == "" {
		w.until = time.Now().Add(freshTTL)
	}
	if ctx.Err() == nil {
		i.mu.Lock()
		defer i.mu.Unlock()
		if i.worlds == nil {
			i.worlds = map[string]world{}
		}
		i.worlds[key] = w
	}
	return w
}

// Preflight comprueba si el servidor puede arrancar. full pregunta también a Internet; sin él
// es barata y se puede llamar a menudo.
func (i *Inspector) Preflight(ctx context.Context, s Situation, full bool) ([]Check, error) {
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	now, err := ReadLock(root)
	installed := err == nil
	mc, file, err := Properties(root, s.Version)
	if err != nil {
		return nil, err
	}
	checks := []Check{
		checkEULA(s.EULA), i.checkVersion(ctx, s, now, installed, full), i.checkJava(ctx, now, mc, installed, full),
		checkPort(s), i.checkRAM(s), checkDisk(s.Dir),
	}
	if s.Gated {
		checks = append(checks, checkGate(mc, file, s.RealIP && now.TakesRealIP()))
	} else if file.Value(mc, "online-mode") == "false" {
		checks = append(checks, Check{
			ID: "online_mode", State: Warn, Code: "online_mode.off",
			Title:  "Entra cualquiera con cualquier nombre",
			Detail: "No se comprueban las cuentas de Minecraft: alguien puede entrar con el nombre de un operador.",
			Fix:    "Enciende «Comprobar cuentas de Minecraft» en los ajustes o usa la lista blanca.",
		})
	}
	if !(s.Gated && s.RealIP) && now.TakesRealIP() && !now.RealIP && expectsProxy(root) {
		checks = append(checks, checkProxy(s.Gated))
	}
	if file.Value(mc, "white-list") == "true" && emptyWhitelist(root) {
		checks = append(checks, Check{
			ID: "whitelist", State: Warn, Code: "whitelist.empty",
			Title:  "Todavía no puede entrar nadie",
			Detail: "La lista blanca está encendida y vacía. Desde Minecraft 26.3 viene así de fábrica.",
			Fix:    "Añade a tus jugadores a la lista blanca o apágala en los ajustes.",
		})
	}
	return checks, nil
}

// checkProxy avisa de una opción proxy-protocol que no puso Colmena y que se queda como está.
func checkProxy(gated bool) Check {
	const id = "proxy_protocol"
	if gated {
		return Check{
			ID: id, State: Bad, Code: "proxy_protocol.gated",
			Title:  "Nadie va a poder entrar",
			Detail: "«proxy-protocol» está en true en config/paper-global.yml y el juego corta a quien llega por la portería.",
			Fix:    "Enciende «Pasar al juego la IP real» en «Red y túnel», o ponla en false.",
		}
	}
	return Check{
		ID: id, State: Warn, Code: "proxy_protocol.direct",
		Title:  "El juego espera un proxy delante",
		Detail: "«proxy-protocol» está en true en config/paper-global.yml: tus amigos no pueden entrar directamente y, si el puerto está abierto a la red, cualquiera puede inventar su dirección.",
		Fix:    "Si no usas un proxy delante, ponla en false.",
	}
}

// checkGate mira lo que cambia cuando delante está la portería.
func checkGate(mc string, file props.File, realIP bool) Check {
	const id = "gate"
	switch {
	case !realIP && file.Value(mc, "prevent-proxy-connections") == "true":
		return Check{
			ID: id, State: Bad, Code: "gate.block_proxies",
			Title:  "Nadie va a poder entrar",
			Detail: "«Rechazar proxys y VPN» está encendido y con la portería todas llegan desde este equipo.",
			Fix:    "Apágalo en los ajustes avanzados.",
		}
	case file.Value(mc, "online-mode") == "false":
		return Check{
			ID: id, State: Warn, Code: "gate.offline",
			Title:  "Solo entra quien apruebes, por su conexión",
			Detail: "No se comprueban las cuentas de Minecraft: el nombre se puede falsificar y lo que de verdad decide es la dirección desde la que se conecta.",
			Fix:    "Aprueba solo a quien sepas que está pidiendo entrar en ese momento, o enciende «Comprobar cuentas de Minecraft».",
		}
	}
	return Check{
		ID: id, State: OK, Code: "gate.ok",
		Title:  "Solo entra quien apruebes",
		Detail: "La portería recibe a los jugadores y el servidor escucha solo en este equipo.",
	}
}

func checkEULA(accepted bool) Check {
	if accepted {
		return Check{ID: "eula", State: OK, Code: "eula.ok", Title: "EULA aceptado", Detail: "Se aceptaron las condiciones de Mojang."}
	}
	return Check{
		ID: "eula", State: Bad, Code: "eula.missing",
		Title:  "Falta aceptar el EULA",
		Detail: "Minecraft no arranca sin aceptar las condiciones de Mojang.",
		Fix:    "Léelas en https://aka.ms/MinecraftEULA y acéptalas en los ajustes.",
	}
}

func (i *Inspector) checkVersion(ctx context.Context, s Situation, now Installed, installed, full bool) Check {
	const id = "version"
	reinstall := "Apaga el servidor, haz una copia y vuelve a instalarlo."
	if installed {
		name := nameOf(now.Software) + " " + now.MCVersion
		if now.Software != s.Software || (s.Version != versions.Latest && s.Version != now.MCVersion) {
			wanted := nameOf(s.Software) + " " + s.Version
			return Check{
				ID: id, State: Warn, Code: "version.mismatch",
				Title:  "Hay otra versión elegida",
				Detail: fmt.Sprintf("Está instalado %s y en los ajustes pone %s.", name, wanted),
				Fix:    reinstall,
				Params: map[string]string{"installed": name, "wanted": wanted},
			}
		}
		if !full {
			return Check{
				ID: id, State: OK, Code: "version.installed",
				Title:  name,
				Detail: "Compilación " + now.Build + ".",
				Params: map[string]string{"name": name, "build": now.Build},
			}
		}
	}
	software, version := s.Software, s.Version
	if installed {
		version = now.MCVersion
	} else if !full {
		return Check{
			ID: id, State: Warn, Code: "version.not_installed",
			Title:  "Sin instalar",
			Detail: "El servidor todavía no se ha descargado.",
			Fix:    "Espera a que termine la instalación o repítela.",
		}
	}
	list, err := i.Releases.Versions(ctx, software)
	if err != nil {
		return Check{
			ID: id, State: Warn, Code: "version.check_failed",
			Title:  "No se pudo comprobar la versión",
			Detail: err.Error(),
			Fix:    "Revisa la conexión a Internet. Un servidor ya instalado arranca igual.",
			Params: map[string]string{"error": err.Error()},
		}
	}
	for _, v := range list.Versions {
		if !v.Stable || (version != versions.Latest && v.ID != version) {
			continue
		}
		name := nameOf(software) + " " + v.ID
		detail, code := "Tiene una compilación estable.", "version.stable"
		if list.Offline {
			detail, code = "Según los últimos datos guardados; ahora no hay conexión.", "version.stable_offline"
		}
		return Check{ID: id, State: OK, Code: code, Title: name, Detail: detail, Params: map[string]string{"name": name}}
	}
	if installed {
		name := nameOf(software) + " " + version
		return Check{
			ID: id, State: Warn, Code: "version.retired",
			Title:  name,
			Detail: "Su fuente ya no ofrece esta versión: funciona, pero no recibirá arreglos.",
			Fix:    "Haz una copia y pasa a una versión de la lista.",
			Params: map[string]string{"name": name},
		}
	}
	swName := nameOf(software)
	return Check{
		ID: id, State: Bad, Code: "version.unavailable",
		Title:  "Esa versión no se puede instalar",
		Detail: fmt.Sprintf("%s no tiene una compilación estable para %s.", swName, version),
		Fix:    "Elige otra versión de la lista.",
		Params: map[string]string{"software": swName, "version": version},
	}
}

func nameOf(software string) string {
	if sw, ok := versions.Find(software); ok {
		return sw.Name
	}
	return software
}

func (i *Inspector) checkJava(ctx context.Context, now Installed, mc string, installed, full bool) Check {
	const id = "java"
	major := versions.JavaFor(mc)
	if installed {
		major = now.JavaMajor
	}
	majorText := strconv.Itoa(major)
	name := fmt.Sprintf("Java %d", major)
	if r, ok := i.Java.Find(major); ok {
		where, code := "Ya estaba en este equipo", "java.ready_system"
		if r.Managed {
			where, code = "Lo descargó Colmena", "java.ready_managed"
		}
		return Check{
			ID: id, State: OK, Code: code,
			Title:  name + " listo",
			Detail: where + ": " + r.Version + ".",
			Params: map[string]string{"major": majorText, "version": r.Version},
		}
	}
	if full {
		if err := i.Java.Available(ctx, major); err != nil {
			return Check{
				ID: id, State: Bad, Code: "java.unavailable",
				Title:  "Falta " + name,
				Detail: err.Error(),
				Fix:    "Conéctate a Internet o instala " + name + " a mano.",
				Params: map[string]string{"major": majorText, "error": err.Error()},
			}
		}
	}
	if installed {
		return Check{
			ID: id, State: Bad, Code: "java.missing",
			Title:  "Falta " + name,
			Detail: "Este servidor lo necesita y ya no está en el equipo.",
			Fix:    "Vuelve a instalar el servidor: Colmena lo descarga sola.",
			Params: map[string]string{"major": majorText},
		}
	}
	return Check{
		ID: id, State: OK, Code: "java.will_download",
		Title:  name + " se descargará",
		Detail: "Colmena lo descarga al instalar, sin tocar el Java del sistema.",
		Params: map[string]string{"major": majorText},
	}
}

// PortFree comprueba que ningún programa de este equipo escucha en un puerto. Windows deja abrirlo aunque
// otro lo tenga ya en todas las redes, así que además se intenta llamar.
func PortFree(port int) bool {
	number := strconv.Itoa(port)
	// El primero ve lo que escucha en todas las direcciones; el segundo, lo que solo en este equipo.
	for _, host := range []string{listen.Host(""), Loopback} {
		l, err := net.Listen("tcp", net.JoinHostPort(host, number))
		if err != nil {
			return false
		}
		l.Close()
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort(Loopback, number), portWait)
	if err != nil {
		return true
	}
	c.Close()
	return false
}

func checkPort(s Situation) Check {
	const id = "port"
	port := strconv.Itoa(s.Port)
	params := map[string]string{"port": port}
	if s.Online || s.Asleep {
		return Check{ID: id, State: OK, Code: "port.in_use_self", Title: "Puerto " + port, Detail: "Lo está usando este servidor.", Params: params}
	}
	if !PortFree(s.Port) {
		return Check{
			ID: id, State: Bad, Code: "port.busy",
			Title:  "El puerto " + port + " está ocupado",
			Detail: "Otro programa de este equipo lo está usando.",
			Fix:    "Ciérralo o cambia el puerto de la instancia.",
			Params: params,
		}
	}
	return Check{ID: id, State: OK, Code: "port.free", Title: "Puerto " + port + " libre", Detail: "Ningún otro programa de este equipo lo usa.", Params: params}
}

func (i *Inspector) checkRAM(s Situation) Check {
	const id = "ram"
	if s.LimitMB > 0 && java.HeapFor(s.LimitMB) < java.MinHeapMB {
		minMB := java.Footprint(java.MinHeapMB)
		return Check{
			ID: id, State: Bad, Code: "ram.limit_too_low",
			Title:  "El límite de RAM es muy bajo",
			Detail: fmt.Sprintf("La instancia no puede pasar de %d MB.", s.LimitMB),
			Fix:    fmt.Sprintf("Súbelo al menos a %d MB.", minMB),
			Params: map[string]string{"limit": strconv.Itoa(s.LimitMB), "min": strconv.Itoa(minMB)},
		}
	}
	if s.LimitMB > 0 && s.LimitMB < s.RAMMB {
		heap, suggest := java.HeapFor(s.LimitMB), java.Footprint(s.RAMMB)
		return Check{
			ID: id, State: Warn, Code: "ram.limit_clips",
			Title:  "El límite de RAM recorta la memoria",
			Detail: fmt.Sprintf("Se pidieron %d MB para el juego, pero con un límite de %d MB solo caben %d.", s.RAMMB, s.LimitMB, heap),
			Fix:    fmt.Sprintf("Sube el límite a %d MB o quítalo.", suggest),
			Params: map[string]string{"ram": strconv.Itoa(s.RAMMB), "limit": strconv.Itoa(s.LimitMB), "heap": strconv.Itoa(heap), "suggest": strconv.Itoa(suggest)},
		}
	}
	if s.Online {
		return Check{
			ID: id, State: OK, Code: "ram.running",
			Title:  fmt.Sprintf("%d MB para el juego", s.RAMMB),
			Detail: "El servidor ya está en marcha.",
			Params: map[string]string{"ram": strconv.Itoa(s.RAMMB)},
		}
	}
	memory := i.Memory
	if memory == nil {
		memory = func() (int, int) { return isolate.TotalRAMMB(), isolate.FreeRAMMB() }
	}
	total, free := memory()
	heap := s.RAMMB
	if s.LimitMB > 0 {
		heap = min(heap, java.HeapFor(s.LimitMB)) // lo mismo que se hará al encender
	}
	need := java.Footprint(heap)
	switch {
	case total > 0 && need > total:
		return Check{
			ID: id, State: Bad, Code: "ram.exceeds_total",
			Title:  "No hay tanta RAM",
			Detail: fmt.Sprintf("Hacen falta unos %d MB y este equipo tiene %d.", need, total),
			Fix:    "Baja la memoria del juego en los ajustes.",
			Params: map[string]string{"need": strconv.Itoa(need), "total": strconv.Itoa(total)},
		}
	case free > 0 && need > free:
		return Check{
			ID: id, State: Warn, Code: "ram.low_free",
			Title:  "Queda poca RAM libre",
			Detail: fmt.Sprintf("Hacen falta unos %d MB y ahora quedan %d.", need, free),
			Fix:    "Cierra otros programas o baja la memoria del juego.",
			Params: map[string]string{"need": strconv.Itoa(need), "free": strconv.Itoa(free)},
		}
	}
	return Check{
		ID: id, State: OK, Code: "ram.ok",
		Title:  fmt.Sprintf("%d MB para el juego", heap),
		Detail: fmt.Sprintf("Ocupará unos %d MB en total.", need),
		Params: map[string]string{"heap": strconv.Itoa(heap), "need": strconv.Itoa(need)},
	}
}

func checkDisk(dir string) Check {
	const id = "disk"
	free, err := disk.Free(dir)
	if err != nil {
		return Check{ID: id, State: Warn, Code: "disk.unknown", Title: "No se pudo medir el disco", Detail: "El sistema no dijo cuánto espacio queda."}
	}
	gb := fmt.Sprintf("%.1f", float64(free)/(1<<30))
	text := "Quedan " + gb + " GB."
	params := map[string]string{"gb": gb}
	switch {
	case free < badDisk:
		return Check{ID: id, State: Bad, Code: "disk.bad", Title: "Disco casi lleno", Detail: text + " El mundo podría estropearse al guardar.", Fix: "Libera espacio antes de encender.", Params: params}
	case free < lowDisk:
		return Check{ID: id, State: Warn, Code: "disk.low", Title: "Queda poco disco", Detail: text, Fix: "Libera espacio: el mundo y las copias crecen.", Params: params}
	}
	return Check{ID: id, State: OK, Code: "disk.ok", Title: "Hay espacio en el disco", Detail: text, Params: params}
}

func emptyWhitelist(root *os.Root) bool {
	data, err := readFile(root, "whitelist.json")
	if err != nil {
		return true
	}
	var list []json.RawMessage
	return json.Unmarshal(data, &list) == nil && len(list) == 0
}

func levelFile(level string) string { return path.Join(level, "level.dat") }
