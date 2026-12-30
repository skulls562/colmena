package players

import "slices"

// Fases de una instancia, tal como las nombra Colmena. Las acciones dicen en cuáles se pueden hacer.
const (
	PhaseStopped  = "stopped"
	PhaseStarting = "starting"
	PhaseRunning  = "running"
	PhaseStopping = "stopping"
	PhaseCrashed  = "crashed"
)

// Kind es cómo se ejecuta una acción.
type Kind string

// Maneras de ejecutar una acción.
const (
	// KindCommand escribe una línea en la consola del juego.
	KindCommand Kind = "command"
	// KindLifecycle enciende, apaga o reinicia la instancia.
	KindLifecycle Kind = "lifecycle"
	// KindSetting cambia un ajuste de la instancia o de su server.properties.
	KindSetting Kind = "setting"
)

// Tipos de parámetro, los mismos que usa la interfaz.
const (
	TypePlayer = "player"
	TypeEnum   = "enum"
	TypeText   = "text"
	TypeInt    = "int"
	// TypeItem es el id de un objeto, del juego o de un mod.
	TypeItem = "item"
)

// Param es un dato que pide una acción. Solo hay cuatro tipos y ninguno es «texto libre» salvo
// el del anuncio.
type Param struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Optional bool   `json:"optional,omitempty"`
	// Options y Labels son los valores de un enum y su nombre en español.
	Options []string          `json:"options,omitempty"`
	Labels  map[string]string `json:"labels,omitempty"`
	Min     int               `json:"min,omitempty"`
	Max     int               `json:"max,omitempty"`
	// Source dice de qué lista sale la sugerencia de un jugador: online, known, ops, banned o whitelist.
	Source string `json:"source,omitempty"`
}

// Action es una acción del catálogo cerrado.
type Action struct {
	ID          string
	Group       string
	Title       string
	Description string
	Kind        Kind
	// Template es el texto exacto de la acción, con {clave} donde va cada parámetro.
	Template string
	Params   []Param
	// When son las fases en las que se puede hacer.
	When []string
	// Danger decide si pide confirmación según los valores; nil, nunca.
	Danger func(values map[string]string) bool
	// Admin exige ser el dueño del servidor (cambia la configuración de la instancia).
	Admin bool
}

func always(map[string]string) bool { return true }

var (
	running  = []string{PhaseRunning}
	idle     = []string{PhaseStopped, PhaseCrashed}
	anyPhase = []string{PhaseStopped, PhaseStarting, PhaseRunning, PhaseStopping, PhaseCrashed}
)

func player(key, label, source string) Param {
	return Param{Key: key, Label: label, Type: TypePlayer, Source: source}
}

func choice(key, label string, options ...string) Param {
	return Param{Key: key, Label: label, Type: TypeEnum, Options: options}
}

func (p Param) labeled(pairs ...string) Param {
	p.Labels = map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		p.Labels[pairs[i]] = pairs[i+1]
	}
	return p
}

func (p Param) optional() Param { p.Optional = true; return p }

func number(key, label string, min, max int) Param {
	return Param{Key: key, Label: label, Type: TypeInt, Min: min, Max: max}
}

// reasons son los únicos motivos de expulsión y veto: un texto libre acabaría escrito en un archivo
// que lee otra gente.
var reasons = choice("reason", "Motivo", "Trampas", "Destrozos", "Mal comportamiento", "Spam").optional()

// onOff es el valor de una regla del mundo.
func onOff(key, label string) Param {
	return choice(key, label, "true", "false").labeled("true", "Sí", "false", "No")
}

