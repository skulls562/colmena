package cloud

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/cloudauth"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
)

// rcloneVersion es la que se baja. Para cambiarla hay que cambiar también las huellas, que son las del archivo
// SHA256SUMS oficial de esa versión (github.com/rclone/rclone/releases y downloads.rclone.org).
const rcloneVersion = "1.76.1"

const rcloneURL = "https://github.com/rclone/rclone/releases/download/v" + rcloneVersion + "/"

var rcloneBuilds = map[string]struct{ name, sum string }{
	"windows/amd64": {"windows-amd64", "dd427474e0cdb8bf1461c742340c893f153ec7bede92e5c1c80659248ec1dfa8"},
	"windows/arm64": {"windows-arm64", "66b5f01604aa913284689a6b0c1111523c4d8317d47650232cf995a9fe50f805"},
	"windows/386":   {"windows-386", "7c54d5f4bbce65d766e6d407787ac0d6685ee7d8c7eeb5a488840463865ca812"},
	"linux/amd64":   {"linux-amd64", "76e009a1d5d9325eeec3f9e0f6140c48f7b06a8cc66cec4d8ce8f1024ffa6c31"},
	"linux/arm64":   {"linux-arm64", "3eef4b7ed3f71f9d8c37ab63939caafb35f61441819bb91c53b4ce5c1181c698"},
	"linux/arm":     {"linux-arm-v7", "e50314809549402de2f8aa6173fb48d31af0f0c3bb05abebdd8a4cdbc3c5c05d"},
	"linux/386":     {"linux-386", "a0fce142e66a6f380e1dfde7810d0ab37e8f5bc0399897491f4f208c555969c7"},
	"darwin/amd64":  {"osx-amd64", "e87e6578a46f1f4fc6c47f06cc998b738c6ef4499ead8409f1a85fef63386213"},
	"darwin/arm64":  {"osx-arm64", "f8a11796fca19cf93e8f2ea9975c63ce976b48975af3f3ccf734441479eac292"},
}

// Los nombres de las dos conexiones que se definen por variables de entorno: baseRemote es la nube y
// cryptRemote, lo cifrado encima de su carpeta cloudFolder.
const (
	baseRemote  = "colmenabase"
	cryptRemote = "colmena"
	cloudFolder = "Colmena"
	maxListing  = 32 << 20
	maxStderr   = 2 << 10
)

// Fetcher baja un archivo comprobando su huella (install.Installer).
type Fetcher interface {
	Fetch(ctx context.Context, root *os.Root, f install.File) error
}

// Backend da las variables que definen la conexión base de una cuenta y, aparte, lo que en ellas es secreto. Es la
// costura por proveedor (AccountBackend).
type Backend func(ctx context.Context, user string) (env map[string]string, secrets []string, err error)

// run ejecuta rclone; las pruebas lo cambian.
type run func(ctx context.Context, bin string, args, env []string, stdin io.Reader, stdout io.Writer) error

// Rclone usa el rclone oficial, bajado aparte. Ningún secreto va en sus argumentos: todo llega por el entorno.
type Rclone struct {
	// Dir guarda el programa.
	Dir     string
	Fetch   Fetcher
	Backend Backend

	run run
	mu  sync.Mutex
	// ready es el programa ya comprobado: mientras su archivo no cambie no se vuelve a leer entero.
	ready os.FileInfo
	// obscured guarda, solo en memoria, las contraseñas de cada clave como las quiere rclone.
	obscured map[Key][2]string
}

