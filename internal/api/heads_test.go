package api

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/skulls562/colmena/internal/mc/heads"
)

// headsMojang contesta los tres pasos sin abrir ningún puerto.
type headsMojang struct{ asked atomic.Int32 }

func (m *headsMojang) RoundTrip(r *http.Request) (*http.Response, error) {
	m.asked.Add(1)
	var body []byte
	switch r.URL.Host {
	case "api.mojang.com":
		body = []byte(`{"id":"853c80ef3c3749fdaa49938b674adae6"}`)
	case "sessionserver.mojang.com":
		value := `{"textures":{"SKIN":{"url":"http://textures.minecraft.net/texture/` + strings.Repeat("a", 64) + `"}}}`
		body = []byte(`{"properties":[{"name":"textures","value":"` + base64.StdEncoding.EncodeToString([]byte(value)) + `"}]}`)
	default:
		var out bytes.Buffer
		if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, 64, 64))); err != nil {
			return nil, err
		}
		body = out.Bytes()
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

func TestPlayerHeads(t *testing.T) {
	h := setup(t, "")
	mojang := &headsMojang{}
	h.api.Heads = heads.New(heads.Options{Dir: filepath.Join(h.dir, "cache", "cabezas"), HTTP: &http.Client{Transport: mojang}})
	adm := h.admin()
	other := h.owner("otra")

	(&client{h: h}).want(401, "GET", "/api/minecraft/heads/Jeb_", "")
	adm.want(400, "GET", "/api/minecraft/heads/con%20espacio", "")
	if mojang.asked.Load() != 0 {
		t.Fatal("sin sesión o sin nombre válido no se pregunta")
	}

	r := other.want(200, "GET", "/api/minecraft/heads/Jeb_", "")
	if r.header.Get("Content-Type") != "image/png" || !strings.HasPrefix(r.header.Get("Cache-Control"), "private") {
		t.Errorf("encabezados = %v", r.header)
	}
	if img, err := png.Decode(strings.NewReader(r.body)); err != nil || img.Bounds().Dx() != 64 {
		t.Errorf("imagen: %v", err)
	}

	// El interruptor es de la dueña del equipo y viene encendido.
	other.want(403, "GET", "/api/settings/heads", "")
	other.want(403, "PUT", "/api/settings/heads", `{"enabled":false}`)
	if body := adm.want(200, "GET", "/api/settings/heads", "").body; !strings.Contains(body, `"enabled":true`) {
		t.Errorf("de entrada: %s", body)
	}
	adm.want(400, "PUT", "/api/settings/heads", `{}`)
	if body := adm.want(200, "PUT", "/api/settings/heads", `{"enabled":false}`).body; !strings.Contains(body, `"enabled":false`) {
		t.Errorf("apagado: %s", body)
	}
	asked := mojang.asked.Load()
	other.want(204, "GET", "/api/minecraft/heads/Nuevo", "")
	other.want(204, "GET", "/api/minecraft/heads/Jeb_", "") // ni siquiera lo guardado
	if mojang.asked.Load() != asked {
		t.Error("apagado, se preguntó a Mojang")
	}
	if log := adm.want(200, "GET", "/api/audit?limit=20", "").body; !strings.Contains(log, "settings.player_heads") {
		t.Error("el cambio no quedó en la auditoría")
	}
}

func TestPlayerHeadsWithoutService(t *testing.T) {
	h := setup(t, "")
	h.admin().want(204, "GET", "/api/minecraft/heads/Jeb_", "")
}

func TestPlayerHeadsTraversalAndPerUserQuota(t *testing.T) {
	h := setup(t, "")
	mojang := &headsMojang{}
	h.api.Heads = heads.New(heads.Options{Dir: filepath.Join(h.dir, "cache", "cabezas"), HTTP: &http.Client{Transport: mojang}})
	adm := h.admin()
	other := h.owner("otra")

	for _, bad := range []string{"..%2f..%2fetc", "%2e%2e", "a%00b"} {
		r := other.do("GET", "/api/minecraft/heads/"+bad, "")
		if r.status != 400 && r.status != 404 {
			t.Errorf("%s: código %d", bad, r.status)
		}
	}
	if mojang.asked.Load() != 0 {
		t.Fatal("nombres maliciosos no deben consultar a Mojang")
	}

	// Una cuenta agotando su cupo por minuto no impide que otra saque una cabeza.
	for i := range 25 {
		other.want(200, "GET", "/api/minecraft/heads/spam"+strings.Repeat("a", 3)+string(rune('a'+i%26))+string(rune('0'+i/10)), "")
	}
	other.want(204, "GET", "/api/minecraft/heads/spamExtra1", "")
	adm.want(200, "GET", "/api/minecraft/heads/Jeb_", "")
}
