// Package mapa dibuja el mapa cenital de un mundo de Minecraft a partir de sus archivos region (Anvil).
// Esos archivos no son de fiar (hay mundos subidos): todo se lee por os.Root, sin seguir enlaces, con
// topes de tamaño, de descompresión y de tiempo.
package mapa

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"math/bits"
	"os"
	"path"
	"slices"

	"github.com/skulls562/colmena/internal/archive"
)

// Tamaño del mapa: un píxel por bloque.
const (
	Width  = 512
	Height = 288

	sectorSize = 4096
	// maxChunk y maxTotal son lo más que se descomprime, de un trozo y en todo el mapa.
	maxChunk = 8 << 20
	maxTotal = 768 << 20
	// minCover es lo menos que se enseña, un trozo; por debajo de lowCover la ventana del punto de
	// aparición se da por vacía y se busca dónde está el terreno.
	minCover = 16 * 16
	lowCover = Width * Height / 4
	// maxRegions acota los archivos que se miran para buscar el terreno.
	maxRegions = 64
	// spanUntil es la última DataVersion (20w16a) con índices a caballo entre dos long.
	spanUntil = 2529
	maxWater  = 24
)

// ErrEmpty indica que no hay terreno que enseñar alrededor del punto de aparición.
var ErrEmpty = errors.New("no hay terreno que dibujar")

type canvas struct {
	img     *image.RGBA
	height  []int16
	depth   []uint8
	done    int
	palette map[string]color.RGBA
	// x0 y z0 son el bloque de la esquina noroeste.
	x0, z0 int
	buf    bytes.Buffer
	total  int
}

