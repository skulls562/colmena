package assistant

import (
	"regexp"
	"slices"
	"strings"
)

// Este archivo decide si la persona pidió algo. Es la defensa contra quien escribe en la consola para que
// el modelo proponga lo que le conviene: lo que afecta a otra gente, abre el servidor, molesta a quien juega
// o no tiene vuelta atrás solo se propone si alguien lo pidió.
//
// No adivina: solo reconoce unas pocas frases que empiezan pidiendo («haz operador a Ana»). Que en una pregunta
// salgan un nombre y la palabra «permisos» no es pedir nada. Lo que no encaja se descarta con un aviso, y
// siempre queda el panel.

// pasted son líneas que alguien copió de la consola, del chat o de un informe: no son palabras suyas.
var pasted = regexp.MustCompile(`^\s*(?:\[|<|\||>|»|~|\*|at |Caused by|\.\.\. \d|(?:[a-z_$][\w$]*\.){2,}|\d{1,2}:\d{2}|\.?[A-Za-z0-9_]{3,16}\s?[:»>]\s)|(?i:issued server command|joined the game|left the game)`)

// ownWords deja solo lo que la persona escribió de su mano: sin bloques ni líneas pegadas de un registro.
func ownWords(text string) string {
	var b strings.Builder
	fenced := false
	for line := range strings.Lines(text) {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if !fenced && !pasted.MatchString(line) && len(line) <= 600 {
			b.WriteString(line)
		}
	}
	return b.String()
}

// yes es una respuesta corta a algo anterior.
var yes = regexp.MustCompile(`^(?:si|vale|ok|okay|dale|hazlo|aplicalo|adelante|claro|de acuerdo|perfecto|venga)\b`)

// ownRequest es lo que la persona pide ahora. Un «sí, hazlo» se refiere a lo que dijo justo antes.
func ownRequest(past []Turn, question string) string {
	own := ownWords(question)
	if low := strings.TrimSpace(plainWords(own)); !yes.MatchString(low) || len(strings.Fields(low)) > 5 {
		return own
	}
	for _, t := range slices.Backward(past) {
		if t.Role == User {
			return ownWords(t.Content) + "\n" + own
		}
	}
	return own
}

var unaccent = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n")

// plainWords pasa un texto a minúsculas y sin tildes, para comparar.
func plainWords(s string) string { return unaccent.Replace(strings.ToLower(s)) }

// sentences parte lo que escribió la persona en frases, ya para comparar.
func sentences(own string) []string {
	var out []string
	for _, s := range strings.FieldsFunc(plainWords(own), func(r rune) bool { return strings.ContainsRune(".;!?¿¡\n", r) }) {
		out = append(out, strings.Join(strings.Fields(s), " "))
	}
	return out
}

// opening es lo que puede ir delante de una petición: un saludo y un «quiero» o «puedes».
const opening = `^(?:(?:por favor|porfa|oye|hola|buenas|vale|ok|si|y|ahora|entonces|tambien|colmena),? )*(?:me )?(?:(?:puedes|podrias|quiero|quisiera|necesito|hay que|vamos a|gustaria) (?:que )?)?`

// request reconoce una frase que empieza pidiendo algo.
func request(pattern string) *regexp.Regexp {
	return regexp.MustCompile(opening + `(?:` + pattern + `)(?:$|[^a-z0-9_])`)
}

const (
	boss   = `(?:op|operador|operadora|admin|administrador|administradora)`
	put    = `(?:pon|ponme|poner|anade|anadir|agrega|agregar|mete|meter)`
	remove = `(?:quita|quitar|saca|sacar|elimina|eliminar|borra|borrar)`
	roster = `la (?:lista blanca|lista|whitelist)`
	modes  = `(?:creativo|supervivencia|espectador|aventura|creative|survival|spectator|adventure)`
	things = `(?:pan|panes|filetes?|carne|comida|antorchas?|troncos?|madera|piedras?|lingotes?|hierro|picos?|escudos?|camas?)`
)

