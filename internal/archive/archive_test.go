package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/safepath"
)

var (
	ctx = context.Background()
	mod = time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC)
)

func openRoot(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func extract(root *os.Root, f Format, data []byte, l Limits) (Summary, error) {
	return Extract(ctx, root, "out", f, bytes.NewReader(data), int64(len(data)), l, safepath.Clean, nil, nil)
}

func TestRoundTrip(t *testing.T) {
	for _, f := range []Format{Zip, TarGz, TarZst} {
		var buf bytes.Buffer
		w, err := NewWriter(f, &buf)
		if err != nil {
			t.Fatal(err)
		}
		long := strings.Repeat("carpeta/", 30) + "ñandú.txt"
		for _, err := range []error{w.Dir("vacía", mod), w.File("a.txt", 4, false, mod, strings.NewReader("hola")), w.File(long, 3, true, mod, strings.NewReader("abcdef")), w.Close()} {
			if err != nil {
				t.Fatal(f, err)
			}
		}
		root := openRoot(t)
		var read int64
		s, err := Extract(ctx, root, "out", f, bytes.NewReader(buf.Bytes()), int64(buf.Len()), Limits{}, safepath.Clean, func(n int64) { read += n }, nil)
		if err != nil || s.Files != 2 || s.Bytes != 7 || read == 0 {
			t.Fatalf("%s: %+v, %v", f, s, err)
		}
		if b, _ := root.ReadFile("out/" + long); string(b) != "abc" {
			t.Errorf("%s: %q", f, b)
		}
		if info, err := root.Stat("out/vacía"); err != nil || !info.IsDir() {
			t.Errorf("%s: falta la carpeta vacía", f)
		}
		if info, _ := root.Stat("out/a.txt"); !info.ModTime().Equal(mod) {
			t.Errorf("%s: fecha %v", f, info.ModTime())
		}
	}
	if _, err := NewWriter("rar", io.Discard); err == nil {
		t.Error("formato inventado")
	}
	w, _ := NewWriter(TarGz, io.Discard)
	if err := w.File("a", 10, false, mod, strings.NewReader("corto")); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("%v", err)
	}
}

