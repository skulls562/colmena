package recipes

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/mctest/lab"
	"github.com/skulls562/colmena/internal/mc/updates"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	lab.MaybeRunGame()
	os.Exit(m.Run())
}

func TestBundledRecipes(t *testing.T) {
	all, err := List("")
	if err != nil || len(all) < 6 {
		t.Fatalf("%d %v", len(all), err)
	}
	for _, r := range all {
		if required := slices.IndexFunc(r.Items, func(i Item) bool { return !i.Optional }); required < 0 {
			t.Errorf("%s no instala nada", r.ID)
		}
		for _, i := range r.Items {
			if strings.Count(i.Why, " ") < 4 || !strings.HasSuffix(i.Why, ".") {
				t.Errorf("%s/%s no explica para qué: %q", r.ID, i.Name, i.Why)
			}
		}
	}
	paper, _ := List("paper")
	fabric, _ := List("fabric")
	vanilla, _ := List("vanilla")
	if len(paper) < 4 || len(fabric) < 2 || len(vanilla) != 0 || paper[0].Kind != content.Plugin {
		t.Errorf("%d %d %d", len(paper), len(fabric), len(vanilla))
	}
	if _, err := Find("nada"); !fault.Is(err, fault.KindNotFound) {
		t.Error(err)
	}
}

func TestBadRecipesAreRejected(t *testing.T) {
	good := "schema: 1\nid: x\nversion: 1\nname: X\nsummary: x\nkind: plugin\nsoftware: [paper]\nitems:\n  - {id: a, name: A, why: para algo}\n"
	if list, err := read(fstest.MapFS{"data/x.yaml": {Data: []byte(good)}}); err != nil || list[0].Items[0].Source != "modrinth" {
		t.Fatal(list, err)
	}
	for what, body := range map[string]string{
		"campo raro":      good + "jar: https://x\n",
		"otro id":         strings.Replace(good, "id: x", "id: y", 1),
		"software de mod": strings.Replace(good, "[paper]", "[fabric]", 1),
		"no existe":       strings.Replace(good, "[paper]", "[spigot]", 1),
		"sin motivo":      strings.Replace(good, "para algo", "''", 1),
		"id tramposo":     strings.Replace(good, "id: a", "id: ../a", 1),
		"repetido":        good + "  - {id: a, name: B, why: x}\n",
		"dos tiendas":     good + "  - {id: b, name: B, why: x, source: hangar}\n",
		"no es yaml":      "{",
	} {
		if _, err := read(fstest.MapFS{"data/x.yaml": {Data: []byte(body)}}); err == nil {
			t.Errorf("%s: aceptada", what)
		}
	}
}

func setup(t *testing.T) (*lab.Lab, *Service, *instance.Instance) {
	t.Helper()
	l := lab.New(t)
	l.Paper("26.3", 1)
	engine := updates.New(updates.Options{
		Store: l.Store, Manager: l.Manager, Backups: l.Backups, Tasks: l.Tasks, Content: l.Library.Content, Releases: l.Minecraft.Releases, Modpacks: l.Library.Modpacks,
		Incidents: l.Doctor.Incidents, Audit: l.Audit, Log: l.Log, Settle: 200 * time.Millisecond, Ready: 30 * time.Second,
	})
	return l, &Service{l.Library.Content, engine}, l.Server("paper", "26.3")
}

func status(p Preview) string {
	var out []string
	for _, l := range p.Lines {
		out = append(out, l.Name+":"+l.Status)
	}
	return strings.Join(out, " ")
}

func TestRecipeIsShownThenAppliedOnlyIfConfirmed(t *testing.T) {
	l, s, inst := setup(t)
	// Los ids son los de la receta; la tienda de mentira usa el id también como nombre.
	const luck, core, grim, tab = "Vebnzrzj", "Lu3KuzdV", "LJNGWSvH", "gG7VFbG0"
	l.Publish(lab.Release{ID: "Lib", Version: "1.0"})
	l.Publish(lab.Release{ID: luck, Version: "1.0"})
	l.Publish(lab.Release{ID: core, Version: "1.0", Needs: []string{"Lib"}})
	l.Publish(lab.Release{ID: grim, Version: "1.0", MC: []string{"1.20"}})
	l.Publish(lab.Release{ID: tab, Version: "1.0"})
	if _, err := l.Library.Content.Install(l.Ctx, content.Place{Dir: inst.Dir()}, content.Install{Source: "modrinth", ID: luck}, nil); err != nil {
		t.Fatal(err)
	}
	p, _, err := s.Preview(l.Ctx, inst, "administrar", nil)
	if err != nil || status(p) != "LuckPerms:installed CoreProtect:install Grim Anticheat:skipped TAB:left_out Lib:dependency" || p.Lines[1].Version != "1.0" || p.Lines[2].Reason == "" || p.Confirm == "" {
		t.Fatalf("%s %+v %v", status(p), p, err)
	}
	if l.Jars(inst) != luck+"-1.0.jar" {
		t.Error("mirar no instala")
	}
	with, _, err := s.Preview(l.Ctx, inst, "administrar", []string{core, tab})
	if err != nil || !strings.Contains(status(with), "TAB:install") || with.Confirm == p.Confirm {
		t.Errorf("%s %v", status(with), err)
	}
	for _, confirm := range []string{"", "si", with.Confirm} {
		if _, err := s.Plan(l.Ctx, inst, "administrar", nil, confirm); !errors.Is(err, ErrChanged) {
			t.Errorf("%q: %v", confirm, err)
		}
	}
	// Si sale una versión nueva entre mirar y confirmar, hay que mirarla.
	l.Publish(lab.Release{ID: core, Version: "2.0", Needs: []string{"Lib"}})
	if _, err := s.Plan(l.Ctx, inst, "administrar", nil, p.Confirm); !errors.Is(err, ErrChanged) {
		t.Error(err)
	}
	p, _, err = s.Preview(l.Ctx, inst, "administrar", nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := s.Plan(l.Ctx, inst, "administrar", nil, p.Confirm)
	if err != nil || len(plan.Changes) != 2 || len(plan.Notes) != 1 {
		t.Fatalf("%+v %v", plan, err)
	}
	u, tk, err := s.Updates.Run(l.Ctx, inst, plan, updates.RunOptions{User: "ana", AutoRevert: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Wait(inst.ID(), tk); err != nil {
		t.Fatal(err)
	}
	if u, err = s.Updates.Get(l.Ctx, inst.ID(), u.ID); err != nil || u.Kind != updates.Recipe || u.Status != updates.Done || !u.Revertible || l.Jars(inst) != "Lib-1.0.jar "+core+"-2.0.jar "+luck+"-1.0.jar" {
		t.Errorf("%+v %v %s", u, err, l.Jars(inst))
	}
	// Todo puesto: no queda nada que hacer.
	if plan, err := s.Plan(l.Ctx, inst, "administrar", []string{core}, ""); err != nil || len(plan.Changes) != 0 {
		t.Errorf("%+v %v", plan, err)
	}
}

func TestPreviewRejects(t *testing.T) {
	l, s, inst := setup(t)
	for id, chosen := range map[string][]string{"nada": nil, "fabric-rendimiento": nil, "administrar": {"otra-cosa"}} {
		if _, _, err := s.Preview(l.Ctx, inst, id, chosen); err == nil {
			t.Errorf("%s aceptada", id)
		}
	}
	inst.SetInstalled("rota")
	if _, _, err := s.Preview(l.Ctx, inst, "administrar", nil); !fault.Is(err, fault.KindConflict) {
		t.Error(err)
	}
}