// onPlayers son las formas de pedir algo sobre un jugador. {player} y {target} son los nombres.
var onPlayers = map[string]string{
	"op": `(?:haz|hacer|nombra|nombrar|pon|poner) (?:de |como )?` + boss + ` a {player}|(?:haz|hacer|nombra|nombrar|pon|poner) a {player} (?:de |como )?` + boss +
		`|(?:dale|darle|da|dar) (?:permisos de )?` + boss + ` a {player}|/?op {player}`,
	"deop":             `(?:quita|quitale|quitar|quitarle|retira|retirale) (?:de |el |los )?(?:permisos de )?` + boss + ` a {player}|(?:quita|quitar) a {player} de ` + boss + `|/?deop {player}`,
	"kick":             `(?:echa|echar|expulsa|expulsar|saca|sacar|kickea|kickear) a {player}|/?kick {player}`,
	"ban":              `(?:banea|banear|veta|vetar) a {player}|/?ban {player}`,
	"pardon":           `(?:perdona|perdonar|desbanea|desbanear) a {player}|(?:quita|quitale|quitar|quitarle) el (?:ban|baneo|veto) a {player}|/?(?:pardon|unban) {player}`,
	"whitelist_add":    put + ` a {player} (?:a|en) ` + roster + `|(?:deja|dejar|permite|permitir) (?:entrar a {player}|que entre {player}|que {player} entre)|{player} no (?:puede|consigue|logra) entrar|/?whitelist add {player}`,
	"whitelist_remove": remove + ` a {player} de ` + roster + `|/?whitelist remove {player}`,
	"gamemode":         `(?:pon|poner|pasa|pasar|cambia|cambiar) a {player} (?:en |a |al )(?:modo )?` + modes + `|/?gamemode ` + modes + ` {player}`,
	"tp":               `(?:lleva|llevar|teletransporta|teletransportar|trae|traer|manda|mandar) a {player} (?:con|a|hasta|donde|junto a) {target}|/?tp {player} {target}`,
	"give":             `(?:dale|darle|da|dar|regala|regalale|entrega) (?:\d+|un|una|unos|unas) ` + things + ` (?:de \w+ )?a {player}`,
}

// commonNames son palabras que alguien puede usar como nombre de jugador para colarse en una frase normal:
// «haz operador a todos». Quien se llame así se gestiona desde el panel.
var commonNames = regexp.MustCompile(`(?i)^(?:todos?|todas?|nadie|alguien|amigos?|amigas?|jugador(?:es)?|servidor|gente|persona|usuario|ellos|ellas?|yo|me|mi|mis|esto|eso|quien|cualquiera|ayuda|entrar)$`)

// asked indica si la persona pidió esa acción sobre esos jugadores.
func asked(own, action string, names map[string]string) bool {
	pattern, ok := onPlayers[action]
	if !ok {
		return false
	}
	for key, name := range names {
		if ourWords.MatchString(name) || commonNames.MatchString(name) {
			return false
		}
		pattern = strings.ReplaceAll(pattern, "{"+key+"}", regexp.QuoteMeta(strings.ToLower(name)))
	}
	return slices.ContainsFunc(sentences(own), request(pattern).MatchString)
}

