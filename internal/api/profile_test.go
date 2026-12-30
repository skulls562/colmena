package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/imagefit"
	"github.com/skulls562/colmena/internal/store"
)

func TestProfile(t *testing.T) {
	h := setup(t, "")
	h.api.DataDir = h.dir
	adm := h.admin()
	id := adm.instance()
	ana := h.member(adm, "ana", store.LevelViewer)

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

// Sin completar un 2FA obligatorio, home: instance:<id> no sirve de oráculo de instancias.
func TestProfileHomeRequiresTwoFactor(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	op := h.member(adm, "opera", store.LevelOperator)
	op.want(200, "PATCH", "/api/me/profile", fmt.Sprintf(`{"home":"instance:%s"}`, id))

	adm.want(200, "PUT", "/api/settings/security", `{"totp_required_roles":["member"]}`)

	var me struct{ Profile profileView }
	op.want(200, "GET", "/api/me", "").into(t, &me)
	if me.Profile.Home != "" {
		t.Errorf("GET /api/me enseñó home con 2FA pendiente: %q", me.Profile.Home)
	}
	real := op.want(403, "PATCH", "/api/me/profile", fmt.Sprintf(`{"home":"instance:%s"}`, id))
	fake := op.want(403, "PATCH", "/api/me/profile", `{"home":"instance:noexiste00"}`)
	if real.code() != "totp_setup_required" || real.body != fake.body {
		t.Errorf("oráculo en home: real=%s fake=%s", real.body, fake.body)
	}
	// Preferencias sin instancias siguen funcionando durante el alta de 2FA.
	op.want(200, "PATCH", "/api/me/profile", `{"lang":"en"}`)
}

// Subidas mayores que el límite se rechazan y la decodificación acota concurrencia respetando el contexto.
func TestAvatarDecodeConcurrencyAndSize(t *testing.T) {
	h := setup(t, "")
	h.api.DataDir = h.dir
	adm := h.admin()
	ana := h.member(adm, "ana", store.LevelViewer)

	big := strings.Repeat("x", imagefit.MaxBytes+10)
	ana.want(400, "PUT", "/api/me/avatar", big)

	h.api.imageDecode <- struct{}{}
	defer func() { <-h.api.imageDecode }()
	c, cancel := context.WithCancel(ctx)
	cancel()
	req := httptest.NewRequest(http.MethodPut, "/api/me/avatar", strings.NewReader("abc")).WithContext(c)
	if _, err := h.api.readImage(httptest.NewRecorder(), req, avatarSide, avatarSide); !errors.Is(err, context.Canceled) {
		t.Errorf("con turno ocupado y contexto cancelado: %v", err)
	}
}

// removeAvatar no sale de la carpeta avatars y putAvatar no escribe a través de un enlace simbólico.
func TestAvatarPathConfinementAndSymlink(t *testing.T) {
	h := setup(t, "")
	h.api.DataDir = h.dir
	adm := h.admin()
	ana := h.member(adm, "ana", store.LevelViewer)
	anaID := h.account("ana").ID

	dir := filepath.Join(h.dir, avatarsDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(h.dir, "fuera.png")
	if err := os.WriteFile(outside, []byte("no tocar"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.api.removeAvatar("../fuera"); err == nil {
		t.Error("removeAvatar debía rechazar salida de carpeta")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("removeAvatar borró fuera de avatars: %v", err)
	}

	t.Run("symlink", func(t *testing.T) {
		victim := filepath.Join(dir, "victima.png")
		if err := os.WriteFile(victim, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, anaID+".png")
		if err := os.Symlink(victim, link); err != nil {
			t.Skipf("sin permiso para crear enlaces simbólicos: %v", err)
		}
		var img bytes.Buffer
		if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
			t.Fatal(err)
		}
		ana.want(204, "PUT", "/api/me/avatar", img.String())
		got, err := os.ReadFile(victim)
		if err != nil || string(got) != "original" {
			t.Errorf("putAvatar escribió a través del enlace: %q %v", got, err)
		}
	})
}

// displayName rechaza rellenos invisibles, espacios no ASCII y UTF-8 inválido, pero admite texto normal.
func TestDisplayNameInvisibleChars(t *testing.T) {
	for _, bad := range []string{"a\u034fb", "\u3164", "\u2800", "\u115f", "a\u00a0b", "a\u200ab", "\xff"} {
		if _, err := displayName(bad); err == nil {
			t.Errorf("displayName aceptó %q", bad)
		}
	}
	if got, err := displayName(" Ána Ñ ❤️ "); err != nil || got != "Ána Ñ ❤️" {
		t.Errorf("displayName rechazó texto válido: %q %v", got, err)
	}
}
