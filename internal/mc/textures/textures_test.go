package textures

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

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