// Render dibuja en PNG el mundo normal de la carpeta world, centrado en el punto de aparición.
// palette, si se da, cambia el color de los bloques que nombre.
func Render(ctx context.Context, root *os.Root, world string, palette map[string]color.RGBA) (out []byte, err error) {
	defer func() {
		if p := recover(); p != nil {
			out, err = nil, fmt.Errorf("mundo dañado: %v", p)
		}
	}()
	c := &canvas{palette: palette}
	sx, sz := c.spawn(root, world)
	dir, regions := regionDir(root, world)
	if dir == "" {
		return nil, ErrEmpty
	}
	if err := c.draw(ctx, root, dir, sx, sz); err != nil {
		return nil, err
	}
	// El terreno puede estar lejos del punto de aparición (o este no haberse podido leer).
	if c.done < lowCover {
		if x, z, ok := middle(root, dir, regions, sx, sz); ok {
			other := &canvas{total: c.total, palette: palette}
			if err := other.draw(ctx, root, dir, x, z); err != nil {
				return nil, err
			}
			if other.done > c.done {
				c = other
			}
		}
	}
	if c.done < minCover {
		return nil, ErrEmpty
	}
	c.shade()
	var b bytes.Buffer
	if err := png.Encode(&b, c.img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// draw pinta la ventana centrada en el bloque (x, z).
func (c *canvas) draw(ctx context.Context, root *os.Root, dir string, x, z int) error {
	c.img = image.NewRGBA(image.Rect(0, 0, Width, Height))
	c.height, c.depth = make([]int16, Width*Height), make([]uint8, Width*Height)
	c.x0, c.z0 = x-Width/2, z-Height/2
	for rz := c.z0 >> 9; rz <= (c.z0+Height-1)>>9; rz++ {
		for rx := c.x0 >> 9; rx <= (c.x0+Width-1)>>9; rx++ {
			if err := c.region(ctx, root, path.Join(dir, fmt.Sprintf("r.%d.%d.mca", rx, rz)), rx, rz); err != nil {
				return err
			}
		}
	}
	return nil
}

type regionPos struct{ x, z int }

// regionDir es la carpeta del mundo normal que tiene archivos region, y cuáles. Según la versión es una
// u otra, y la que no se usa puede haber quedado vacía.
func regionDir(root *os.Root, world string) (string, []regionPos) {
	for _, dir := range []string{path.Join(world, "dimensions/minecraft/overworld/region"), path.Join(world, "region")} {
		if !plainDir(root, dir) {
			continue
		}
		items, err := archive.ReadDir(root, dir)
		if err != nil {
			continue
		}
		var out []regionPos
		for _, item := range items {
			var p regionPos
			_, err := fmt.Sscanf(item.Name(), "r.%d.%d.mca", &p.x, &p.z)
			if err == nil && item.Mode().IsRegular() && item.Name() == fmt.Sprintf("r.%d.%d.mca", p.x, p.z) &&
				max(p.x, -p.x, p.z, -p.z) < 60_000 {
				out = append(out, p)
			}
		}
		if len(out) > 0 {
			return dir, out
		}
	}
	return "", nil
}

// middle es el bloque central (la mediana) de los trozos que existen en las regiones más cercanas a (x, z).
func middle(root *os.Root, dir string, regions []regionPos, x, z int) (int, int, bool) {
	far := func(p regionPos) int { return max(abs(p.x*512+256-x), abs(p.z*512+256-z)) }
	slices.SortFunc(regions, func(a, b regionPos) int { return cmp.Compare(far(a), far(b)) })
	var xs, zs, anyX, anyZ []int
	for _, p := range regions[:min(len(regions), maxRegions)] {
		f, _, err := open(root, path.Join(dir, fmt.Sprintf("r.%d.%d.mca", p.x, p.z)))
		if err != nil {
			continue
		}
		var table [sectorSize]byte
		_, err = f.ReadAt(table[:], 0)
		f.Close()
		if err != nil {
			continue
		}
		for i := range 1024 {
			// Un trozo a medio generar, sin bloques, ocupa un solo sector.
			if size := table[4*i+3]; size > 0 {
				cx, cz := p.x*32+i%32, p.z*32+i/32
				anyX, anyZ = append(anyX, cx), append(anyZ, cz)
				if size > 1 {
					xs, zs = append(xs, cx), append(zs, cz)
				}
			}
		}
	}
	if len(xs) == 0 {
		xs, zs = anyX, anyZ
	}
	if len(xs) == 0 {
		return 0, 0, false
	}
	slices.Sort(xs)
	slices.Sort(zs)
	return xs[len(xs)/2]*16 + 8, zs[len(zs)/2]*16 + 8, true
}

func abs(n int) int { return max(n, -n) }

// plainDir indica que es una carpeta y que ningún tramo de la ruta es un enlace.
func plainDir(root *os.Root, name string) bool {
	for p := name; p != "."; p = path.Dir(p) {
		info, err := root.Lstat(p)
		if err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

func open(root *os.Root, name string) (*os.File, fs.FileInfo, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, archive.ErrNotRegular
	}
	return archive.OpenRegular(root, name)
}

// spawn lee el punto de aparición de level.dat; si no se puede, el origen.
func (c *canvas) spawn(root *os.Root, world string) (int, int) {
	f, _, err := open(root, path.Join(world, "level.dat"))
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	gz, err := gzip.NewReader(io.LimitReader(f, maxChunk))
	if err != nil {
		return 0, 0
	}
	doc, err := c.inflate(gz)
	if err != nil {
		return 0, 0
	}
	data, _ := doc["Data"].(compound)
	x, okx := data["SpawnX"].(int64)
	z, okz := data["SpawnZ"].(int64)
	if !okx || !okz { // desde la 1.21.9 va en Data/spawn/pos
		sp, _ := data["spawn"].(compound)
		switch pos := sp["pos"].(type) {
		case ints:
			if len(pos) == 12 {
				x = int64(int32(binary.BigEndian.Uint32(pos)))     //nolint:gosec // con signo
				z = int64(int32(binary.BigEndian.Uint32(pos[8:]))) //nolint:gosec // con signo
			}
		case []any:
			if len(pos) == 3 {
				x, _ = pos[0].(int64)
				z, _ = pos[2].(int64)
			}
		}
	}
	const edge = 30_000_000
	return int(max(-edge, min(edge, x))), int(max(-edge, min(edge, z)))
}

// inflate descomprime con tope y lee el NBT.
func (c *canvas) inflate(r io.Reader) (compound, error) {
	c.buf.Reset()
	n, err := c.buf.ReadFrom(io.LimitReader(r, maxChunk+1))
	c.total += int(n)
	if err != nil || n > maxChunk {
		return nil, errBad
	}
	return parse(c.buf.Bytes())
}

// region dibuja los trozos de un archivo que caen en el mapa. Uno que falte o esté dañado se salta.
func (c *canvas) region(ctx context.Context, root *os.Root, name string, rx, rz int) error {
	f, info, err := open(root, name)
	if err != nil {
		return nil
	}
	defer f.Close()
	var table [sectorSize]byte
	if _, err := f.ReadAt(table[:], 0); err != nil {
		return nil
	}
	for i := range 1024 {
		cx, cz := rx*32+i%32, rz*32+i/32
		if cx*16+15 < c.x0 || cx*16 >= c.x0+Width || cz*16+15 < c.z0 || cz*16 >= c.z0+Height {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if c.total > maxTotal {
			return errors.New("el mundo ocupa demasiado al descomprimirlo")
		}
		entry := binary.BigEndian.Uint32(table[4*i:])
		offset, size := int64(entry>>8)*sectorSize, int(entry&0xff)*sectorSize
		if offset < 2*sectorSize || size == 0 || offset >= info.Size() {
			continue
		}
		c.chunk(io.NewSectionReader(f, offset, int64(size)), size, cx, cz)
	}
	return nil
}

func (c *canvas) chunk(r io.Reader, size, cx, cz int) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return
	}
	length := int(binary.BigEndian.Uint32(head[:4])) - 1
	if length <= 0 || length > size-5 {
		return
	}
	var plain io.Reader = io.LimitReader(r, int64(length))
	var err error
	switch head[4] {
	case 1:
		plain, err = gzip.NewReader(plain)
	case 2:
		plain, err = zlib.NewReader(plain)
	case 3:
	default: // LZ4 o trozo aparte (.mcc): no se dibujan
		return
	}
	if err != nil {
		return
	}
	doc, err := c.inflate(plain)
	if err != nil {
		return
	}
	version, _ := doc["DataVersion"].(int64)
	if level, ok := doc["Level"].(compound); ok {
		doc = level
	}
	list, ok := doc["sections"].([]any)
	if !ok {
		list, _ = doc["Sections"].([]any)
	}
	c.columns(sections(list, version < spanUntil), cx*16-c.x0, cz*16-c.z0)
}

// section es un cubo de 16 de lado.
type section struct {
	y       int
	palette []string
	at      func(i int) int
}

func sections(list []any, spanning bool) []section {
	var out [256]*section
	for _, v := range list {
		m, _ := v.(compound)
		y, ok := m["Y"].(int64)
		if !ok || y < -128 || y > 127 {
			continue
		}
		s := &section{y: int(y)}
		var names []any
		var data longs
		if bs, ok := m["block_states"].(compound); ok { // 1.18 en adelante
			names, _ = bs["palette"].([]any)
			data, _ = bs["data"].(longs)
		} else if p, ok := m["Palette"].([]any); ok { // 1.13 a 1.17
			names, data = p, nil
			data, _ = m["BlockStates"].(longs)
		} else if old, ok := m["Blocks"].([]byte); ok && len(old) == 4096 { // antes de la 1.13
			for id := range 256 {
				s.palette = append(s.palette, legacy[byte(id)])
			}
			s.at = func(i int) int { return int(old[i]) }
			out[s.y+128] = s
			continue
		}
		if len(names) == 0 || len(names) > 4096 {
			continue
		}
		for _, n := range names {
			b, _ := n.(compound)
			name, _ := b["Name"].(string)
			s.palette = append(s.palette, name)
		}
		s.at = indexer(data, len(names), spanning)
		out[s.y+128] = s
	}
	var sorted []section
	for i := len(out) - 1; i >= 0; i-- {
		if out[i] != nil {
			sorted = append(sorted, *out[i])
		}
	}
	return sorted
}

// indexer lee el número de la paleta de cada bloque, empaquetado en long.
func indexer(data longs, palette int, spanning bool) func(int) int {
	width := max(4, bits.Len(uint(palette-1))) //nolint:gosec // palette es positivo
	mask := uint64(1)<<width - 1
	word := func(i int) uint64 {
		if 8*i+8 > len(data) {
			return 0
		}
		return binary.BigEndian.Uint64(data[8*i:])
	}
	return func(i int) int {
		var v uint64
		if spanning {
			bit := i * width
			v = word(bit/64) >> (bit % 64)
			if bit%64+width > 64 {
				v |= word(bit/64+1) << (64 - bit%64)
			}
		} else {
			per := 64 / width
			v = word(i/per) >> (i % per * width)
		}
		return int(v & mask) //nolint:gosec // cabe en 12 bits
	}
}

// columns pinta las 16×16 columnas de un trozo cuyo primer bloque cae en el píxel (px, pz).
func (c *canvas) columns(list []section, px, pz int) {
	type info struct {
		c     color.RGBA
		solid bool
		water bool
	}
	colors := make([][]info, len(list))
	for i, s := range list {
		colors[i] = make([]info, len(s.palette))
		for j, n := range s.palette {
			col, wet, ok := colorOf(n, c.palette)
			colors[i][j] = info{col, ok, wet}
		}
	}
	for z := range 16 {
		for x := range 16 {
			ix, iz := px+x, pz+z
			if ix < 0 || iz < 0 || ix >= Width || iz >= Height {
				continue
			}
			var top color.RGBA
			height, water, found, wetTop := 0, 0, false, false
		column:
			for i, s := range list {
				for y := 15; y >= 0; y-- {
					n := s.at(y<<8 | z<<4 | x)
					if n >= len(colors[i]) || !colors[i][n].solid {
						continue
					}
					b := colors[i][n]
					if !found {
						top, height, found, wetTop = b.c, s.y*16+y, true, b.water
					}
					if !wetTop || !b.water || water >= maxWater {
						break column
					}
					water++
				}
			}
			if !found {
				continue
			}
			k := iz*Width + ix
			c.img.SetRGBA(ix, iz, top)
			c.height[k] = int16(height) //nolint:gosec // entre -2048 y 2047
			c.depth[k] = uint8(water)   //nolint:gosec // como mucho maxWater
			c.done++
		}
	}
}

// shade sombrea por el desnivel con el vecino del norte, la altura y la profundidad del agua.
func (c *canvas) shade() {
	for z := range Height {
		for x := range Width {
			k := z*Width + x
			col := c.img.RGBAAt(x, z)
			if col.A == 0 {
				c.img.SetRGBA(x, z, cVoid)
				continue
			}
			factor := 100
			if c.depth[k] > 0 {
				factor = 112 - 2*int(c.depth[k])
			} else {
				if z > 0 && c.img.RGBAAt(x, z-1) != cVoid {
					switch d := c.height[k] - c.height[k-Width]; {
					case d > 0:
						factor = 118
					case d < 0:
						factor = 82
					}
				}
				factor += max(-12, min(18, (int(c.height[k])-64)/4))
			}
			scale := func(v uint8) uint8 { return uint8(min(255, int(v)*factor/100)) } //nolint:gosec // acotado
			c.img.SetRGBA(x, z, color.RGBA{scale(col.R), scale(col.G), scale(col.B), 255})
		}
	}
}
