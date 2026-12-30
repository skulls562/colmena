package heads

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	uuid    = "853c80ef3c3749fdaa49938b674adae6"
	texture = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

var (
	face = color.NRGBA{200, 10, 10, 255}
	hat  = color.NRGBA{10, 200, 10, 255}
)

// mojang es un Mojang de mentira: contesta sin abrir ningún puerto y anota lo que le piden.
type mojang struct {
	mu    sync.Mutex
	asked []string
	// name, profile y skin contestan cada paso; nil usa la respuesta buena.
	name, profile, skin func() (int, []byte)
	// textureURL es la dirección de la skin que anuncia el perfil.
	textureURL string
	// down hace fallar la red; hold retiene la primera respuesta hasta que se cierra.
	down bool
	hold chan struct{}
}

func (m *mojang) RoundTrip(r *http.Request) (*http.Response, error) {
	m.mu.Lock()
	m.asked = append(m.asked, r.URL.String())
	down, hold := m.down, m.hold
	m.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if down {
		return nil, errors.New("sin red")
	}
	status, body := 404, []byte(nil)
	switch r.URL.Host {
	case "api.mojang.com":
		status, body = answer(m.name, 200, []byte(`{"id":"`+uuid+`","name":"Jeb_"}`))
	case "sessionserver.mojang.com":
		status, body = answer(m.profile, 200, profileWith(m.textureURL))
	case "textures.minecraft.net":
		status, body = answer(m.skin, 200, skinPNG(64, 64, true))
	}
	h := http.Header{}
	if status >= 300 && status < 400 {
		h.Set("Location", "https://intruso.example/x")
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

func (m *mojang) urls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.asked)
}

func answer(custom func() (int, []byte), status int, body []byte) (int, []byte) {
	if custom != nil {
		return custom()
	}
	return status, body
}

func status(code int) func() (int, []byte) { return func() (int, []byte) { return code, nil } }

func profileWith(url string) []byte {
	if url == "" {
		url = "http://textures.minecraft.net/texture/" + texture
	}
	value := base64.StdEncoding.EncodeToString([]byte(`{"textures":{"SKIN":{"url":"` + url + `"}}}`))
	return []byte(`{"id":"` + uuid + `","properties":[{"name":"textures","value":"` + value + `"}]}`)
}

// skinPNG es una skin con la cara de un color y un píxel de sombrero en la esquina; sheer deja el resto de la zona
// del sombrero transparente.
func skinPNG(w, h int, sheer bool) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range min(h, 32) {
		for x := range w {
			if x >= 32 && !sheer {
				img.SetNRGBA(x, y, hat)
			}
		}
	}
	for y := 8; y < 16 && y < h; y++ {
		for x := 8; x < 16 && x < w; x++ {
			img.SetNRGBA(x, y, face)
		}
	}
	if w > 40 && h > 8 {
		img.SetNRGBA(40, 8, hat)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		panic(err)
	}
	return out.Bytes()
}

type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }

func service(t *testing.T, m *mojang, dir string, c *clock) *Service {
	t.Helper()
	if c == nil {
		c = &clock{time.Now()}
	}
	return New(Options{Dir: dir, HTTP: &http.Client{Transport: m}, UserAgent: "Colmena/prueba", Now: c.now})
}