// binary deja en Dir el programa sacado del archivo oficial ya comprobado y devuelve su ruta.
func (r *Rclone) binary(ctx context.Context) (string, error) {
	b, ok := rcloneBuilds[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return "", errors.New("no hay rclone oficial para este sistema")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(r.Dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	name := "rclone"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if now, err := root.Lstat(name); err == nil && r.ready != nil && os.SameFile(now, r.ready) &&
		now.Mode() == r.ready.Mode() && now.Size() == r.ready.Size() && now.ModTime().Equal(r.ready.ModTime()) {
		return filepath.Join(r.Dir, name), nil
	}
	r.ready = nil
	folder := "rclone-v" + rcloneVersion + "-" + b.name
	err = r.Fetch.Fetch(ctx, root, install.File{
		URL: rcloneURL + folder + ".zip", Algorithm: "sha256", Sum: b.sum, Dest: folder + ".zip", Max: 128 << 20,
		AllowedHosts: []string{"github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com"},
	})
	if err != nil {
		return "", fmt.Errorf("bajar rclone: %w", err)
	}
	if err := unpackFile(root, folder+".zip", folder+"/"+name, name); err != nil {
		return "", err
	}
	r.ready, err = root.Lstat(name)
	return filepath.Join(r.Dir, name), err
}

// unpackFile saca un archivo del zip de forma atómica, salvo que el que ya está sea idéntico.
func unpackFile(root *os.Root, archiveName, entry, dest string) error {
	f, err := root.Open(archiveName)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return err
	}
	in, err := z.Open(entry)
	if err != nil {
		return fmt.Errorf("el archivo de rclone no trae %s: %w", entry, err)
	}
	defer in.Close()
	data, err := io.ReadAll(io.LimitReader(in, 512<<20))
	if err != nil {
		return err
	}
	want := sha256.Sum256(data)
	if existing, err := root.Lstat(dest); err == nil && existing.Mode().IsRegular() && existing.Size() == int64(len(data)) &&
		(runtime.GOOS == "windows" || existing.Mode().Perm() == 0o700) {
		if have, err := root.ReadFile(dest); err == nil && sha256.Sum256(have) == want {
			return nil
		}
	}
	tmp := dest + ".tmp"
	if err := root.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	out, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	defer root.Remove(tmp) //nolint:errcheck // tras renombrar ya no existe
	_, err = out.Write(data)
	if err := errors.Join(err, out.Sync(), out.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, dest)
}

// exitError es un final con fallo de rclone. Su texto ya va sin secretos.
type exitError struct {
	code   int
	stderr string
}

func (e *exitError) Error() string {
	return fmt.Sprintf("rclone terminó con %d: %s", e.code, e.stderr)
}

// exitNotFound es lo que devuelve rclone cuando la carpeta no existe.
const exitNotFound = 3

// tail se queda con el final de lo que escribe.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > maxStderr {
		t.b = t.b[len(t.b)-maxStderr:]
	}
	return len(p), nil
}

func execRun(ctx context.Context, bin string, args, env []string, stdin io.Reader, stdout io.Writer) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	var stderr tail
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = env, stdin, stdout, &stderr, 5*time.Second
	hideWindow(cmd)
	err := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return &exitError{exit.ExitCode(), string(stderr.b)}
	}
	return err
}

// Connect prepara la conexión cifrada de una cuenta con su clave k.
func (r *Rclone) Connect(ctx context.Context, user string, k Key) (Remote, error) {
	base, secrets, err := r.Backend(ctx, user)
	if err != nil {
		return nil, err
	}
	bin, err := r.binary(ctx)
	if err != nil {
		return nil, err
	}
	c := &connection{bin: bin, name: cloudauth.Name(base["type"]), run: r.run, secrets: append(slices.Clone(secrets), string(k), k.salt())}
	if c.run == nil {
		c.run = execRun
	}
	// Del entorno heredado no vale nada de rclone: podría cambiar a dónde sube o sin cifrar.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "RCLONE_") {
			c.env = append(c.env, kv)
		}
	}
	// Con la configuración en el dispositivo nulo, rclone solo la tiene en memoria.
	c.env = append(c.env, "RCLONE_CONFIG="+os.DevNull)
	obscured, err := r.obscure(ctx, c, k)
	if err != nil {
		return nil, err
	}
	c.secrets = append(c.secrets, obscured[:]...)
	set := func(remote, key, value string) {
		c.env = append(c.env, "RCLONE_CONFIG_"+strings.ToUpper(remote)+"_"+strings.ToUpper(key)+"="+value)
	}
	for key, value := range base {
		set(baseRemote, key, value)
	}
	set(cryptRemote, "type", "crypt")
	set(cryptRemote, "remote", baseRemote+":"+cloudFolder)
	set(cryptRemote, "password", obscured[0])
	set(cryptRemote, "password2", obscured[1])
	set(cryptRemote, "filename_encryption", "standard")
	set(cryptRemote, "directory_name_encryption", "true")
	return c, nil
}

