package install

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/template"
)

type zipItem struct {
	name, body string
	mode       fs.FileMode
}

func makeZip(t *testing.T, items ...zipItem) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, it := range items {
		h := &zip.FileHeader{Name: it.name, Method: zip.Deflate}
		h.SetMode(it.mode)
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(it.body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func (in *Installer) hurry() *Installer { in.retryDelay = 0; return in }

func run(t *testing.T, in *Installer, dir string, steps ...template.Step) error {
	t.Helper()
	return in.Run(context.Background(), dir, &template.Template{Install: steps}, template.Context{InstanceName: "Mi mundo"}, func(string) {})
}

func dl(url, hash, dest string) template.Step {
	return template.Step{Download: &template.Download{URL: url, SHA256: hash, Dest: dest, MaxMB: 1}}
}

func TestDownloadExtractAndWrite(t *testing.T) {
	data := makeZip(t, zipItem{"bin/", "", fs.ModeDir | 0o755}, zipItem{"bin/srv", "x", 0o755}, zipItem{"a/leeme.txt", "hola", 0o644})
	hits := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; _, _ = w.Write(data) }))
	defer srv.Close()
	dir := t.TempDir()
	var seen []string
	tpl := &template.Template{Install: []template.Step{
		dl(srv.URL, sum(data), "tmp/juego.zip"),
		{Extract: &template.Extract{Src: "tmp/juego.zip", Dest: "juego"}},
		{Write: &template.Write{Dest: "juego/cfg.txt", Content: "nombre={{instance.name}}"}},
	}}
	in := New(srv.Client(), "")
	for range 2 {
		if err := in.Run(context.Background(), dir, tpl, template.Context{InstanceName: "Mi mundo"}, func(s string) { seen = append(seen, s) }); err != nil {
			t.Fatal(err)
		}
	}
	if hits != 1 {
		t.Errorf("descargó %d veces lo mismo", hits)
	}
	if len(seen) != 6 || seen[1] != "2/3 Extraer tmp/juego.zip" {
		t.Errorf("avance: %q", seen)
	}
	for name, want := range map[string]string{"juego/bin/srv": "x", "juego/a/leeme.txt": "hola", "juego/cfg.txt": "nombre=Mi mundo"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v", name, got, err)
		}
	}
}

func TestDownloadRejectsBadContent(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("malo")) })
	mux.HandleFunc("/grande", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 1<<20+1)) })
	mux.HandleFunc("/http", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/x", http.StatusFound)
	})
	mux.HandleFunc("/vueltas", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/vueltas", http.StatusFound) })
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	for path, want := range map[string]string{
		"/ok": "no coincide", "/grande": "supera el máximo", "/nada": "404", "/http": "sin HTTPS", "/vueltas": "redirecciones",
	} {
		dir := t.TempDir()
		err := run(t, New(srv.Client(), "").hurry(), dir, dl(srv.URL+path, strings.Repeat("0", 64), "a.bin"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v; quería %q", path, err, want)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: dejó restos: %v", path, left)
		}
	}
	if err := run(t, New(nil, "").hurry(), t.TempDir(), dl("https://127.0.0.1:1/x", strings.Repeat("0", 64), "a")); err == nil {
		t.Error("un servidor caído debe dar error")
	}
}

func TestExtractBlocksZipSlipLinksAndBombs(t *testing.T) {
	cases := map[string]zipItem{
		"sube":      {"../fuera.txt", "x", 0o644},
		"barra":     {`..\fuera.txt`, "x", 0o644},
		"absoluta":  {"/fuera.txt", "x", 0o644},
		"unidad":    {"C:/fuera.txt", "x", 0o644},
		"enlace":    {"enlace", "../..", fs.ModeSymlink | 0o777},
		"bomba":     {"grande", strings.Repeat("a", 2000), 0o644},
		"reservado": {"nul.txt", "x", 0o644},
	}
	for name, item := range cases {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			dir := filepath.Join(parent, "instancia")
			_ = os.Mkdir(dir, 0o755)
			if err := os.WriteFile(filepath.Join(dir, "a.zip"), makeZip(t, item), 0o644); err != nil {
				t.Fatal(err)
			}
			in := New(nil, "")
			in.maxZipContent = 1000
			if err := run(t, in, dir, template.Step{Extract: &template.Extract{Src: "a.zip"}}); err == nil {
				t.Error("debía rechazarse")
			}
			if left, _ := os.ReadDir(parent); len(left) != 1 {
				t.Errorf("escribió fuera de la instancia: %v", left)
			}
		})
	}
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.zip"), []byte("no es un zip"), 0o644)
	if err := run(t, New(nil, ""), dir, template.Step{Extract: &template.Extract{Src: "a.zip"}}); err == nil {
		t.Error("zip dañado")
	}
}

