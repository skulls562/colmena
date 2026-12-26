package planner

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/mc/versions"
)

var ctx = context.Background()

// shop es una tienda de mentira que se hace pasar por Modrinth.
type shop struct {
	projects []content.Project
	versions map[string][]content.Version
	err      error
	asked    []string
}

func (s *shop) Info() content.Info {
	return content.Info{ID: modrinth.ID, Name: "Modrinth", Kinds: []content.Kind{content.Plugin, content.Mod, content.Modpack}}
}
func (s *shop) Hosts() []string { return []string{"cdn.modrinth.com"} }

func (s *shop) Search(_ context.Context, q content.Query) (content.Results, error) {
	s.asked = append(s.asked, q.Text)
	out := content.Results{Hits: []content.Hit{}}
	for _, p := range s.projects {
		if p.Kind == q.Kind && (content.Resembles(p.Name, q.Text) || content.Resembles(p.Slug, q.Text) || strings.Contains(p.Summary, q.Text)) {
			out.Hits = append(out.Hits, content.Hit{Project: p})
		}
	}
	return out, s.err
}

func (s *shop) Projects(_ context.Context, ids []string) ([]content.Project, error) {
	var out []content.Project
	for _, p := range s.projects {
		if slices.Contains(ids, p.ID) || slices.Contains(ids, p.Slug) {
			out = append(out, p)
		}
	}
	return out, s.err
}

func (s *shop) Versions(_ context.Context, id string, t content.Target) ([]content.Version, error) {
	var out []content.Version
	for _, v := range s.versions[id] {
		if t.Software == "" || t.Fits(v) {
			out = append(out, v)
		}
	}
	return out, s.err
}

func (s *shop) Version(_ context.Context, project, id string) (content.Version, error) {
	for _, v := range s.versions[project] {
		if v.ID == id {
			return v, s.err
		}
	}
	return content.Version{}, fault.NotFound("no existe")
}

// add publica algo con una versión para esas versiones de Minecraft.
func (s *shop) add(kind content.Kind, slug, name string, downloads int64, loader string, mc []string, needs ...string) {
	id := "id-" + slug
	s.projects = append(s.projects, content.Project{ID: id, Slug: slug, Name: name, Summary: "Resumen de " + name, Author: "ana", URL: "https://modrinth.com/project/" + id,
		Downloads: downloads, Kind: kind, Loaders: []string{loader}, MCVersions: mc, Side: content.Side{Client: content.SupportOptional, Server: content.SupportRequired}})
	v := content.Version{ID: "v-" + slug, ProjectID: id, Number: "1.0", Channel: content.Release, Loaders: []string{loader}, MCVersions: mc,
		File: content.File{Name: slug + ".jar", URL: "https://cdn.modrinth.com/" + slug + ".jar", Algorithm: "sha512", Sum: strings.Repeat("a", 128), Size: 10}}
	for _, n := range needs {
		v.Dependencies = append(v.Dependencies, content.Dependency{ID: "id-" + n, Kind: content.Required})
	}
	if s.versions == nil {
		s.versions = map[string][]content.Version{}
	}
	s.versions[id] = append(s.versions[id], v)
}

type releases struct {
	list map[string][]string
	err  error
}

func (r releases) Versions(_ context.Context, software string) (versions.List, error) {
	var out versions.List
	for _, id := range r.list[software] {
		out.Versions = append(out.Versions, versions.Version{ID: strings.TrimSuffix(id, "?"), Stable: !strings.HasSuffix(id, "?")})
	}
	return out, r.err
}

type rig struct {
	*Service
	shop     *shop
	releases *releases
	now      time.Time
}

