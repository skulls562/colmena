package loan

import (
	"bytes"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/safepath"
)

// Kind es por qué un archivo que manda otra persona espera a que alguien lo apruebe. Vacío: son datos y pasa.
type Kind string

// Motivos.
const (
	KindData    Kind = ""
	KindProgram Kind = "program" // se ejecuta: un plugin, un mod, una biblioteca, un programa
	KindScript  Kind = "script"  // instrucciones que ejecuta el servidor o un plugin
	KindControl Kind = "control" // decide quién manda en el juego o qué se ejecuta
	KindSecret  Kind = "secret"  // ajustes que se prestaron sin sus claves: ponerlos encima las borraría
	KindUnknown Kind = "unknown" // no se sabe qué es
)

// La regla es al revés que en un antivirus: solo pasa lo que se sabe que son datos. Lo que no está en dataExt espera.
var (
	programExt = []string{".jar", ".class", ".exe", ".dll", ".so", ".dylib", ".jnilib", ".com", ".msi", ".war", ".node", ".wasm", ".dex", ".pyc"}
	scriptExt  = []string{".sh", ".bat", ".cmd", ".ps1", ".vbs", ".py", ".js", ".mjs", ".cjs", ".ts", ".lua", ".sk", ".zs", ".groovy", ".kts", ".kt",
		".java", ".rb", ".pl", ".php", ".command", ".desktop", ".lnk", ".url", ".reg", ".jsh", ".gradle", ".ms"}
	// Los .mv.db de H2 no son solo datos: pueden llevar código Java que se ejecuta al abrirlos.
	h2Ext   = []string{".mv.db", ".h2.db", ".trace.db"}
	dataExt = []string{
		// el mundo
		".mca", ".mcr", ".mcc", ".linear", ".dat", ".dat_old", ".dat_new", ".nbt", ".snbt", ".schem", ".schematic", ".litematic", ".lock", ".mcfunction", ".mcmeta",
		// ajustes y registros
		".json", ".json5", ".yml", ".yaml", ".toml", ".properties", ".cfg", ".conf", ".ini", ".txt", ".md", ".lang", ".csv", ".tsv", ".log", ".bak",
		// bases de datos sin código
		".db", ".sqlite", ".sqlite3", ".db-wal", ".db-shm", ".db-journal",
		// imágenes y sonido
		".png", ".jpg", ".jpeg", ".gif", ".webp", ".ogg",
	}
	// controls son los ajustes que deciden quién manda o qué se arranca: el restart-script de Spigot ejecuta un programa, y
	// Minecraft convierte al arrancar las listas de antes (ops.txt) en las de ahora.
	controls = []string{"ops.json", "whitelist.json", "ops.txt", "white-list.txt", "permissions.yml", "bukkit.yml", "spigot.yml", "commands.yml", "paper.yml", "config/paper-global.yml", "velocity.toml"}

	// code son los principios de un archivo que delatan un programa, se llame como se llame: zip y jar, Windows, Linux,
	// macOS, clase de Java, objeto de Java guardado (al leerlo puede ejecutar código), guion, WebAssembly y Android.
	code = [][]byte{
		[]byte("PK\x03\x04"), []byte("PK\x05\x06"), []byte("MZ"), []byte("\x7fELF"), {0xca, 0xfe, 0xba, 0xbe}, {0xfe, 0xed, 0xfa, 0xce}, {0xfe, 0xed, 0xfa, 0xcf},
		{0xce, 0xfa, 0xed, 0xfe}, {0xcf, 0xfa, 0xed, 0xfe}, {0xac, 0xed, 0x00, 0x05}, []byte("#!"), []byte("\x00asm"), []byte("dex\n"),
	}
)

// headSize es lo que hace falta del principio de un archivo para reconocerlo.
const headSize = 16

// unfolded son las letras que los discos de Mac leen como varias corrientes: «conﬁg» es config.
var unfolded = strings.NewReplacer("ß", "ss", "ﬀ", "ff", "ﬁ", "fi", "ﬂ", "fl", "ﬃ", "ffi", "ﬄ", "ffl", "ﬅ", "st", "ﬆ", "st")

// fold iguala los nombres que Windows o macOS confunden.
func fold(name string) string { return unfolded.Replace(strings.ToLower(strings.ToUpper(name))) }

// remade dice si es un archivo que el juego rehace y que no se toma de nadie: usercache.json dice qué cuenta es cada nombre, y
// con uno ajeno nombrar operador a alguien nombraría a otro.
func remade(name string) bool { return fold(name) == "usercache.json" }

// kindOf dice qué es un archivo por su nombre y su principio.
func kindOf(name string, head []byte) Kind {
	name = fold(name)
	ext := path.Ext(name)
	hasSuffix := func(suffix string) bool { return strings.HasSuffix(name, suffix) }
	switch {
	case slices.Contains(controls, name):
		return KindControl
	case slices.Contains(programExt, ext) || slices.ContainsFunc(h2Ext, hasSuffix):
		return KindProgram
	case slices.Contains(scriptExt, ext):
		return KindScript
	case bytes.HasPrefix(head, []byte("#!")):
		return KindScript
	case slices.ContainsFunc(code, func(start []byte) bool { return bytes.HasPrefix(head, start) }):
		return KindProgram
	case slices.Contains(dataExt, ext) || path.Base(name) == "level.dat_old":
		return KindData
	}
	return KindUnknown
}

// usable dice si un nombre puede ir de una Colmena a otra: que signifique lo mismo en todos los sistemas y no toque nada
// de lo que cada una se instala.
func usable(name string) bool {
	clean, err := safepath.Clean(name)
	first, _, _ := strings.Cut(name, "/")
	switch {
	case err != nil || clean != name || name == ".":
		return false
	case strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(unicode.Cf, r) }): // invisibles: hay discos que no los cuentan
		return false
	case strings.Contains(first, "~"): // nombres cortos de Windows, como COLMEN~1
		return false
	case fold(first) == fold(files.Private):
		return false
	case fold(name) == props.FileName && name != props.FileName:
		return false
	}
	return backup.Travels(name) && !backup.SecretFile(name)
}
