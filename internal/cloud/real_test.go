package cloud

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/skulls562/colmena/internal/install"
)

// Con el rclone oficial y una carpeta en vez de Drive: baja un programa de Internet, así que solo corre si se pide con
// COLMENA_RCLONE=<carpeta donde dejarlo>. Lo propio de Drive (fechas de Google, papelera, límites) no se ve aquí.
func TestRealRclone(t *testing.T) {
	dir := os.Getenv("COLMENA_RCLONE")
	if dir == "" {
		t.Skip("COLMENA_RCLONE no está puesta")
	}
	ctx, base := context.Background(), filepath.ToSlash(t.TempDir())
	r := &Rclone{Dir: dir, Fetch: install.New(nil, "Colmena/prueba"), Backend: func(context.Context, string) (map[string]string, []string, error) {
		return map[string]string{"type": "alias", "remote": base}, nil, nil
	}}
	remote, err := r.Connect(ctx, "u1", testKey)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := remote.Folder(ctx, "sync/state"); err != nil || len(list) != 0 {
		t.Fatalf("sin nada todavía: %v %v", list, err)
	}
	file := filepath.Join(t.TempDir(), "a")
	if err := os.WriteFile(file, []byte("hola"), 0o600); err != nil {
		t.Fatal(err)
	}
	names := []string{"sync/state/claim.abc.1.def.ghi.-", "sync/state/beat.def.x.1", "sync/data/abc/[raro]*.txt"}
	for i, n := range names {
		if err := remote.Send(ctx, file, n, int64(i)*1_000_000); err != nil {
			t.Fatal(err)
		}
	}
	got := func(folder string) (out []string) {
		list, err := remote.Folder(ctx, folder)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range list {
			if e.Size != 4 || e.At.IsZero() {
				t.Errorf("%+v", e)
			}
			out = append(out, e.Path)
		}
		slices.Sort(out)
		return out
	}
	if l := got("sync/state"); !slices.Equal(l, []string{"beat.def.x.1", "claim.abc.1.def.ghi.-"}) {
		t.Errorf("%q", l)
	}
	if l := got("sync"); len(l) != 3 {
		t.Errorf("%q", l)
	}
	if err := remote.Delete(ctx, []string{names[1], names[2], "sync/no-existe"}, false); err != nil {
		t.Fatal(err)
	}
	if l := got("sync"); !slices.Equal(l, []string{"state/claim.abc.1.def.ghi.-"}) {
		t.Errorf("tras borrar: %q", l)
	}
	var out bytes.Buffer
	if err := remote.Get(ctx, names[0], &out); err != nil || out.String() != "hola" {
		t.Errorf("%q %v", out.String(), err)
	}
	if free, known, err := remote.Free(ctx); err != nil || !known || free <= 0 {
		t.Errorf("%d %v %v", free, known, err)
	}
	if err := remote.Get(ctx, "sync/no-existe", &out); err == nil {
		t.Error("leer lo que no existe debe fallar")
	}
}
