package mapa

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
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

// world escribe un mundo con los trozos (0..15, 0..8) de la región 0,0 iguales a chunk, cada uno en su sector.
func world(t *testing.T, chunk []byte) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "world", "region"), 0o750); err != nil {
		t.Fatal(err)
	}
	level := tag(10, "", tag(10, "Data", tag(3, "SpawnX", num(256)), tag(3, "SpawnZ", num(144)), []byte{0}), []byte{0})
	packed := pack(func(w io.Writer) io.WriteCloser { return gzip.NewWriter(w) }, level)
	z := pack(func(w io.Writer) io.WriteCloser { return zlib.NewWriter(w) }, chunk)
	payload := append(num(uint32(len(z)+1)), append([]byte{2}, z...)...)
	sectors := max(1, (len(payload)+sectorSize-1)/sectorSize)
	region := make([]byte, (2+16*9*sectors)*sectorSize)
	next := 2
	for x := range 16 {
		for y := range 9 {
			copy(region[4*(y*32+x):], num(uint32(next<<8|sectors))) //nolint:gosec // acotado en pruebas
			copy(region[next*sectorSize:], payload)
			next += sectors
		}
	}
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
	for name, tc := range map[string]struct {
		chunk []byte
		want  error
	}{
		"lista enorme":         {bomb, ErrEmpty},
		"enorme descomprimido": {make([]byte, maxChunk+2), errTotalLimit},
		"basura":               {[]byte("no es NBT"), ErrEmpty},
	} {
		root, err := os.OpenRoot(world(t, tc.chunk))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Render(context.Background(), root, "world", nil); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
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

// Varios trozos apuntando al mismo sector solo se leen una vez.
func TestRenderSkipsRepeatedSector(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "world", "region"), 0o750); err != nil {
		t.Fatal(err)
	}
	level := tag(10, "", tag(10, "Data", tag(3, "SpawnX", num(256)), tag(3, "SpawnZ", num(144)), []byte{0}), []byte{0})
	packed := pack(func(w io.Writer) io.WriteCloser { return gzip.NewWriter(w) }, level)
	z := pack(func(w io.Writer) io.WriteCloser { return zlib.NewWriter(w) }, flatChunk("minecraft:sand"))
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
	if r, g, b, _ := img.At(10, 10).RGBA(); r>>8 < 200 || g>>8 < 180 || b>>8 > 180 {
		t.Fatalf("el primer trozo debe dibujarse: %d %d %d", r>>8, g>>8, b>>8)
	}
	if r, g, b, _ := img.At(20, 10).RGBA(); r>>8 != uint32(cVoid.R) || g>>8 != uint32(cVoid.G) || b>>8 != uint32(cVoid.B) {
		t.Fatalf("el sector repetido no debe dibujarse: %d %d %d", r>>8, g>>8, b>>8)
	}
}

