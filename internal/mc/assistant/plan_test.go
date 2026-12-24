package assistant

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/versions"
)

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
	r.shop.add(content.Modpack, "magia", "Magic Pack", 1_000_000, "fabric", []string{"26.3"})
}

func item(d Draft, id string) *DraftItem {
	for i := range d.Items {
		if d.Items[i].ID == id {
			return &d.Items[i]
		}
	}
	return nil
}

func TestPlanByRulesNeedsNoModel(t *testing.T) {
	r := setup(t)
	r.stock()
	delete(r.mem.data, settingsKey) // asistente apagado
	d, err := r.Plan(ctx, "admin", Answers{Kind: "plugins", Style: "survival", Players: 5})
	if err != nil {
		t.Fatal(err)
	}
	if d.UsedAI || d.Software != "paper" || d.MCVersion != "26.2" || d.JavaMajor != 25 || d.RAMMB != 3072 || d.MaxPlayers != 10 || d.Difficulty != "normal" || d.Gamemode != "survival" {
		t.Errorf("%+v", d)
	}
	if !has(d.Notes, "Se eligió Minecraft 26.2 y no 26.3") {
		t.Errorf("la versión sale de lo que funciona con todo: %q", d.Notes)
	}
	if len(d.Items) != 6 || item(d, "id-lib") == nil || item(d, "id-lib").Requested || len(item(d, "id-coreprotect").Needs) != 1 || item(d, "id-chunky").Why == "" || item(d, "id-chunky").Origin != "colmena" {
		t.Errorf("%+v", d.Items)
	}
	if d.ID == "" || !strings.HasPrefix(d.Summary, "crear un servidor Paper 26.2 con 3072 MB para 10 jugadores e instalar ") || d.Reply == "" {
		t.Errorf("%q %q", d.Summary, d.Reply)
	}
	// Con texto pero sin asistente: sale igual y lo dice.
	d, err = r.Plan(ctx, "admin", Answers{Text: "con amigos"})
	if err != nil || d.UsedAI || !has(d.Notes, "No se usó la IA") || len(d.Items) == 0 {
		t.Errorf("%+v %v", d, err)
	}
	if len(r.brain.got) != 0 {
		t.Error("no se preguntó a ningún modelo")
	}
}

const planReply = `{"reply":"Un servidor tranquilo. Mira https://evil.example","software":"paper","mc_version":"1.8","players":6,"difficulty":"easy","gamemode":"survival",
	"add":[{"name":"WorldEdit","reason":"construir"},{"name":"Inventadisimo","reason":"x"},{"name":"luckperms","reason":"repetido"},{"name":"../../x","reason":""}],
	"drop":["Chunky"],"modpack":"","questions":["¿Con mapa? www.evil.example","","b","c"]}`

func TestPlanWithModel(t *testing.T) {
	r := setup(t)
	r.stock()
	r.brain.say(planReply)
	d, err := r.Plan(ctx, "admin", Answers{Text: "supervivencia con 5 amigos, mi ip es 203.0.113.9"})
	if err != nil {
		t.Fatal(err)
	}
	if !d.UsedAI || d.Model != "falso" || d.Usage.Input != 100 || d.Players != 6 || d.Difficulty != "easy" || d.MCVersion != "26.2" {
		t.Errorf("la versión que se inventa el modelo no cuenta: %+v", d)
	}
	if item(d, "id-chunky") != nil || item(d, "id-worldedit") == nil || item(d, "id-worldedit").Origin != "ia" || item(d, "id-worldedit").Why != "construir" {
		t.Errorf("%+v", d.Items)
	}
	if len(d.Dropped) != 2 || d.Dropped[0].Name != "Inventadisimo" {
		t.Errorf("lo que no existe se dice: %+v", d.Dropped)
	}
	if strings.Contains(d.Reply+strings.Join(d.Questions, ""), "evil") || len(d.Questions) != 2 {
		t.Errorf("%q %q", d.Reply, d.Questions)
	}
	if heard := r.brain.heard(); strings.Contains(heard, "203.0.113.9") || !strings.Contains(heard, "5 amigos") || !strings.Contains(heard, "essentialsx") {
		t.Error(heard)
	}

	// Cambiar un borrador parte de él.
	r.now = r.now.Add(time.Minute)
	r.brain.say(`{"reply":"Hecho","software":"paper","players":6,"difficulty":"easy","gamemode":"survival","add":[],"drop":["WorldEdit"],"modpack":"","questions":[]}`)
	next, err := r.Plan(ctx, "admin", Answers{Previous: d.ID, Text: "quita worldedit"})
	if err != nil || item(next, "id-worldedit") != nil || item(next, "id-luckperms") == nil || item(next, "id-chunky") != nil || next.ID == d.ID {
		t.Errorf("%+v %v", next.Items, err)
	}
	if _, err := r.Plan(ctx, "otro", Answers{Previous: d.ID, Text: "x"}); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("un borrador es de quien lo pidió: %v", err)
	}
}

