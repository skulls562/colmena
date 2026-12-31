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
	c, ok := parseCopy(Entry{Path: "abc123/mundo-de-ana-20261229-101500-k3j4h5.tar.zst", Size: 5})
	if !ok || c.Server != "abc123" || c.Label != "mundo-de-ana" || c.ID != "k3j4h5" || c.Size != 5 {
		t.Fatalf("%+v %v", c, ok)
	}
	for _, bad := range []string{"x.tar.zst", "../a/-20261229-101500-k.tar.zst", "a/b/-20261229-101500-k.tar.zst", "a/-20269999-101500-k.tar.zst", "a/-20261229-101500-k.tar.zst.json"} {
		if _, ok := parseCopy(Entry{Path: bad, Size: 1}); ok {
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

// El programa se comprueba entero una vez; mientras su archivo no cambie no se vuelve a leer ni a ofuscar la clave.
func TestRcloneIsCheckedOnce(t *testing.T) {
	fetch, obscured := &fakeFetch{}, 0
	r := &Rclone{Dir: t.TempDir(), Fetch: fetch, Backend: testBackend}
	r.run = func(_ context.Context, _ string, a, _ []string, _ io.Reader, stdout io.Writer) error {
		if a[0] == "obscure" {
			obscured++
			_, err := io.WriteString(stdout, "x\n")
			return err
		}
		return nil
	}
	for range 3 {
		if _, err := r.Connect(context.Background(), "u1", testKey); err != nil {
			t.Fatal(err)
		}
	}
	if len(fetch.asked) != 1 || obscured != 2 {
		t.Errorf("%d comprobaciones y %d ofuscaciones", len(fetch.asked), obscured)
	}
}

func TestRcloneSyncCommands(t *testing.T) {
	var calls []string
	var stdin string
	answers := map[string]string{
		"lsjson": `[{"Path":"a","Size":1,"ModTime":"2026-12-29T10:00:00.000Z"},{"Path":"b","Size":2,"ModTime":"raro"}]`,
		"about":  `{"total":15,"used":5,"free":10}`,
	}
	r := &Rclone{Dir: t.TempDir(), Fetch: &fakeFetch{}, Backend: testBackend}
	r.run = func(_ context.Context, _ string, a, _ []string, in io.Reader, out io.Writer) error {
		if a[0] == "obscure" {
			_, err := io.WriteString(out, "x\n")
			return err
		}
		calls = append(calls, strings.Join(a[:len(a)-7], " "))
		if in != nil {
			data, err := io.ReadAll(in)
			if stdin = string(data); err != nil {
				return err
			}
		}
		_, err := io.WriteString(out, answers[a[0]])
		return err
	}
	ctx := context.Background()
	remote, err := r.Connect(ctx, "u1", testKey)
	if err != nil {
		t.Fatal(err)
	}
	list, err := remote.Folder(ctx, "sync/state")
	if err != nil || len(list) != 2 || list[0].At.Hour() != 10 || !list[1].At.IsZero() {
		t.Errorf("%+v %v", list, err)
	}
	if free, known, err := remote.Free(ctx); err != nil || !known || free != 10 {
		t.Errorf("%d %v %v", free, known, err)
	}
	answers["about"] = `{"used":5}`
	if _, known, err := remote.Free(ctx); err != nil || known {
		t.Errorf("sin tope: %v %v", known, err)
	}
	if err := errors.Join(remote.Send(ctx, "f", "sync/x", 0), remote.Send(ctx, "f", "sync/x", 1000), remote.Delete(ctx, nil, false),
		remote.Delete(ctx, []string{"sync/a", "sync/b"}, false)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "a\nb", "../otro", "sync/../otro", "/sync/a", ".", `sync\a`} {
		if remote.Delete(ctx, []string{bad}, false) == nil {
			t.Errorf("se admitió un nombre que borraría otra cosa: %q", bad)
		}
	}
	want := []string{
		"lsjson -R --files-only --drive-use-created-date colmena:sync/state", "about --json colmenabase:", "about --json colmenabase:",
		"copyto f colmena:sync/x", "copyto f colmena:sync/x --bwlimit 1000B",
		"delete --files-from-raw - --drive-use-trash=false colmena:",
	}
	if !slices.Equal(calls, want) || stdin != "sync/a\nsync/b\n" {
		t.Errorf("%q\n%q", calls, stdin)
	}
}

func TestDriveLimitsAreRecognized(t *testing.T) {
	for text, want := range map[string]error{
		"googleapi: Error 403: The user's Drive storage quota has been exceeded., storageQuotaExceeded": ErrFull,
		"googleapi: Error 403: User Rate Limit Exceeded, userRateLimitExceeded":                         ErrBusy,
		"googleapi: Error 429: Too many requests":                                                       ErrBusy,
	} {
		if err := classify(&exitError{1, text}, "Google Drive"); !errors.Is(err, want) {
			t.Errorf("%q: %v", text, err)
		}
	}
	if err := classify(&exitError{1, "dial tcp: no such host"}, "Google Drive"); errors.Is(err, ErrFull) || errors.Is(err, ErrBusy) {
		t.Errorf("%v", err)
	}
}

func TestRclonePutBytesUsesRcatOverStdin(t *testing.T) {
	var attempts int
	var gotArgs [][]string
	var payloads []string
	r := &Rclone{Dir: t.TempDir(), Fetch: &fakeFetch{}, Backend: testBackend}
	r.run = func(_ context.Context, _ string, a, _ []string, in io.Reader, out io.Writer) error {
		if a[0] == "obscure" {
			plain, err := io.ReadAll(in)
			_, werr := io.WriteString(out, "ofuscado-"+string(plain)+"\n")
			return errors.Join(err, werr)
		}
		attempts++
		gotArgs = append(gotArgs, slices.Clone(a))
		data, err := io.ReadAll(in)
		if err != nil {
			return err
		}
		payloads = append(payloads, string(data))
		if attempts == 1 {
			return &exitError{1, "fallo temporal con acceso-secreto"}
		}
		return nil
	}
	remote, err := r.Connect(context.Background(), "u1", testKey)
	if err != nil {
		t.Fatal(err)
	}
	bp, ok := remote.(BytesPutter)
	if !ok {
		t.Fatal("la conexión debe implementar BytesPutter")
	}
	const wantPayload = "punto-con-secreto"
	if err := bp.PutBytes(context.Background(), "sync/data/srv/point.1.json.gz", []byte(wantPayload)); err != nil {
		t.Fatalf("debía reintentar y terminar bien: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("esperaba 2 intentos, hubo %d", attempts)
	}
	for i, a := range gotArgs {
		if got := strings.Join(a[:len(a)-7], " "); got != "rcat colmena:sync/data/srv/point.1.json.gz" {
			t.Errorf("intento %d: args %q", i, got)
		}
		if idx := slices.Index(a, "--retries"); idx < 0 || idx+1 >= len(a) || a[idx+1] != "1" {
			t.Errorf("intento %d: debía usar --retries 1, args %v", i, a)
		}
		if payloads[i] != wantPayload {
			t.Errorf("intento %d: stdin %q, quería %q", i, payloads[i], wantPayload)
		}
	}
	// Un error permanente (disco lleno) no reintenta y tapa secretos.
	attempts = 0
	r.run = func(_ context.Context, _ string, a, _ []string, _ io.Reader, _ io.Writer) error {
		attempts++
		return &exitError{1, "storageQuotaExceeded con acceso-secreto"}
	}
	remote, err = r.Connect(context.Background(), "u1", testKey)
	if err != nil {
		t.Fatal(err)
	}
	err = remote.(BytesPutter).PutBytes(context.Background(), "sync/data/srv/point.2.json.gz", []byte("x"))
	if !errors.Is(err, ErrFull) || attempts != 1 || strings.Contains(err.Error(), "acceso-secreto") {
		t.Errorf("error permanente: err=%v attempts=%d", err, attempts)
	}
}

type plainWriter struct{ buf bytes.Buffer }

func (w *plainWriter) Write(p []byte) (int, error) { return w.buf.Write(p) }

func TestRcloneStdoutCommandsUseSingleRetryAndResetDestination(t *testing.T) {
	ctx := context.Background()
	checkSingleRetry := func(t *testing.T, a []string) {
		t.Helper()
		idx := slices.Index(a, "--retries")
		if idx < 0 || idx+1 >= len(a) || a[idx+1] != "1" {
			t.Errorf("%s debía usar --retries 1, args: %v", a[0], a)
		}
	}
	newRemote := func(fn func(a []string, out io.Writer) error) Remote {
		r := &Rclone{Dir: t.TempDir(), Fetch: &fakeFetch{}, Backend: testBackend}
		r.run = func(_ context.Context, _ string, a, _ []string, in io.Reader, out io.Writer) error {
			if a[0] == "obscure" {
				plain, err := io.ReadAll(in)
				_, werr := io.WriteString(out, "ofuscado-"+string(plain)+"\n")
				return errors.Join(err, werr)
			}
			checkSingleRetry(t, a)
			return fn(a, out)
		}
		remote, err := r.Connect(ctx, "u1", testKey)
		if err != nil {
			t.Fatal(err)
		}
		return remote
	}

	// cat hacia un buffer: el fallo a medias se borra antes de reintentar.
	attempts := 0
	remote := newRemote(func(_ []string, out io.Writer) error {
		attempts++
		if attempts == 1 {
			_, _ = io.WriteString(out, "parcial-")
			return &exitError{1, "connection reset"}
		}
		_, err := io.WriteString(out, "completo")
		return err
	})
	var buf bytes.Buffer
	if err := remote.Get(ctx, "a/b", &buf); err != nil {
		t.Fatalf("cat con buffer: %v", err)
	}
	if attempts != 2 || buf.String() != "completo" {
		t.Errorf("cat con buffer: attempts=%d got=%q", attempts, buf.String())
	}

	// cat hacia un archivo envuelto en limit: trunca y rebobina el límite.
	attempts = 0
	f, err := os.CreateTemp(t.TempDir(), "dl-*")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lim := &limit{w: f, left: 8}
	if err := remote.Get(ctx, "a/b", lim); err != nil {
		t.Fatalf("cat con archivo+limit: %v", err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	if attempts != 2 || string(data) != "completo" || lim.left != 0 {
		t.Errorf("cat con archivo+limit: attempts=%d data=%q left=%d", attempts, string(data), lim.left)
	}

	// cat hacia un io.Writer no reiniciable que ya recibió bytes: no reintenta para no duplicar.
	attempts = 0
	var plain plainWriter
	if err := remote.Get(ctx, "a/b", &plain); err == nil {
		t.Fatal("no debía reintentar sobre un Writer no reiniciable con bytes ya escritos")
	}
	if attempts != 1 || plain.buf.String() != "parcial-" {
		t.Errorf("writer no reiniciable: attempts=%d got=%q", attempts, plain.buf.String())
	}

	// cat hacia un io.Writer no reiniciable sin bytes escritos aún: sí reintenta.
	attempts = 0
	remoteZero := newRemote(func(_ []string, out io.Writer) error {
		attempts++
		if attempts == 1 {
			return &exitError{1, "timeout antes de escribir"}
		}
		_, err := io.WriteString(out, "ok")
		return err
	})
	plain = plainWriter{}
	if err := remoteZero.Get(ctx, "a/b", &plain); err != nil || attempts != 2 || plain.buf.String() != "ok" {
		t.Errorf("writer sin bytes escritos: err=%v attempts=%d got=%q", err, attempts, plain.buf.String())
	}

	// lsjson con salida parcial en el primer intento.
	attempts = 0
	remoteList := newRemote(func(_ []string, out io.Writer) error {
		attempts++
		if attempts == 1 {
			_, _ = io.WriteString(out, `[{"Path":"a"`)
			return &exitError{1, "EOF"}
		}
		_, err := io.WriteString(out, `[{"Path":"a","Size":1}]`)
		return err
	})
	list, err := remoteList.List(ctx)
	if err != nil || attempts != 2 || len(list) != 1 || list[0].Path != "a" {
		t.Errorf("lsjson: err=%v attempts=%d list=%+v", err, attempts, list)
	}

	// about con salida parcial en el primer intento.
	attempts = 0
	remoteAbout := newRemote(func(_ []string, out io.Writer) error {
		attempts++
		if attempts == 1 {
			_, _ = io.WriteString(out, `{"free":`)
			return &exitError{1, "EOF"}
		}
		_, err := io.WriteString(out, `{"free":99}`)
		return err
	})
	if free, known, err := remoteAbout.Free(ctx); err != nil || attempts != 2 || !known || free != 99 {
		t.Errorf("about: err=%v attempts=%d known=%v free=%d", err, attempts, known, free)
	}
}
