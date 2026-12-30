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
	"strings"
	"sync"
	"time"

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
// costura por proveedor: hoy solo Google Drive.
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
	folder := "rclone-v" + rcloneVersion + "-" + b.name
	err = r.Fetch.Fetch(ctx, root, install.File{
		URL: rcloneURL + folder + ".zip", Algorithm: "sha256", Sum: b.sum, Dest: folder + ".zip", Max: 128 << 20,
		AllowedHosts: []string{"github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com"},
	})
	if err != nil {
		return "", fmt.Errorf("bajar rclone: %w", err)
	}
	name := "rclone"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(r.Dir, name), unpackFile(root, folder+".zip", folder+"/"+name, name)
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
	c := &connection{bin: bin, run: r.run, secrets: append(slices.Clone(secrets), string(k), k.salt())}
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
	// Las contraseñas van ofuscadas, como las quiere rclone; él mismo las ofusca leyéndolas de su entrada.
	var obscured [2]string
	for i, plain := range []string{string(k), k.salt()} {
		var out bytes.Buffer
		if err := c.do(ctx, strings.NewReader(plain), &out, "obscure", "-"); err != nil {
			return nil, err
		}
		obscured[i] = strings.TrimSpace(out.String())
		if obscured[i] == "" {
			return nil, errors.New("rclone no ofuscó la clave")
		}
		c.secrets = append(c.secrets, obscured[i])
	}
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

type connection struct {
	bin     string
	env     []string
	secrets []string
	run     run
}

// do ejecuta rclone y quita los secretos de lo que diga al fallar.
func (c *connection) do(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
	args = append(args, "--retries", "3", "--contimeout", "30s", "--timeout", "5m", "--ask-password=false")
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
	}
	return err
}

func (c *connection) List(ctx context.Context) ([]Entry, error) { return c.list(ctx, cryptRemote+":") }

// Stored mira la carpeta sin descifrar.
func (c *connection) Stored(ctx context.Context) (int, error) {
	list, err := c.list(ctx, baseRemote+":"+cloudFolder)
	return len(list), err
}

func (c *connection) list(ctx context.Context, dir string) ([]Entry, error) {
	out := &limited{limit: maxListing}
	err := c.do(ctx, nil, out, "lsjson", "-R", "--files-only", dir)
	var exit *exitError
	if errors.As(err, &exit) && exit.code == exitNotFound {
		return []Entry{}, nil // todavía no se ha subido nada
	}
	if err != nil {
		return nil, err
	}
	var list []Entry
	if err := json.Unmarshal(out.Bytes(), &list); err != nil {
		return nil, errors.New("rclone devolvió una lista que no se entiende")
	}
	return list, nil
}

func (c *connection) Put(ctx context.Context, file, name string) error {
	return c.do(ctx, nil, io.Discard, "copyto", file, cryptRemote+":"+name)
}

func (c *connection) Get(ctx context.Context, name string, w io.Writer) error {
	return c.do(ctx, nil, w, "cat", cryptRemote+":"+name)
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