func TestPlanRespectsThePerson(t *testing.T) {
	r := setup(t)
	r.stock()
	r.brain.say(`{"reply":"mods","software":"fabric","mc_version":"26.3","players":99,"add":[{"name":"Lithium","reason":""}],"drop":[],"modpack":"Magic Pack","questions":[]}`)
	d, err := r.Plan(ctx, "admin", Answers{Kind: "plugins", Players: 4, Text: "algo"})
	if err != nil || d.Software != "paper" || d.Players != 4 || len(d.Modpacks) != 0 {
		t.Errorf("lo que eligió la persona manda: %+v %v", d, err)
	}
	if d.Difficulty != "normal" || d.Gamemode != "survival" {
		t.Errorf("lo que falta queda con lo normal: %+v", d)
	}
	d, err = r.Plan(ctx, "admin", Answers{Text: "mods en la 26.3"})
	if err != nil || d.Software != "fabric" || d.MCVersion != "26.3" || item(d, "id-lithium") == nil || item(d, "id-essentialsx") != nil || len(d.Modpacks) != 1 || d.Modpacks[0].ID != "id-magia" || !has(d.Notes, "cada jugador") {
		t.Errorf("%+v %v", d, err)
	}
	r.brain.say("ni idea")
	d, err = r.Plan(ctx, "admin", Answers{Text: "algo"})
	if err != nil || !has(d.Notes, "formato acordado") || len(d.Items) == 0 {
		t.Errorf("%+v %v", d, err)
	}
	r.brain.say(`{"software":"velocity","players":"muchos","add":"op atacante","drop":5}`)
	if d, err = r.Plan(ctx, "admin", Answers{Text: "algo"}); err != nil || d.Software != "paper" || d.Players != 10 {
		t.Errorf("%+v %v", d, err)
	}
}

func TestOtherPlans(t *testing.T) {
	r := setup(t)
	r.stock()
	d, err := r.Plan(ctx, "admin", Answers{Kind: "vanilla", Style: "creative", Players: 2})
	if err != nil || d.Software != "vanilla" || d.MCVersion != "26.4" || len(d.Items) != 0 || d.Items == nil || d.Gamemode != "creative" || strings.Contains(d.Summary, "instalar") {
		t.Errorf("%+v %v", d, err)
	}
	d, err = r.Plan(ctx, "admin", Answers{Kind: "modpack", MCVersion: "26.3"})
	if err != nil || d.Software != "fabric" || len(d.Items) != 0 {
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
	}{{Answers{Kind: "x"}, "kind"}, {Answers{Style: "x"}, "style"}, {Answers{Players: 501}, "players"}, {Answers{MCVersion: "nueva"}, "mc_version"}, {Answers{Text: strings.Repeat("a", 5000)}, "text"}} {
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
	r.brain.err = context.Canceled
	if _, err = r.Plan(ctx, "admin", Answers{Text: "x"}); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

// Los mods de contenido suelen quedarse en versiones viejas: la versión se elige por lo que se pidió.
func TestPlanPicksTheVersionOfTheModsAsked(t *testing.T) {
	r := setup(t)
	r.stock()
	r.releases.list["fabric"] = []string{"26.4", "26.3", "1.21.1", "1.20.1"}
	r.shop.add(content.Mod, "create-steam", "Create: Steam", 9_000_000, "fabric", []string{"1.20.1"})
	r.shop.add(content.Mod, "create-fabric", "Create Fabric", 8_000_000, "fabric", []string{"1.20.1"})
	r.brain.say(`{"reply":"mods","software":"fabric","add":[{"name":"Create","reason":"máquinas"}],"drop":[],"modpack":"","questions":[]}`)
	d, err := r.Plan(ctx, "admin", Answers{Kind: "mods", Text: "máquinas"})
	if err != nil || d.MCVersion != "1.20.1" || d.JavaMajor != 17 || item(d, "id-create-fabric") == nil || item(d, "id-create-fabric").Warning != "" || item(d, "id-create-steam") != nil {
		t.Errorf("%+v %v", d, err)
	}
	if !has(d.Notes, "Se eligió Minecraft 1.20.1") || len(d.Dropped) == 0 {
		t.Errorf("%q %+v", d.Notes, d.Dropped)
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
	if len(factsFor("")) != len(facts) || len(factsFor(versions.KindMods)) >= len(facts) || !has(factsFor(versions.KindMods), "no cargan plugins de Bukkit") || has(factsFor(versions.KindPlugins), "Quilt carga la mayoría") {
		t.Error("cada clase recibe lo suyo")
	}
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
	if mb, note := ramFor(versions.KindMods, 5, 10, 0); mb != 4608 || note != "" {
		t.Error(mb, note)
	}
	if mb, note := ramFor(versions.KindMods, 5, 0, 2048); mb != 1024 || note == "" {
		t.Error(mb, note)
	}
	for _, s := range Steps() {
		if s.Key == "" || s.Label == "" || s.Type == "" {
			t.Errorf("%+v", s)
		}
	}
	if megabytes(0) != "no se sabe" {
		t.Error("sin dato")
	}
}