func TestWritesNeverFollowLinksOutside(t *testing.T) {
	outside, dir := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "enlace")); err != nil {
		t.Skipf("este equipo no deja crear enlaces: %v", err)
	}
	if err := run(t, New(nil, ""), dir, template.Step{Write: &template.Write{Dest: "enlace/a.txt", Content: "x"}}); err == nil {
		t.Error("siguió un enlace hacia fuera")
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Errorf("escribió fuera: %v", left)
	}
}

func TestWriteOnStart(t *testing.T) {
	dir := t.TempDir()
	tpl := &template.Template{Install: []template.Step{
		{Write: &template.Write{Dest: "una.txt", Content: "x"}},
		{Write: &template.Write{Dest: "siempre.txt", Content: "{{instance.name}}", EachStart: true}},
	}}
	if err := WriteOnStart(dir, tpl, template.Context{InstanceName: "A"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "siempre.txt")); string(got) != "A" {
		t.Errorf("%q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "una.txt")); err == nil {
		t.Error("solo debe reescribir los marcados")
	}
	if err := WriteOnStart(filepath.Join(dir, "no-existe"), tpl, template.Context{}); err == nil {
		t.Error("carpeta inexistente")
	}
	tpl.Install[1].Write.Content = "{{vars.nada}}"
	if err := WriteOnStart(dir, tpl, template.Context{}); err == nil {
		t.Error("hueco inexistente")
	}
}

type routeTransport struct{ targets map[string]*httptest.Server }

func (rt routeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	srv := rt.targets[req.URL.Hostname()]
	target, err := url.Parse(srv.URL)
	if err != nil {
		return nil, err
	}
	clone := req.Clone(req.Context())
	clone.Host, clone.URL.Scheme, clone.URL.Host = req.URL.Host, target.Scheme, target.Host
	resp, err := http.DefaultTransport.RoundTrip(clone)
	if resp != nil {
		resp.Request = req
	}
	return resp, err
}

func TestFetchAllowedHosts(t *testing.T) {
	body := []byte("contenido seguro")
	evilHits := 0
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			http.Redirect(w, r, "https://cdn.example/archivo.bin", http.StatusFound)
		case "/malo":
			http.Redirect(w, r, "https://malo.example/archivo.bin", http.StatusFound)
		}
	}))
	defer origin.Close()
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer cdn.Close()
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		evilHits++
		_, _ = w.Write(body)
	}))
	defer evil.Close()

	client := &http.Client{Transport: routeTransport{targets: map[string]*httptest.Server{
		"origen.example": origin, "cdn.example": cdn, "malo.example": evil,
	}}}
	in := New(client, "Colmena/prueba").hurry()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	allowed := []string{"origen.example", "cdn.example"}
	if err := in.Fetch(context.Background(), root, File{
		URL: "https://origen.example/ok", Algorithm: "sha256", Sum: sum(body), Dest: "ok.bin", Max: 1024, AllowedHosts: allowed,
	}); err != nil {
		t.Fatalf("redirección permitida falló: %v", err)
	}
	if err := in.Fetch(context.Background(), root, File{
		URL: "https://origen.example/malo", Algorithm: "sha256", Sum: sum(body), Dest: "malo.bin", Max: 1024, AllowedHosts: allowed,
	}); err == nil || !strings.Contains(err.Error(), "no está permitido") {
		t.Fatalf("debía rechazar redirección a malo.example: %v", err)
	}
	if err := in.Fetch(context.Background(), root, File{
		URL: "https://malo.example/archivo.bin", Algorithm: "sha256", Sum: sum(body), Dest: "malo2.bin", Max: 1024, AllowedHosts: allowed,
	}); err == nil || !strings.Contains(err.Error(), "no está permitido") {
		t.Fatalf("debía rechazar URL inicial en malo.example: %v", err)
	}
	if evilHits != 0 {
		t.Errorf("llegaron %d peticiones a malo.example", evilHits)
	}
}
