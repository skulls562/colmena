package planner

import (
	"fmt"
	"slices"

	"github.com/skulls562/colmena/internal/mc/versions"
)

// Estilos de juego de la guía.
const (
	StyleSurvival  = "survival"
	StyleCreative  = "creative"
	StyleMinigames = "minigames"
	StyleTechnical = "technical"
	StyleAdventure = "adventure"
)

// pick es algo que la guía propone. slug es su nombre corto en Modrinth;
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

// ramPlan calcula la memoria del juego en MB: lo normal para su clase, un poco más por cada jugador y por
// cada mod, y sin pasar de lo que cabe en este equipo (0 si no se sabe). want es lo ideal y room lo que cabe.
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
