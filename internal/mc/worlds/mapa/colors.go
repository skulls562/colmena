package mapa

import (
	"image/color"
	"slices"
	"strings"
)

// Paleta propia: colores planos elegidos a mano, sin texturas de Mojang.
var (
	cGrass = rgb(104, 159, 56)
	cWater = rgb(52, 119, 189)
	cStone = rgb(128, 128, 126)
	cWood  = rgb(150, 111, 65)
	cSand  = rgb(219, 205, 148)
	cOther = rgb(146, 134, 118)
	cVoid  = rgb(30, 29, 28)
)

func rgb(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }

// rules se miran en orden: la primera que aparezca en el nombre manda.
var rules = []struct {
	part string
	c    color.RGBA
}{
	{"water", cWater}, {"seagrass", cWater}, {"kelp", cWater}, {"bubble_column", cWater},
	{"lava", rgb(226, 108, 24)}, {"magma", rgb(150, 70, 30)},
	{"cherry_leaves", rgb(231, 160, 190)}, {"spruce_leaves", rgb(56, 92, 60)}, {"leaves", rgb(66, 118, 44)},
	{"grass_block", cGrass}, {"moss", rgb(92, 130, 48)}, {"podzol", rgb(112, 80, 42)}, {"mycelium", rgb(122, 100, 112)},
	{"red_sandstone", rgb(181, 98, 40)}, {"red_sand", rgb(190, 104, 42)}, {"sand", cSand},
	{"snow", rgb(240, 246, 250)}, {"ice", rgb(160, 196, 240)},
	{"dirt", rgb(134, 96, 67)}, {"farmland", rgb(110, 76, 48)}, {"path", rgb(170, 140, 90)}, {"mud", rgb(72, 66, 68)},
	{"clay", rgb(158, 164, 176)}, {"gravel", rgb(140, 132, 128)}, {"terracotta", rgb(160, 92, 66)},
	{"mangrove", rgb(120, 56, 48)}, {"dark_oak", rgb(70, 46, 24)}, {"spruce", rgb(106, 78, 46)}, {"birch", rgb(196, 176, 122)},
	{"planks", cWood}, {"_log", cWood}, {"_wood", cWood}, {"_stairs", cWood}, {"_slab", cWood},
	{"netherrack", rgb(112, 46, 46)}, {"end_stone", rgb(220, 222, 164)}, {"obsidian", rgb(28, 20, 44)},
	{"deepslate", rgb(80, 80, 84)}, {"tuff", rgb(108, 110, 102)}, {"granite", rgb(150, 108, 90)},
	{"diorite", rgb(190, 190, 192)}, {"andesite", rgb(136, 136, 138)}, {"calcite", rgb(224, 224, 220)},
	{"stone", cStone}, {"bedrock", rgb(70, 70, 70)}, {"brick", rgb(152, 92, 76)},
}

var dyes = map[string]color.RGBA{
	"white": rgb(226, 230, 231), "light_gray": rgb(150, 150, 144), "gray": rgb(70, 76, 80), "black": rgb(26, 28, 32),
	"brown": rgb(116, 72, 40), "red": rgb(160, 40, 36), "orange": rgb(232, 112, 20), "yellow": rgb(242, 192, 40),
	"lime": rgb(108, 182, 28), "green": rgb(86, 108, 32), "cyan": rgb(22, 134, 146), "light_blue": rgb(52, 170, 214),
	"blue": rgb(50, 56, 150), "purple": rgb(120, 46, 170), "magenta": rgb(180, 66, 170), "pink": rgb(232, 130, 164),
}

// thin son cosas que no tapan el suelo: el mapa mira lo que hay debajo.
var thin = []string{"air", "cave_air", "void_air", "barrier", "light", "structure_void", "short_grass", "tall_grass", "grass",
	"fern", "large_fern", "dead_bush", "torch", "poppy", "dandelion", "allium", "azure_bluet", "oxeye_daisy", "cornflower"}

// colorOf devuelve el color de un bloque y si es agua; ok falso si es transparente para el mapa. palette
// son los colores que mandan sobre los propios.
func colorOf(name string, palette map[string]color.RGBA) (c color.RGBA, water, ok bool) {
	name = strings.TrimPrefix(name, "minecraft:")
	if name == "" || slices.Contains(thin, name) || strings.HasSuffix(name, "_tulip") {
		return c, false, false
	}
	own := ownColor(name)
	water = own == cWater
	key := name
	if water {
		key = "water"
	}
	if other, found := palette[key]; found {
		return other, water, true
	}
	return own, water, true
}

func ownColor(name string) color.RGBA {
	for _, kind := range []string{"_wool", "_concrete", "_concrete_powder", "_carpet", "_stained_glass", "_terracotta"} {
		if dye, ok := strings.CutSuffix(name, kind); ok {
			if c, ok := dyes[dye]; ok {
				return c
			}
		}
	}
	for _, r := range rules {
		if strings.Contains(name, r.part) {
			return r.c
		}
	}
	return cOther
}

// legacy traduce los números de bloque de antes de la 1.13; los que faltan salen grises.
var legacy = map[byte]string{
	0: "air", 1: "stone", 2: "grass_block", 3: "dirt", 4: "cobblestone", 5: "oak_planks", 7: "bedrock", 8: "water", 9: "water",
	10: "lava", 11: "lava", 12: "sand", 13: "gravel", 17: "oak_log", 18: "oak_leaves", 24: "sandstone", 31: "short_grass",
	37: "dandelion", 38: "poppy", 60: "farmland", 78: "snow", 79: "ice", 80: "snow_block", 82: "clay", 159: "terracotta",
	161: "oak_leaves", 162: "oak_log", 172: "terracotta", 174: "packed_ice",
}
