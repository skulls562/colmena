// Package nbt lee unos pocos valores de un archivo NBT, el formato binario de Minecraft. Lo escribe
// el juego, pero también llega en mundos subidos y cualquiera con acceso a los archivos puede
// cambiarlo: se lee de corrido, con topes de tamaño y de profundidad, y solo se guarda lo pedido.
package nbt

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/skulls562/colmena/internal/archive"
)

const (
	// maxPacked y maxPlain son lo más que ocupa un archivo, comprimido y sin comprimir.
	maxPacked = 16 << 20
	maxPlain  = 16 << 20
	// MaxDepth es la misma profundidad que admite Minecraft.
	MaxDepth = 512
	// MaxTags acota el número total de etiquetas que se leen de un archivo para que un NBT
	// pequeño y muy comprimido no consuma segundos de CPU.
	MaxTags = 100_000
	// maxText y maxItems acotan lo que se guarda de un texto y de una lista.
	maxText  = 1 << 10
	maxItems = 1000
)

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

// ErrInvalid indica que no es un NBT válido o que pasa de los topes.
var ErrInvalid = errors.New("NBT no válido")

// Doc son los valores pedidos que había, por su ruta («Data/Version/Name»).
type Doc map[string]any

// Has indica si estaba, sea del tipo que sea.
func (d Doc) Has(path string) bool { _, ok := d[path]; return ok }

// Int devuelve un número entero de cualquier tamaño.
func (d Doc) Int(path string) (int64, bool) { n, ok := d[path].(int64); return n, ok }

// Text devuelve un texto, vacío si no está.
func (d Doc) Text(path string) string { s, _ := d[path].(string); return s }

// List devuelve una lista de textos, nil si no está.
func (d Doc) List(path string) []string { l, _ := d[path].([]string); return l }

// Open lee un archivo comprimido dentro de root. Un nombre no puede salir de él.
func Open(root *os.Root, name string, want ...string) (Doc, error) {
	f, info, err := archive.OpenRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info.Size() > maxPacked {
		return nil, ErrInvalid
	}
	return Decode(f, want...)
}

// Decode lee un NBT comprimido con gzip hasta el final: así un archivo cortado no pasa por bueno.
func Decode(r io.Reader, want ...string) (Doc, error) {
	gz, err := gzip.NewReader(bufio.NewReader(r))
	if err != nil {
		return nil, ErrInvalid
	}
	defer gz.Close()
	d := &decoder{r: bufio.NewReader(io.LimitReader(gz, maxPlain)), want: want, doc: Doc{}}
	kind, err := d.r.ReadByte()
	if err != nil || kind != tagCompound {
		return nil, ErrInvalid
	}
	if err := d.skipText(); err != nil { // el nombre de la raíz va vacío
		return nil, ErrInvalid
	}
	if err := d.compound("", true, 0); err != nil {
		return nil, ErrInvalid
	}
	return d.doc, nil
}

type decoder struct {
	r    *bufio.Reader
	want []string
	doc  Doc
	tags int
}

func (d *decoder) step() error {
	if d.tags++; d.tags > MaxTags {
		return ErrInvalid
	}
	return nil
}

// wanted dice si una ruta se pidió y si puede llevar a otra pedida.
func (d *decoder) wanted(path string) (exact, inside bool) {
	for _, w := range d.want {
		exact = exact || w == path
		inside = inside || (len(w) > len(path) && w[len(path)] == '/' && strings.HasPrefix(w, path))
	}
	return exact, inside
}

// compound lee un compuesto. track indica que dentro puede haber algo pedido.
func (d *decoder) compound(path string, track bool, depth int) error {
	if depth > MaxDepth {
		return ErrInvalid
	}
	for {
		kind, err := d.r.ReadByte()
		if err != nil || kind == tagEnd {
			return err
		}
		if err := d.step(); err != nil {
			return err
		}
		if !track {
			if err := d.skipText(); err != nil {
				return err
			}
			if err := d.skip(kind, depth+1); err != nil {
				return err
			}
			continue
		}
		name, err := d.text()
		if err != nil {
			return err
		}
		child := name
		if path != "" {
			child = path + "/" + name
		}
		if err := d.value(kind, child, depth+1); err != nil {
			return err
		}
	}
}