func head(t *testing.T, s *Service, name string) image.Image {
	t.Helper()
	data := s.Head(context.Background(), name)
	if data == nil {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func same(a, b color.Color) bool {
	r1, g1, b1, a1 := a.RGBA()
	r2, g2, b2, a2 := b.RGBA()
	return r1 == r2 && g1 == g2 && b1 == b2 && a1 == a2
}

func TestHeadFollowsTheThreeSteps(t *testing.T) {
	m := &mojang{}
	img := head(t, service(t, m, t.TempDir(), nil), "Jeb_")
	if img == nil || img.Bounds() != image.Rect(0, 0, 64, 64) {
		t.Fatalf("cabeza = %v", img)
	}
	// El sombrero tapa la primera casilla de la cara (8×8 píxeles al ampliar); lo demás es la cara, sin suavizar.
	for _, p := range []struct {
		x, y int
		want color.Color
	}{{0, 0, hat}, {7, 7, hat}, {8, 0, face}, {0, 8, face}, {63, 63, face}} {
		if got := img.At(p.x, p.y); !same(got, p.want) {
			t.Errorf("(%d,%d) = %v; quería %v", p.x, p.y, got, p.want)
		}
	}
	want := []string{
		"https://api.mojang.com/minecraft/profile/lookup/name/Jeb_",
		"https://sessionserver.mojang.com/session/minecraft/profile/" + uuid,
		"https://textures.minecraft.net/texture/" + texture,
	}
	if got := m.urls(); !slices.Equal(got, want) {
		t.Errorf("pidió %q", got)
	}
}

func TestOldSkinsIgnoreAnOpaqueHat(t *testing.T) {
	for sheer, want := range map[bool]color.Color{true: hat, false: face} {
		m := &mojang{skin: func() (int, []byte) { return 200, skinPNG(64, 32, sheer) }}
		img := head(t, service(t, m, t.TempDir(), nil), "viejo")
		if img == nil || !same(img.At(0, 0), want) {
			t.Errorf("transparente=%v: (0,0) = %v", sheer, img)
		}
	}
}

func TestHeadIsCachedOnDiskUntilItExpires(t *testing.T) {
	m, dir, c := &mojang{}, t.TempDir(), &clock{time.Now()}
	s := service(t, m, dir, c)
	first := s.Head(context.Background(), "Jeb_")
	if again := service(t, m, dir, c).Head(context.Background(), "jeb_"); first == nil || !bytes.Equal(first, again) {
		t.Fatal("no salió de la caché")
	}
	if n := len(m.urls()); n != 3 {
		t.Errorf("pidió %d veces", n)
	}
	c.at = c.at.Add(hitTTL + time.Second)
	if s.Head(context.Background(), "Jeb_") == nil || len(m.urls()) != 6 {
		t.Errorf("caducada: pidió %d veces", len(m.urls()))
	}
	// Sin red, la que había sigue valiendo y no se insiste en cada petición.
	c.at = c.at.Add(hitTTL + time.Second)
	m.down = true
	for range 3 {
		if s.Head(context.Background(), "Jeb_") == nil {
			t.Fatal("se perdió la cabeza guardada")
		}
	}
	if n := len(m.urls()); n != 7 {
		t.Errorf("sin red: pidió %d veces", n)
	}
}

func TestNoHeadIsRememberedAndExpires(t *testing.T) {
	bare := []byte(`{"id":"` + uuid + `","properties":[]}`)
	noSkin := []byte(`{"properties":[{"name":"textures","value":"` + base64.StdEncoding.EncodeToString([]byte(`{"textures":{}}`)) + `"}]}`)
	for what, c := range map[string]struct {
		m   *mojang
		ttl time.Duration
	}{
		"no existe":       {&mojang{name: status(404)}, missTTL},
		"sin contenido":   {&mojang{name: status(204)}, missTTL},
		"sin perfil":      {&mojang{profile: status(204)}, missTTL},
		"sin texturas":    {&mojang{profile: func() (int, []byte) { return 200, bare }}, missTTL},
		"sin skin":        {&mojang{profile: func() (int, []byte) { return 200, noSkin }}, missTTL},
		"sin red":         {&mojang{down: true}, errorTTL},
		"Mojang fallando": {&mojang{name: status(500)}, errorTTL},
	} {
		at := &clock{time.Now()}
		s := service(t, c.m, t.TempDir(), at)
		if head(t, s, "nadie") != nil || head(t, s, "nadie") != nil {
			t.Errorf("%s: dio una cabeza", what)
		}
		n := len(c.m.urls())
		at.at = at.at.Add(c.ttl - time.Second)
		if head(t, s, "nadie"); len(c.m.urls()) != n {
			t.Errorf("%s: no recordó el fallo", what)
		}
		at.at = at.at.Add(2 * time.Second)
		if head(t, s, "nadie"); len(c.m.urls()) == n {
			t.Errorf("%s: el fallo no caducó", what)
		}
	}
}

func TestInvalidNamesNeverLeave(t *testing.T) {
	m := &mojang{}
	s := service(t, m, t.TempDir(), nil)
	for _, name := range []string{"", "ab", "diecisiete_letras", ".bedrock", "a/b", "../x", "con espacio", "ñandú", "abc\n"} {
		if ValidName(name) || s.Head(context.Background(), name) != nil {
			t.Errorf("%q se aceptó", name)
		}
	}
	if len(m.urls()) != 0 {
		t.Errorf("salió %q", m.urls())
	}
	// Un nombre reservado de Windows es un jugador como otro.
	if head(t, s, "CON") == nil || head(t, s, "CON") == nil || len(m.urls()) != 3 {
		t.Errorf("CON: %q", m.urls())
	}
}

func TestOnlyTheOfficialTextureAddressIsFetched(t *testing.T) {
	for _, bad := range []string{
		"https://intruso.example/texture/" + texture,
		"https://textures.minecraft.net.intruso.example/texture/" + texture,
		"https://textures.minecraft.net@intruso.example/texture/" + texture,
		"https://yo@textures.minecraft.net/texture/" + texture,
		"https://textures.minecraft.net:8443/texture/" + texture,
		"ftp://textures.minecraft.net/texture/" + texture,
		"file:///etc/passwd",
		"https://textures.minecraft.net/otra/" + texture,
		"https://textures.minecraft.net/texture/../x",
		"https://textures.minecraft.net/texture/" + texture + "?x=1",
		"https://127.0.0.1/texture/" + texture,
	} {
		m := &mojang{textureURL: bad}
		if head(t, service(t, m, t.TempDir(), nil), "Jeb_") != nil || len(m.urls()) != 2 {
			t.Errorf("%s: pidió %q", bad, m.urls())
		}
	}
}

func TestBadAnswersGiveNoHead(t *testing.T) {
	huge := func() (int, []byte) { return 200, append(skinPNG(64, 64, true), make([]byte, maxSkin)...) }
	for what, m := range map[string]*mojang{
		"redirección":     {skin: status(302)},
		"nombre redirige": {name: status(301)},
		"uuid raro":       {name: func() (int, []byte) { return 200, []byte(`{"id":"../../x"}`) }},
		"no es JSON":      {name: func() (int, []byte) { return 200, []byte("<html>") }},
		"JSON enorme": {name: func() (int, []byte) {
			return 200, []byte(`{"id":"` + uuid + `","x":"` + strings.Repeat("a", maxJSON) + `"}`)
		}},
		"skin enorme":     {skin: huge},
		"otro tamaño":     {skin: func() (int, []byte) { return 200, skinPNG(128, 128, true) }},
		"demasiado ancha": {skin: func() (int, []byte) { return 200, skinPNG(4096, 64, true) }},
		"no es PNG":       {skin: func() (int, []byte) { return 200, []byte("GIF89a") }},
	} {
		if head(t, service(t, m, t.TempDir(), nil), "Jeb_") != nil {
			t.Errorf("%s: dio una cabeza", what)
		}
		for _, u := range m.urls() {
			if strings.Contains(u, "intruso") {
				t.Errorf("%s: siguió la redirección", what)
			}
		}
	}
}

func TestLookupsAreRateLimited(t *testing.T) {
	m, c := &mojang{}, &clock{time.Now()}
	s := service(t, m, t.TempDir(), c)
	for i := range lookupsPerMinute {
		if head(t, s, fmt.Sprintf("jugador%d", i)) == nil {
			t.Fatalf("la %d no salió", i)
		}
	}
	if head(t, s, "otro") != nil || len(m.urls()) != 3*lookupsPerMinute {
		t.Fatalf("sin límite: %d", len(m.urls()))
	}
	c.at = c.at.Add(time.Minute + time.Second)
	if head(t, s, "otro") == nil { // lo frenado por el límite no se apunta como fallo
		t.Error("no se recuperó")
	}
}

func TestMojangLimitPausesEveryLookup(t *testing.T) {
	m, c := &mojang{name: status(429)}, &clock{time.Now()}
	s := service(t, m, t.TempDir(), c)
	head(t, s, "uno")
	m.name = nil
	if head(t, s, "dos") != nil || len(m.urls()) != 1 {
		t.Fatalf("siguió preguntando: %q", m.urls())
	}
	c.at = c.at.Add(cooldown + time.Second)
	if head(t, s, "dos") == nil {
		t.Error("no se recuperó")
	}
}

func TestOneRequestInFlightPerName(t *testing.T) {
	m := &mojang{hold: make(chan struct{})}
	s := service(t, m, t.TempDir(), nil)
	var wg sync.WaitGroup
	got := make([][]byte, 8)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = s.Head(context.Background(), []string{"Jeb_", "jeb_"}[i%2])
		}()
	}
	for len(m.urls()) == 0 {
		time.Sleep(time.Millisecond)
	}
	// Quien se cansa de esperar no corta la petición de los demás.
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if s.Head(gone, "jeb_") != nil {
		t.Error("una petición cancelada no espera")
	}
	close(m.hold)
	wg.Wait()
	for _, data := range got {
		if data == nil {
			t.Fatal("alguien se quedó sin cabeza")
		}
	}
	if n := len(m.urls()); n != 3 {
		t.Errorf("pidió %d veces", n)
	}
}

func TestCacheHasACap(t *testing.T) {
	dir := t.TempDir()
	c := &clock{time.Now()}
	s := New(Options{Dir: dir, HTTP: &http.Client{Transport: &mojang{}}, Now: c.now, MaxEntries: 3})
	for i := range 6 {
		c.at = c.at.Add(time.Second)
		head(t, s, fmt.Sprintf("jugador%d", i))
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 3 {
		t.Fatalf("%v %v", entries, err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), "jugador0") {
			t.Error("se quedó la más antigua")
		}
	}
}
