package doctor

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/skulls562/colmena/internal/console"
)

// Severity es la gravedad de un incidente.
type Severity string

// Gravedades.
const (
	Bad  Severity = "bad"
	Warn Severity = "warn"
)

// where dice en qué tipo de línea mira una regla.
type where int

const (
	// framed mira el cuerpo de las líneas con la cabecera del servidor.
	framed where = iota
	// raw mira las que no la traen: salida de Java y trazas de excepciones.
	raw
	// either mira las dos.
	either
)

// rule es una regla del doctor. Todas las expresiones van pegadas al principio del cuerpo o de la
// línea: así un jugador no puede disparar una regla con un texto suyo que aparezca «en medio» de una
// línea (el chat y las órdenes ni siquiera llegan aquí).
type rule struct {
	id    string
	sev   Severity
	where where
	// levels son los niveles en que vale una línea con cabecera; vacío son info, warn y error.
	levels []string
	re     *regexp.Regexp
	// keyVar es la variable que separa los incidentes de esta regla (el plugin, el mod…); vacía los junta.
	keyVar              string
	title, detail, hint string
}

// trace es lo que puede ir delante de una excepción en una traza: «Caused by:», el hilo y los nombres de
// las excepciones que envuelven a otra («org.x.InvalidPluginException: java.lang.…»).
const trace = `(?:Caused by: )?(?:Exception in thread "[^"]{1,80}" )?(?:` + className + `: ){0,3}`

// className es un nombre de clase de Java con su paquete, como java.io.IOException.
const className = `(?:[A-Za-z_$][\w$]*\.){1,8}[A-Za-z_$][\w$]*`

// loading son las líneas que dicen qué mod se estaba cargando al fallar, justo antes de la traza.
var loading = rx(`^Failed to (?:create mod instance|register automatic subscribers)\. ModID: (?P<mod>[a-z][\w-]{1,63}),` +
	`|^` + trace + `Could not execute entrypoint stage '[\w:-]{1,40}' due to errors, provided by '(?P<mod2>[a-z][\w-]{1,63})'`)

// loadingMod es el mod que se estaba cargando después de esta línea; last, el de antes. Una línea con
// cabecera empieza otra cosa.
func loadingMod(l Line, last string) string {
	if l.Framed && l.Level != console.LevelError {
		return ""
	}
	if m := loading.FindStringSubmatch(l.Body); m != nil {
		return m[1] + m[2]
	}
	if l.Framed {
		return ""
	}
	return last
}

func rx(pattern string) *regexp.Regexp { return regexp.MustCompile(pattern) }

var (
	allGame   = []string{"info", "warn", "error"}
	warnError = []string{"warn", "error"}
	errorOnly = []string{"error"}
)

