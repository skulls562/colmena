// Package server instala, arranca y vigila servidores de Minecraft (Java). Es el proveedor
// minecraft-server de las plantillas y de él salen el resumen y la comprobación previa.
package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"runtime"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/versions"
)

const (
	eulaFile   = "eula.txt"
	serverJar  = "server.jar"
	logConfig  = "colmena-log4j2.xml"
	installJar = files.Private + "/instalador.jar"

	// Loopback es donde escucha el servidor cuando delante está la portería.
	Loopback = "127.0.0.1"

	maxServer = 1 << 30
	maxLog    = 1 << 20

	// installerJava es el Java más antiguo con el que funciona el instalador de Quilt.
	installerJava = 17
)

// Resolver averigua qué se descarga para una versión.
type Resolver interface {
	// ResolveBuild recibe además la versión del cargador de mods, o «» para la estable más nueva.
	ResolveBuild(ctx context.Context, software, mc, build string) (versions.Release, error)
}

// Provider es el proveedor minecraft-server.
type Provider struct {
	Versions Resolver
	Java     *java.Manager
	// Isolator lanza los instaladores de los cargadores de mods con las mismas garantías que un
	// juego: se cierran con todo su árbol si algo falla.
	Isolator isolate.Isolator
}

// config son los datos de la plantilla ya interpretados.
type config struct {
	software versions.Software
	version  string
	loader   string // versión del cargador de mods, vacía si da igual
	ramMB    int
	profile  string
	extra    string
	wanted   map[string]string // ajustes para server.properties
}

var errEULA = fault.Invalid("variables.eula_accepted", "para usar un servidor de Minecraft tienes que aceptar el EULA de Mojang: https://aka.ms/MinecraftEULA")

// optionalParams son los que la plantilla manda vacíos cuando nadie los elige.
var optionalParams = map[string]bool{"whitelist": true, "view_distance": true, "simulation_distance": true}

func parse(p map[string]string) (config, error) {
	// La plantilla y la API ya lo exigen; sin esto no se escribe eula.txt pase lo que pase.
	if p["eula"] != "true" {
		return config{}, errEULA
	}
	sw, ok := versions.Find(p["software"])
	if !ok || sw.Kind == versions.KindProxy {
		return config{}, fault.Invalid("variables.software", "ese software no existe")
	}
	ram, err := strconv.Atoi(p["ram_mb"])
	if err != nil || ram < java.MinHeapMB {
		return config{}, fault.Invalid("variables.ram_mb", "el servidor necesita al menos %d MB", java.MinHeapMB)
	}
	c := config{software: sw, version: p["mc_version"], loader: p["loader_version"], ramMB: ram, profile: p["jvm_profile"], extra: p["jvm_args"], wanted: map[string]string{}}
	for param, key := range map[string]string{
		"port": props.ServerPort, "motd": "motd", "max_players": "max-players", "difficulty": "difficulty", "gamemode": "gamemode", "online_mode": "online-mode", "whitelist": "white-list",
		"view_distance": "view-distance", "simulation_distance": "simulation-distance",
	} {
		// Vacía es «sin elegir»: se queda lo que traiga el juego o lo que ya hubiera.
		if value, given := p[param]; given && (value != "" || !optionalParams[param]) {
			c.wanted[key] = value
		}
	}
	return c, nil
}

// Install descarga el servidor y su Java. Repetirla actualiza lo que haya cambiado.
func (p *Provider) Install(ctx context.Context, job install.Job) error {
	c, err := parse(job.Params)
	if err != nil {
		return err
	}
	before, err := ReadLock(job.Root)
	installed := err == nil
	if installed && c.version == versions.Latest && before.Software == c.software.ID {
		// Pasar a otra versión convierte el mundo para siempre: solo si se pide una concreta.
		c.version = before.MCVersion
	}
	job.Step("Buscando " + c.software.Name)
	rel, err := p.Versions.ResolveBuild(ctx, c.software.ID, c.version, c.loader)
	if err != nil {
		return err
	}
	if installed && versions.Compare(rel.MCVersion, before.MCVersion) < 0 && hasWorld(job.Root) {
		return fault.Conflict("el mundo ya se usó con Minecraft %s y abrirlo con %s lo estropearía; restaura una copia anterior o crea otra instancia", before.MCVersion, rel.MCVersion)
	}
	vm, err := p.Java.Ensure(ctx, rel.JavaMajor, job.Step)
	if err != nil {
		return err
	}
	launch, err := p.installServer(ctx, job, rel, vm)
	if err != nil {
		return err
	}
	if rel.LogConfig != nil {
		if err := job.Fetch(ctx, download(*rel.LogConfig, logConfig, maxLog)); err != nil {
			return fmt.Errorf("proteger el registro: %w", err)
		}
		launch.LogConfig = logConfig
	}
	if err := acceptEULA(job.Root); err != nil {
		return err
	}
	now := Installed{
		Software: rel.Software, MCVersion: rel.MCVersion, Build: rel.Build, JavaMajor: rel.JavaMajor,
		Launch: launch, InstalledAt: time.Now().UTC().Truncate(time.Second), RealIP: before.RealIP,
	}
	applied, err := syncProps(job.Root, now.MCVersion, c.wanted, before.Applied, false)
	if err != nil {
		return err
	}
	return writeLock(job.Root, now.with(applied))
}

