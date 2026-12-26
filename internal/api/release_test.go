package api

import (
	"strings"
	"testing"
)

func TestTestTemplateShownForDevelopment(t *testing.T) {
	h := setup(t, "")
	h.api.ShowTestTemplate = true
	if body := h.admin().want(200, "GET", "/api/templates", "").body; !strings.Contains(body, `"id":"testgame"`) {
		t.Error("con la bandera debe verse")
	}
}

func TestTestTemplateIsHiddenInReleases(t *testing.T) {
	for version, shown := range map[string]bool{"0.1.0-beta.1": false, "v1.2.3": false, "0.1.0-dev": false, "prueba": false} {
		h := setup(t, "")
		h.api.Version = version
		body := h.admin().want(200, "GET", "/api/templates", "").body
		if got := strings.Contains(body, `"id":"testgame"`); got != shown {
			t.Errorf("%s: plantilla de prueba visible=%v", version, got)
		}
		if !strings.Contains(body, `"id":"minecraft-java"`) {
			t.Errorf("%s: falta Minecraft", version)
		}
	}
}
