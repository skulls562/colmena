package textures

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/versions"
)

// fakeJar es un client.jar inventado: cuadros de un color, nada de Mojang.
func fakeJar(t *testing.T, names ...string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 32)) // como una textura animada
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{200, 200, 200, 255}), image.Point{}, draw.Src)
	var pic, jar bytes.Buffer
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(&jar)
	for _, n := range names {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(pic.Bytes())
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return jar.Bytes()
}

func TestEnableExtractsOnlyListed(t *testing.T) {
	data := t.TempDir()
	names := []string{"../fuera.png", blockDir + "../../x.png", blockDir + "otra_cosa.png", panoramaDir + "panorama_0.png"}
	for _, n := range required {
		names = append(names, blockDir+n+".png")
	}
	jar := fakeJar(t, names...)
	s := New(Options{Dir: filepath.Join(data, "textures"), Log: slog.New(slog.DiscardHandler),
		Client: func(context.Context) (versions.File, string, error) { return versions.File{}, "1.0", nil },
		Fetch: func(_ context.Context, root *os.Root, f install.File) error {
			return root.WriteFile(f.Dest, jar, 0o600)
		}})
	if s.Status().State != Off {
		t.Fatal("debe empezar apagado")
	}
	s.Enable(context.Background())
	s.Wait()
	if st := s.Status(); st.State != Ready || st.Version != "1.0" {
		t.Fatalf("estado: %+v", st)
	}
	files, _ := os.ReadDir(filepath.Join(data, "textures"))
	if all, _ := os.ReadDir(data); len(all) != 1 || len(files) != len(required)+2 {
		t.Fatalf("se escribió de más: %d y %d", len(all), len(files))
	}
	if _, _, err := s.Open("../listo"); err == nil {
		t.Fatal("un nombre fuera de la lista no se sirve")
	}
	palette, _ := s.Palette()
	if c := palette["grass_block"]; c.G <= c.R {
		t.Fatalf("la hierba gris debe teñirse de verde: %+v", c)
	}
	if err := s.Disable(); err != nil || s.Status().State != Off {
		t.Fatal("al apagarlo se borran")
	}
}

// Las de los cubos de las secciones: el cofre y la skin de Steve no están entre los bloques, y Steve cambió de sitio
// en la 1.19.3.
func TestCubeTextures(t *testing.T) {
	for what, steve := range map[string][]string{
		"actual":  {"assets/minecraft/textures/entity/player/wide/steve.png"},
		"antigua": {"assets/minecraft/textures/entity/steve.png"},
		"las dos": {"assets/minecraft/textures/entity/steve.png", "assets/minecraft/textures/entity/player/wide/steve.png"},
	} {
		names := append([]string{blockDir + "bookshelf.png", "assets/minecraft/textures/entity/chest/normal.png"}, steve...)
		for _, n := range required {
			names = append(names, blockDir+n+".png")
		}
		jar := fakeJar(t, names...)
		s := New(Options{Dir: filepath.Join(t.TempDir(), "textures"), Log: slog.New(slog.DiscardHandler),
			Client: func(context.Context) (versions.File, string, error) { return versions.File{}, "1.0", nil },
			Fetch: func(_ context.Context, root *os.Root, f install.File) error {
				return root.WriteFile(f.Dest, jar, 0o600)
			}})
		s.Enable(context.Background())
		s.Wait()
		for _, name := range []string{"bookshelf", "chest", "steve"} {
			if _, _, err := s.Open(name); err != nil {
				t.Errorf("%s: %s: %v", what, name, err)
			}
		}
	}
}