func download(f versions.File, dest string, limit int64) install.File {
	return install.File{URL: f.URL, Algorithm: f.Algorithm, Sum: f.Sum, Dest: dest, Max: limit}
}

func (p *Provider) installServer(ctx context.Context, job install.Job, rel versions.Release, vm java.Runtime) (Launch, error) {
	job.Step("Descargando servidor")
	sw, _ := versions.Find(rel.Software)
	if sw.Loader == "" {
		return Launch{Jar: serverJar}, job.Fetch(ctx, download(rel.File, serverJar, maxServer))
	}
	if rel.Vanilla != nil {
		if err := job.Fetch(ctx, download(*rel.Vanilla, serverJar, maxServer)); err != nil {
			return Launch{}, err
		}
	}
	defer job.Root.Remove(installJar) //nolint:errcheck // ya no hace falta; si queda, no molesta
	if err := job.Fetch(ctx, download(rel.File, installJar, maxServer)); err != nil {
		return Launch{}, err
	}
	if rel.Software == versions.Quilt && vm.Major < installerJava {
		var err error
		if vm, err = p.Java.Ensure(ctx, installerJava, job.Step); err != nil {
			return Launch{}, err
		}
	}
	job.Step("Instalando " + sw.Name)
	if err := p.runInstaller(ctx, job, sw.Name, vm, installerArgs(rel)); err != nil {
		return Launch{}, err
	}
	_ = job.Root.Remove(path.Base(installJar) + ".log") // el de Forge deja su registro al lado
	return findLaunch(job.Root, rel)
}

// installerArgs son las opciones de cada instalador. Es una lista cerrada: los únicos datos que
// cambian son dos versiones que ya pasaron por versions.
func installerArgs(rel versions.Release) []string {
	switch rel.Software {
	case versions.Fabric:
		return []string{"server", "-dir", ".", "-mcversion", rel.MCVersion, "-loader", rel.Build}
	case versions.Quilt:
		return []string{"install", "server", rel.MCVersion, rel.Build, "--install-dir=."}
	}
	return []string{"--installServer"}
}

// findLaunch localiza lo que dejó el instalador.
func findLaunch(root *os.Root, rel versions.Release) (Launch, error) {
	full := rel.MCVersion + "-" + rel.Build
	var jars []string
	args := ""
	switch rel.Software {
	case versions.Fabric:
		jars = []string{"fabric-server-launch.jar"}
	case versions.Quilt:
		jars = []string{"quilt-server-launch.jar"}
	case versions.NeoForge:
		args = "libraries/net/neoforged/neoforge/" + rel.Build
	default:
		args = "libraries/net/minecraftforge/forge/" + full
		jars = []string{"forge-" + full + ".jar", "forge-" + full + "-universal.jar"}
	}
	if args != "" && isFile(root, path.Join(args, argsFile(runtime.GOOS))) {
		return Launch{ArgsDir: args}, nil
	}
	for _, jar := range jars {
		if isFile(root, jar) {
			return Launch{Jar: jar}, nil
		}
	}
	return Launch{}, errors.New("el instalador terminó, pero no dejó el servidor donde se esperaba")
}

func argsFile(goos string) string {
	if goos == "windows" {
		return "win_args.txt"
	}
	return "unix_args.txt"
}

func isFile(root *os.Root, name string) bool {
	info, err := root.Stat(name)
	return err == nil && info.Mode().IsRegular()
}

// Prepare deja listos los archivos y compone la orden de arranque.
func (p *Provider) Prepare(job install.Job) (install.Command, error) {
	c, err := parse(job.Params)
	if err != nil {
		return install.Command{}, err
	}
	now, err := ReadLock(job.Root)
	if err != nil {
		return install.Command{}, err
	}
	vm, ok := p.Java.Find(now.JavaMajor)
	if !ok {
		return install.Command{}, fault.Conflict("falta Java %d; vuelve a instalar el servidor y Colmena lo descarga", now.JavaMajor)
	}
	heap, err := heapFor(c.ramMB, job.Limits.RAMMB)
	if err != nil {
		return install.Command{}, err
	}
	flags, err := java.Flags(c.profile, c.extra, now.JavaMajor, heap)
	if err != nil {
		return install.Command{}, err
	}
	if now.Launch.ArgsDir != "" {
		argPath := path.Join(now.Launch.ArgsDir, argsFile(runtime.GOOS))
		data, err := readFile(job.Root, argPath)
		if err != nil {
			return install.Command{}, fmt.Errorf("leer %s: %w", argPath, err)
		}
		if err := java.CheckArgFile(data); err != nil {
			return install.Command{}, fault.Invalid("launch.args_dir", "%v", err)
		}
	}
	if err := acceptEULA(job.Root); err != nil {
		return install.Command{}, err
	}
	realIP := job.RealIP && job.Loopback && now.TakesRealIP()
	if now, err = syncRealIP(job.Root, now, realIP); err != nil {
		return install.Command{}, err
	}
	applied, err := syncProps(job.Root, now.MCVersion, c.wanted, now.Applied, job.Loopback)
	if err != nil {
		return install.Command{}, err
	}
	if err := writeLock(job.Root, now.with(applied)); err != nil {
		return install.Command{}, err
	}
	listen := applied[props.ServerIP] // con la portería delante, lo que había antes
	if !job.Loopback {
		_, file, err := Properties(job.Root, now.MCVersion)
		if err != nil {
			return install.Command{}, err
		}
		listen, _ = file.Get(props.ServerIP)
	}
	return install.Command{Path: vm.Path, Args: append(flags, now.args(runtime.GOOS)...), Listen: listen, RealIP: realIP}, nil
}

