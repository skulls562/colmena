package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/mc/textures"
	"github.com/skulls562/colmena/internal/mc/versions"
)

func offlineTextures(dir string) *textures.Service {
	return textures.New(textures.Options{Dir: dir, Client: func(context.Context) (versions.File, string, error) {
		return versions.File{}, "", errors.New("sin red")
	}})
}

func TestTexturesWelcomeAsksOnlyTheMachineOwnerUntilDecided(t *testing.T) {
	for _, decision := range []string{`{"enabled":false}`, `{"enabled":true,"accept_eula":true}`} {
		h := setup(t, "")
		h.api.Textures = offlineTextures(filepath.Join(h.dir, "textures"))
		adm := h.admin()
		other := h.owner("otra")
		asks := func(c *client) bool {
			return strings.Contains(c.want(200, "GET", "/api/textures", "").body, `"ask":true`)
		}
		if !asks(adm) || asks(other) {
			t.Fatal("solo se le pregunta a la dueña del equipo")
		}
		// Un intento sin aceptar el EULA no decide nada.
		adm.want(400, "PUT", "/api/settings/textures", `{"enabled":true}`)
		if !asks(adm) {
			t.Fatal("sin aceptar sigue sin decidir")
		}
		adm.want(200, "PUT", "/api/settings/textures", decision)
		h.api.Textures.Wait()
		// Ni aunque se vacíe la auditoría, ni aunque la descarga haya fallado.
		if asks(adm) {
			t.Fatalf("tras %s no se vuelve a preguntar", decision)
		}
		if v, err := h.api.Store.Setting(context.Background(), settingTexturesDecided); err != nil || v == "" {
			t.Fatalf("la decisión no quedó guardada: %q %v", v, err)
		}
	}
}

func TestTexturesWelcomeRespectsAnEarlierDecision(t *testing.T) {
	h := setup(t, "")
	dir := filepath.Join(h.dir, "textures")
	h.api.Textures = offlineTextures(dir)
	adm := h.admin()
	// Quien actualiza y ya las tenía.
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "listo"), []byte("1.21"), 0o600); err != nil {
		t.Fatal(err)
	}
	if body := adm.want(200, "GET", "/api/textures", "").body; strings.Contains(body, `"ask"`) {
		t.Errorf("ya las tiene: %s", body)
	}
	// Quien actualiza y las había activado y quitado antes: solo queda la auditoría.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	Audit(h.api.Store, h.api.Log, "", "admin", "settings.textures", "", "borradas", nil)
	if body := adm.want(200, "GET", "/api/textures", "").body; strings.Contains(body, `"ask"`) {
		t.Errorf("ya había decidido: %s", body)
	}
}