func setup(t *testing.T) *rig {
	t.Helper()
	r := &rig{shop: &shop{}, now: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC),
		releases: &releases{list: map[string][]string{
			"paper": {"26.4?", "26.3", "26.2", "26.1"}, "fabric": {"26.4", "26.3", "26.2"}, "vanilla": {"26.4", "26.3"}, "neoforge": {"26.3"},
		}}}
	r.Service = New(Options{Content: content.New(nil, r.shop), Releases: r.releases,
		HostRAMMB: func() int { return 16384 }, Now: func() time.Time { return r.now }})
	return r
}

func has(list []string, want string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.Contains(s, want) })
}

func field(err error) string {
	var f *fault.Error
	if errors.As(err, &f) {
		return f.Field
	}
	return ""
}

// stock llena la tienda con lo que proponen las reglas para sobrevivir con plugins, y algo más.
func (r *rig) stock() {
	all := []string{"26.1", "26.2", "26.3"}
	for slug, name := range map[string]string{"essentialsx": "EssentialsX", "luckperms": "LuckPerms", "griefprevention": "GriefPrevention", "chunky": "Chunky", "worldedit": "WorldEdit"} {
		r.shop.add(content.Plugin, slug, name, 1_000_000, "paper", all)
	}
	r.shop.add(content.Plugin, "coreprotect", "CoreProtect", 600_000, "paper", []string{"26.1", "26.2"}, "lib")
	r.shop.add(content.Plugin, "lib", "Lib", 10, "paper", all)
	r.shop.add(content.Mod, "fabric-api", "Fabric API", 1_000_000, "fabric", []string{"26.4", "26.3"})
	r.shop.add(content.Mod, "lithium", "Lithium", 1_000_000, "fabric", []string{"26.4", "26.3"}, "fabric-api")
}

func item(d Draft, id string) *DraftItem {
	for i := range d.Items {
		if d.Items[i].ID == id {
			return &d.Items[i]
		}
	}
	return nil
}

func TestPlanByRules(t *testing.T) {
	r := setup(t)
	r.stock()
	d, err := r.Plan(ctx, "admin", Answers{Kind: "plugins", Style: "survival", Players: 5})
	if err != nil {
		t.Fatal(err)
	}
	if d.Software != "paper" || d.MCVersion != "26.2" || d.JavaMajor != 25 || d.RAMMB != 3072 || d.MaxPlayers != 10 || d.Difficulty != "normal" || d.Gamemode != "survival" {
		t.Errorf("%+v", d)
	}
	if !has(d.Notes, "Se eligió Minecraft 26.2 y no 26.3") {
		t.Errorf("la versión sale de lo que funciona con todo: %q", d.Notes)
	}
	if len(d.Items) != 6 || item(d, "id-lib") == nil || item(d, "id-lib").Requested || len(item(d, "id-coreprotect").Needs) != 1 || item(d, "id-chunky").Why == "" {
		t.Errorf("%+v", d.Items)
	}
	if d.ID == "" || !strings.HasPrefix(d.Summary, "crear un servidor Paper 26.2 con 3072 MB para 10 jugadores e instalar ") {
		t.Errorf("%q", d.Summary)
	}
}