// heapFor reparte el límite de memoria de la instancia, si lo hay: Java usa más de lo que se le
// da al juego y pasarse del límite lo mataría de golpe.
func heapFor(ramMB, limitMB int) (int, error) {
	if limitMB > 0 {
		ramMB = min(ramMB, java.HeapFor(limitMB))
	}
	if ramMB < java.MinHeapMB {
		return 0, fault.Conflict("el límite de RAM de la instancia (%d MB) es muy bajo; súbelo al menos a %d MB", limitMB, java.Footprint(java.MinHeapMB))
	}
	return ramMB, nil
}

// args son las opciones que dependen de lo instalado.
func (i Installed) args(goos string) []string {
	var args []string
	if i.Launch.LogConfig != "" {
		args = append(args, "-Dlog4j.configurationFile="+i.Launch.LogConfig)
	}
	if needsLookupFix(i) {
		args = append(args, "-Dlog4j2.formatMsgNoLookups=true")
	}
	if i.Launch.Jar != "" {
		args = append(args, "-jar", i.Launch.Jar)
	} else {
		args = append(args, "@"+path.Join(i.Launch.ArgsDir, argsFile(goos)))
	}
	if versions.Compare(i.MCVersion, "1.16") < 0 {
		return append(args, "nogui")
	}
	return append(args, "--nogui")
}

// needsLookupFix cubre 1.17 a 1.18, donde Mojang aconseja una opción contra Log4Shell en vez de
// una configuración (ver versions.Release.LogConfig). A los demás no les afecta.
func needsLookupFix(i Installed) bool {
	return versions.Compare(i.MCVersion, "1.17") >= 0 && versions.Compare(i.MCVersion, "1.18") <= 0
}

// acceptEULA escribe que el usuario aceptó el EULA. Solo se llama tras comprobarlo en parse.
func acceptEULA(root *os.Root) error {
	if data, err := readFile(root, eulaFile); err == nil {
		if value, _ := props.Parse(data).Get("eula"); value == "true" {
			return nil
		}
	}
	return replace(root, eulaFile, []byte("# Aceptado en Colmena por quien creó la instancia: https://aka.ms/MinecraftEULA\neula=true\n"))
}

// syncProps escribe en server.properties el puerto, siempre, y los ajustes de la plantilla que
// cambiaron desde la última vez. Devuelve los que quedan aplicados.
//
// Con loopback, el servidor escucha solo en este equipo. Lo que hubiera en server-ip se guarda en
// lo aplicado y vuelve al dejar de pedirlo, para no abrir a la red lo que alguien había cerrado.
func syncProps(root *os.Root, mc string, wanted, applied map[string]string, loopback bool) (map[string]string, error) {
	data, err := readFile(root, props.FileName)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	file := props.Parse(data)
	changes := map[string]string{}
	for key, value := range wanted {
		if old, ok := applied[key]; key == props.ServerPort || !ok || old != value {
			changes[key] = props.Encode(mc, key, value)
		}
	}
	next := maps.Clone(wanted)
	before, moved := applied[props.ServerIP]
	switch {
	case loopback && !moved:
		next[props.ServerIP], _ = file.Get(props.ServerIP)
		changes[props.ServerIP] = Loopback
	case loopback:
		next[props.ServerIP] = before
		changes[props.ServerIP] = Loopback
	case moved:
		changes[props.ServerIP] = before
	}
	if next := file.With(changes); string(next.Bytes()) != string(data) {
		if err := replace(root, props.FileName, next.Bytes()); err != nil {
			return nil, fmt.Errorf("escribir %s: %w", props.FileName, err)
		}
	}
	return next, nil
}

// LevelName es la carpeta del mundo según server.properties.
func LevelName(file props.File) string {
	if name, _ := file.Get("level-name"); name != "" {
		return name
	}
	return "world"
}

func hasWorld(root *os.Root) bool {
	_, file, err := Properties(root, "")
	return err == nil && isFile(root, levelFile(LevelName(file)))
}
