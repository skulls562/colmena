package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/store"
)

func TestProfile(t *testing.T) {
	h := setup(t, "")
	h.api.DataDir = h.dir
	adm := h.admin()
	id := adm.instance()
	ana := h.member(adm, "ana", store.RoleViewer)

	var me struct{ Profile profileView }
	ana.want(200, "PATCH", "/api/me/profile", fmt.Sprintf(`{"display_name":" Ana M ","accent":"agua","lang":"en","home":"instance:%s"}`, id)).into(t, &me)
	if me.Profile.DisplayName != "Ana M" || me.Profile.Accent != "agua" || me.Profile.Home != "instance:"+id {
		t.Fatalf("perfil = %+v", me.Profile)
	}
	odd := []string{strings.Repeat("a", 41), "a\nb", "a‮b", "a​b"}
	for _, name := range odd {
		data, _ := json.Marshal(map[string]string{"display_name": name})
		ana.want(400, "PATCH", "/api/me/profile", string(data))
	}
	ana.want(400, "PATCH", "/api/me/profile", `{"accent":"rosa"}`)

	// Un servidor escondido contesta como uno inventado y deja de ser el inicio.
	h.areas("ana", store.CapsAll, map[string]store.Caps{id: 0})
	hidden := ana.want(400, "PATCH", "/api/me/profile", fmt.Sprintf(`{"home":"instance:%s"}`, id))
	invented := ana.want(400, "PATCH", "/api/me/profile", `{"home":"instance:noexiste00"}`)
	if hidden.body != invented.body {
		t.Errorf("escondido = %s, inventado = %s", hidden.body, invented.body)
	}
	ana.want(200, "GET", "/api/me", "").into(t, &me)
	if me.Profile.Home != "" {
		t.Errorf("inicio = %q", me.Profile.Home)
	}

	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	userID := h.account("ana").ID
	file := filepath.Join(h.dir, avatarsDir, userID+".png")
	ana.want(404, "GET", "/api/me/avatar", "")
	ana.want(204, "PUT", "/api/me/avatar", img.String())
	ana.want(200, "GET", "/api/me/avatar", "")
	adm.want(200, "GET", "/api/users/"+userID+"/avatar", "")
	ana.want(403, "GET", "/api/users/"+userID+"/avatar", "")
	for range 4 {
		ana.want(204, "PUT", "/api/me/avatar", img.String())
	}
	ana.want(429, "PUT", "/api/me/avatar", img.String())
	adm.want(204, "DELETE", "/api/users/"+userID, fmt.Sprintf(`{"admin_password":%q}`, password))
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("la foto sigue ahí: %v", err)
	}
}
