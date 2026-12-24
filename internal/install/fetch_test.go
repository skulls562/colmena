package install

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/template"
)

func fetch(t *testing.T, in *Installer, f File) (string, error) {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := in.Fetch(context.Background(), root, f); err != nil {
		return "", err
	}
	data, err := root.ReadFile(f.Dest)
	return string(data), err
}

func TestFetchAlgorithmsAndRetries(t *testing.T) {
	failures, agent := 0, ""
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent = r.UserAgent()
		if failures > 0 {
			failures--
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte("hola"))
	}))
	defer srv.Close()
	in := New(srv.Client(), "Colmena/1").hurry()
	for algorithm, sum := range map[string]string{
		"md5": "4d186321c1a7f0f354b297e8914ab240", "sha1": "99800b85d3383e3a2fb45eb7d0066a4879a9dad0",
		"sha256": sum([]byte("hola")),
		"sha512": "e83e8535d6f689493e5819bd60aa3e5fdcba940e6d111ab6fb5c34f24f86496bf3726e2bf4ec59d6d2f5a2aeb1e4f103283e7d64e4f49c03b4c4725cb361e773",
	} {
		f := File{URL: srv.URL, Algorithm: algorithm, Sum: sum, Dest: "a/b.jar", Max: 100}
		if got, err := fetch(t, in, f); got != "hola" || err != nil {
			t.Errorf("%s: %q, %v", algorithm, got, err)
		}
		f.Sum = strings.Repeat("0", len(sum))
		if _, err := fetch(t, in, f); err == nil || !strings.Contains(err.Error(), "no coincide") {
			t.Errorf("%s con otra huella: %v", algorithm, err)
		}
	}
	if agent != "Colmena/1" {
		t.Errorf("User-Agent %q", agent)
	}
	good := File{URL: srv.URL, Algorithm: "sha256", Sum: sum([]byte("hola")), Dest: "a", Max: 100}
	failures = fetchAttempts - 1
	if _, err := fetch(t, in, good); err != nil {
		t.Errorf("un fallo temporal se repite: %v", err)
	}
	failures = fetchAttempts
	if _, err := fetch(t, in, good); err == nil || !strings.Contains(err.Error(), "502") {
		t.Errorf("%v", err)
	}
	failures = 0
	for name, f := range map[string]File{
		"sin huella":    {URL: srv.URL, Dest: "a", Max: 100},
		"sin destino":   {URL: srv.URL, Algorithm: "md5", Max: 100},
		"fuera":         {URL: srv.URL, Algorithm: "md5", Dest: "../a", Max: 100},
		"sin dirección": {URL: "://", Algorithm: "md5", Dest: "a", Max: 100},
	} {
		if _, err := fetch(t, in, f); err == nil {
			t.Errorf("%s: debía fallar", name)
		}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	root, _ := os.OpenRoot(t.TempDir())
	defer root.Close()
	if err := in.Fetch(canceled, root, good); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelada: %v", err)
	}
}

type fakeProvider struct {
	job Job
	err error
}

func (p *fakeProvider) Install(_ context.Context, job Job) error {
	p.job = job
	job.Step("Trabajando")
	return errors.Join(p.err, job.Root.WriteFile("hecho", nil, 0o600))
}

func (p *fakeProvider) Prepare(job Job) (Command, error) {
	p.job = job
	return Command{Path: "/x", Args: []string{job.Params["software"]}}, p.err
}

func TestProviderRuns(t *testing.T) {
	dir, fake := t.TempDir(), &fakeProvider{}
	in := New(nil, "")
	in.Register("prueba", fake)
	step := template.Step{Provider: &template.Provider{Name: "prueba", Params: map[string]string{"software": "{{instance.name}}"}}}
	tpl := &template.Template{ID: "x", Install: []template.Step{step}}
	c := template.Context{InstanceID: "i1", InstanceName: "Mundo", Limits: template.Limits{RAMMB: 100}}
	var seen []string
	note := func(s string) { seen = append(seen, s) }
	if err := in.Run(context.Background(), dir, tpl, c, note); err != nil {
		t.Fatal(err)
	}
	if j := fake.job; j.Instance != "i1" || j.Dir != dir || j.Params["software"] != "Mundo" || j.Limits.RAMMB != 100 || j.Fetch == nil {
		t.Errorf("%+v", j)
	}
	if _, err := os.Stat(filepath.Join(dir, "hecho")); err != nil {
		t.Error(err)
	}
	tpl.Install = append(tpl.Install, template.Step{Write: &template.Write{Dest: "a", Content: "x"}})
	if err := in.Run(context.Background(), dir, tpl, c, note); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Trabajando", "1/2 Trabajando", "2/2 Escribir a"}; !slices.Equal(seen, want) {
		t.Errorf("avance %q", seen)
	}
	if cmd, err := in.Prepare(dir, tpl, c); err != nil || cmd.Path != "/x" || cmd.Args[0] != "Mundo" {
		t.Errorf("%+v, %v", cmd, err)
	}
	fake.err = errors.New("no se pudo")
	if err := in.Run(context.Background(), dir, tpl, c, note); !errors.Is(err, fake.err) {
		t.Errorf("%v", err)
	}
	for name, bad := range map[string]*template.Template{
		"sin proveedor": {}, "desconocido": {Install: []template.Step{{Provider: &template.Provider{Name: "otro"}}}},
		"hueco malo": {Install: []template.Step{{Provider: &template.Provider{Name: "prueba", Params: map[string]string{"a": "{{vars.nada}}"}}}}},
	} {
		if _, err := in.Prepare(dir, bad, c); err == nil {
			t.Errorf("%s: debía fallar", name)
		}
		if len(bad.Install) > 0 && in.Run(context.Background(), dir, bad, c, note) == nil {
			t.Errorf("%s: debía fallar al instalar", name)
		}
	}
	if _, err := in.Prepare(filepath.Join(dir, "no"), tpl, c); err == nil {
		t.Error("carpeta inexistente")
	}
}
