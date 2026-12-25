package mapa

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func str(s string) []byte { return append(binary.BigEndian.AppendUint16(nil, uint16(len(s))), s...) }

func tag(kind byte, name string, payload ...[]byte) []byte {
	return append(append([]byte{kind}, str(name)...), bytes.Join(payload, nil)...)
}

func num(n uint32) []byte { return binary.BigEndian.AppendUint32(nil, n) }

// flatChunk es un trozo 1.18+ de un solo bloque.
func flatChunk(block string) []byte {
	end := []byte{0}
	palette := tag(9, "palette", []byte{10}, num(1), tag(8, "Name", str(block)), end)
	sec := bytes.Join([][]byte{tag(1, "Y", []byte{4}), tag(10, "block_states", palette, end), end}, nil)
	return tag(10, "", tag(3, "DataVersion", num(3700)), tag(9, "sections", []byte{10}, num(1), sec), end)
}

func pack(w func(io.Writer) io.WriteCloser, b []byte) []byte {
	var out bytes.Buffer
	z := w(&out)
	_, _ = z.Write(b)
	_ = z.Close()
	return out.Bytes()
}

// world escribe un mundo con los trozos (0..15, 0..8) de la región 0,0 iguales a chunk.
func world(t *testing.T, chunk []byte) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "world", "region"), 0o750); err != nil {
		t.Fatal(err)
	}
	level := tag(10, "", tag(10, "Data", tag(3, "SpawnX", num(256)), tag(3, "SpawnZ", num(144)), []byte{0}), []byte{0})
	packed := pack(func(w io.Writer) io.WriteCloser { return gzip.NewWriter(w) }, level)
	z := pack(func(w io.Writer) io.WriteCloser { return zlib.NewWriter(w) }, chunk)
	region := make([]byte, 3*sectorSize)
	for x := range 16 {
		for y := range 9 {
			copy(region[4*(y*32+x):], num(2<<8|1))
		}
	}
	copy(region[2*sectorSize:], append(num(uint32(len(z)+1)), append([]byte{2}, z...)...))
	for name, data := range map[string][]byte{"level.dat": packed, "region/r.0.0.mca": region} {
		if err := os.WriteFile(filepath.Join(dir, "world", name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRenderAndCache(t *testing.T) {
	dir := world(t, flatChunk("minecraft:sand"))
	s := New(context.Background(), slog.New(slog.DiscardHandler))
	q := Request{Dir: dir, World: "world"}
	if img, _, err := s.Get(q); err != nil || img != nil {
		t.Fatalf("la primera vez no debe esperar: %d bytes, %v", len(img), err)
	}
	s.Wait()
	data, _, err := s.Get(q)
	if err != nil || data == nil {
		t.Fatalf("sin mapa: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != Width || img.Bounds().Dy() != Height {
		t.Fatalf("imagen mala: %v", err)
	}
	r, g, b, _ := img.At(10, 10).RGBA()
	if r>>8 < 200 || g>>8 < 180 || b>>8 > 180 {
		t.Fatalf("color de arena inesperado: %d %d %d", r>>8, g>>8, b>>8)
	}
}

// Un mundo dañado o malicioso no rompe nada ni reserva memoria según lo que declare.
func TestRenderHostile(t *testing.T) {
	bomb := tag(10, "", tag(9, "sections", []byte{10}, num(1<<31-1)))
	for name, chunk := range map[string][]byte{"lista enorme": bomb, "enorme descomprimido": make([]byte, maxChunk+2), "basura": []byte("no es NBT")} {
		root, err := os.OpenRoot(world(t, chunk))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Render(context.Background(), root, "world", nil); !errors.Is(err, ErrEmpty) {
			t.Errorf("%s: %v", name, err)
		}
		root.Close()
	}
}

// Un mundo de 26.x recién creado: la carpeta region antigua está vacía y el terreno cae lejos del punto
// de aparición (o este no se sabe leer).
func TestRenderFarFromSpawn(t *testing.T) {
	dir := world(t, flatChunk("minecraft:sand"))
	modern := filepath.Join(dir, "world", "dimensions", "minecraft", "overworld", "region")
	if err := os.MkdirAll(modern, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "world", "region", "r.0.0.mca"), filepath.Join(modern, "r.-1.-2.mca")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	data, err := Render(context.Background(), root, "world", nil)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := img.At(Width/2, Height/2).RGBA(); r>>8 < 200 || g>>8 < 180 || b>>8 > 180 {
		t.Fatalf("el centro no es el terreno: %d %d %d", r>>8, g>>8, b>>8)
	}
}
