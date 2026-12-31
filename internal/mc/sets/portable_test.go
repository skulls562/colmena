package sets

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
)

const good = `{"format":"colmena-profile","version":1,"name":" Mi pack ","software":"fabric","mc_version":"26.3",
	"items":[{"source":"modrinth","id":"A1","version_id":"v1","enabled":false},{"source":"hangar","id":"a/b-no"}]}`

func TestParse(t *testing.T) {
	x, err := Parse([]byte(strings.Replace(good, "a/b-no", "B2", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if x.Name != "Mi pack" || x.Software != "fabric" || x.MCVersion != "26.3" || len(x.Items) != 2 {
		t.Fatalf("%+v", x)
	}
	if a, b := x.Items[0], x.Items[1]; a.VersionID != "v1" || a.Enabled || !b.Enabled || b.Source != "hangar" {
		t.Errorf("%+v", x.Items)
	}
	twice := strings.Replace(good, `{"source":"hangar","id":"a/b-no"}`, `{"source":"modrinth","id":"A1"}`, 1)
	if x, err = Parse([]byte(twice)); err != nil || len(x.Items) != 1 {
		t.Errorf("repetidos: %+v %v", x, err)
	}
}

func TestParseRejects(t *testing.T) {
	file := func(change ...string) string {
		return strings.NewReplacer(append(change, "a/b-no", "B2")...).Replace(good)
	}
	many := make([]string, MaxItems+1)
	for i := range many {
		many[i] = fmt.Sprintf(`{"source":"modrinth","id":"m%d"}`, i)
	}
	for what, data := range map[string]string{
		"no es JSON":           `hola`,
		"otro formato":         file("colmena-profile", "otra-cosa"),
		"versión futura":       file(`"version":1`, `"version":2`),
		"campo desconocido":    file(`"name"`, `"url":"https://x","name"`),
		"campo en elemento":    file(`"enabled":false`, `"path":"/etc"`),
		"dos objetos":          file() + `{}`,
		"sin nombre":           file(" Mi pack ", "  "),
		"nombre largo":         file(" Mi pack ", strings.Repeat("a", maxName+1)),
		"nombre con control":   file(" Mi pack ", `a\u0007b`),
		"nombre con bidi":      file(" Mi pack ", "a\u202eb"),
		"software":             file("fabric", "vanilla"),
		"versión de Minecraft": file("26.3", "../26.3"),
		"id con ruta":          file(`"A1"`, `"../A1"`),
		"id larguísimo":        file(`"A1"`, `"`+strings.Repeat("a", 65)+`"`),
		"tienda rara":          file(`"modrinth"`, `"mo/drinth"`),
		"versión rara":         file(`"v1"`, `"v 1"`),
		"demasiados":           `{"format":"colmena-profile","version":1,"name":"a","software":"fabric","mc_version":"26.3","items":[` + strings.Join(many, ",") + `]}`,
		"demasiado grande":     file() + strings.Repeat(" ", MaxFile),
	} {
		if _, err := Parse([]byte(data)); !fault.Is(err, fault.KindInvalid) && !fault.Is(err, fault.KindTooLarge) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func TestExportCarriesNothingPersonal(t *testing.T) {
	x := Set{ID: "secreto", Name: "Mi pack", Software: "fabric", MCVersion: "26.3", Rev: 7, Items: []content.SetItem{
		{Source: "modrinth", ID: "A1", Slug: "sodio", Name: "Sodio", VersionID: "v1", Version: "1.0"},
	}}
	data, err := json.Marshal(Export(x))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"format":"colmena-profile","version":1,"name":"Mi pack","software":"fabric","mc_version":"26.3","items":[{"source":"modrinth","id":"A1","version_id":"v1","enabled":false}]}`
	if string(data) != want {
		t.Errorf("%s", data)
	}
	back, err := Parse(data)
	if err != nil || back.Items[0].VersionID != "v1" || back.Items[0].Enabled {
		t.Errorf("%+v %v", back, err)
	}
}

func TestPreview(t *testing.T) {
	s, _ := setup(t)
	x := Set{Name: "a", Software: "fabric", MCVersion: "26.3", Items: []content.SetItem{
		item("una", "sodio"), item("una", "A1"), item("una", "nada"), item("una", "forja"), item("una", "pack"), item("nadie", "x"),
	}}
	p, err := s.Preview(ctx, x)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, l := range p.Left {
		left = append(left, l.Name+":"+l.Why)
	}
	want := "nada:missing Forja:incompatible Pack:incompatible x:store"
	if ids(p.Set) != "A1" || strings.Join(left, " ") != want {
		t.Errorf("%q %q", ids(p.Set), left)
	}
	if list, _ := s.List(ctx, "ana"); len(list) != 0 {
		t.Error("la vista previa no debe guardar nada")
	}
}

func TestFromPack(t *testing.T) {
	s, a := setup(t)
	a.id = "modrinth"
	s = New(nil, content.New(nil, identifier{a, map[string]content.Version{"aaa": {ID: "A1-1", ProjectID: "A1"}}}))
	p, err := s.FromPack(ctx, "  Pack\u0007 "+strings.Repeat("x", 80), "fabric", "26.3", []content.PackMod{
		{File: "mods/sodio.jar", Sum: "aaa"}, {File: "mods/casero.jar", Sum: "bbb"}, {File: "mods/vista.jar", Sum: "ccc", Group: content.ClientSide},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(p.Set.Name)) > maxName || !strings.HasPrefix(p.Set.Name, "Pack x") || ids(p.Set) != "A1" || p.Set.Items[0].VersionID != "A1-1" {
		t.Errorf("%+v", p.Set)
	}
	if len(p.Left) != 2 || p.Left[0].Name != "vista.jar" || p.Left[0].Why != content.LeftClient || p.Left[1].Name != "casero.jar" || p.Left[1].Why != content.LeftUnknown {
		t.Errorf("%+v", p.Left)
	}
}

type identifier struct {
	*shop
	known map[string]content.Version
}

func (i identifier) Identify(context.Context, []string) (map[string]content.Version, error) {
	return i.known, nil
}
