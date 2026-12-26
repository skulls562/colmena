package assistant

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/skulls562/colmena/internal/mc/versions"
)

// fact es algo que conviene saber al combinar software, plugins y mods. Es corto y va escrito aquí para
// que ni el modelo ni la guía dependan de Internet ni de la memoria de nadie.
type fact struct {
	// kinds son las clases de servidor a las que afecta; vacío, a todas.
	kinds []string
	text  string
}

var facts = []fact{
	{nil, "Un plugin y un mod son cosas distintas: los plugins (Bukkit, Spigot, Paper) los carga Paper, Purpur o Folia; los mods, un cargador (Fabric, Quilt, Forge o NeoForge). Uno no sirve en el otro."},
	{[]string{versions.KindPlugins}, "Con plugins, los jugadores entran con el Minecraft normal: no instalan nada. Es lo más fácil para jugar con amigos."},
	{[]string{versions.KindPlugins}, "Paper carga plugins de Bukkit, Spigot y Paper. Folia solo carga los que se hicieron para Folia. Purpur carga los de Paper."},
	{[]string{versions.KindPlugins}, "Paper ya trae spark para medir el rendimiento: no hace falta instalarlo."},
	{[]string{versions.KindPlugins}, "Dos plugins que hacen lo mismo se pisan: uno solo para permisos (LuckPerms), uno para órdenes básicas (EssentialsX) y uno para proteger terrenos."},
	{[]string{versions.KindPlugins}, "Vault no hace nada solo: conecta la economía y los permisos de otros plugins. VaultUnlocked es su versión mantenida."},
	{[]string{versions.KindMods}, "Fabric y Quilt no cargan plugins de Bukkit ni mods de Forge. Quilt carga la mayoría de los de Fabric; Fabric no carga los de Quilt."},
	{[]string{versions.KindMods}, "Forge y NeoForge son distintos desde Minecraft 1.20.2: un mod debe decir que es para el que se usa."},
	{[]string{versions.KindMods}, "Casi todos los mods de Fabric necesitan Fabric API. Colmena instala solas las dependencias obligatorias."},
	{[]string{versions.KindMods}, "Los mods que añaden bloques, objetos o criaturas hacen falta en el servidor y en el juego de cada jugador, con la misma versión. Los que solo mejoran el rendimiento del servidor (Lithium, Krypton, FerriteCore, C2ME) no los necesita quien juega."},
	{[]string{versions.KindMods}, "Son solo para el cliente, y en un servidor no hacen nada o impiden que arranque: Sodium, Iris, OptiFine, minimapas como Xaero's, Mod Menu, Dynamic FPS y los de interfaz o sonido."},
	{[]string{versions.KindMods}, "Mezclar muchos mods sueltos falla a menudo por versiones. Un modpack ya viene probado: si se quieren más de unos 30 mods, es mejor partir de uno."},
	{[]string{versions.KindVanilla}, "Vanilla no admite plugins ni mods. Para tenerlos hace falta otro servidor: Paper con plugins o Fabric con mods."},
	{nil, "El Java lo decide la versión de Minecraft: 26.1 o posterior usa Java 25; de 1.20.5 a 1.21.11, Java 21; de 1.18 a 1.20.4, Java 17; 1.17, Java 16; 1.16 o anterior, Java 8. Colmena descarga el que toca."},
	{nil, "La versión más nueva de Minecraft suele tener menos plugins y mods listos que la anterior."},
	{nil, "Un mundo no se puede abrir con una versión de Minecraft más vieja que la que lo guardó."},
	{nil, "«Can't keep up» quiere decir que el servidor va lento. Ayuda bajar view-distance y simulation-distance, generar el mundo antes con Chunky y quitar lo que más gasta."},
	{nil, "Más memoria no arregla la lentitud si no falta memoria; de más, las pausas de Java se alargan. Suelen bastar 3 GB con plugins y 6 GB con mods, y algo más con muchos jugadores."},
	{nil, "UnsupportedClassVersionError es Java demasiado viejo; NoClassDefFoundError o ClassNotFoundException con net/minecraft/client, un mod solo de cliente; NoSuchMethodError o NoSuchFieldError, un plugin o mod de otra versión."},
	{nil, "Con la lista blanca encendida y vacía no entra nadie. Con online-mode=false cualquiera puede entrar con el nombre de otro."},
	{nil, "Para jugadores de Bedrock (consolas, móvil) en un servidor Java hacen falta Geyser y Floodgate."},
}

