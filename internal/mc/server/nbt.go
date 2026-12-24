package server

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strconv"

	"github.com/skulls562/colmena/internal/archive"
)

// Topes al leer un archivo NBT: lo escribe el juego, pero cualquiera con acceso a los archivos
// puede cambiarlo.
const (
	maxNBT   = 16 << 20
	maxDepth = 64
)

// Tipos de etiqueta de NBT, el formato binario de Minecraft.
const (
	tagEnd = iota
	tagByte
	tagShort
	tagInt
	tagLong
	tagFloat
	tagDouble
	tagBytes
	tagString
	tagList
	tagCompound
	tagInts
	tagLongs
)

var errNBT = errors.New("NBT no válido")

// Sitios donde cada época de Minecraft guarda la semilla.
var seedPlaces = []struct {
	file string // dentro de la carpeta del mundo
	path []string
}{
	{"dimensions/minecraft/overworld/data/minecraft/world_gen_settings.dat", []string{"data", "seed"}}, // Paper 26
	{"data/minecraft/world_gen_settings.dat", []string{"data", "seed"}},                                // 26.1 en adelante
	{"level.dat", []string{"Data", "WorldGenSettings", "seed"}},                                        // 1.16 a 1.21
	{"level.dat", []string{"Data", "RandomSeed"}},                                                      // hasta 1.15
}

// worldSeed lee la semilla de los archivos del mundo.
func worldSeed(root *os.Root, level string) (string, bool) {
	for _, place := range seedPlaces {
		if n, err := readLong(root, level+"/"+place.file, place.path); err == nil {
			return strconv.FormatInt(n, 10), true
		}
	}
	return "", false
}

// readLong busca un entero largo en un archivo NBT comprimido.
func readLong(root *os.Root, name string, path []string) (int64, error) {
	f, info, err := archive.OpenRegular(root, name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if info.Size() > maxNBT {
		return 0, errNBT
	}
	gz, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return 0, err
	}
	r := &nbt{bufio.NewReader(io.LimitReader(gz, maxNBT))}
	kind, err := r.ReadByte()
	if err != nil {
		return 0, err
	}
	if _, err := r.text(); err != nil || kind != tagCompound { // el nombre de la raíz va vacío
		return 0, errNBT
	}
	return r.long(path)
}

type nbt struct{ *bufio.Reader }

func (r *nbt) number(size int) (int64, error) {
	var b [8]byte
	if _, err := io.ReadFull(r, b[8-size:]); err != nil {
		return 0, err
	}
	n := int64(binary.BigEndian.Uint64(b[:])) //nolint:gosec // se conserva el patrón de bits
	return n << (64 - 8*size) >> (64 - 8*size), nil
}

func (r *nbt) text() (string, error) {
	n, err := r.number(2)
	if err != nil {
		return "", err
	}
	b := make([]byte, uint16(n)) //nolint:gosec // la longitud no lleva signo
	_, err = io.ReadFull(r, b)
	return string(b), err
}

// long recorre un compuesto hasta encontrar la ruta pedida.
func (r *nbt) long(path []string) (int64, error) {
	for {
		kind, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		if kind == tagEnd {
			return 0, errNBT
		}
		name, err := r.text()
		if err != nil {
			return 0, err
		}
		switch {
		case name == path[0] && len(path) == 1 && kind == tagLong:
			return r.number(8)
		case name == path[0] && len(path) > 1 && kind == tagCompound:
			return r.long(path[1:])
		}
		if err := r.skip(kind, 0); err != nil {
			return 0, err
		}
	}
}

var fixedSizes = map[byte]int64{tagByte: 1, tagShort: 2, tagInt: 4, tagLong: 8, tagFloat: 4, tagDouble: 8}

func (r *nbt) skip(kind byte, depth int) error {
	if depth > maxDepth {
		return errNBT
	}
	if size, ok := fixedSizes[kind]; ok {
		return r.discard(size)
	}
	switch kind {
	case tagString:
		_, err := r.text()
		return err
	case tagBytes, tagInts, tagLongs:
		n, err := r.number(4)
		if err != nil || n < 0 {
			return errNBT
		}
		return r.discard(n * map[byte]int64{tagBytes: 1, tagInts: 4, tagLongs: 8}[kind])
	case tagList:
		return r.skipList(depth)
	case tagCompound:
		return r.skipCompound(depth)
	}
	return errNBT
}

func (r *nbt) skipList(depth int) error {
	kind, err := r.ReadByte()
	if err != nil {
		return err
	}
	n, err := r.number(4)
	if err != nil {
		return err
	}
	if n <= 0 || kind == tagEnd {
		return nil
	}
	if size, ok := fixedSizes[kind]; ok {
		return r.discard(n * size)
	}
	for range n { // cada elemento ocupa al menos un byte: el tope de lectura acota el bucle
		if err := r.skip(kind, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (r *nbt) skipCompound(depth int) error {
	for {
		kind, err := r.ReadByte()
		if err != nil || kind == tagEnd {
			return err
		}
		if _, err := r.text(); err != nil {
			return err
		}
		if err := r.skip(kind, depth+1); err != nil {
			return err
		}
	}
}

func (r *nbt) discard(n int64) error {
	_, err := io.CopyN(io.Discard, r, n)
	return err
}