// El lector corta por contexto, por tope comprimido y no concatena flujos gzip.
func TestRenderLimitsAndNoMultistream(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	root, err := os.OpenRoot(world(t, flatChunk("minecraft:sand")))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := Render(ctx, root, "world", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("esperaba cancelación, obtuve %v", err)
	}

	used := 0
	br := &boundedReader{ctx: context.Background(), r: bytes.NewReader([]byte("123456")), used: &used, limit: 4}
	if _, err := io.ReadAll(br); !errors.Is(err, errPackedLimit) {
		t.Fatalf("esperaba errPackedLimit, obtuve %v", err)
	}

	// Dos flujos gzip pegados: el primero está vacío y el segundo trae arena válida.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "world", "region"), 0o750); err != nil {
		t.Fatal(err)
	}
	level := pack(func(w io.Writer) io.WriteCloser { return gzip.NewWriter(w) },
		tag(10, "", tag(10, "Data", tag(3, "SpawnX", num(256)), tag(3, "SpawnZ", num(144)), []byte{0}), []byte{0}))
	g1 := pack(func(w io.Writer) io.WriteCloser { return gzip.NewWriter(w) }, nil)
	g2 := pack(func(w io.Writer) io.WriteCloser { return gzip.NewWriter(w) }, flatChunk("minecraft:sand"))
	gzBoth := append(g1, g2...)
	region := make([]byte, 3*sectorSize)
	copy(region[0:], num(2<<8|1))
	copy(region[2*sectorSize:], append(num(uint32(len(gzBoth)+1)), append([]byte{1}, gzBoth...)...))
	for name, data := range map[string][]byte{"level.dat": level, "region/r.0.0.mca": region} {
		if err := os.WriteFile(filepath.Join(dir, "world", name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r2, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	if _, err := Render(context.Background(), r2, "world", nil); !errors.Is(err, ErrEmpty) {
		t.Fatalf("no debe leer el segundo flujo gzip: %v", err)
	}
}

// Con el servidor en marcha no se dibuja; si ya hay mapa válido se sirve, y un PNG manipulado se rechaza.
func TestServiceOnlinePNGAndCooldown(t *testing.T) {
	dir := world(t, flatChunk("minecraft:sand"))
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	s := New(context.Background(), slog.New(slog.DiscardHandler))
	s.now = func() time.Time { return now }

	// Encendido: ni Online ni Running disparan dibujo.
	if img, _, err := s.Get(Request{Dir: dir, World: "world", Online: true}); err != nil || img != nil {
		t.Fatalf("encendido sin mapa: %d %v", len(img), err)
	}
	s.Wait()
	if img, _, err := s.Get(Request{Dir: dir, World: "world", Running: func() bool { return true }}); err != nil || img != nil {
		t.Fatalf("Running=true sin mapa: %d %v", len(img), err)
	}
	s.Wait()
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(imageFile))); err == nil {
		t.Fatal("no debió dibujar con el servidor en marcha")
	}

	// Apagado: dibuja y guarda.
	q := Request{Dir: dir, World: "world"}
	if _, _, err := s.Get(q); err != nil {
		t.Fatal(err)
	}
	s.Wait()
	stamp1, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(stampFile)))
	if err != nil {
		t.Fatal(err)
	}

	// Encendido de nuevo, aunque cambie el aspecto o haya copia, sirve lo guardado sin redibujar.
	now = now.Add(2 * minInterval)
	img, _, err := s.Get(Request{Dir: dir, World: "world", Online: true, Look: "v2", Backup: now})
	if err != nil || !ValidPNG(img) {
		t.Fatalf("debía servir el mapa guardado: %d %v", len(img), err)
	}
	s.Wait()
	if stampNow, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(stampFile))); !bytes.Equal(stampNow, stamp1) {
		t.Fatal("redibujó con el servidor en marcha")
	}

	// Frecuencia de redibujado: cambia level.dat, redibuja una vez y la siguiente dentro de minInterval se frena.
	lvl := filepath.Join(dir, "world", "level.dat")
	t1 := now.Add(time.Hour)
	if err := os.Chtimes(lvl, t1, t1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Get(q); err != nil {
		t.Fatal(err)
	}
	s.Wait()
	stamp2, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(stampFile)))
	if bytes.Equal(stamp2, stamp1) {
		t.Fatal("debía redibujar tras pasar minInterval")
	}
	t2 := now.Add(2 * time.Hour)
	if err := os.Chtimes(lvl, t2, t2); err != nil {
		t.Fatal(err)
	}
	now = now.Add(5 * time.Second)
	if _, _, err := s.Get(q); err != nil {
		t.Fatal(err)
	}
	s.Wait()
	if stamp3, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(stampFile))); !bytes.Equal(stamp3, stamp2) {
		t.Fatal("no debía redibujar antes de minInterval")
	}

	// PNG manipulado o de tamaño distinto no se sirve.
	var tiny bytes.Buffer
	_ = png.Encode(&tiny, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	for _, bad := range [][]byte{[]byte("<html>malo</html>"), tiny.Bytes()} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(imageFile)), bad, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, _, err := s.Get(Request{Dir: dir, World: "world", Online: true}); err != nil || got != nil {
			t.Fatalf("sirvió PNG inválido (%d bytes, %v)", len(got), err)
		}
	}
}

// Ni level.dat ni .colmena/mapa.png siguen enlaces.
func TestServiceRejectsSymlinks(t *testing.T) {
	dir := world(t, flatChunk("minecraft:sand"))
	realLevel := filepath.Join(dir, "real-level.dat")
	if err := os.Rename(filepath.Join(dir, "world", "level.dat"), realLevel); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realLevel, filepath.Join(dir, "world", "level.dat")); err != nil {
		t.Skipf("sin permiso para crear enlaces: %v", err)
	}
	s := New(context.Background(), slog.New(slog.DiscardHandler))
	if img, _, err := s.Get(Request{Dir: dir, World: "world"}); err != nil || img != nil {
		t.Fatalf("level.dat enlazado: %d %v", len(img), err)
	}
	s.Wait()
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(imageFile))); err == nil {
		t.Fatal("dibujó siguiendo un enlace en level.dat")
	}

	// Enlace en .colmena al escribir.
	dir2 := world(t, flatChunk("minecraft:sand"))
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir2, ".colmena")); err != nil {
		t.Skipf("sin permiso para crear enlaces: %v", err)
	}
	if _, _, err := s.Get(Request{Dir: dir2, World: "world"}); err != nil {
		t.Fatal(err)
	}
	s.Wait()
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("escribió a través de un enlace en .colmena: %v", entries)
	}
}
