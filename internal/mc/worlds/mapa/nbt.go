package mapa

import (
	"encoding/binary"
	"errors"
)

// El paquete nbt de al lado solo saca textos y números sueltos; un trozo de mundo lleva listas de
// compuestos y matrices, así que aquí va un lector sobre bytes ya descomprimidos (y por tanto acotados).

const (
	maxDepth = 64
	maxTags  = 200_000
)

var errBad = errors.New("NBT no válido")

// keep son los únicos nombres que se guardan; lo demás se recorre y se tira.
var keep = map[string]bool{
	"DataVersion": true, "Level": true, "sections": true, "Sections": true, "Y": true,
	"block_states": true, "palette": true, "data": true, "Palette": true, "BlockStates": true,
	"Blocks": true, "Name": true, "Data": true, "SpawnX": true, "SpawnZ": true, "spawn": true, "pos": true,
}

type compound = map[string]any

// longs e ints son matrices sin convertir, en big endian.
type (
	longs []byte
	ints  []byte
)

type reader struct {
	b    []byte
	tags int
}

func parse(b []byte) (compound, error) {
	r := &reader{b: b}
	head, err := r.take(3)
	if err != nil || head[0] != 10 {
		return nil, errBad
	}
	if _, err := r.take(int(binary.BigEndian.Uint16(head[1:]))); err != nil {
		return nil, err
	}
	v, err := r.value(10, 0, true)
	c, _ := v.(compound)
	return c, err
}

func (r *reader) take(n int) ([]byte, error) {
	if n < 0 || n > len(r.b) {
		return nil, errBad
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out, nil
}

func (r *reader) array(size int) ([]byte, error) {
	b, err := r.take(4)
	if err != nil {
		return nil, err
	}
	n := int(int32(binary.BigEndian.Uint32(b))) //nolint:gosec // con signo
	if n < 0 || n > len(r.b)/size {
		return nil, errBad
	}
	return r.take(n * size)
}

func (r *reader) text() (string, error) {
	b, err := r.take(2)
	if err != nil {
		return "", err
	}
	s, err := r.take(int(binary.BigEndian.Uint16(b)))
	return string(s), err
}

// value lee un valor; con store falso solo avanza.
func (r *reader) value(kind byte, depth int, store bool) (any, error) {
	if r.tags++; r.tags > maxTags || depth > maxDepth {
		return nil, errBad
	}
	switch kind {
	case 1, 2, 3, 4:
		b, err := r.take(1 << (kind - 1))
		if err != nil {
			return nil, err
		}
		n := int64(int8(b[0])) //nolint:gosec // con signo
		for _, x := range b[1:] {
			n = n<<8 | int64(x)
		}
		return n, nil
	case 5, 6:
		_, err := r.take(4 * int(kind-4))
		return nil, err
	case 7:
		b, err := r.array(1)
		return b, err
	case 8:
		s, err := r.text()
		return s, err
	case 9:
		return r.list(depth, store)
	case 10:
		var c compound
		if store {
			c = compound{}
		}
		for {
			b, err := r.take(1)
			if err != nil {
				return nil, err
			}
			if b[0] == 0 {
				return c, nil
			}
			name, err := r.text()
			if err != nil {
				return nil, err
			}
			wanted := store && keep[name]
			v, err := r.value(b[0], depth+1, wanted)
			if err != nil {
				return nil, err
			}
			if wanted {
				c[name] = v
			}
		}
	case 11:
		b, err := r.array(4)
		return ints(b), err
	case 12:
		b, err := r.array(8)
		return longs(b), err
	}
	return nil, errBad
}

func (r *reader) list(depth int, store bool) (any, error) {
	h, err := r.take(5)
	if err != nil {
		return nil, err
	}
	kind, n := h[0], int(int32(binary.BigEndian.Uint32(h[1:]))) //nolint:gosec // con signo
	if n <= 0 {
		return []any(nil), nil
	}
	if kind == 0 || n > len(r.b) {
		return nil, errBad
	}
	var out []any
	for range n {
		v, err := r.value(kind, depth+1, store)
		if err != nil {
			return nil, err
		}
		if store {
			out = append(out, v)
		}
	}
	return out, nil
}