// rules están por orden: gana la primera que encaje.
var rules = []rule{
	{id: "eula", sev: Bad, where: framed, levels: allGame,
		re:     rx(`^You need to agree to the EULA in order to run the server`),
		title:  "Falta aceptar el EULA de Minecraft",
		detail: "El servidor no arranca hasta que se acepten las condiciones de uso de Mojang (el archivo eula.txt dice eula=false).",
		hint:   "Lee el EULA en https://aka.ms/MinecraftEULA y, si estás de acuerdo, acéptalo con el botón «Arreglar»."},
	{id: "java_version", sev: Bad, where: raw,
		re: rx(`^` + trace + `(?:java\.lang\.)?UnsupportedClassVersionError: (?P<class>[\w./$-]{1,200}) has been compiled by a more recent version of the Java Runtime ` +
			`\(class file version (?P<need>\d{2})(?:\.\d+)?\), this version of the Java Runtime only recognizes class file versions up to (?P<have>\d{2})`),
		title:  "Java demasiado antiguo: hace falta Java {need} y hay Java {have}",
		detail: "Lo que se está cargando ({class}) necesita una versión de Java más nueva que la que usa el servidor.",
		hint: "Si es el propio servidor, vuelve a instalarlo: Colmena elige el Java que pide cada versión. " +
			"Si es un plugin o un mod, busca una versión suya que sirva para tu Java o quítalo."},
	{id: "java_version", sev: Bad, where: framed, levels: allGame,
		re:     rx(`^Unsupported Java detected \((?P<have>[\d.]+)\)\. (?:This version of Minecraft requires at least Java (?P<need>\d+)|Only up to Java (?P<max>\d+) is supported)`),
		title:  "Versión de Java equivocada",
		detail: "Paper no acepta la versión de Java con la que se arrancó (clase {have}).",
		hint:   "Vuelve a instalar el servidor: Colmena elige el Java que pide cada versión."},
	{id: "jvm_memory", sev: Bad, where: raw,
		re:     rx(`^(?:Error occurred during initialization of VM|Could not reserve enough space for (?P<kb>\d+)\s?KB object heap|Invalid (?:maximum|initial) heap size|The specified size exceeds the maximum representable size|Could not create the Java Virtual Machine)`),
		title:  "Java no pudo reservar la memoria",
		detail: "El juego pide más memoria de la que este equipo puede darle, y Java se cerró antes de arrancar.",
		hint:   "Baja la memoria del juego (Ajustes) a menos de la mitad de la RAM del equipo y enciéndelo de nuevo."},
	{id: "oom", sev: Bad, where: either,
		re: rx(`^(?:Caused by: )?(?:Exception in thread "[^"]{1,80}" )?(?:java\.lang\.)?OutOfMemoryError(?:: (?P<what>[A-Za-z ]{1,40}))?` +
			`|^(?:#\s+)?(?:There is insufficient memory for the Java Runtime Environment|Native memory allocation \((?:mmap|malloc)\) failed)`),
		title:  "El servidor se quedó sin memoria",
		detail: "Java se quedó sin RAM ({what}): el servidor irá a tirones o se cerrará.",
		hint:   "Sube la memoria del juego (Ajustes) mientras el equipo tenga RAM libre, o baja la distancia de vista."},
	{id: "port", sev: Bad, where: either, levels: warnError,
		re:     rx(`^\*{4} FAILED TO BIND TO PORT!|^(?:The exception was: )?(?:java\.net\.)?BindException: Address already in use|^Perhaps a server is already running on that port\?`),
		title:  "El puerto del juego está ocupado",
		detail: "Otro programa o servidor ya usa el puerto de esta instancia, y por eso no puede abrirse.",
		hint:   "Cierra el otro programa o cambia el puerto del juego (Ajustes). Si lo cambias, avisa a quien se conecta."},
	{id: "disk", sev: Bad, where: either, levels: warnError,
		re:     rx(`^(?:` + className + `: )?No space left on device`),
		title:  "El disco está lleno",
		detail: "No queda espacio para guardar el mundo y puede perderse lo último que se hizo.",
		hint:   "Libera espacio en el disco: borra copias antiguas o archivos que no uses."},
	{id: "dependency", sev: Bad, where: raw, keyVar: "dep",
		re: rx(`^\s*(?:- )?Mod '(?P<mod>[^']{1,60})' \((?P<id>[\w.-]{1,64})\) \S{1,40} requires (?:any version|version \S{1,60}(?: or later)?|[^,]{1,60}?) of (?:mod )?'(?P<dep>[^']{1,60})' \((?P<depid>[\w.-]{1,64})\), which is missing!` +
			`|^\s*Mod ID: '(?P<dep2>[^']{1,64})', Requested by: '(?P<mod2>[^']{1,64})', Expected range: '[^']{0,64}', Actual version: '\[?MISSING\]?'` +
			`|^(?:Caused by: )?(?:` + className + `: )?Unknown/missing dependency plugins: \[(?P<deps>[^\]]{1,120})\]`),
		title:  "Falta una dependencia: {dep}",
		detail: "{mod} necesita {dep}, que no está instalado.",
		hint:   "Instala lo que falta (o una versión que sirva) desde la tienda de Plugins y mods, o quita lo que lo pide."},
	{id: "mixin", sev: Bad, where: either, levels: warnError, keyVar: "mod",
		re:     rx(`^(?:Mixin apply for mod (?P<mod>[\w.-]{1,64}) failed|` + trace + `(?:[a-z_][\w$]*\.){0,10}(?:MixinApplyError|MixinTransformerError|InvalidMixinException|InvalidInjectionException)\b|Critical injection failure)`),
		title:  "Falla un mod por incompatibilidad (Mixin) {mod}",
		detail: "Un mod intentó cambiar una parte del juego que no es como esperaba. Suele pasar al mezclar mods de versiones distintas o dos que tocan lo mismo.",
		hint:   "Actualiza el mod que sale en el error o quítalo; si no sale ninguno, quita el último que añadiste."},
	{id: "client_mod", sev: Bad, where: raw,
		re: rx(`^` + trace + `(?:java\.lang\.)?(?:NoClassDefFoundError|ClassNotFoundException): net[/.]minecraft[/.]client[/.](?P<class>[\w/.$]{1,120})` +
			`|^` + trace + `Attempted to load class net/minecraft/client/[\w/$]{1,120} for invalid dist DEDICATED_SERVER` +
			`|^` + trace + `Cannot load class net\.minecraft\.client\.[\w.$]{1,120} in environment type SERVER`),
		title:  "Hay un mod que solo sirve para el cliente{who}",
		detail: "Un mod intenta usar partes del juego que solo existen en el ordenador de quien juega (net/minecraft/client). En un servidor no se puede cargar.",
		hint:   "Quítalo: suele ser de mapas, gráficos o interfaz. En Plugins y mods → Revisión salen los que son solo para clientes, y ahí mismo se quitan."},
	{id: "plugin_api", sev: Bad, where: either, levels: errorOnly,
		re:     rx(`^(?:` + className + `: )?Unsupported API version (?P<api>\d+(?:\.\d+){1,2})`),
		title:  "Un plugin es de otra versión de Minecraft",
		detail: "Un plugin pide la versión {api} de Minecraft, que no es la de este servidor.",
		hint:   "Busca una versión del plugin hecha para tu versión de Minecraft o quítalo de la carpeta plugins."},
	{id: "plugin_load", sev: Bad, where: framed, levels: errorOnly, keyVar: "file",
		re:     rx(`^Could not load '(?:plugins[/\\])?(?P<file>[\w. -]{1,60})' in folder '[^']{1,40}'`),
		title:  "No se pudo cargar {file}",
		detail: "Un plugin no arrancó: puede faltarle una dependencia, ser de otra versión de Minecraft o estar dañado.",
		hint:   "Mira las líneas que siguen en la consola para saber cuál es el motivo, o quítalo de la carpeta plugins."},
	{id: "plugin", sev: Warn, where: framed, levels: errorOnly, keyVar: "plugin",
		re:     rx(`^(?:Error occurred while (?:enabling|loading) (?P<plugin>[\w.-]{1,40})|Could not pass event \w{1,60} to (?P<plugin2>[\w.-]{1,40}))`),
		title:  "Falla el plugin {plugin}",
		detail: "El plugin {plugin} dio un error mientras funcionaba.",
		hint:   "Busca una versión compatible con tu servidor o quítalo de la carpeta plugins."},
	{id: "world_newer", sev: Bad, where: either, levels: warnError,
		re:     rx(`(?i)^` + trace + `(?:Server attempted to load chunk saved with newer version of minecraft! (?P<chunk>\d+) > (?P<server>\d+)|Failed to load (?:world|level)[^:]{0,40}: [^.]{0,120}(?:newer|downgrad))`),
		title:  "El mundo es de una versión más nueva del juego",
		detail: "El mundo se guardó con una versión de Minecraft más nueva que la de este servidor, y bajarlo de versión puede estropearlo.",
		hint:   "Usa una versión igual o más nueva que la del mundo, o restaura una copia de seguridad hecha antes de actualizar."},
	{id: "watchdog", sev: Bad, where: either, levels: warnError,
		re:     rx(`^(?:--- DO NOT REPORT THIS TO PAPER - THIS IS NOT A BUG OR A CRASH|A single server tick took [\d.]+ seconds|The server has (?:not responded for \d+ seconds|stopped responding!))`),
		title:  "El servidor se quedó colgado",
		detail: "Un tick tardó tanto que el vigilante del servidor lo dio por colgado. Suele ser una granja enorme, un plugin o falta de memoria.",
		hint:   "Reinícialo para destrabarlo; si se repite, mira el informe de fallo o baja la distancia de vista."},
	{id: "crash", sev: Bad, where: framed, levels: warnError,
		re:     rx(`^(?:This crash report has been saved to: |Encountered an unexpected exception|Exception in server tick loop|Failed to start the minecraft server)`),
		title:  "El servidor se cerró por un error",
		detail: "Minecraft se detuvo por un error y guardó un informe en la carpeta crash-reports.",
		hint:   "Abre el último informe de crash-reports en Archivos: el plugin o mod que falla suele salir cerca del principio."},
	{id: "lag", sev: Warn, where: framed, levels: []string{"warn"},
		re:     rx(`^Can't keep up! Is the server overloaded\? Running (?P<ms>\d{1,7})ms or (?P<ticks>\d{1,6}) ticks? behind`),
		title:  "El servidor va con retraso",
		detail: "Va más lento de lo normal (lag): demasiados jugadores, granjas o mundo nuevo cargando.",
		hint:   "Baja la distancia de vista y reinícialo cuando no moleste; si se repite, mira qué plugin o mod gasta más."},
	{id: "exception", sev: Warn, where: raw, keyVar: "class",
		re:     rx(`^Exception in thread "(?P<thread>[^"]{1,60})" (?P<class>[\w.$]{1,120})`),
		title:  "Una excepción sin explicación conocida",
		detail: "Un hilo del servidor terminó con la excepción {class}.",
		hint:   "Si se repite, busca esa excepción en la línea de ejemplo para ver qué plugin o mod la causa."},
}

