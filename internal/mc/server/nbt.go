package server

import (
	"os"
	"strconv"

	"github.com/skulls562/colmena/internal/mc/worlds/nbt"
)

// Sitios donde cada época de Minecraft guarda la semilla, dentro de la carpeta del mundo.
var seedPlaces = []struct {
	file  string
	paths []string
}{
	{"dimensions/minecraft/overworld/data/minecraft/world_gen_settings.dat", []string{"data/seed"}}, // Paper 26
	{"data/minecraft/world_gen_settings.dat", []string{"data/seed"}},                                // 26.1 en adelante
	{"level.dat", []string{"Data/WorldGenSettings/seed", "Data/RandomSeed"}},                        // 1.16 a 1.21 y hasta 1.15
}

// WorldSeed lee la semilla de los archivos del mundo level.
func WorldSeed(root *os.Root, level string) (string, bool) {
	for _, place := range seedPlaces {
		doc, err := nbt.Open(root, level+"/"+place.file, place.paths...)
		if err != nil {
			continue
		}
		for _, path := range place.paths {
			if n, ok := doc.Int(path); ok {
				return strconv.FormatInt(n, 10), true
			}
		}
	}
	return "", false
}
