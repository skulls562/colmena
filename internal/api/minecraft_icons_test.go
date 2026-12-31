package api

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/store"
)

func pictureOf(t *testing.T, side int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestContentIcons(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	const address = "https://cdn.modrinth.com/data/main/icon.png"
	h.mc.Set(address, pictureOf(t, 96))
	h.mc.Set("https://malo.example/x.png", pictureOf(t, 96))
	h.mc.Set(modrinthAPI+"search", []byte(`{"total_hits":1,"hits":[{"project_id":"main","slug":"main","title":"Main","icon_url":"`+address+`","latest_version":"mainv1","categories":["paper"],"versions":["26.3"]}]}`))
	h.mc.Set(modrinthAPI+"projects", []byte(`[{"id":"main","slug":"main","title":"Main","icon_url":"`+address+`"},{"id":"lib","slug":"lib","title":"Lib"},{"id":"malo","slug":"malo","title":"Malo","icon_url":"https://malo.example/x.png"}]`))
	adm := h.admin()
	id := adm.minecraft()
	look := h.member(adm, "mira", "viewer")
	base := "/api/instances/" + id + "/content"
	const icon = "/api/minecraft/content/modrinth/main/icon"

	var found struct{ Hits []hitView }
	look.want(200, "GET", "/api/minecraft/content/search?q=main", "").into(t, &found)
	if len(found.Hits) != 1 || found.Hits[0].Icon != icon || strings.Contains(look.do("GET", "/api/minecraft/content/search?q=main", "").body, "cdn.modrinth.com") {
		t.Errorf("la dirección de fuera no sale: %+v", found.Hits)
	}
	r := look.want(200, "GET", icon, "")
	if r.header.Get("Content-Type") != "image/png" || !strings.Contains(r.header.Get("Content-Security-Policy"), "sandbox") || r.header.Get("X-Content-Type-Options") != "nosniff" || len(r.body) == 0 {
		t.Errorf("%v", r.header)
	}
	for _, path := range []string{
		"/api/minecraft/content/modrinth/lib/icon",  // no tiene
		"/api/minecraft/content/modrinth/nada/icon", // no existe
		"/api/minecraft/content/modrinth/malo/icon", // la tienda da una dirección de otro sitio
		"/api/minecraft/content/curseforge/1/icon",  // sin clave
		"/api/minecraft/content/nadie/1/icon",
		"/api/minecraft/content/modrinth/https:%2F%2Fmalo.example%2Fx.png/icon",
	} {
		look.want(204, "GET", path, "")
	}
	for _, hit := range h.mc.Hits() {
		if strings.HasPrefix(hit, "malo.example") {
			t.Error("se pidió algo a un sitio que no es de la tienda")
		}
	}

	// Inventar ids no gasta el cupo que la tienda da al equipo; lo ya conocido sigue saliendo.
	before := len(h.mc.Hits())
	for i := range iconLookupsPerMinute + 20 {
		look.want(204, "GET", fmt.Sprintf("/api/minecraft/content/modrinth/raro%d/icon", i), "")
	}
	if asked := len(h.mc.Hits()) - before; asked > iconLookupsPerMinute {
		t.Errorf("%d consultas a la tienda", asked)
	}
	look.want(200, "GET", icon, "")

	op := h.editor(adm, "opera")
	op.want(201, "POST", base, `{"source":"modrinth","content_id":"main"}`)
	descriptor := map[string]string{"META-INF/mods.toml": "logoFile=\"logo.png\"\n[[mods]]\nmodId=\"mio\"\n", "plugin.yml": "name: Mio\nversion: '1'\n", "logo.png": string(pictureOf(t, 200))}
	for name, files := range map[string]map[string]string{"Mio.jar": descriptor, "Liso.jar": {"plugin.yml": "name: Liso\nversion: '1'\n"}} {
		if r := op.send(base+"/upload", name, zipped(t, files)); r.status != 201 {
			t.Fatalf("%d %s", r.status, r.body)
		}
	}
	var list struct{ Items []itemView }
	look.want(200, "GET", base, "").into(t, &list)
	icons := map[string]string{}
	for _, i := range list.Items {
		icons[i.Name] = i.Icon
	}
	if icons["Main"] != icon || icons["Lib"] != "" || icons["Liso"] != "" || !strings.HasPrefix(icons["Mio"], base+"/") {
		t.Fatalf("%q", icons)
	}
	drawn := look.want(200, "GET", icons["Mio"], "")
	if cfg, err := png.DecodeConfig(strings.NewReader(drawn.body)); err != nil || cfg.Width != jarIconSide {
		t.Errorf("%+v %v", cfg, err)
	}
	h.shareWith("sinarchivos", store.Grant{Caps: store.CapView, Level: store.LevelViewer}).want(403, "GET", icons["Mio"], "")

	var set setView
	op.want(201, "POST", "/api/minecraft/sets", `{"name":"x","software":"paper","mc_version":"26.3","items":[{"source":"modrinth","id":"main"},{"source":"modrinth","id":"lib"}]}`).into(t, &set)
	op.want(200, "GET", "/api/minecraft/sets/"+set.ID, "").into(t, &set)
	if set.Items[0].Icon != icon || set.Items[1].Icon != "" {
		t.Errorf("%+v", set.Items)
	}
}

// Un icono de 1 MB puede dar 4096×4096 píxeles: redibujarlo una y otra vez ocupaba el equipo y la cola de las portadas.
func TestBigJarIconsAreRationed(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	base := "/api/instances/" + adm.minecraft() + "/content"
	for name, side := range map[string]int{"Grande": 1100, "Chico": 64} {
		files := map[string]string{"META-INF/mods.toml": "logoFile=\"logo.png\"\n[[mods]]\nmodId=\"" + name + "\"\n", "plugin.yml": "name: " + name + "\nversion: '1'\n", "logo.png": string(pictureOf(t, side))}
		if r := adm.send(base+"/upload", name+".jar", zipped(t, files)); r.status != 201 {
			t.Fatalf("%d %s", r.status, r.body)
		}
	}
	var list struct{ Items []itemView }
	adm.want(200, "GET", base+"?updates=false", "").into(t, &list)
	icons := map[string]string{}
	for _, i := range list.Items {
		icons[i.Name] = i.Icon
	}
	for range iconLookupsPerMinute {
		adm.want(200, "GET", icons["Grande"], "")
	}
	adm.want(204, "GET", icons["Grande"], "")
	adm.want(200, "GET", icons["Chico"], "")
}