func TestFormatOf(t *testing.T) {
	for name, want := range map[string]Format{"a.ZIP": Zip, "a.tar.gz": TarGz, "a.tgz": TarGz, "a.tar.zst": TarZst, "a.rar": "", "zip": ""} {
		if got, ok := FormatOf(name); got != want || ok != (want != "") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func tarGz(t *testing.T, headers ...tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range headers {
		h.Mode = 0o777
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write(make([]byte, h.Size))
	}
	_, _ = tw.Close(), gz.Close()
	return buf.Bytes()
}

func zipOf(t *testing.T, edit func(*zip.FileHeader), names ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range names {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if edit != nil {
			edit(h)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("x"))
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestMaliciousNames(t *testing.T) {
	for _, name := range []string{"../fuera", "a/../../fuera", "/etc/passwd", `..\fuera`, `C:\x`, "C:x", `\\srv\c\x`, "NUL", "x/con.txt", "a.txt:oculto", "a\x01b", "a."} {
		root := openRoot(t)
		if _, err := extract(root, Zip, zipOf(t, nil, "bien.txt", name), Limits{}); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("zip %q: %v", name, err)
		}
		if _, err := extract(root, TarGz, tarGz(t, tar.Header{Name: name, Size: 1}), Limits{}); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("tar %q: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(root.Name()), "fuera")); err == nil {
			t.Fatalf("%q escribió fuera", name)
		}
	}
}

func TestLinksAreSkipped(t *testing.T) {
	root := openRoot(t)
	s, err := extract(root, TarGz, tarGz(t,
		tar.Header{Name: "enlace", Typeflag: tar.TypeSymlink, Linkname: "../.."}, tar.Header{Name: "duro", Typeflag: tar.TypeLink, Linkname: "/etc/passwd"},
		tar.Header{Name: "fifo", Typeflag: tar.TypeFifo}, tar.Header{Name: "disco", Typeflag: tar.TypeBlock},
		tar.Header{Name: "enlace/dentro.txt", Size: 1}), Limits{})
	if err != nil || s.Skipped != 4 || s.Files != 1 {
		t.Fatalf("%+v, %v", s, err)
	}
	if info, err := root.Lstat("out/enlace"); err != nil || !info.IsDir() {
		t.Error("debía ser una carpeta normal, no un enlace")
	}
	s, err = extract(openRoot(t), Zip, zipOf(t, func(h *zip.FileHeader) { h.SetMode(fs.ModeSymlink | 0o777) }, "enlace"), Limits{})
	if err != nil || s.Skipped != 1 {
		t.Errorf("%+v, %v", s, err)
	}
	// Un enlace simbólico cuyo nombre acaba en «/» no debe crearse como carpeta.
	rootSlash := openRoot(t)
	s, err = extract(rootSlash, Zip, zipOf(t, func(h *zip.FileHeader) { h.SetMode(fs.ModeSymlink | 0o777) }, "enlace/"), Limits{})
	if err != nil || s.Skipped != 1 {
		t.Errorf("enlace con barra: %+v, %v", s, err)
	}
	if _, err := rootSlash.Lstat("out/enlace"); err == nil {
		t.Error("se creó una carpeta a partir de un enlace simbólico con barra final")
	}
}

func TestBombsAreStopped(t *testing.T) {
	big := tarGz(t, tar.Header{Name: "a", Size: 5 << 20}, tar.Header{Name: "b", Size: 5 << 20})
	if _, err := extract(openRoot(t), TarGz, big, Limits{Bytes: 8 << 20}); !fault.Is(err, fault.KindTooLarge) {
		t.Errorf("tamaño: %v", err)
	}
	if _, err := extract(openRoot(t), Zip, zipOf(t, nil, "a", "b", "c"), Limits{Entries: 2}); !fault.Is(err, fault.KindTooLarge) {
		t.Errorf("elementos: %v", err)
	}
	if _, err := extract(openRoot(t), Zip, zipOf(t, nil, "a", "a"), Limits{}); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("repetidos: %v", err)
	}
	if _, err := extract(openRoot(t), Zip, zipOf(t, nil, "a", "a/b"), Limits{}); err == nil {
		t.Error("un archivo no puede ser también carpeta")
	}
}

func TestHugeZipIndexIsRejected(t *testing.T) {
	data := zipOf(t, nil, "a", "b", "c")
	src := &countingReaderAt{ctx: ctx, r: bytes.NewReader(data), index: 100}
	if err := read(ctx, Zip, src, int64(len(data)), nil); !fault.Is(err, fault.KindTooLarge) {
		t.Errorf("%v", err)
	}
}

// El tope del índice es de los zip: aplicado a un tar rechazaba los de más de 64 MB.
func TestTarHasNoIndexLimit(t *testing.T) {
	data := tarGz(t, tar.Header{Name: "a"}, tar.Header{Name: "b"})
	src := &countingReaderAt{ctx: ctx, r: bytes.NewReader(data), index: 1}
	seen := 0
	if err := read(ctx, TarGz, src, int64(len(data)), func(Entry, io.Reader) error { seen++; return nil }); err != nil || seen != 2 {
		t.Errorf("%d, %v", seen, err)
	}
}

func TestDamagedArchives(t *testing.T) {
	good := tarGz(t, tar.Header{Name: "a", Size: 1000})
	for f, data := range map[Format][]byte{Zip: []byte("no soy un zip"), TarGz: good[:len(good)/2], TarZst: good} {
		if _, err := extract(openRoot(t), f, data, Limits{}); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("%s: %v", f, err)
		}
	}
	damaged := zipOf(t, nil, "a")
	damaged[31] ^= 0xff
	if _, err := extract(openRoot(t), Zip, damaged, Limits{}); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("zip con datos cambiados: %v", err)
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if err := Read(c, TarGz, bytes.NewReader(good), int64(len(good)), nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
}

func TestWalk(t *testing.T) {
	root := openRoot(t)
	_ = root.MkdirAll("b/c", 0o750)
	_ = root.WriteFile("b/c/x", nil, 0o640)
	_ = root.WriteFile("a", nil, 0o640)
	var seen []string
	err := Walk(ctx, root, ".", func(name string, _ fs.FileInfo) error {
		seen = append(seen, name)
		if name == "b/c" {
			return fs.SkipDir
		}
		return nil
	})
	if got := strings.Join(seen, " "); err != nil || got != ". a b b/c" {
		t.Errorf("%s, %v", got, err)
	}
	if err := Walk(ctx, root, "falta", nil); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%v", err)
	}
}

type spyReaderAt struct {
	r     io.ReaderAt
	bytes int64
}

func (s *spyReaderAt) ReadAt(p []byte, off int64) (int, error) {
	n, err := s.r.ReadAt(p, off)
	s.bytes += int64(n)
	return n, err
}

func TestZipEntriesPrecheckedBeforeDirectory(t *testing.T) {
	prefix := strings.Repeat("d", 70)
	names := make([]string, 120)
	for i := range names {
		names[i] = prefix + "/" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ".txt"
	}
	data := zipOf(t, nil, names...)
	// El directorio central supera los 14 KB; rechazar desde el EOCD debe leer menos de 2 KB.
	spy := &spyReaderAt{r: bytes.NewReader(data)}
	_, err := Extract(ctx, openRoot(t), "out", Zip, spy, int64(len(data)), Limits{Entries: 5}, safepath.Clean, nil, nil)
	if !fault.Is(err, fault.KindTooLarge) {
		t.Fatalf("esperaba TooLarge por entradas, obtuve %v", err)
	}
	if spy.bytes >= 2048 {
		t.Errorf("leyó %d bytes del zip en lugar de rechazar antes de cargar el índice", spy.bytes)
	}

	// Límite de índice por llamada (ZipIndex): rechaza cuando se indica menor, pero el por defecto (64 MB) sigue aceptando.
	spyIdx := &spyReaderAt{r: bytes.NewReader(data)}
	_, err = Extract(ctx, openRoot(t), "out", Zip, spyIdx, int64(len(data)), Limits{ZipIndex: 1024}, safepath.Clean, nil, nil)
	if !fault.Is(err, fault.KindTooLarge) {
		t.Fatalf("esperaba TooLarge por ZipIndex, obtuve %v", err)
	}
	if spyIdx.bytes >= 2048 {
		t.Errorf("leyó %d bytes del zip con ZipIndex=1024", spyIdx.bytes)
	}
	if _, err := extract(openRoot(t), Zip, data, Limits{}); err != nil {
		t.Errorf("el límite general no debía cambiar: %v", err)
	}
}

func TestMaxBytesDoesNotOverflow(t *testing.T) {
	if got := MaxBytes(1); got != freeGrowth {
		t.Errorf("MaxBytes(1) = %d, quería %d", got, freeGrowth)
	}
	if got := MaxBytes(1 << 62); got <= 0 {
		t.Errorf("MaxBytes desbordó: %d", got)
	}
}

func TestShortZipWithFakeZip64LocatorDoesNotUnderflow(t *testing.T) {
	// 42 bytes (< 56): localizador ZIP64 falso justo antes del EOCD con 0xffff registros.
	buf := make([]byte, 42)
	copy(buf[0:4], []byte{0x50, 0x4b, 0x06, 0x07})
	copy(buf[20:24], []byte{0x50, 0x4b, 0x05, 0x06})
	buf[30], buf[31] = 0xff, 0xff
	if err := checkZipDirectory(ctx, bytes.NewReader(buf), int64(len(buf)), 10, 1024); !fault.Is(err, fault.KindTooLarge) {
		t.Errorf("esperaba TooLarge (sin leer fuera de rango por underflow), obtuve %v", err)
	}
}