// generic agrupa los errores que ninguna regla conoce.
var generic = rule{
	id: "error", sev: Warn,
	title:  "Error del servidor",
	detail: "El servidor escribió un error que Colmena no sabe explicar.",
	hint:   "Si se repite o algo no funciona, copia la línea de ejemplo para buscarla o pedir ayuda.",
}

// ruleFor busca la regla de un incidente por su id.
func ruleFor(id string) (rule, bool) {
	if id == generic.id {
		return generic, true
	}
	if r, ok := special[id]; ok {
		return r, true
	}
	i := slices.IndexFunc(rules, func(r rule) bool { return r.id == id })
	if i < 0 {
		return rule{}, false
	}
	return rules[i], true
}

// special son los incidentes que no salen de una línea: los dice el estado o los archivos.
var special = map[string]rule{
	"crashed": {id: "crashed", sev: Bad, title: "El servidor se cayó",
		detail: "Se cerró sin que nadie se lo pidiera. Colmena anotó: {reason}.",
		hint:   "Mira los otros avisos de esta lista para saber por qué, y enciéndelo de nuevo. Con el autoencendido activado, Colmena lo intenta sola."},
	"autorestart": {id: "autorestart", sev: Warn, title: "Se volvió a encender solo",
		detail: "El servidor se había caído y Colmena lo encendió otra vez (intento {attempt} de {max}).",
		hint:   "Revisa por qué se cae: si sigue cayendo, Colmena dejará de intentarlo."},
	"gave_up": {id: "gave_up", sev: Bad, title: "No se pudo levantar solo",
		detail: "Se cayó {max} veces en {minutes} minutos y Colmena dejó de intentar encenderlo para no empeorarlo.",
		hint:   "Mira los errores de esta lista antes de encenderlo a mano."},
	"crash_report": {id: "crash_report", sev: Bad, keyVar: "file", title: "Hay un informe de fallo nuevo",
		detail: "Minecraft guardó {file}: {description}. {exception}",
		hint:   "Ábrelo en Archivos (carpeta crash-reports): el plugin o mod que falla suele salir cerca del principio."},
	"jvm_crash": {id: "jvm_crash", sev: Bad, title: "Java se cerró de golpe",
		detail: "Java dejó un informe de fallo propio ({file}): suele ser un problema del equipo, de la memoria o de un mod nativo.",
		hint:   "Reinicia el servidor; si se repite, actualiza Java reinstalando el servidor o baja la memoria del juego."},
	"whitelist_empty": {id: "whitelist_empty", sev: Warn, title: "La lista blanca está encendida y vacía",
		detail: "Nadie puede entrar: la lista blanca está encendida y no tiene a nadie.",
		hint:   "Añade a quien deba entrar a la lista blanca o apágala (con online-mode=false, cualquiera podría entrar con el nombre de otro)."},
}