var catalog = []Action{
	{ID: "op", Group: "players", Title: "Hacer operador", Kind: KindCommand, Template: "op {player}", When: running,
		Description: "Le da permisos de operador: podrá usar todos los comandos del servidor.",
		Params:      []Param{player("player", "Jugador", "known")}, Danger: always},
	{ID: "deop", Group: "players", Title: "Quitar de operador", Kind: KindCommand, Template: "deop {player}", When: running,
		Description: "Le quita los permisos de operador.", Params: []Param{player("player", "Jugador", "ops")}},
	{ID: "kick", Group: "players", Title: "Expulsar", Kind: KindCommand, Template: "kick {player} {reason}", When: running,
		Description: "Saca del servidor a un jugador conectado; puede volver a entrar.",
		Params:      []Param{player("player", "Jugador", "online"), reasons}},
	{ID: "ban", Group: "players", Title: "Vetar", Kind: KindCommand, Template: "ban {player} {reason}", When: running,
		Description: "Le prohíbe entrar hasta que lo perdones.",
		Params:      []Param{player("player", "Jugador", "known"), reasons}, Danger: always},
	{ID: "pardon", Group: "players", Title: "Quitar el veto", Kind: KindCommand, Template: "pardon {player}", When: running,
		Description: "Quita el veto para que pueda volver a entrar.", Params: []Param{player("player", "Jugador", "banned")}},
	{ID: "whitelist_add", Group: "players", Title: "Añadir a la lista blanca", Kind: KindCommand, Template: "whitelist add {player}", When: running,
		Description: "Deja entrar a ese nombre cuando la lista blanca está encendida.", Params: []Param{player("player", "Jugador", "known")}},
	{ID: "whitelist_remove", Group: "players", Title: "Quitar de la lista blanca", Kind: KindCommand, Template: "whitelist remove {player}", When: running,
		Description: "Ese nombre ya no podrá entrar con la lista blanca encendida.", Params: []Param{player("player", "Jugador", "whitelist")}},
	{ID: "gamemode", Group: "players", Title: "Cambiar el modo de juego", Kind: KindCommand, Template: "gamemode {mode} {player}", When: running,
		Description: "Pasa a un jugador conectado a supervivencia, creativo, aventura o espectador.",
		Params: []Param{player("player", "Jugador", "online"), choice("mode", "Modo", "survival", "creative", "adventure", "spectator").
			labeled("survival", "Supervivencia", "creative", "Creativo", "adventure", "Aventura", "spectator", "Espectador")}},
	{ID: "tp", Group: "players", Title: "Llevar a un jugador con otro", Kind: KindCommand, Template: "tp {player} {target}", When: running,
		Description: "Teletransporta a un jugador hasta donde está otro.",
		Params:      []Param{player("player", "Llevar a", "online"), player("target", "Hasta", "online")}},
	{ID: "give", Group: "players", Title: "Dar objetos", Kind: KindCommand, Template: "give {player} {item} {count}", When: running,
		Description: "Da a un jugador conectado cualquier objeto del juego (o de un mod, con su id).",
		Params:      []Param{player("player", "Jugador", "online"), {Key: "item", Label: "Objeto", Type: TypeItem}, number("count", "Cantidad", 1, 64)}},

	{ID: "time", Group: "world", Title: "Cambiar la hora", Kind: KindCommand, Template: "time set {when}", When: running,
		Description: "Pone la hora del día para todo el mundo.",
		Params: []Param{choice("when", "Hora", "day", "noon", "night", "midnight").
			labeled("day", "Mañana", "noon", "Mediodía", "night", "Noche", "midnight", "Medianoche")}},
	{ID: "weather", Group: "world", Title: "Cambiar el tiempo", Kind: KindCommand, Template: "weather {kind}", When: running,
		Description: "Cambia el tiempo que hace.",
		Params:      []Param{choice("kind", "Tiempo", "clear", "rain", "thunder").labeled("clear", "Despejado", "rain", "Lluvia", "thunder", "Tormenta")}},
	{ID: "difficulty", Group: "world", Title: "Cambiar la dificultad", Kind: KindCommand, Template: "difficulty {level}", When: running,
		Description: "Cambia la dificultad hasta que se reinicie el servidor.",
		Params: []Param{choice("level", "Nivel", "peaceful", "easy", "normal", "hard").
			labeled("peaceful", "Pacífico", "easy", "Fácil", "normal", "Normal", "hard", "Difícil")}},

	{ID: "keep_inventory", Group: "world", Title: "Conservar el inventario al morir", Kind: KindCommand, Template: "gamerule keepInventory {state}", When: running,
		Description: "Regla del mundo: con «Sí», quien muere no pierde sus cosas.", Params: []Param{onOff("state", "Conservar")}},
	{ID: "pvp", Group: "world", Title: "Daño entre jugadores (PvP)", Kind: KindCommand, Template: "gamerule pvp {state}", When: running,
		Description: "Regla del mundo desde Minecraft 1.21.9; antes es un ajuste que pide reiniciar.", Params: []Param{onOff("state", "Permitir")}},

	{ID: "save", Group: "server", Title: "Guardar el mundo", Kind: KindCommand, Template: "save-all", When: running,
		Description: "Guarda en disco todo lo que ha pasado en el mundo."},
	{ID: "say", Group: "server", Title: "Anunciar en el chat", Kind: KindCommand, Template: "say {message}", When: running,
		Description: "Escribe un mensaje en el chat para todos, como «[Server]».",
		Params:      []Param{{Key: "message", Label: "Mensaje", Type: TypeText, Max: maxLine}}},
	{ID: "whitelist_toggle", Group: "server", Title: "Encender o apagar la lista blanca", Kind: KindCommand, Template: "whitelist {state}", When: running,
		Description: "Con la lista encendida solo entra quien esté en ella.",
		Params:      []Param{choice("state", "Estado", "on", "off").labeled("on", "Encendida", "off", "Apagada")},
		Danger:      func(v map[string]string) bool { return v["state"] == "off" }},
	{ID: "start", Group: "server", Title: "Encender", Kind: KindLifecycle, Template: "start", When: idle,
		Description: "Arranca el servidor."},
	{ID: "stop", Group: "server", Title: "Apagar", Kind: KindLifecycle, Template: "stop", When: []string{PhaseRunning, PhaseStarting},
		Description: "Guarda el mundo y cierra el servidor; quien esté jugando sale.", Danger: always},
	{ID: "restart", Group: "server", Title: "Reiniciar", Kind: KindLifecycle, Template: "restart", When: running,
		Description: "Lo apaga y lo vuelve a encender; los jugadores salen un momento.", Danger: always},

	{ID: "set_ram", Group: "settings", Title: "Cambiar la memoria del juego", Kind: KindSetting, Template: "memoria del juego: {mb} MB", When: idle, Admin: true,
		Description: "Cambia la RAM que usa el juego. El servidor debe estar apagado.", Params: []Param{number("mb", "Memoria (MB)", 512, 262144)}},
	{ID: "set_port", Group: "settings", Title: "Cambiar el puerto del juego", Kind: KindSetting, Template: "puerto del juego: {port}", When: idle, Admin: true,
		Description: "Cambia el puerto donde escucha el juego. El servidor debe estar apagado.", Params: []Param{number("port", "Puerto", 1024, 65535)}},
	{ID: "accept_eula", Group: "settings", Title: "Aceptar el EULA de Minecraft", Kind: KindSetting, Admin: true, When: idle,
		Template: "aceptar el EULA de Minecraft (https://aka.ms/MinecraftEULA)", Danger: always,
		Description: "Confirma que has leído y aceptas las condiciones de uso de Mojang."},
	{ID: "view_distance", Group: "settings", Title: "Bajar la distancia de vista", Kind: KindSetting, Template: "view-distance={n}", When: anyPhase,
		Description: "Menos chunks por jugador: el servidor va más ligero. Se aplica al reiniciar.", Params: []Param{number("n", "Chunks", 2, 32)}},
	{ID: "reinstall", Group: "settings", Title: "Reinstalar el servidor", Kind: KindSetting, Template: "reinstalar el servidor", When: idle, Admin: true, Danger: always,
		Description: "Vuelve a descargar el servidor y su Java (el mundo no se toca)."},
}

// Catalog devuelve las acciones, en su orden de siempre.
func Catalog() []Action { return slices.Clone(catalog) }

// Find busca una acción por su id.
func Find(id string) (Action, bool) {
	i := slices.IndexFunc(catalog, func(a Action) bool { return a.ID == id })
	if i < 0 {
		return Action{}, false
	}
	return catalog[i], true
}

// IDs devuelve los ids de todas las acciones.
func IDs() []string {
	out := make([]string, len(catalog))
	for i, a := range catalog {
		out[i] = a.ID
	}
	return out
}