// obscure da las dos contraseñas ofuscadas, como las quiere rclone; él mismo las ofusca leyéndolas de su entrada.
func (r *Rclone) obscure(ctx context.Context, c *connection, k Key) ([2]string, error) {
	r.mu.Lock()
	known, ok := r.obscured[k]
	r.mu.Unlock()
	if ok {
		return known, nil
	}
	var out [2]string
	for i, plain := range []string{string(k), k.salt()} {
		var buf bytes.Buffer
		if err := c.do(ctx, strings.NewReader(plain), &buf, "obscure", "-"); err != nil {
			return out, err
		}
		if out[i] = strings.TrimSpace(buf.String()); out[i] == "" {
			return out, errors.New("rclone no ofuscó la clave")
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.obscured == nil {
		r.obscured = map[Key][2]string{}
	}
	r.obscured[k] = out
	return out, nil
}

type connection struct {
	bin string
	// name es la nube, para los mensajes.
	name    string
	env     []string
	secrets []string
	run     run
}

const maxAttempts = 3

// do ejecuta rclone y quita los secretos de lo que diga al fallar.
func (c *connection) do(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
	return c.doWithRetries(ctx, "3", stdin, stdout, args...)
}

func (c *connection) doWithRetries(ctx context.Context, retries string, stdin io.Reader, stdout io.Writer, args ...string) error {
	args = append(slices.Clone(args), "--retries", retries, "--contimeout", "30s", "--timeout", "5m", "--ask-password=false")
	err := c.run(ctx, c.bin, args, c.env, stdin, stdout)
	var exit *exitError
	if errors.As(err, &exit) {
		ordered := slices.Clone(c.secrets)
		slices.SortFunc(ordered, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
		for _, s := range ordered {
			if s != "" {
				exit.stderr = strings.ReplaceAll(exit.stderr, s, "***")
			}
		}
		return classify(exit, c.name)
	}
	return err
}

// Resetter es un destino que se puede vaciar antes de reintentar una descarga sin duplicar bytes.
type Resetter interface {
	Reset() error
}

type trackWriter struct {
	w       io.Writer
	written int64
	err     error
}

func (t *trackWriter) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	t.written += int64(n)
	if err != nil && t.err == nil {
		t.err = err
	}
	return n, err
}

func resetWriter(w io.Writer) (bool, error) {
	switch x := w.(type) {
	case Resetter:
		return true, x.Reset()
	case interface{ Reset() }:
		x.Reset()
		return true, nil
	case *os.File:
		if err := x.Truncate(0); err != nil {
			return true, err
		}
		_, err := x.Seek(0, io.SeekStart)
		return true, err
	}
	if w == io.Discard {
		return true, nil
	}
	return false, nil
}

// doStdout ejecuta comandos de rclone que escriben a stdout (cat, lsjson, about). Usa --retries 1 para que rclone no
// concatene bytes al reintentar; los reintentos se hacen aquí reiniciando el destino.
func (c *connection) doStdout(ctx context.Context, stdout io.Writer, args ...string) error {
	var err error
	for attempt := range maxAttempts {
		tw := &trackWriter{w: stdout}
		err = c.doWithRetries(ctx, "1", nil, tw, args...)
		if !retryable(ctx, err) || tw.err != nil || attempt == maxAttempts-1 {
			return err
		}
		if tw.written > 0 {
			ok, rerr := resetWriter(stdout)
			if !ok {
				return err
			}
			if rerr != nil {
				return errors.Join(err, rerr)
			}
		}
	}
	return err
}

func retryable(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil || errors.Is(err, ErrFull) || errors.Is(err, ErrBusy) {
		return false
	}
	var exit *exitError
	return errors.As(err, &exit) && exit.code != exitNotFound
}

var (
	// ErrFull: no cabe más en la nube. Lo de esta constante es lo que dice de Drive, donde sincroniza tandem; el
	// mensaje de cada nube lo pone classify.
	ErrFull = fault.WithCode(fault.NoSpace("no queda espacio en Google Drive"), "cloud.full", map[string]string{"provider": "Google Drive"})
	// ErrBusy: la nube pide ir más despacio.
	ErrBusy = fault.WithCode(fault.Unavailable("Google Drive pide esperar un poco antes de seguir"), "cloud.busy", map[string]string{"provider": "Google Drive"})
)

// classify reconoce los fallos de cada nube que cambian lo que hay que hacer. name es la nube, para el mensaje.
func classify(exit *exitError, name string) error {
	text := strings.ToLower(exit.stderr)
	for _, sign := range []string{"storagequotaexceeded", "teamdrivefilelimitexceeded", "quota has been exceeded",
		"insufficient_space", "quotalimitreached"} {
		if strings.Contains(text, sign) {
			return named(ErrFull, fault.NoSpace("no queda espacio en %s", name), "cloud.full", name, exit)
		}
	}
	for _, sign := range []string{"ratelimitexceeded", "dailylimitexceeded", "too many requests", "error 429",
		"too_many_requests", "too_many_write_operations", "activitylimitreached"} {
		if strings.Contains(text, sign) {
			return named(ErrBusy, fault.Unavailable("%s pide esperar un poco antes de seguir", name), "cloud.busy", name, exit)
		}
	}
	return exit
}

// named envuelve el fallo con el mensaje de su nube; errors.Is lo sigue reconociendo como kind.
func named(kind, shown error, code, name string, exit *exitError) error {
	return fmt.Errorf("%w: %w: %w", fault.WithCode(shown, code, map[string]string{"provider": name}), kind, exit)
}

func (c *connection) List(ctx context.Context) ([]Entry, error) { return c.list(ctx, cryptRemote+":") }

// Stored mira la carpeta sin descifrar.
func (c *connection) Stored(ctx context.Context) (int, error) {
	list, err := c.list(ctx, baseRemote+":"+cloudFolder)
	return len(list), err
}

func (c *connection) list(ctx context.Context, dir string, flags ...string) ([]Entry, error) {
	out := &limited{limit: maxListing}
	err := c.doStdout(ctx, out, append(append([]string{"lsjson", "-R", "--files-only"}, flags...), dir)...)
	var exit *exitError
	if errors.As(err, &exit) && exit.code == exitNotFound {
		return []Entry{}, nil // todavía no se ha subido nada
	}
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Path    string
		Size    int64
		ModTime string
	}
	if err := json.Unmarshal(out.Bytes(), &raw); err != nil {
		return nil, errors.New("rclone devolvió una lista que no se entiende")
	}
	list := make([]Entry, 0, len(raw))
	for _, r := range raw {
		e := Entry{Path: r.Path, Size: r.Size}
		if at, err := time.Parse(time.RFC3339Nano, r.ModTime); err == nil && len(flags) > 0 && at.Year() > 2000 {
			e.At = at.UTC()
		}
		list = append(list, e)
	}
	return list, nil
}

// createdDate hace que Drive dé la fecha de creación, que la pone Google. La de modificación es la del equipo que subió.
const createdDate = "--drive-use-created-date"

func (c *connection) Folder(ctx context.Context, dir string) ([]Entry, error) {
	return c.list(ctx, cryptRemote+":"+dir, createdDate)
}

func (c *connection) Send(ctx context.Context, file, name string, rate int64) error {
	args := []string{"copyto", file, cryptRemote + ":" + name}
	if rate > 0 {
		args = append(args, "--bwlimit", strconv.FormatInt(rate, 10)+"B")
	}
	return c.do(ctx, nil, io.Discard, args...)
}

func (c *connection) Delete(ctx context.Context, names []string, trash bool) error {
	if len(names) == 0 {
		return nil
	}
	for _, n := range names {
		if !fs.ValidPath(n) || n == "." || strings.ContainsAny(n, "\r\n\\") {
			return errors.New("nombre no válido para borrar")
		}
	}
	// Los nombres van por la entrada: así no hay límite ni comodines que se puedan interpretar.
	return c.do(ctx, strings.NewReader(strings.Join(names, "\n")+"\n"), io.Discard,
		"delete", "--files-from-raw", "-", "--drive-use-trash="+strconv.FormatBool(trash), cryptRemote+":")
}

func (c *connection) Free(ctx context.Context) (int64, bool, error) {
	out := &limited{limit: 1 << 20}
	if err := c.doStdout(ctx, out, "about", "--json", baseRemote+":"); err != nil {
		return 0, false, err
	}
	var about struct{ Free *int64 }
	if err := json.Unmarshal(out.Bytes(), &about); err != nil {
		return 0, false, errors.New("rclone devolvió un espacio que no se entiende")
	}
	if about.Free == nil { // cuentas sin tope
		return 0, false, nil
	}
	return *about.Free, true, nil
}

func (c *connection) Put(ctx context.Context, file, name string) error {
	return c.do(ctx, nil, io.Discard, "copyto", file, cryptRemote+":"+name)
}

// PutBytes sube datos desde memoria con rclone rcat, sin escribir un archivo temporal en claro en disco.
func (c *connection) PutBytes(ctx context.Context, name string, data []byte) error {
	var err error
	for range maxAttempts {
		err = c.doWithRetries(ctx, "1", bytes.NewReader(data), io.Discard, "rcat", cryptRemote+":"+name)
		if !retryable(ctx, err) {
			return err
		}
	}
	return err
}

var _ BytesPutter = (*connection)(nil)

func (c *connection) Get(ctx context.Context, name string, w io.Writer) error {
	return c.doStdout(ctx, w, "cat", cryptRemote+":"+name)
}

// limited admite como mucho limit bytes.
type limited struct {
	bytes.Buffer
	limit int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.Len()+len(p) > l.limit {
		return 0, errors.New("la respuesta de rclone es demasiado grande")
	}
	return l.Buffer.Write(p)
}
