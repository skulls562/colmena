package sets

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/store"
)

var ctx = context.Background()

// shop es una tienda de mentira: tiene lo que hay en projects, con una versión «<id>-1» cada uno.
type shop struct {
	id       string
	projects []content.Project
	asked    int
}

func (s *shop) Info() content.Info { return content.Info{ID: s.id, Name: s.id} }
func (s *shop) Hosts() []string    { return nil }
func (s *shop) Search(context.Context, content.Query) (content.Results, error) {
	return content.Results{}, nil
}
func (s *shop) Projects(_ context.Context, ids []string) ([]content.Project, error) {
	s.asked++
	return slices.DeleteFunc(slices.Clone(s.projects), func(p content.Project) bool { return !slices.Contains(ids, p.ID) && !slices.Contains(ids, p.Slug) }), nil
}
func (s *shop) Versions(context.Context, string, content.Target) ([]content.Version, error) {
	return nil, nil
}
func (s *shop) Version(_ context.Context, _, id string) (content.Version, error) {
	return content.Version{ID: id, ProjectID: strings.TrimSuffix(id, "-1"), Number: "1.0"}, nil
}

func setup(t *testing.T) (*Service, *shop) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, id := range []string{"ana", "luis"} {
		if err := db.CreateUser(ctx, store.User{ID: id, Username: id, PasswordHash: "h", Role: store.RoleMember, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	a := &shop{id: "una", projects: []content.Project{
		{ID: "A1", Slug: "sodio", Name: "Sodio", Kind: content.Mod, Loaders: []string{"fabric"}}, {ID: "B1", Slug: "litio", Name: "Litio", Kind: content.Mod},
		{ID: "F1", Slug: "forja", Name: "Forja", Kind: content.Mod, Loaders: []string{"forge"}}, {ID: "P1", Slug: "pack", Name: "Pack", Kind: content.Modpack},
	}}
	b := &shop{id: "dos", projects: []content.Project{{ID: "9", Slug: "otro", Name: "Otro", Kind: content.Mod}}}
	return New(db, content.New(nil, a, b)), a
}

func item(source, id string) content.SetItem {
	return content.SetItem{Source: source, ID: id, Enabled: true}
}

func ids(x Set) string {
	out := []string{}
	for _, i := range x.Items {
		out = append(out, i.ID)
	}
	return strings.Join(out, " ")
}

func TestLifeOfASet(t *testing.T) {
	s, a := setup(t)
	x, err := s.Create(ctx, "ana", Set{Name: "  Mi pack ", Software: "fabric", MCVersion: "26.3", Items: []content.SetItem{item("una", "sodio"), item("dos", "9")}})
	if err != nil {
		t.Fatal(err)
	}
	if x.Name != "Mi pack" || x.Rev != 1 || ids(x) != "A1 9" || x.Items[0].Name != "Sodio" || x.Items[1].Name != "Otro" {
		t.Errorf("%+v", x)
	}
	pinned := item("una", "B1")
	pinned.VersionID, pinned.Enabled = "B1-1", false
	if x, err = s.Add(ctx, "ana", x.ID, pinned); err != nil || ids(x) != "A1 9 B1" || x.Items[2].Version != "1.0" || x.Items[2].Enabled || x.Rev != 2 {
		t.Fatalf("%+v %v", x, err)
	}
	if _, err := s.Add(ctx, "ana", x.ID, item("una", "sodio")); !fault.Is(err, fault.KindConflict) {
		t.Errorf("repetido: %v", err)
	}
	// Reordenar, quitar y soltar la versión no preguntan nada a la tienda.
	asked := a.asked
	name := "Otro nombre"
	x, err = s.Edit(ctx, "ana", x.ID, x.Rev, Patch{Name: &name, Items: []content.SetItem{item("una", "B1"), item("una", "A1")}})
	if err != nil || ids(x) != "B1 A1" || x.Name != name || x.Items[0].Version != "" || !x.Items[0].Enabled || x.Items[0].Name != "Litio" || a.asked != asked {
		t.Errorf("%+v %v (%d consultas)", x, err, a.asked-asked)
	}
	if _, err := s.Edit(ctx, "ana", x.ID, 1, Patch{Name: &name}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("con una revisión vieja: %v", err)
	}
	if again, err := s.Get(ctx, "ana", x.ID); err != nil || ids(again) != "B1 A1" || again.Rev != x.Rev {
		t.Errorf("%+v %v", again, err)
	}

	for what, err := range map[string]error{
		"leer":   func() error { _, err := s.Get(ctx, "luis", x.ID); return err }(),
		"editar": func() error { _, err := s.Edit(ctx, "luis", x.ID, x.Rev, Patch{Name: &name}); return err }(),
		"añadir": func() error { _, err := s.Add(ctx, "luis", x.ID, item("dos", "9")); return err }(),
		"borrar": s.Delete(ctx, "luis", x.ID),
	} {
		if !fault.Is(err, fault.KindNotFound) {
			t.Errorf("otra cuenta puede %s: %v", what, err)
		}
	}
	if list, err := s.List(ctx, "luis"); err != nil || len(list) != 0 {
		t.Errorf("%+v %v", list, err)
	}
	if err := s.Delete(ctx, "ana", x.ID); err != nil {
		t.Error(err)
	}
	if list, _ := s.List(ctx, "ana"); len(list) != 0 {
		t.Errorf("%+v", list)
	}
}

func TestSetsAreChecked(t *testing.T) {
	s, _ := setup(t)
	good := Set{Name: "x", Software: "fabric", MCVersion: "26.3"}
	many := make([]content.SetItem, MaxItems+1)
	for name, c := range map[string]struct {
		change func(*Set)
		want   fault.Kind
	}{
		"sin nombre": {func(x *Set) { x.Name = " " }, fault.KindInvalid},
		"largo":      {func(x *Set) { x.Name = strings.Repeat("a", maxName+1) }, fault.KindInvalid},
		"invisible":  {func(x *Set) { x.Name = "a\u202eb" }, fault.KindInvalid},
		"vanilla":    {func(x *Set) { x.Software = "vanilla" }, fault.KindInvalid},
		"versión":    {func(x *Set) { x.MCVersion = "../x" }, fault.KindInvalid},
		"demasiados": {func(x *Set) { x.Items = many }, fault.KindInvalid},
		"tienda":     {func(x *Set) { x.Items = []content.SetItem{item("local", "A1")} }, fault.KindInvalid},
		"id":         {func(x *Set) { x.Items = []content.SetItem{item("una", "../a")} }, fault.KindInvalid},
		"no existe":  {func(x *Set) { x.Items = []content.SetItem{item("una", "nada")} }, fault.KindNotFound},
		"modpack":    {func(x *Set) { x.Items = []content.SetItem{item("una", "P1")} }, fault.KindConflict},
		"de Forge":   {func(x *Set) { x.Items = []content.SetItem{item("una", "F1")} }, fault.KindConflict},
		"otra versión": {func(x *Set) {
			i := item("una", "A1")
			i.VersionID = "B1-1"
			x.Items = []content.SetItem{i}
		}, fault.KindInvalid},
	} {
		x := good
		c.change(&x)
		if _, err := s.Create(ctx, "ana", x); !fault.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for n := range MaxSets {
		x := good
		x.Name = strconv.Itoa(n)
		if _, err := s.Create(ctx, "ana", x); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create(ctx, "ana", good); !fault.Is(err, fault.KindConflict) {
		t.Errorf("tope: %v", err)
	}
	if _, err := s.Create(ctx, "luis", good); err != nil {
		t.Errorf("el tope es de cada cuenta: %v", err)
	}
}

func TestSnapshotSavesWhatIsInstalled(t *testing.T) {
	s, a := setup(t)
	entry := func(source, id, file string) content.Item {
		return content.Item{Managed: true, Entry: content.Entry{Source: source, ID: id, Name: id, VersionID: id + "-1", Version: "1", File: file, Requested: true}}
	}
	mine := content.Item{Entry: content.Entry{Source: content.Local, ID: "x", Name: "mio", File: "mods/mio.jar"}}
	target, _ := content.TargetFor("fabric", "26.3")
	x, left, err := s.Snapshot(ctx, "ana", "Lo mío", target, []content.Item{entry("una", "A1", "mods/a.jar"), entry("dos", "9", "mods/b.jar.disabled"), mine})
	if err != nil || ids(x) != "A1 9" || x.Items[0].VersionID != "A1-1" || x.Items[1].Enabled || x.Software != "fabric" || len(left) != 1 || a.asked != 0 {
		t.Errorf("%+v %+v %v", x, left, err)
	}
	if _, _, err := s.Snapshot(ctx, "ana", "Nada", target, []content.Item{mine}); !fault.Is(err, fault.KindConflict) {
		t.Error(err)
	}
}
