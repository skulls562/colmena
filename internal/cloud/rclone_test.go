package cloud

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/install"
)

// fakeFetch hace como que baja el zip oficial y anota qué se le pidió.
type fakeFetch struct{ asked []install.File }

func (f *fakeFetch) Fetch(_ context.Context, root *os.Root, spec install.File) error {
	f.asked = append(f.asked, spec)
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	folder := strings.TrimSuffix(spec.Dest, ".zip")
	name := "rclone"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	w, err := z.Create(folder + "/" + name)
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte("programa")); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return root.WriteFile(spec.Dest, buf.Bytes(), 0o600)
}

const testKey = Key("ABCDEFGHIJKLMNOPQRSTUVWXYZ")

func testBackend(context.Context, string) (map[string]string, []string, error) {
	return map[string]string{"type": "drive", "token": `{"access_token":"acceso-secreto"}`, "client_secret": "secreto-cliente"},
		[]string{"acceso-secreto", "secreto-cliente"}, nil
}

func TestRcloneKeepsSecretsOutOfArguments(t *testing.T) {
	t.Setenv("RCLONE_CONFIG_COLMENA_TYPE", "local") // del usuario: no debe valer
	t.Setenv("RCLONE_DRIVE_CHUNK_SIZE", "1M")
	var args, env []string
	fetch := &fakeFetch{}
	r := &Rclone{Dir: t.TempDir(), Fetch: fetch, Backend: testBackend}
	r.run = func(_ context.Context, _ string, a, e []string, stdin io.Reader, stdout io.Writer) error {
		args, env = append(args, a...), e
		switch a[0] {
		case "obscure":
			plain, err := io.ReadAll(stdin)
			_, werr := io.WriteString(stdout, "ofuscado-"+string(plain)+"\n")
			return errors.Join(err, werr)
		case "lsjson":
			return &exitError{exitNotFound, "directory not found"}
		case "copyto":
			return &exitError{1, "fallo con acceso-secreto y ofuscado-" + string(testKey) + " y " + testKey.salt()}
		}
		return nil
	}
	remote, err := r.Connect(context.Background(), "u1", testKey)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := remote.List(context.Background()); err != nil || len(list) != 0 {
		t.Errorf("sin carpeta todavía: %v %v", list, err)
	}
	err = remote.Put(context.Background(), "local", "a/b.tar.zst")
	if err == nil || strings.Contains(err.Error(), "secreto") || strings.Contains(err.Error(), string(testKey)) || strings.Contains(err.Error(), testKey.salt()) {
		t.Errorf("el error debe ir sin secretos: %v", err)
	}
	if err := remote.Get(context.Background(), "a/b.tar.zst", io.Discard); err != nil {
		t.Error(err)
	}
	for _, a := range args {
		for _, secret := range []string{string(testKey), testKey.salt(), "secreto", "ofuscado"} {
			if strings.Contains(a, secret) {
				t.Errorf("secreto en los argumentos: %q", a)
			}
		}
	}
	for _, want := range []string{
		"RCLONE_CONFIG=" + os.DevNull, "RCLONE_CONFIG_COLMENA_TYPE=crypt", "RCLONE_CONFIG_COLMENA_REMOTE=colmenabase:Colmena",
		"RCLONE_CONFIG_COLMENA_PASSWORD=ofuscado-" + string(testKey), "RCLONE_CONFIG_COLMENA_PASSWORD2=ofuscado-" + testKey.salt(),
		"RCLONE_CONFIG_COLMENA_FILENAME_ENCRYPTION=standard", "RCLONE_CONFIG_COLMENABASE_TYPE=drive",
	} {
		if !slices.Contains(env, want) {
			t.Errorf("falta %s", want)
		}
	}
	if slices.Contains(env, "RCLONE_CONFIG_COLMENA_TYPE=local") || slices.ContainsFunc(env, func(v string) bool { return strings.HasPrefix(v, "RCLONE_DRIVE_") }) {
		t.Error("se heredó configuración de rclone")
	}
	f := fetch.asked[0]
	if f.Algorithm != "sha256" || f.Sum != rcloneBuilds[runtime.GOOS+"/"+runtime.GOARCH].sum || len(f.AllowedHosts) == 0 ||
		!strings.HasPrefix(f.URL, "https://github.com/rclone/rclone/releases/download/v"+rcloneVersion+"/") {
		t.Errorf("descarga: %+v", f)
	}
}

func TestPinnedHashesAreWellFormed(t *testing.T) {
	form := regexp.MustCompile(`^[0-9a-f]{64}$`)
	seen := map[string]bool{}
	for system, b := range rcloneBuilds {
		if !form.MatchString(b.sum) || seen[b.sum] {
			t.Errorf("%s: %q", system, b.sum)
		}
		seen[b.sum] = true
	}
}

type answer []byte

func (a answer) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(a)), Request: r, Header: http.Header{}}, nil
}

// Un archivo que no tiene la huella fijada no llega a instalarse ni a ejecutarse.
func TestRcloneRefusesATamperedDownload(t *testing.T) {
	ran := false
	dir := t.TempDir()
	r := &Rclone{Dir: dir, Fetch: install.New(&http.Client{Transport: answer("no es rclone")}, "prueba"), Backend: testBackend,
		run: func(context.Context, string, []string, []string, io.Reader, io.Writer) error { ran = true; return nil }}
	if _, err := r.Connect(context.Background(), "u1", testKey); err == nil || !strings.Contains(err.Error(), "huella") {
		t.Fatalf("%v", err)
	}
	if entries, _ := os.ReadDir(dir); ran || len(entries) != 0 {
		t.Errorf("quedó %v (ejecutado: %v)", entries, ran)
	}
}