// fill rellena los {huecos} de un texto con las variables de una regla.
func fill(text string, vars map[string]string) string {
	if !strings.Contains(text, "{") {
		return text
	}
	pairs := make([]string, 0, 2*len(vars)+2)
	for k, v := range vars {
		pairs = append(pairs, "{"+k+"}", v)
	}
	out := strings.NewReplacer(pairs...).Replace(text)
	// Un hueco sin dato no debe verse tal cual.
	return strings.Join(strings.Fields(unfilled.ReplaceAllString(out, "")), " ")
}

var unfilled = regexp.MustCompile(`\{[a-z_0-9]+\}`)

// match aplica una regla a una línea y devuelve sus variables.
func (r *rule) match(l Line) (map[string]string, bool) {
	var subject string
	switch {
	case l.Framed && r.where != raw:
		if !slices.Contains(cmpLevels(r.levels), l.Level) {
			return nil, false
		}
		subject = l.Body
	case !l.Framed && r.where != framed:
		subject = l.Text
	default:
		return nil, false
	}
	m := r.re.FindStringSubmatch(subject)
	if m == nil {
		return nil, false
	}
	vars := map[string]string{}
	for i, name := range r.re.SubexpNames() {
		if name != "" && m[i] != "" {
			vars[strings.TrimSuffix(name, "2")] = m[i]
		}
	}
	if need, have := vars["need"], vars["have"]; need != "" || have != "" {
		vars["need"], vars["have"] = javaOf(need), javaOf(have)
	}
	if d := vars["deps"]; d != "" {
		vars["dep"], vars["mod"] = cleanDeps(d), "Un plugin"
	}
	return vars, true
}

func cmpLevels(l []string) []string {
	if len(l) == 0 {
		return allGame
	}
	return l
}

// javaOf traduce la versión de un archivo de clases (65) o de Java (21.0.1) al número de Java.
func javaOf(v string) string {
	n, err := strconv.Atoi(strings.SplitN(v, ".", 2)[0])
	if err != nil {
		return v
	}
	if n >= 45 && n < 100 { // versión de archivo de clases: 52 es Java 8, 61 es 17, 65 es 21, 69 es 25
		return strconv.Itoa(n - 44)
	}
	return strconv.Itoa(n)
}

var pluginName = regexp.MustCompile(`^[\w.-]{1,40}$`)

// cleanDeps deja la lista de plugins que faltan: solo nombres que parecen de plugin.
func cleanDeps(list string) string {
	var out []string
	for _, name := range strings.Split(list, ",") {
		if name = strings.TrimSpace(name); pluginName.MatchString(name) {
			out = append(out, name)
		}
	}
	return strings.Join(out[:min(len(out), 6)], ", ")
}