// value lee una etiqueta con nombre y la guarda si se pidió.
func (d *decoder) value(kind byte, path string, depth int) error {
	exact, inside := d.wanted(path)
	if kind == tagCompound {
		if exact {
			d.doc[path] = struct{}{}
		}
		return d.compound(path, inside, depth)
	}
	if !exact {
		return d.skip(kind, depth)
	}
	switch kind {
	case tagByte, tagShort, tagInt, tagLong:
		n, err := d.number(int(fixed[kind]))
		d.doc[path] = n
		return err
	case tagString:
		s, err := d.text()
		d.doc[path] = s
		return err
	case tagList:
		return d.texts(path, depth)
	}
	return d.skip(kind, depth)
}

// texts lee una lista y, si es de textos, la guarda.
func (d *decoder) texts(path string, depth int) error {
	if depth > MaxDepth {
		return ErrInvalid
	}
	kind, n, err := d.listHead()
	if err != nil {
		return err
	}
	if kind != tagString {
		return d.items(kind, n, depth)
	}
	if n > int64(MaxTags-d.tags) {
		return ErrInvalid
	}
	list := []string{}
	for range n {
		if err := d.step(); err != nil {
			return err
		}
		s, err := d.text()
		if err != nil {
			return err
		}
		if len(list) < maxItems {
			list = append(list, s)
		}
	}
	d.doc[path] = list
	return nil
}

func (d *decoder) listHead() (kind byte, n int64, err error) {
	if kind, err = d.r.ReadByte(); err != nil {
		return 0, 0, err
	}
	if n, err = d.number(4); err != nil {
		return 0, 0, err
	}
	if kind == tagEnd && n > 0 {
		return 0, 0, ErrInvalid
	}
	return kind, max(0, n), nil
}

func (d *decoder) items(kind byte, n int64, depth int) error {
	if size, ok := fixed[kind]; ok {
		return d.discard(n * size)
	}
	if n > int64(MaxTags-d.tags) {
		return ErrInvalid
	}
	for range n { // cada elemento ocupa al menos un byte y también cuenta contra MaxTags
		if err := d.step(); err != nil {
			return err
		}
		if err := d.skip(kind, depth+1); err != nil {
			return err
		}
	}
	return nil
}

var fixed = map[byte]int64{tagByte: 1, tagShort: 2, tagInt: 4, tagLong: 8, tagFloat: 4, tagDouble: 8}

func (d *decoder) skip(kind byte, depth int) error {
	if depth > MaxDepth {
		return ErrInvalid
	}
	if size, ok := fixed[kind]; ok {
		return d.discard(size)
	}
	switch kind {
	case tagString:
		return d.skipText()
	case tagBytes, tagInts, tagLongs:
		n, err := d.number(4)
		if err != nil || n < 0 {
			return ErrInvalid
		}
		return d.discard(n * map[byte]int64{tagBytes: 1, tagInts: 4, tagLongs: 8}[kind])
	case tagList:
		inner, n, err := d.listHead()
		if err != nil {
			return err
		}
		return d.items(inner, n, depth)
	case tagCompound:
		return d.compound("", false, depth)
	}
	return ErrInvalid
}

func (d *decoder) number(size int) (int64, error) {
	var b [8]byte
	if _, err := io.ReadFull(d.r, b[8-size:]); err != nil {
		return 0, err
	}
	n := int64(binary.BigEndian.Uint64(b[:])) //nolint:gosec // se conserva el patrón de bits
	return n << (64 - 8*size) >> (64 - 8*size), nil
}

// text lee un texto y guarda como mucho maxText bytes.
func (d *decoder) text() (string, error) {
	n, err := d.number(2)
	if err != nil {
		return "", err
	}
	size := int(uint16(n)) //nolint:gosec // la longitud no lleva signo
	b := make([]byte, min(size, maxText))
	if _, err := io.ReadFull(d.r, b); err != nil {
		return "", err
	}
	return strings.ToValidUTF8(string(b), "?"), d.discard(int64(size - len(b)))
}

func (d *decoder) skipText() error {
	n, err := d.number(2)
	if err != nil {
		return err
	}
	return d.discard(int64(uint16(n))) //nolint:gosec // la longitud no lleva signo
}

func (d *decoder) discard(n int64) error {
	for n > 0 {
		chunk := int(min(n, 1<<20))
		k, err := d.r.Discard(chunk)
		n -= int64(k)
		if err != nil {
			return err
		}
	}
	return nil
}
