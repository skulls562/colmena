package modpack

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/server"
)

// class dice qué hacer con un archivo de un modpack.
type class int

const (
	// keep se instala.
	keep class = iota
	// script es un programa o guion que alguien podría ejecutar: solo se deja si el usuario lo
	// confirma después de verlo, y Colmena nunca lo ejecuta.
	script
	// ignored no se instala: es de Colmena, del propio servidor o de quién puede entrar.
	ignored
	// settings es server.properties, del que solo se toman algunos ajustes del juego.
	settings
)

var scriptSuffixes = []string{
	".sh", ".bash", ".zsh", ".fish", ".command", ".run", ".bat", ".cmd", ".ps1", ".psm1", ".vbs", ".vbe", ".wsf", ".hta", ".exe", ".com",
	".msi", ".scr", ".pif", ".lnk", ".url", ".desktop", ".service", ".py", ".pl", ".reg", ".appimage", ".wsh", ".jse",
	// Java busca bibliotecas del sistema en la carpeta desde la que arranca.
	".dll", ".so", ".dylib", ".jnilib",
}

// owned son los elementos de la raíz que un modpack no puede traer. libraries, versions y .fabric
// tienen el código del propio servidor, y los .json, quién es operador y quién puede entrar.
var owned = []string{
	files.Private, server.LockFile, "colmena-log4j2.xml", "eula.txt", "libraries", "versions", ".fabric", ".quilt", ".mixin.out", "cache", "logs",
	"crash-reports", "ops.json", "ops.txt", "whitelist.json", "white-list.txt", "banned-players.json", "banned-ips.json", "banned-players.txt",
	"banned-ips.txt", "usercache.json", "fabric-server-launcher.properties", "quilt-server-launcher.properties", "user_jvm_args.txt",
	"modrinth.index.json", "manifest.json", "modlist.html",
}

// shortName son los nombres cortos que Windows inventa (LIBRAR~1): con uno se llegaría a una
// carpeta reservada sin nombrarla.
var shortName = regexp.MustCompile(`~\d`)

// misleading indica si un texto lleva marcas que cambian el orden en que se lee: haría que se viera
// una cosa y fuera otra.
func misleading(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Bidi_Control, r) })
}

// classify decide qué hacer con una ruta ya limpia, relativa a la instancia.
func classify(name string) class {
	lower := strings.ReplaceAll(strings.ToLower(name), "ſ", "s") // para macOS «opſ.json» es «ops.json»
	first, _, nested := strings.Cut(lower, "/")
	switch {
	case shortName.MatchString(name) || slices.Contains(owned, first) || misleading(name):
		return ignored
	case slices.Contains(scriptSuffixes, path.Ext(lower)) || !nested && path.Ext(lower) == ".js":
		return script
	case !nested && path.Ext(lower) == ".jar": // el servidor, un instalador o algo que se hace pasar por ellos
		return ignored
	case lower == props.FileName:
		return settings
	}
	return keep
}

// gameplay son los ajustes de server.properties que un modpack puede traer: cómo es el mundo. Los
// de red, acceso, administración y permisos son del dueño del servidor.
var gameplay = []string{
	"level-type", "level-seed", "generator-settings", "generate-structures", "max-world-size", "view-distance", "simulation-distance",
	"spawn-protection", "spawn-monsters", "spawn-animals", "spawn-npcs", "allow-flight", "allow-nether", "enable-command-block", "max-tick-time",
	"entity-broadcast-range-percentage", "initial-enabled-packs", "initial-disabled-packs", "pvp", "hardcore", "force-gamemode",
}
