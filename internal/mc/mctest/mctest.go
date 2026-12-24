// Package mctest simula las fuentes de Minecraft en las pruebas. testdata/ guarda respuestas
// reales, recortadas, por dirección (servidor/ruta.body). Las comprueban contra la red las
// pruebas con la etiqueta net.
package mctest

import (
	"bytes"
	"embed"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

//go:embed testdata
var data embed.FS

// Fake es un servidor que contesta por todas las fuentes.
type Fake struct {
	server *httptest.Server

	mu      sync.Mutex
	replies map[string][]byte
	status  int
	cut     bool
	hits    []string
}

// New crea un Fake con las respuestas guardadas.
func New(t testing.TB) *Fake {
	t.Helper()
	f := &Fake{replies: map[string][]byte{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

// Client devuelve un cliente que lleva todas las peticiones a este servidor.
func (f *Fake) Client() *http.Client { return &http.Client{Transport: redirect{f}} }

type redirect struct{ f *Fake }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	target, err := url.Parse(r.f.server.URL)
	if err != nil {
		return nil, err
	}
	clone := req.Clone(req.Context())
	clone.Host, clone.URL.Host, clone.URL.Scheme = req.URL.Host, target.Host, target.Scheme
	resp, err := http.DefaultTransport.RoundTrip(clone)
	if resp != nil {
		resp.Request = req
	}
	return resp, err
}

// Set cambia la respuesta de una dirección (con https://). Nil la quita.
func (f *Fake) Set(url string, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[strings.TrimPrefix(url, "https://")] = body
}

// Fail hace que todo responda con ese código; 0 vuelve a la normalidad.
func (f *Fake) Fail(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

// Cut corta cada conexión sin contestar, como si no hubiera red.
func (f *Fake) Cut(cut bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cut = cut
}

// Hits devuelve las direcciones pedidas hasta ahora.
func (f *Fake) Hits() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.hits...)
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	name := key(r, body)
	f.mu.Lock()
	f.hits = append(f.hits, name)
	reply, changed := f.replies[name]
	status, cut := f.status, f.cut
	f.mu.Unlock()
	switch {
	case cut:
		panic(http.ErrAbortHandler)
	case !strings.HasPrefix(r.UserAgent(), "Colmena"):
		http.Error(w, "falta el User-Agent", http.StatusForbidden)
		return
	case status != 0:
		w.WriteHeader(status)
		return
	}
	if !changed {
		reply, _ = data.ReadFile("testdata/" + name + ".body") // si no está, 404
	}
	if reply == nil {
		http.NotFound(w, r)
		return
	}
	_, _ = io.Copy(w, bytes.NewReader(reply))
}

// key traduce una petición al nombre de su respuesta.
func key(r *http.Request, body []byte) string {
	name := r.Host + r.URL.Path
	if r.Method == http.MethodPost { // GraphQL: el proyecto va dentro de la consulta
		var q struct {
			Query string `json:"query"`
		}
		_ = json.Unmarshal(body, &q) // si no es JSON no habrá respuesta
		if parts := strings.Split(q.Query, `"`); len(parts) > 1 {
			name += "-" + parts[1]
		}
	}
	if q := r.URL.Query(); q.Has("image_type") {
		name += "-" + q.Get("image_type") + "-" + q.Get("os")
	}
	return name
}
