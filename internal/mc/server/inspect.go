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
	ID     string
	State  State
	Title  string
	Detail string
	// Fix dice qué hacer, vacío si no hay nada que arreglar.
	Fix string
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
		checks = append(checks, Check{"online_mode", Warn, "Entra cualquiera con cualquier nombre",
			"No se comprueban las cuentas de Minecraft: alguien puede entrar con el nombre de un operador.",
			"Enciende «Comprobar cuentas de Minecraft» en los ajustes o usa la lista blanca."})
	}
	if !(s.Gated && s.RealIP) && now.TakesRealIP() && !now.RealIP && expectsProxy(root) {
		checks = append(checks, checkProxy(s.Gated))
	}
	if file.Value(mc, "white-list") == "true" && emptyWhitelist(root) {
		checks = append(checks, Check{"whitelist", Warn, "Todavía no puede entrar nadie",
			"La lista blanca está encendida y vacía. Desde Minecraft 26.3 viene así de fábrica.",
			"Añade a tus jugadores a la lista blanca o apágala en los ajustes."})
	}
	return checks, nil
}

// checkProxy avisa de una opción proxy-protocol que no puso Colmena y que se queda como está.
func checkProxy(gated bool) Check {
	const id = "proxy_protocol"
	if gated {
		return Check{id, Bad, "Nadie va a poder entrar", "«proxy-protocol» está en true en config/paper-global.yml y el juego corta a quien llega por la portería.",
			"Enciende «Pasar al juego la IP real» en «Red y túnel», o ponla en false."}
	}
	return Check{id, Warn, "El juego espera un proxy delante", "«proxy-protocol» está en true en config/paper-global.yml: tus amigos no pueden entrar directamente y, si el puerto está abierto a la red, cualquiera puede inventar su dirección.",
		"Si no usas un proxy delante, ponla en false."}
}

// checkGate mira lo que cambia cuando delante está la portería.
func checkGate(mc string, file props.File, realIP bool) Check {
	const id = "gate"
	switch {
	case !realIP && file.Value(mc, "prevent-proxy-connections") == "true":
		return Check{id, Bad, "Nadie va a poder entrar", "«Rechazar proxys y VPN» está encendido y con la portería todas llegan desde este equipo.",
			"Apágalo en los ajustes avanzados."}
	case file.Value(mc, "online-mode") == "false":
		return Check{id, Warn, "Solo entra quien apruebes, por su conexión",
			"No se comprueban las cuentas de Minecraft: el nombre se puede falsificar y lo que de verdad decide es la dirección desde la que se conecta.",
			"Aprueba solo a quien sepas que está pidiendo entrar en ese momento, o enciende «Comprobar cuentas de Minecraft»."}
	}
	return Check{id, OK, "Solo entra quien apruebes", "La portería recibe a los jugadores y el servidor escucha solo en este equipo.", ""}
}

func checkEULA(accepted bool) Check {
	if accepted {
		return Check{"eula", OK, "EULA aceptado", "Se aceptaron las condiciones de Mojang.", ""}
	}
	return Check{"eula", Bad, "Falta aceptar el EULA", "Minecraft no arranca sin aceptar las condiciones de Mojang.", "Léelas en https://aka.ms/MinecraftEULA y acéptalas en los ajustes."}
}

func (i *Inspector) checkVersion(ctx context.Context, s Situation, now Installed, installed, full bool) Check {
	const id = "version"
	reinstall := "Apaga el servidor, haz una copia y vuelve a instalarlo."
	if installed {
		name := nameOf(now.Software) + " " + now.MCVersion
		if now.Software != s.Software || (s.Version != versions.Latest && s.Version != now.MCVersion) {
			return Check{id, Warn, "Hay otra versión elegida", fmt.Sprintf("Está instalado %s y en los ajustes pone %s %s.", name, nameOf(s.Software), s.Version), reinstall}
		}
		if !full {
			return Check{id, OK, name, "Compilación " + now.Build + ".", ""}
		}
	}
	software, version := s.Software, s.Version
	if installed {
		version = now.MCVersion
	} else if !full {
		return Check{id, Warn, "Sin instalar", "El servidor todavía no se ha descargado.", "Espera a que termine la instalación o repítela."}
	}
	list, err := i.Releases.Versions(ctx, software)
	if err != nil {
		return Check{id, Warn, "No se pudo comprobar la versión", err.Error(), "Revisa la conexión a Internet. Un servidor ya instalado arranca igual."}
	}
	for _, v := range list.Versions {
		if !v.Stable || (version != versions.Latest && v.ID != version) {
			continue
		}
		detail := "Tiene una compilación estable."
		if list.Offline {
			detail = "Según los últimos datos guardados; ahora no hay conexión."
		}
		return Check{id, OK, nameOf(software) + " " + v.ID, detail, ""}
	}
	if installed {
		return Check{id, Warn, nameOf(software) + " " + version, "Su fuente ya no ofrece esta versión: funciona, pero no recibirá arreglos.", "Haz una copia y pasa a una versión de la lista."}
	}
	return Check{id, Bad, "Esa versión no se puede instalar", fmt.Sprintf("%s no tiene una compilación estable para %s.", nameOf(software), version), "Elige otra versión de la lista."}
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
	name := fmt.Sprintf("Java %d", major)
	if r, ok := i.Java.Find(major); ok {
		where := "Ya estaba en este equipo"
		if r.Managed {
			where = "Lo descargó Colmena"
		}
		return Check{id, OK, name + " listo", where + ": " + r.Version + ".", ""}
	}
	if full {
		if err := i.Java.Available(ctx, major); err != nil {
			return Check{id, Bad, "Falta " + name, err.Error(), "Conéctate a Internet o instala " + name + " a mano."}
		}
	}
	if installed {
		return Check{id, Bad, "Falta " + name, "Este servidor lo necesita y ya no está en el equipo.", "Vuelve a instalar el servidor: Colmena lo descarga sola."}
	}
	return Check{id, OK, name + " se descargará", "Colmena lo descarga al instalar, sin tocar el Java del sistema.", ""}
}

