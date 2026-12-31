package modpack

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
)

func mrpack(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(f, body)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestProfile(t *testing.T) {
	s := &Service{Options: Options{Dir: t.TempDir()}}
	sum := strings.Repeat("a", 128)
	file := func(path, server string) string {
		return `{"path":"` + path + `","hashes":{"sha512":"` + sum + `"},"env":{"client":"required","server":"` + server + `"},"downloads":["https://cdn.modrinth.com/data/x.jar"],"fileSize":3}`
	}
	index := `{"formatVersion":1,"game":"minecraft","versionId":"1","name":"Aventura","dependencies":{"minecraft":"26.3","fabric-loader":"0.17.0"},"files":[` +
		file("mods/uno.jar", "required") + "," + file("mods/vista.jar", "unsupported") + "," + file("resourcepacks/a.zip", "unsupported") + `]}`
	p, err := s.Profile(context.Background(), bytes.NewReader(mrpack(t, map[string]string{modrinthIndex: index, "overrides/mods/dentro.jar": "x"})))
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Aventura" || p.Software != "fabric" || p.MCVersion != "26.3" || len(p.Mods) != 2 || p.Mods[1].Group != content.ClientSide {
		t.Errorf("%+v", p)
	}
	for what, data := range map[string][]byte{
		"no es un zip":     []byte("PK no"),
		"sin índice":       mrpack(t, map[string]string{"a.txt": "a"}),
		"ruta que escapa":  mrpack(t, map[string]string{modrinthIndex: strings.Replace(index, "mods/uno.jar", "../uno.jar", 1)}),
		"índice enorme":    mrpack(t, map[string]string{modrinthIndex: strings.Repeat(" ", maxIndex+1)}),
		"entrada tramposa": mrpack(t, map[string]string{modrinthIndex: index, "../fuera": "x"}),
	} {
		if _, err := s.Profile(context.Background(), bytes.NewReader(data)); err == nil || !fault.Is(err, fault.KindInvalid) && !fault.Is(err, fault.KindTooLarge) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if left, _ := os.ReadDir(s.Dir); len(left) != 0 {
		t.Errorf("quedan temporales: %v", left)
	}
}

// Un índice pequeño comprimido con millones de elementos vacíos se rechaza sin llegar a reservar memoria para ellos.
func TestProfileDoesNotSwallowHugeLists(t *testing.T) {
	s := &Service{Options: Options{Dir: t.TempDir()}}
	const head = `{"formatVersion":1,"game":"minecraft","dependencies":{"minecraft":"26.3","fabric-loader":"0.17.0"},"files":[`
	for what, index := range map[string]string{
		"archivos":    head + strings.Repeat("{},", maxIndex/3-100) + "{}]}",
		"direcciones": head + `{"downloads":[` + strings.Repeat(`"",`, maxIndex/3-100) + `""]}]}`,
	} {
		pack := mrpack(t, map[string]string{modrinthIndex: index})
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := s.Profile(context.Background(), bytes.NewReader(pack))
		runtime.ReadMemStats(&after)
		if !fault.Is(err, fault.KindTooLarge) {
			t.Errorf("%s: %v", what, err)
		}
		if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 64 {
			t.Errorf("%s: %d KB comprimidos reservaron %d MB", what, len(pack)>>10, used)
		}
	}
}