func TestHardening(t *testing.T) {
	// Panorama re-codificado: descarta datos sobrantes tras IEND.
	var pic, jar bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	dirty := append(bytes.Clone(pic.Bytes()), []byte("cola-ajena")...)
	z := zip.NewWriter(&jar)
	for _, n := range required {
		w, _ := z.Create(blockDir + n + ".png")
		_, _ = w.Write(pic.Bytes())
	}
	w, _ := z.Create(panoramaDir + "panorama_0.png")
	_, _ = w.Write(dirty)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "textures")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := extract(root, bytes.NewReader(jar.Bytes()), int64(jar.Len())); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(doneFile, []byte("1.0"), 0o640); err != nil {
		t.Fatal(err)
	}
	s := New(Options{Dir: dir, Log: slog.New(slog.DiscardHandler)})
	pano, _, err := s.Open("panorama_0")
	if err != nil || bytes.Contains(pano, []byte("cola-ajena")) {
		t.Fatalf("panorama sin re-codificar: err=%v, conserva cola=%v", err, bytes.Contains(pano, []byte("cola-ajena")))
	}
	// Open devuelve NotFound si falta, es directorio o pasa el tope de bytes.
	if _, _, err := s.Open("sand"); !fault.Is(err, fault.KindNotFound) {
		t.Fatalf("faltante debe ser NotFound: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sand.png"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Open("sand"); !fault.Is(err, fault.KindNotFound) {
		t.Fatalf("no regular debe ser NotFound: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gravel.png"), make([]byte, maxEntry+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Open("gravel"); !fault.Is(err, fault.KindNotFound) {
		t.Fatalf("demasiado grande debe ser NotFound: %v", err)
	}
	// Palette no cachea mapa vacío si no hay bloques legibles.
	emptyDir := filepath.Join(t.TempDir(), "empty")
	if err := os.MkdirAll(emptyDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(emptyDir, doneFile), []byte("1.0"), 0o640); err != nil {
		t.Fatal(err)
	}
	emptySvc := New(Options{Dir: emptyDir, Log: slog.New(slog.DiscardHandler)})
	if p, v := emptySvc.Palette(); p != nil || v != "" || emptySvc.colors != nil {
		t.Fatalf("no debe cachear paleta vacía: %v %q %v", p, v, emptySvc.colors)
	}
	// Rechaza PNG mayor a maxSide y zip con más de maxEntries entradas.
	var bigPic, bigJar bytes.Buffer
	if err := png.Encode(&bigPic, image.NewGray(image.Rect(0, 0, maxSide+1, 1))); err != nil {
		t.Fatal(err)
	}
	bz := zip.NewWriter(&bigJar)
	bw, _ := bz.Create(blockDir + "stone.png")
	_, _ = bw.Write(bigPic.Bytes())
	_ = bz.Close()
	if err := extract(root, bytes.NewReader(bigJar.Bytes()), int64(bigJar.Len())); err == nil {
		t.Fatal("debe rechazar PNG mayor a maxSide")
	}
	var manyJar bytes.Buffer
	mz := zip.NewWriter(&manyJar)
	for i := range maxEntries + 1 {
		_, _ = mz.Create(fmt.Sprintf("e/%d", i))
	}
	_ = mz.Close()
	if err := extract(root, bytes.NewReader(manyJar.Bytes()), int64(manyJar.Len())); err == nil {
		t.Fatal("debe rechazar zip con demasiadas entradas")
	}
}

func TestSecurityHardening(t *testing.T) {
	// Rechaza entradas no regulares en el jar (por ejemplo, un enlace simbólico en la ruta de Steve).
	var pic, symJar bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(&symJar)
	for _, n := range required {
		w, _ := z.Create(blockDir + n + ".png")
		_, _ = w.Write(pic.Bytes())
	}
	hdr := &zip.FileHeader{Name: "assets/minecraft/textures/entity/steve.png"}
	hdr.SetMode(fs.ModeSymlink | 0o777)
	w, err := z.CreateHeader(hdr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(pic.Bytes())
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "textures")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := extract(root, bytes.NewReader(symJar.Bytes()), int64(symJar.Len())); err == nil {
		t.Fatal("debe rechazar una entrada enlace simbólico en el jar")
	}
	if err := extract(root, bytes.NewReader(symJar.Bytes()), maxJar+1); err == nil {
		t.Fatal("debe rechazar un jar mayor a maxJar")
	}

	// Open rechaza contenido que no es PNG.
	if err := os.WriteFile(filepath.Join(dir, doneFile), []byte("1.0"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stone.png"), []byte("no-soy-png"), 0o640); err != nil {
		t.Fatal(err)
	}
	s := New(Options{Dir: dir})
	if _, _, err := s.Open("stone"); !fault.Is(err, fault.KindNotFound) {
		t.Fatalf("no-PNG debe ser NotFound: %v", err)
	}

	// average (Palette) comprueba dimensiones antes de decodificar: un PNG bomba de 20000×20000 se ignora sin OOM.
	var tiny bytes.Buffer
	if err := png.Encode(&tiny, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	bomb := bytes.Clone(tiny.Bytes())
	binary.BigEndian.PutUint32(bomb[16:20], 20000)
	binary.BigEndian.PutUint32(bomb[20:24], 20000)
	binary.BigEndian.PutUint32(bomb[29:33], crc32.ChecksumIEEE(bomb[12:29]))
	if err := os.WriteFile(filepath.Join(dir, "dirt.png"), bomb, 0o640); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Palette(); p != nil {
		t.Fatalf("Palette debía ignorar el PNG bomba y el no-PNG, devolvió %v", p)
	}

	// Status rechaza listo demasiado grande o no regular (y enlaces simbólicos si el SO los permite).
	bigDoneDir := filepath.Join(t.TempDir(), "bigdone")
	if err := os.MkdirAll(bigDoneDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bigDoneDir, doneFile), bytes.Repeat([]byte("a"), maxVersion+1), 0o640); err != nil {
		t.Fatal(err)
	}
	if st := New(Options{Dir: bigDoneDir}).Status(); st.State != Off {
		t.Fatalf("listo demasiado grande debe devolver Off: %+v", st)
	}
	outside := filepath.Join(t.TempDir(), "secreto.txt")
	if err := os.WriteFile(outside, []byte("clave"), 0o600); err != nil {
		t.Fatal(err)
	}
	symDoneDir := filepath.Join(t.TempDir(), "symdone")
	if err := os.MkdirAll(symDoneDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(symDoneDir, doneFile)); err == nil {
		if st := New(Options{Dir: symDoneDir}).Status(); st.State != Off || st.Version != "" {
			t.Fatalf("listo como enlace simbólico filtró contenido: %+v", st)
		}
	}

	// New sin Log no provoca pánico si falla la descarga.
	noLog := New(Options{
		Dir: filepath.Join(t.TempDir(), "nolog"),
		Client: func(context.Context) (versions.File, string, error) {
			return versions.File{}, "", errors.New("sin red")
		},
	})
	noLog.Enable(context.Background())
	noLog.Wait()
	if st := noLog.Status(); st.State != Off || st.Error == "" {
		t.Fatalf("estado tras error sin Log: %+v", st)
	}
}
