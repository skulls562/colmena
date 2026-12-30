package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/task"
)

// fromPC monta un archivo como el que arma la sincronización; sum cambia la huella que dice el manifiesto.
func (f *fixture) fromPC(content, sum string) string {
	f.t.Helper()
	name := filepath.Join(f.t.TempDir(), "llega.tar.zst")
	out, err := os.Create(name)
	must(f.t, err)
	defer out.Close()
	a, err := NewAssembler(out, Manifest{Instance: f.id, CreatedAt: time.Now()}, []string{"mundo"})
	must(f.t, err)
	must(f.t, a.Add(ManifestFile{Path: "mundo/nivel.dat", Size: int64(len(content)), SHA256: sum}, false, time.Now(), strings.NewReader(content)))
	must(f.t, a.Close())
	return name
}

func (f *fixture) place(content string) {
	f.t.Helper()
	must(f.t, f.within(func(ctx context.Context, p *task.Progress) error {
		inst, err := f.Manager.Get(f.id)
		if err != nil {
			return err
		}
		b, err := f.ImportSync(ctx, f.id, f.fromPC(content, sumOf(content)), p)
		if err != nil {
			return err
		}
		_, err = f.RestoreSync(ctx, inst, b.ID, p)
		return err
	}))
}

func TestSyncPlacesAndKeepsWhatWasThere(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/nivel.dat", "lo de aquí")
	f.take(ReasonPreRestore)
	f.place("v1")
	if got := f.read("mundo/nivel.dat"); got != "v1" {
		t.Errorf("%q", got)
	}
	for _, v := range []string{"v2", "v3", "v4"} {
		f.place(v)
	}
	list, err := f.List(ctx, f.id)
	must(t, err)
	count := map[Reason]int{}
	for _, b := range list {
		count[b.Reason]++
	}
	if count[ReasonPreSync] != keepPreSync || count[ReasonPreRestore] != 1 {
		t.Errorf("%v: las de sincronizar tienen su propio tope y no empujan a las demás", count)
	}
}

func TestSyncRefusesADamagedFile(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/nivel.dat", "lo de aquí")
	err := f.within(func(ctx context.Context, p *task.Progress) error {
		_, err := f.ImportSync(ctx, f.id, f.fromPC("otra cosa", sumOf("v1")), p)
		return err
	})
	if err == nil || f.read("mundo/nivel.dat") != "lo de aquí" {
		t.Errorf("%v, %q", err, f.read("mundo/nivel.dat"))
	}
}