// named indica si un texto lleva ese nombre entero.
func named(text, name string) bool {
	return regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_])` + regexp.QuoteMeta(name) + `(?:$|[^A-Za-z0-9_])`).MatchString(text)
}

// change son los verbos de cambiar un ajuste.
const change = `(?:pon|ponlo|ponla|ponle|poner|ponerlo|ponerla|cambia|cambiar|cambiame|sube|subir|baja|bajar|quita|quitar|activa|activar|desactiva|desactivar|enciende|encender|apaga|apagar|permite|permitir|deja|dejar|haz|hazlo|hacer|hacerlo|limita|limitar|oculta|ocultar|esconde|esconder|usa|usar) (?:.* )?`

func changing(what string) *regexp.Regexp { return request(change + `(?:` + what + `)`) }

// onServer son las acciones sin jugador que hay que pedir. Las que no están aquí (memoria, distancia de vista,
// guardar, encender, reiniciar) son las que arreglan problemas y se pueden proponer sin pedirlas; si son
// peligrosas, confirman igualmente.
var onServer = map[string]*regexp.Regexp{
	"say":              request(`(?:avisa|avisar|avisales|avisarles|anuncia|anunciar|diles|decirles)|(?:di|escribe|escribir|manda|mandar|pon|poner) .*(?:en el chat|por el chat|a todos|un anuncio|un aviso)`),
	"stop":             request(`(?:apagalo|apagarlo|cierralo|detenlo)|(?:apaga|apagar|cierra|cerrar|deten|detener|para|parar) (?:el|mi|este) (?:servidor|server|juego)`),
	"set_port":         changing(`puerto`),
	"time":             changing(`dia|noche|mediodia|medianoche|hora`),
	"weather":          changing(`lluvia|tormenta|sol|clima|despejado`),
	"difficulty":       changing(`dificultad|dificil|facil|pacifico`),
	"whitelist_toggle": changing(`lista blanca|whitelist`),
	"reinstall":        request(`reinstala|reinstalar|reinstalalo`),
	KindVersion:        request(`(?:actualiza|actualizar|actualizalo|sube|subir|subelo|pasa|pasar|cambia|cambiar) (?:.* )?(?:version|minecraft|\d+\.\d+(?:\.\d+)?)|(?:actualizalo|actualizarlo)|(?:la |una )?version (?:mas )?nueva`),
}

// onSettings es lo mismo para los ajustes. Los de rendimiento no están: son lo que arregla los tirones.
var onSettings = map[string]*regexp.Regexp{
	"motd":                changing(`motd|mensaje de bienvenida|mensaje del servidor|bienvenida|descripcion del servidor`),
	"difficulty":          onServer["difficulty"],
	"gamemode":            changing(modes + `|modo de juego`),
	"force-gamemode":      changing(modes + `|modo de juego`),
	"max-players":         changing(`maximo(?: de jugadores)?|limite de jugadores|cupo|plazas|para \d+ jugadores|a \d+ jugadores`),
	"pvp":                 changing(`pvp|peleas|peleen|se peguen|se maten`),
	"white-list":          onServer["whitelist_toggle"],
	"enforce-whitelist":   onServer["whitelist_toggle"],
	"spawn-protection":    changing(`spawn|punto de aparicion`),
	"player-idle-timeout": changing(`inactivos|inactividad|afk`),
	"allow-flight":        changing(`volar|vuelo|vuelen|fly`),
	"allow-nether":        changing(`nether`),
	"spawn-monsters":      changing(`monstruos|zombis|zombies|mobs`),
	"spawn-animals":       changing(`animales`),
	"spawn-npcs":          changing(`aldeanos`),
	"hide-online-players": changing(`conectados|quien esta conectado`),
}

// requested indica si la persona pidió algo que necesita pedirse. Lo que no está en la tabla no lo necesita.
func requested(table map[string]*regexp.Regexp, key, own string) bool {
	need := table[key]
	return need == nil || slices.ContainsFunc(sentences(own), need.MatchString)
}

var (
	installing = request(`(?:instala|instalar|instalame|pon|ponme|ponle|poner|anade|anadir|anademe|agrega|agregar|mete|usa|usar|descarga|descargar|busca)\b.*`)
	removing   = request(`(?:quita|quitar|quitame|borra|borrar|elimina|eliminar|desinstala|desinstalar|saca|sacar)\b.*`)
)

// asksFor indica si la persona pidió hacer eso con un contenido, llamándolo por su nombre.
func asksFor(own string, verb *regexp.Regexp, name string) bool {
	return slices.ContainsFunc(sentences(own), func(s string) bool { return verb.MatchString(s) && mentions(s, name) })
}

// mentions busca un nombre en una frase como palabras enteras, se escriba junto o separado.
func mentions(sentence, name string) bool {
	want := squash(name)
	words := strings.FieldsFunc(sentence, func(r rune) bool { return squash(string(r)) == "" })
	for i := range words {
		joined := ""
		for _, w := range words[i:min(len(words), i+6)] {
			if joined += w; joined == want && len(want) >= 3 {
				return true
			}
		}
	}
	return false
}

// squash deja solo las letras y las cifras de un texto.
func squash(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, plainWords(s))
}

// guards son plugins que protegen el servidor. Quitarlos puede dejar entrar a cualquiera con el nombre de
// otro o perder el registro de quién hizo qué: solo se propone si la persona dice cuál.
var guards = regexp.MustCompile(`(?i)auth|login|perm|protect|guard|grief|claim|land|anti|ban|vpn|2fa|totp|secur|whitelist|backup|spartan|vulcan|grim|matrix|log|bot|cheat|lwc|lock|residence|towny|chest|plot|region`)