func TestOtherPlans(t *testing.T) {
	r := setup(t)
	r.stock()
	d, err := r.Plan(ctx, "admin", Answers{Kind: "vanilla", Style: "creative", Players: 2})
	if err != nil || d.Software != "vanilla" || d.MCVersion != "26.4" || len(d.Items) != 0 || d.Items == nil || d.Gamemode != "creative" || strings.Contains(d.Summary, "instalar") {
		t.Errorf("%+v %v", d, err)
	}
	if d, err = r.Plan(ctx, "admin", Answers{Kind: "mods", Players: 500}); err != nil || d.RAMMB != 7680 || !has(d.Notes, "no cabe") && !has(d.Notes, "caben") {
		t.Errorf("no se pide más memoria de la que hay: %d %q %v", d.RAMMB, d.Notes, err)
	}
	if _, err := r.Plan(ctx, "admin", Answers{MCVersion: "1.2.5"}); field(err) != "mc_version" {
		t.Error(err)
	}
	for _, bad := range []struct {
		a     Answers
		field string
	}{{Answers{Kind: "x"}, "kind"}, {Answers{Style: "x"}, "style"}, {Answers{Players: 501}, "players"}, {Answers{MCVersion: "nueva"}, "mc_version"}, {Answers{Kind: "modpack"}, "kind"}} {
		if _, err := r.Plan(ctx, "admin", bad.a); field(err) != bad.field {
			t.Errorf("%+v: %v", bad.a, err)
		}
	}
	r.shop.err = fault.Unavailable("sin red")
	if d, err = r.Plan(ctx, "admin", Answers{}); err != nil || len(d.Items) != 0 || !has(d.Notes, "sin plugins ni mods") {
		t.Errorf("sin Modrinth el plan sale igual: %+v %v", d, err)
	}
	r.releases.err = fault.Unavailable("sin red")
	if _, err = r.Plan(ctx, "admin", Answers{}); !fault.Is(err, fault.KindUnavailable) {
		t.Error(err)
	}
	r.releases.err, r.releases.list = nil, map[string][]string{"paper": {"26.4?"}}
	if _, err = r.Plan(ctx, "admin", Answers{}); !fault.Is(err, fault.KindUnavailable) {
		t.Error(err)
	}
}

func TestDraftsExpireAndAreUsedOnce(t *testing.T) {
	r := setup(t)
	r.stock()
	d, err := r.Plan(ctx, "admin", Answers{Kind: "plugins"})
	if err != nil {
		t.Fatal(err)
	}
	if items, err := d.Only(nil); err != nil || len(items) != 5 {
		t.Errorf("sin elegir va todo lo pedido, y las dependencias van solas: %+v %v", items, err)
	}
	if items, err := d.Only([]string{"id-chunky"}); err != nil || len(items) != 1 {
		t.Errorf("%+v %v", items, err)
	}
	if items, err := d.Only([]string{}); err != nil || len(items) != 0 {
		t.Errorf("elegir nada es nada: %+v %v", items, err)
	}
	if _, err := d.Only([]string{"id-otro"}); field(err) != "items" {
		t.Error("solo lo que está en el plan")
	}
	if _, err := r.Take("otro", d.ID); err == nil {
		t.Error("es de admin")
	}
	if _, err := r.Take("admin", d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Take("admin", d.ID); err == nil {
		t.Error("no se crea dos veces")
	}
	r.Return(d)
	if _, err := r.Draft("admin", d.ID); err != nil {
		t.Error(err)
	}
	r.now = r.now.Add(draftLife + time.Second)
	if _, err := r.Draft("admin", d.ID); !fault.Is(err, fault.KindNotFound) {
		t.Error("caducan")
	}
	for i := range maxDrafts + 5 {
		r.keep(Draft{ID: strings.Repeat("x", i+1), Expires: r.now.Add(time.Hour + time.Duration(i))})
	}
	if len(r.drafts) != maxDrafts {
		t.Errorf("%d", len(r.drafts))
	}
}

func TestKnowledge(t *testing.T) {
	for _, kind := range []string{versions.KindPlugins, versions.KindMods} {
		for _, style := range styles {
			if len(recipes[kind][style]) == 0 {
				t.Errorf("falta la receta de %s para %s", kind, style)
			}
		}
	}
	for _, p := range recipeFor(versions.NeoForge, StyleTechnical) {
		if p.slug == "fabric-api" || p.slug == "carpet" {
			t.Error(p.slug)
		}
	}
	if mb, _, _, note := ramPlan(versions.KindMods, 5, 10, 0); mb != 4608 || note != "" {
		t.Error(mb, note)
	}
	if mb, _, _, note := ramPlan(versions.KindMods, 5, 0, 2048); mb != 1024 || note == "" {
		t.Error(mb, note)
	}
	for _, s := range Steps() {
		if s.Key == "" || s.Label == "" || s.Type == "" {
			t.Errorf("%+v", s)
		}
	}
}
