package hangar

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/mctest"
)

var ctx = context.Background()

func setup(t *testing.T) (*Source, *mctest.Fake) {
	t.Helper()
	fake := mctest.New(t)
	for path, name := range map[string]string{
		"projects": "search", "projects/12": "project", "projects/31": "dependency", "projects/12/versions": "versions", "versions/36442": "version",
	} {
		body, err := os.ReadFile("testdata/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		fake.Set(api+path, body)
	}
	return New(feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: "Colmena/prueba", HTTP: fake.Client(), Sleep: func(context.Context, time.Duration) error { return nil }})), fake
}

func TestSearch(t *testing.T) {
	s, fake := setup(t)
	for _, q := range []content.Query{{Kind: content.Plugin, Text: "via", MCVersion: "26.3", Loaders: []string{"folia"}}, {Kind: content.Plugin, Page: 2}} {
		got, err := s.Search(ctx, q)
		if err != nil || len(got.Hits) == 0 || got.Total == 0 {
			t.Fatalf("%+v, %v", got, err)
		}
		if h := got.Hits[0]; h.ID != "12" || h.Name != "ViaBackwards" || h.Author != "ViaVersion" || !slices.Equal(h.Loaders, []string{"paper", "folia"}) || h.URL != "https://hangar.papermc.io/ViaVersion/ViaBackwards" {
			t.Errorf("%+v", h)
		}
	}
	fake.Fail(503)
	if _, err := s.Search(ctx, content.Query{Text: "otra"}); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("%v", err)
	}
}

func TestVersions(t *testing.T) {
	s, _ := setup(t)
	target, _ := content.TargetFor("paper", "26.3")
	list, err := s.Versions(ctx, "12", target)
	if err != nil || len(list) == 0 {
		t.Fatalf("%+v, %v", list, err)
	}
	v := list[0]
	if v.ProjectID != "12" || v.File.Algorithm != "sha256" || len(v.File.Sum) != 64 || !strings.HasPrefix(v.File.URL, "https://"+host+"/") || v.Channel != content.Beta || v.Manual != "" {
		t.Errorf("%+v", v)
	}
	if !slices.ContainsFunc(v.Dependencies, func(d content.Dependency) bool { return d.ID == "31" && d.Kind == content.Required }) {
		t.Errorf("%+v", v.Dependencies)
	}
	folia, _ := content.TargetFor("folia", "26.3")
	if list, err := s.Versions(ctx, "12", folia); err != nil || len(list) == 0 || !folia.Fits(list[0]) {
		t.Errorf("%+v, %v", list, err)
	}
	mods, _ := content.TargetFor("fabric", "26.3")
	if list, err := s.Versions(ctx, "12", mods); err != nil || len(list) != 0 {
		t.Errorf("%+v, %v", list, err)
	}
	one, err := s.Version(ctx, "", "36442")
	if err != nil || one.ID != "36442" || one.Channel != content.Release {
		t.Errorf("%+v, %v", one, err)
	}
	for _, id := range []string{"99", "../x"} {
		if _, err := s.Version(ctx, "", id); !fault.Is(err, fault.KindNotFound) {
			t.Errorf("%s: %v", id, err)
		}
		if _, err := s.Versions(ctx, id, target); !fault.Is(err, fault.KindNotFound) {
			t.Errorf("%s: %v", id, err)
		}
	}
	projects, err := s.Projects(ctx, []string{"12", "31", "99"})
	if err != nil || len(projects) != 2 || projects[1].Name != "ViaVersion" || projects[0].Icon != "https://"+s.IconHosts()[0]+"/avatars/project/12.webp?v=1" {
		t.Errorf("%+v, %v", projects, err)
	}
	if i := s.Info(); i.ID != ID || i.NeedsKey || len(s.Hosts()) != 1 {
		t.Errorf("%+v", i)
	}
}

// Muchos plugines, como EssentialsX, alojan sus archivos fuera y sin huella.
func TestExternalDownloadsAreManual(t *testing.T) {
	s, fake := setup(t)
	target, _ := content.TargetFor("paper", "26.3")
	for external, want := range map[string]string{
		"https://github.com/EssentialsX/Essentials/releases/tag/2.22.1": "https://github.com/EssentialsX/Essentials/releases/tag/2.22.1",
		"javascript:alert(1)": "su página en Hangar",
	} {
		s.f = feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: "Colmena/prueba", HTTP: fake.Client()})
		fake.Set(api+"projects/12/versions", []byte(`{"pagination":{"count":1},"result":[{"id":5,"name":"1","channel":{"name":"Alpha"},"downloads":{"PAPER":{"fileInfo":null,"externalUrl":"`+external+`","downloadUrl":null}},"pluginDependencies":{"PAPER":[{"name":"Vault","projectId":null,"required":true}]},"platformDependencies":{"PAPER":["26.3"]}}]}`))
		list, err := s.Versions(ctx, "12", target)
		if err != nil || len(list) != 1 || list[0].Manual != want || list[0].File.URL != "" || list[0].Channel != content.Alpha || list[0].ProjectID != "12" || list[0].Dependencies[0].ID != "" {
			t.Errorf("%+v, %v", list, err)
		}
	}
}
