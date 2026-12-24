package assistant

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/mc/doctor"
)

const hiddenSecret = "[secreto]"

// rewrite cambia lo que encaja con una expresión.
type rewrite struct {
	re   *regexp.Regexp
	with string
}

// secrets son las formas conocidas de lo que no debe salir de este equipo. El orden importa: primero lo
// que tiene nombre, y al final lo que solo parece una clave por ser largo.
var secrets = []rewrite{
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`), hiddenSecret},
	{regexp.MustCompile(`(?i)https?://(?:\w+\.)?discord(?:app)?\.com/api/(?:v\d+/)?webhooks/\S+`), hiddenSecret},
	// Órdenes que llevan la contraseña de un jugador. Se tapa hasta el final de la línea.
	{regexp.MustCompile(`(?i)(/(?:\w+:)?(?:login|log|l|register|reg|changepassword|changepass|changepw|cp|unregister|unreg|2fa|totp|pin|authme|nlogin|email)\b)[^\n]+`), "${1} " + hiddenSecret},
	{regexp.MustCompile(`(?i)((?:executing|ran|running|command|cmd|typed|used|sent)\W{1,4}(?:login|l|register|reg|unregister|authme)\b)[^\n]+`), "${1} " + hiddenSecret},
	{regexp.MustCompile(`(?i)(\bchangep(?:assword|ass|w)\b)[^\n]+`), "${1} " + hiddenSecret},
	// Usuario y contraseña dentro de una dirección: jdbc:mysql://user:clave@host.
	{regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]{1,20}://)[^\s/@:]{1,100}:[^\s/@]{1,200}@`), "${1}" + hiddenSecret + "@"},
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`), "${1} " + hiddenSecret},
	// nombre=valor, nombre: valor, "nombre":"valor", --nombre valor.
	// De una contraseña se tapa hasta el final de la línea: puede llevar espacios, comas o comillas sin cerrar.
	{regexp.MustCompile(`(?i)([\w.-]{0,40}(?:pass|pwd|\bpw|secret|contrase(?:ñ|n)a|clave)[\w.-]{0,40}\\?["']?\s{0,3}[=:])[^\n]+`), "${1} " + hiddenSecret},
	{regexp.MustCompile(`(?i)([\w.-]{0,40}(?:licen[cs]e[ _-]?key|serial[ _-]?key|token|api[_-]?key|apikey|access[_-]?key|private[_-]?key|credential)[\w.-]{0,40}\\?["']?\s{0,3}[=:]\s{0,3})(?:\\?"[^"\n]{1,400}"?|'[^'\n]{1,400}'?|[^\s"',;]{1,400})`), "${1}" + hiddenSecret},
	{regexp.MustCompile(`(?i)(\bauthorization\\?["']?\s{0,3}[=:])[^\n]+`), "${1} " + hiddenSecret},
	{regexp.MustCompile(`(?i)([?&](?:key|auth|sig|sign|signature|access|code|session|pass|pwd)=)[^\s&"']+`), "${1}" + hiddenSecret},
	{regexp.MustCompile(`(?i)(\bidentified by\s+)[^\n]+`), "${1}" + hiddenSecret},
	{regexp.MustCompile("(?i)\\b((?:password|passwd|pass|pw|contrase(?:ñ|n)a|clave)\\s+)(?:'[^'\\n]{1,200}'|\"[^\"\\n]{1,200}\"|`[^`\\n]{1,200}`|«[^»\\n]{1,200}»)"), "${1}" + hiddenSecret},
	{regexp.MustCompile(`(?i)\b((?:password|passwd|pw)\s+)\S*\d\S*`), "${1}" + hiddenSecret},
	{regexp.MustCompile(`\b[A-Z0-9]{4,8}(?:-[A-Z0-9]{4,8}){3,}\b`), hiddenSecret}, // clave de licencia
	{regexp.MustCompile(`(?i)\b((?:password|contrase(?:ñ|n)a|token)\s+es\s+)\S{1,400}`), "${1}" + hiddenSecret},
	{regexp.MustCompile(`(?i)\b((?:password|token)\s+is\s+)\S*\d\S*`), "${1}" + hiddenSecret},
	// «la clave es bajar la distancia» es una frase; con una cifra dentro ya parece una clave.
	{regexp.MustCompile(`(?i)\b(clave\s+es\s+)\S*\d\S*`), "${1}" + hiddenSecret},
	{regexp.MustCompile(`(?i)(--?(?:password|token|accesstoken|secret|apikey|key)\s+)\S+`), "${1}" + hiddenSecret},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{4,}(?:\.[A-Za-z0-9_-]*)?`), hiddenSecret},
	{regexp.MustCompile(`\b(?:sk|pk|rk)[-_][A-Za-z0-9_-]{12,}|\bgh[pousr]_[A-Za-z0-9]{16,}|\bgithub_pat_\w{16,}|\bxox[abprs]-[A-Za-z0-9-]{8,}|\bAKIA[A-Z0-9]{12,}|\bAIza[\w-]{20,}`), hiddenSecret},
	{regexp.MustCompile(`\b[MNO][A-Za-z0-9_-]{22,}\.[A-Za-z0-9_-]{5,8}\.[A-Za-z0-9_-]{25,}`), hiddenSecret}, // bot de Discord
	{regexp.MustCompile(`\b[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,120}\.[A-Za-z]{2,12}\b`), "[correo]"},
	// Equipos: un nombre de DNS dinámico o de casa, o cualquiera con su puerto. Una clase de Java también
	// lleva puntos, pero no acaba en un puerto ni en una de estas zonas.
	{regexp.MustCompile(`(?i)\b(?:[a-z0-9-]+\.)+(?:duckdns\.org|ddns\.net|hopto\.org|zapto\.org|sytes\.net|no-ip\.\w{2,4}|dynu\.\w{2,4}|freeddns\.org|ts\.net|playit\.gg|ngrok\.\w{2,4}|ngrok-free\.app|lan|local|home\.arpa)\b(?::\d{1,5})?`), "[equipo]"},
	{regexp.MustCompile(`\b(?:[a-z0-9-]+\.)+[a-z]{2,12}:\d{2,5}\b`), "[equipo]"},
	{regexp.MustCompile(`\b[0-9a-fA-F]{8}-(?:[0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}\b`), "[id]"},
	{regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`), hiddenSecret},
}

// longToken es una tira larga de letras y cifras mezcladas. Una clase de Java también es larga, pero no
// mezcla mayúsculas, minúsculas y cifras sin puntos ni barras.
var longToken = regexp.MustCompile(`[A-Za-z0-9_+=-]{32,}`)

func looksRandom(s string) bool {
	return strings.ContainsFunc(s, unicode.IsDigit) && strings.ContainsFunc(s, unicode.IsLower) && strings.ContainsFunc(s, unicode.IsUpper)
}

// Rutas de una carpeta personal o del sistema. Se queda lo que sigue, que dice qué archivo es.
var (
	windowsHome = regexp.MustCompile(`(?i)\b[a-z]:[\\/]+(?:users|documents and settings|usuarios)[\\/]+[^\\/\n"'<>|:*?]{1,80}`)
	unixHome    = regexp.MustCompile(`/(?:home|Users)/[^/\s"'<>|:]{1,80}|/root\b`)
	// Una carpeta puede llevar espacios. Se tapa hasta la última barra.
	windowsPath = regexp.MustCompile(`(?:\b[A-Za-z]:|\\)\\+(?:[^\\/"'<>|:*?\n]{1,120}\\+)*|\b[A-Za-z]:/+(?:[^\\/"'<>|:*?\n]{1,120}/+)*`)
	unixPath    = regexp.MustCompile(`(^|[\s"'(=\[])/(?:var|opt|srv|mnt|media|etc|tmp|usr|data|private)/(?:[^/\s"'<>|:]{1,120}/)*`)
)

// redactor tapa lo que no debe salir de este equipo.
type redactor struct{ known *strings.Replacer }

// newRedactor prepara uno que además tapa unos valores y unas carpetas concretas.
func newRedactor(values, dirs []string) redactor {
	var pairs []string
	for _, dir := range dirs {
		if len(dir) < 4 { // «/» o «C:\» taparían todo
			continue
		}
		for _, form := range []string{dir, strings.ReplaceAll(dir, `\`, "/"), strings.ReplaceAll(dir, `\`, `\\`)} {
			pairs = append(pairs, form, "[servidor]")
		}
	}
	values = slices.Clone(values)
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) }) // uno puede contener a otro
	for _, v := range values {
		if len(v) >= 4 { // tapar «1» estropearía el texto sin esconder nada
			pairs = append(pairs, v, hiddenSecret)
		}
	}
	return redactor{strings.NewReplacer(pairs...)}
}

func (r redactor) hide(text string) string {
	if r.known != nil {
		text = r.known.Replace(text)
	}
	for _, x := range secrets {
		text = x.re.ReplaceAllString(text, x.with)
	}
	text = longToken.ReplaceAllStringFunc(text, func(s string) string {
		if looksRandom(s) {
			return hiddenSecret
		}
		return s
	})
	text = windowsHome.ReplaceAllString(text, "[carpeta]")
	text = unixHome.ReplaceAllString(text, "[carpeta]")
	text = windowsPath.ReplaceAllString(text, "[carpeta]/")
	text = unixPath.ReplaceAllString(text, "${1}[carpeta]/")
	return doctor.HideAddresses(text)
}

// tidyText deja un texto de varias líneas sin caracteres de control ni de los que cambian el sentido de
// lectura, y con un tope de letras.
func tidyText(s string, limit int) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "?")
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || unicode.IsPrint(r):
			return r
		case r == '\t':
			return ' '
		}
		return -1
	}, s)
	s = strings.TrimSpace(blankLines.ReplaceAllString(s, "\n\n"))
	if letters := []rune(s); len(letters) > limit {
		s = strings.TrimSpace(string(letters[:limit])) + "…"
	}
	return s
}

var (
	blankLines = regexp.MustCompile(`\n[ \n]*\n`)
	links      = regexp.MustCompile(`(?i)\b(?:https?|ftp|file|javascript|data):/*[^\s<>"')\]]+|\bwww\.[^\s<>"')\]]+|//[a-z0-9-]+\.[^\s<>"')\]]+`)
	// dotted es cualquier cosa con puntos por dentro: un sitio, un archivo o una clase de Java.
	dotted = regexp.MustCompile(`(?i)[a-z0-9-]+(?:\.[a-z0-9_$-]+)+(?:/[^\s<>"')\]]*)?`)
	// siteEnd son finales de sitio, y packages, los paquetes de Java que se les parecen (java.io).
	siteEnd  = regexp.MustCompile(`(?i)\.(?:com|net|org|io|gg|me|xyz|ru|su|tk|ml|ga|cf|gq|ly|co|dev|app|info|link|click|shop|site|online|store|biz|pro|top|club|fun|space|live|cloud|tech|host|cc|tv|to|sh|ws|es|mx|ar|cl|pe|eu|fr|de|uk|br|pt|it|nl|pl)(?:/.*)?$`)
	packages = regexp.MustCompile(`(?i)^(?:java|javax|jdk|sun)\.[^/]*$`)
	// known son los únicos sitios a los que puede enlazar una respuesta.
	known = []string{
		"modrinth.com", "hangar.papermc.io", "papermc.io", "docs.papermc.io", "purpurmc.org", "fabricmc.net", "quiltmc.org", "neoforged.net", "docs.neoforged.net",
		"files.minecraftforge.net", "minecraft.wiki", "curseforge.com", "www.curseforge.com", "adoptium.net", "aka.ms/minecrafteula", "minecraft.net", "www.minecraft.net",
	}
)

// unlink quita los enlaces a sitios desconocidos: a un modelo se le puede engañar para que recomiende una
// página, y quien lee se fía de lo que dice Colmena.
func unlink(s string) (string, bool) {
	removed := false
	s = links.ReplaceAllStringFunc(s, func(link string) string {
		rest, ok := strings.CutPrefix(strings.ToLower(link), "https://")
		if ok && slices.ContainsFunc(known, func(site string) bool { return rest == site || strings.HasPrefix(rest, site+"/") }) {
			return link
		}
		removed = true
		return "[enlace quitado]"
	})
	// Un sitio también se puede escribir sin «https://».
	s = dotted.ReplaceAllStringFunc(s, func(x string) string {
		low := strings.ToLower(x)
		if !siteEnd.MatchString(low) || packages.MatchString(low) || slices.ContainsFunc(known, func(site string) bool { return low == site || strings.HasPrefix(low, site+"/") }) {
			return x
		}
		removed = true
		return "[enlace quitado]"
	})
	return s, removed
}