// PortFree comprueba que ningún programa de este equipo escucha en un puerto. Windows deja abrirlo aunque
// otro lo tenga ya en todas las redes, así que además se intenta llamar.
func PortFree(port int) bool {
	number := strconv.Itoa(port)
	// El primero ve lo que escucha en todas las direcciones; el segundo, lo que solo en este equipo.
	for _, host := range []string{"", Loopback} {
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
	if s.Online || s.Asleep {
		return Check{id, OK, "Puerto " + port, "Lo está usando este servidor.", ""}
	}
	if !PortFree(s.Port) {
		return Check{id, Bad, "El puerto " + port + " está ocupado", "Otro programa de este equipo lo está usando.", "Ciérralo o cambia el puerto de la instancia."}
	}
	return Check{id, OK, "Puerto " + port + " libre", "Ningún otro programa de este equipo lo usa.", ""}
}

func (i *Inspector) checkRAM(s Situation) Check {
	const id = "ram"
	if s.LimitMB > 0 && java.HeapFor(s.LimitMB) < java.MinHeapMB {
		return Check{id, Bad, "El límite de RAM es muy bajo", fmt.Sprintf("La instancia no puede pasar de %d MB.", s.LimitMB), fmt.Sprintf("Súbelo al menos a %d MB.", java.Footprint(java.MinHeapMB))}
	}
	if s.LimitMB > 0 && s.LimitMB < s.RAMMB {
		return Check{id, Warn, "El límite de RAM recorta la memoria", fmt.Sprintf("Se pidieron %d MB para el juego, pero con un límite de %d MB solo caben %d.", s.RAMMB, s.LimitMB, java.HeapFor(s.LimitMB)),
			fmt.Sprintf("Sube el límite a %d MB o quítalo.", java.Footprint(s.RAMMB))}
	}
	if s.Online {
		return Check{id, OK, fmt.Sprintf("%d MB para el juego", s.RAMMB), "El servidor ya está en marcha.", ""}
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
		return Check{id, Bad, "No hay tanta RAM", fmt.Sprintf("Hacen falta unos %d MB y este equipo tiene %d.", need, total), "Baja la memoria del juego en los ajustes."}
	case free > 0 && need > free:
		return Check{id, Warn, "Queda poca RAM libre", fmt.Sprintf("Hacen falta unos %d MB y ahora quedan %d.", need, free), "Cierra otros programas o baja la memoria del juego."}
	}
	return Check{id, OK, fmt.Sprintf("%d MB para el juego", heap), fmt.Sprintf("Ocupará unos %d MB en total.", need), ""}
}

func checkDisk(dir string) Check {
	const id = "disk"
	free, err := disk.Free(dir)
	if err != nil {
		return Check{id, Warn, "No se pudo medir el disco", "El sistema no dijo cuánto espacio queda.", ""}
	}
	text := fmt.Sprintf("Quedan %.1f GB.", float64(free)/(1<<30))
	switch {
	case free < badDisk:
		return Check{id, Bad, "Disco casi lleno", text + " El mundo podría estropearse al guardar.", "Libera espacio antes de encender."}
	case free < lowDisk:
		return Check{id, Warn, "Queda poco disco", text, "Libera espacio: el mundo y las copias crecen."}
	}
	return Check{id, OK, "Hay espacio en el disco", text, ""}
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