// factsFor son los que importan a una clase de servidor; vacía, todos.
func factsFor(kind string) []string {
	out := []string{}
	for _, f := range facts {
		if kind == "" || len(f.kinds) == 0 || slices.Contains(f.kinds, kind) {
			out = append(out, f.text)
		}
	}
	return out
}

// Estilos de juego de la guía.
const (
	StyleSurvival  = "survival"
	StyleCreative  = "creative"
	StyleMinigames = "minigames"
	StyleTechnical = "technical"
	StyleAdventure = "adventure"
)

// pick es algo que la guía propone sin preguntar a ningún modelo. slug es su nombre corto en Modrinth;
// existe de verdad (comprobado el 24-dic-2026), y al proponerlo se vuelve a mirar si sirve.
type pick struct{ slug, code, why string }

var recipes = map[string]map[string][]pick{
	versions.KindPlugins: {
		StyleSurvival: {
			{"essentialsx", "recipe.essentialsx", "Órdenes básicas: /home, /tpa, /spawn, avisos y economía sencilla."},
			{"luckperms", "recipe.luckperms", "Decide qué puede hacer cada jugador sin darle operador."},
			{"coreprotect", "recipe.coreprotect", "Registra quién pone y rompe cada bloque y deja deshacer destrozos."},
			{"griefprevention", "recipe.griefprevention", "Cada jugador protege su terreno con una pala."},
			{"chunky", "recipe.chunky", "Genera el mundo por adelantado para que no vaya a tirones al explorar."},
		},
		StyleCreative: {
			{"worldedit", "recipe.worldedit_build", "Construir a lo grande: copiar, pegar y rellenar zonas."},
			{"worldguard", "recipe.worldguard_creative", "Protege zonas para que nadie las toque."},
			{"luckperms", "recipe.luckperms", "Decide qué puede hacer cada jugador sin darle operador."},
			{"coreprotect", "recipe.coreprotect", "Registra quién pone y rompe cada bloque y deja deshacer destrozos."},
		},
		StyleMinigames: {
			{"multiverse-core", "recipe.multiverse_core", "Varios mundos en un mismo servidor: uno por juego."},
			{"luckperms", "recipe.luckperms", "Decide qué puede hacer cada jugador sin darle operador."},
			{"worldguard", "recipe.worldguard_minigames", "Protege la sala de espera y pone reglas por zona."},
			{"worldedit", "recipe.worldedit_maps", "Para preparar los mapas."},
			{"decentholograms", "recipe.decentholograms", "Textos flotantes para guiar a los jugadores."},
		},
		StyleTechnical: {
			{"chunky", "recipe.chunky", "Genera el mundo por adelantado para que no vaya a tirones al explorar."},
			{"coreprotect", "recipe.coreprotect", "Registra quién pone y rompe cada bloque y deja deshacer destrozos."},
			{"luckperms", "recipe.luckperms", "Decide qué puede hacer cada jugador sin darle operador."},
		},
		StyleAdventure: {
			{"essentialsx", "recipe.essentialsx", "Órdenes básicas: /home, /tpa, /spawn, avisos y economía sencilla."},
			{"luckperms", "recipe.luckperms", "Decide qué puede hacer cada jugador sin darle operador."},
			{"worldguard", "recipe.worldguard_adventure", "Protege pueblos y mazmorras y pone reglas por zona."},
			{"bluemap", "recipe.bluemap", "Un mapa del mundo en el navegador."},
		},
	},
	versions.KindMods: {
		StyleSurvival: {
			{"fabric-api", "recipe.fabric_api", "La base que piden casi todos los mods de Fabric."},
			{"lithium", "recipe.lithium", "El servidor va más ligero sin cambiar el juego."},
			{"ferrite-core", "recipe.ferrite_core", "Gasta menos memoria."},
			{"chunky", "recipe.chunky", "Genera el mundo por adelantado para que no vaya a tirones al explorar."},
		},
		StyleCreative: {
			{"fabric-api", "recipe.fabric_api", "La base que piden casi todos los mods de Fabric."},
			{"lithium", "recipe.lithium", "El servidor va más ligero sin cambiar el juego."},
			{"worldedit", "recipe.worldedit_build", "Construir a lo grande: copiar, pegar y rellenar zonas."},
		},
		StyleMinigames: {
			{"fabric-api", "recipe.fabric_api", "La base que piden casi todos los mods de Fabric."},
			{"lithium", "recipe.lithium", "El servidor va más ligero sin cambiar el juego."},
		},
		StyleTechnical: {
			{"fabric-api", "recipe.fabric_api", "La base que piden casi todos los mods de Fabric."},
			{"carpet", "recipe.carpet", "Herramientas para granjas y redstone: contadores, reglas y jugadores de prueba."},
			{"lithium", "recipe.lithium", "El servidor va más ligero sin cambiar el juego."},
			{"spark", "recipe.spark", "Dice qué está frenando el servidor."},
		},
		StyleAdventure: {
			{"fabric-api", "recipe.fabric_api", "La base que piden casi todos los mods de Fabric."},
			{"terralith", "recipe.terralith", "Paisajes nuevos sin que los jugadores instalen nada."},
			{"lithium", "recipe.lithium", "El servidor va más ligero sin cambiar el juego."},
			{"chunky", "recipe.chunky", "Genera el mundo por adelantado para que no vaya a tirones al explorar."},
		},
	},
}