func TestKeyRoundTrip(t *testing.T) {
	k := newKey()
	got, err := ParseKey(" " + strings.ToLower(k.String()) + "\n")
	if err != nil || got != k || len(k) != keyLength {
		t.Fatalf("%q %q %v", k, got, err)
	}
	for _, bad := range []string{"", "ABC", strings.Repeat("A", 25) + "1", strings.Repeat("A", 27)} {
		if _, err := ParseKey(bad); err == nil {
			t.Errorf("se aceptó %q", bad)
		}
	}
	if k.salt() == string(k) || k.salt() != got.salt() {
		t.Error("la segunda contraseña debe salir de la clave y ser otra")
	}
}

func TestOnlyColmenaNamesAreListed(t *testing.T) {
	c, ok := parseCopy(Entry{"abc123/mundo-de-ana-20261229-101500-k3j4h5.tar.zst", 5})
	if !ok || c.Server != "abc123" || c.Label != "mundo-de-ana" || c.ID != "k3j4h5" || c.Size != 5 {
		t.Fatalf("%+v %v", c, ok)
	}
	for _, bad := range []string{"x.tar.zst", "../a/-20261229-101500-k.tar.zst", "a/b/-20261229-101500-k.tar.zst", "a/-20269999-101500-k.tar.zst", "a/-20261229-101500-k.tar.zst.json"} {
		if _, ok := parseCopy(Entry{bad, 1}); ok {
			t.Errorf("se admitió %q", bad)
		}
	}
}

func TestRcloneRestoresTamperedBinaryAndScrubsLongestFirst(t *testing.T) {
	dir := t.TempDir()
	fetch := &fakeFetch{}
	backend := func(context.Context, string) (map[string]string, []string, error) {
		return map[string]string{"type": "drive"}, []string{"tok", "tok-largo-secreto"}, nil
	}
	r := &Rclone{Dir: dir, Fetch: fetch, Backend: backend}
	var gotBin string
	r.run = func(_ context.Context, bin string, a, _ []string, stdin io.Reader, stdout io.Writer) error {
		gotBin = bin
		switch a[0] {
		case "obscure":
			plain, err := io.ReadAll(stdin)
			_, werr := io.WriteString(stdout, "ofuscado-"+string(plain)+"\n")
			return errors.Join(err, werr)
		case "copyto":
			return &exitError{1, "error con tok-largo-secreto y tok"}
		}
		return nil
	}
	if _, err := r.Connect(context.Background(), "u1", testKey); err != nil {
		t.Fatal(err)
	}
	// Se reemplaza el binario ya extraído: Connect debe reponer el del zip comprobado.
	if err := os.WriteFile(gotBin, []byte("binario-falso"), 0o700); err != nil {
		t.Fatal(err)
	}
	remote, err := r.Connect(context.Background(), "u1", testKey)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(gotBin)
	if err != nil || string(data) != "programa" {
		t.Fatalf("no se repuso el binario verificado: %q (%v)", string(data), err)
	}
	if _, err := os.Stat(gotBin + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("quedó el archivo temporal: %v", err)
	}
	if filepath.Clean(gotBin) != gotBin {
		t.Errorf("ruta sin limpiar: %q", gotBin)
	}
	// El secreto más largo se tapa antes que un prefijo suyo.
	err = remote.Put(context.Background(), "local", "a/b.tar.zst")
	if err == nil || strings.Contains(err.Error(), "largo") || strings.Contains(err.Error(), "secreto") || strings.Contains(err.Error(), "tok") {
		t.Errorf("quedó parte de un secreto en stderr: %v", err)
	}
}

// Lo que hay guardado se cuenta sin descifrar, y cada cuenta se conecta con su propio acceso.
func TestRcloneCountsWhatIsStoredWithoutTheKey(t *testing.T) {
	var asked []string
	var listed []string
	backend := func(_ context.Context, user string) (map[string]string, []string, error) {
		asked = append(asked, user)
		return map[string]string{"type": "drive"}, nil, nil
	}
	r := &Rclone{Dir: t.TempDir(), Fetch: &fakeFetch{}, Backend: backend}
	r.run = func(_ context.Context, _ string, a, _ []string, stdin io.Reader, stdout io.Writer) error {
		switch a[0] {
		case "obscure":
			plain, err := io.ReadAll(stdin)
			_, werr := io.WriteString(stdout, "ofuscado-"+string(plain)+"\n")
			return errors.Join(err, werr)
		case "lsjson":
			listed = append(listed, a[len(a)-8])
			_, err := io.WriteString(stdout, `[{"Path":"x/y","Size":1},{"Path":"x/z","Size":2}]`)
			return err
		}
		return nil
	}
	remote, err := r.Connect(context.Background(), "ana", testKey)
	if err != nil {
		t.Fatal(err)
	}
	n, err := remote.Stored(context.Background())
	if err != nil || n != 2 || !slices.Equal(asked, []string{"ana"}) || !slices.Equal(listed, []string{"colmenabase:Colmena"}) {
		t.Fatalf("%d %v %v %v", n, err, asked, listed)
	}
}
