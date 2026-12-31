package icons

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

func pngOf(t *testing.T, width, height int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// webpOf es la cabecera de un WebP extendido de ese tamaño.
func webpOf(width, height int) []byte {
	b := append([]byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00"), make([]byte, 10)...)
	put := func(at, n int) { b[at], b[at+1], b[at+2] = byte(n), byte(n>>8), byte(n>>16) }
	put(24, width-1)
	put(27, height-1)
	return b
}

// net es una red de mentira: dirección → respuesta. Lo demás es 404.
type net struct {
	replies map[string]*http.Response
	bodies  map[string][]byte
	asked   []string
}

func (n *net) RoundTrip(r *http.Request) (*http.Response, error) {
	address := r.URL.String()
	n.asked = append(n.asked, address)
	out := http.Response{StatusCode: 404, Status: "404", Header: http.Header{}, Request: r}
	if x := n.replies[address]; x != nil {
		out = *x
		out.Request = r
	}
	if n.bodies[address] != nil {
		out.StatusCode = 200
	}
	out.Body = io.NopCloser(bytes.NewReader(n.bodies[address]))
	return &out, nil
}

func setup(t *testing.T) (*Service, *net, *time.Time) {
	t.Helper()
	n := &net{replies: map[string]*http.Response{}, bodies: map[string][]byte{}}
	now := time.Now()
	return New(Options{Dir: t.TempDir(), UserAgent: "Colmena/prueba", HTTP: &http.Client{Transport: n}, Now: func() time.Time { return now }}), n, &now
}

var hosts = []string{"cdn.tienda.example"}

const good = "https://cdn.tienda.example/a.png"

func TestGetKeepsACopy(t *testing.T) {
	s, n, _ := setup(t)
	n.bodies[good] = pngOf(t, 96, 96)
	for range 3 {
		if data, kind := s.Get(ctx, good, hosts); kind != "image/png" || !bytes.Equal(data, n.bodies[good]) {
			t.Fatalf("%q %d", kind, len(data))
		}
	}
	if len(n.asked) != 1 {
		t.Errorf("se pidió %d veces", len(n.asked))
	}
}

func TestGetOnlyTalksToTheStore(t *testing.T) {
	s, n, _ := setup(t)
	for _, address := range []string{
		"", "http://cdn.tienda.example/a.png", "https://127.0.0.1/a.png", "https://otra.example/a.png", "https://cdn.tienda.example.malo.example/a.png",
		"https://cdn.tienda.example@malo.example/a.png", "https://u:p@cdn.tienda.example/a.png", "https://cdn.tienda.example:8443/a.png", "file:///etc/passwd", "://",
	} {
		n.bodies[address] = pngOf(t, 1, 1)
		if data, _ := s.Get(ctx, address, hosts); data != nil {
			t.Errorf("%q devolvió algo", address)
		}
	}
	if data, _ := s.Get(ctx, good, nil); data != nil {
		t.Error("sin servidores permitidos no se pide nada")
	}
	if len(n.asked) != 0 {
		t.Errorf("salieron peticiones: %q", n.asked)
	}
	// Tampoco siguiendo una redirección.
	n.replies[good] = &http.Response{StatusCode: 302, Status: "302", Header: http.Header{"Location": {"https://169.254.169.254/latest"}}}
	if data, _ := s.Get(ctx, good, hosts); data != nil || len(n.asked) != 1 {
		t.Errorf("siguió la redirección: %q", n.asked)
	}
}

func TestGetRemembersWhatFailed(t *testing.T) {
	s, n, now := setup(t)
	for range 3 {
		if data, _ := s.Get(ctx, good, hosts); data != nil {
			t.Fatal("no existe")
		}
	}
	if len(n.asked) != 1 {
		t.Errorf("insiste %d veces", len(n.asked))
	}
	n.bodies[good] = pngOf(t, 8, 8)
	*now = now.Add(missTTL + time.Second)
	if data, _ := s.Get(ctx, good, hosts); data == nil {
		t.Error("al rato se vuelve a probar")
	}
}

func TestKind(t *testing.T) {
	var j, g bytes.Buffer
	small := image.NewGray(image.Rect(0, 0, 4, 4))
	if err := jpeg.Encode(&j, small, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&g, small, nil); err != nil {
		t.Fatal(err)
	}
	lossy := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), make([]byte, 14)...)
	binary.LittleEndian.PutUint16(lossy[26:], 96)
	binary.LittleEndian.PutUint16(lossy[28:], 96)
	lossless := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00\x2f"), make([]byte, 9)...)
	binary.LittleEndian.PutUint32(lossless[21:], 95|95<<14)
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"png": {pngOf(t, 96, 96), "image/png"}, "jpg": {j.Bytes(), "image/jpeg"}, "gif": {g.Bytes(), "image/gif"},
		"webp": {webpOf(96, 96), "image/webp"}, "webp con pérdida": {lossy, "image/webp"}, "webp sin pérdida": {lossless, "image/webp"},
		"webp enorme": {webpOf(maxSide+1, 10), ""}, "png enorme": {pngOf(t, maxSide+1, 1), ""}, "webp cortado": {webpOf(96, 96)[:20], ""},
		"svg": {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), ""}, "html": {[]byte("<!doctype html>"), ""}, "nada": {nil, ""},
		"pesado": {append(pngOf(t, 1, 1), []byte(strings.Repeat("x", maxBytes))...), ""},
	} {
		if got, err := Kind(c.data); (err == nil) != (c.want != "") || err == nil && got != c.want {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}