// recipeFor es lo que se propone para una clase de servidor y un estilo. Con NeoForge o Forge se quita lo
// que solo existe para Fabric.
func recipeFor(software, style string) []pick {
	sw, _ := versions.Find(software)
	list := recipes[sw.Kind][style]
	if list == nil {
		list = recipes[sw.Kind][StyleSurvival]
	}
	if software == versions.NeoForge || software == versions.Forge {
		list = slices.DeleteFunc(slices.Clone(list), func(p pick) bool { return p.slug == "fabric-api" || p.slug == "carpet" })
	}
	return list
}

// ramFor calcula la memoria del juego en MB: lo normal para su clase, un poco más por cada jugador y por
// cada mod, y sin pasar de lo que cabe en este equipo (0 si no se sabe).
func ramFor(kind string, players, contents, hostMB int) (mb int, note string) {
	mb, _, _, note = ramPlan(kind, players, contents, hostMB)
	return mb, note
}

func ramPlan(kind string, players, contents, hostMB int) (mb, want, room int, note string) {
	want = 2048
	switch kind {
	case versions.KindPlugins:
		want = 3072
	case versions.KindMods:
		want = 4096 + 40*contents
	}
	want += 100 * max(0, players-10)
	want = (want + 511) / 512 * 512
	if hostMB <= 0 {
		return want, want, 0, ""
	}
	room = max(1024, (hostMB*3/5*4/5)/512*512)
	if want > room {
		return room, want, room, fmt.Sprintf("Lo ideal serían %d MB, pero en este equipo caben %d MB sin ahogarlo.", want, room)
	}
	return want, want, room, ""
}

func bullets(list []string) string {
	var b strings.Builder
	for _, x := range list {
		b.WriteString("- " + x + "\n")
	}
	return b.String()
}

func megabytes(n int) string {
	if n <= 0 {
		return "no se sabe"
	}
	return strconv.Itoa(n) + " MB"
}
