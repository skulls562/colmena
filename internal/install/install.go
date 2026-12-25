// Package install ejecuta los pasos de instalación de una plantilla dentro de la
// carpeta de una instancia. Todo acceso a archivos pasa por os.Root, así que ni una
// ruta, ni un zip, ni un enlace simbólico pueden salirse de ella.
package install

import (
	"archive/zip"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"time"

	"github.com/skulls562/colmena/internal/safepath"
	"github.com/skulls562/colmena/internal/template"
)

const (
	maxRedirects   = 5
	stepTimeout    = 2 * time.Hour
	partSuffix     = ".descarga"
	dirPerm        = 0o750
	filePerm       = 0o640
	maxZipEntries  = 200_000
	maxZipContents = 64 << 30
)

// Installer ejecuta instalaciones.
type Installer struct {
	client        *http.Client
	userAgent     string
	providers     map[string]Provider
	maxZipContent int64
	retryDelay    time.Duration
}

// errRedirect es una redirección que no se sigue.
var errRedirect = errors.New("redirección rechazada")

// New crea un Installer que solo descarga por HTTPS. client nil usa uno normal, que sí puede
// alcanzar la red local (ver netguard). userAgent identifica a Colmena; vacío usa «colmena».
func New(client *http.Client, userAgent string) *Installer {
	if client == nil {
		client = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			ForceAttemptHTTP2:     true,
		}}
	}
	secured := *client
	prevRedirect := client.CheckRedirect
	secured.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return fmt.Errorf("%w: lleva a una dirección sin HTTPS", errRedirect)
		}
		if len(via) >= maxRedirects {
			return fmt.Errorf("%w: hay demasiadas redirecciones", errRedirect)
		}
		if prevRedirect != nil {
			if err := prevRedirect(req, via); err != nil {
				return fmt.Errorf("%w: %w", errRedirect, err)
			}
		}
		return nil
	}
	return &Installer{
		client: &secured, userAgent: cmp.Or(userAgent, "colmena"), providers: map[string]Provider{},
		maxZipContent: maxZipContents, retryDelay: 2 * time.Second,
	}
}

// Run ejecuta todos los pasos en orden. onStep recibe un texto por paso, para mostrar
// el avance.
func (in *Installer) Run(ctx context.Context, dir string, t *template.Template, c template.Context, onStep func(string)) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("abrir la carpeta de la instancia: %w", err)
	}
	defer root.Close()
	for i, step := range t.Install {
		announce := onStep
		if len(t.Install) > 1 {
			announce = func(text string) { onStep(fmt.Sprintf("%d/%d %s", i+1, len(t.Install), text)) }
		}
		if step.Provider != nil {
			if err := in.provide(ctx, root, dir, t, c, *step.Provider, announce); err != nil {
				return err
			}
			continue
		}
		label := describe(step)
		announce(label)
		stepCtx, cancel := context.WithTimeout(ctx, stepTimeout)
		err := in.step(stepCtx, root, t, c, step)
		cancel()
		if err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
	}
	return nil
}

// provide ejecuta un proveedor, que anuncia sus propias etapas.
func (in *Installer) provide(ctx context.Context, root *os.Root, dir string, t *template.Template, c template.Context, s template.Provider, announce func(string)) error {
	p, job, err := in.job(root, dir, t, c, s)
	if err != nil {
		return err
	}
	job.Step = announce
	job.Fetch = func(ctx context.Context, f File) error { return in.Fetch(ctx, root, f) }
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	return p.Install(ctx, job)
}

func describe(s template.Step) string {
	switch {
	case s.Download != nil:
		return "Descargar " + s.Download.Dest
	case s.Extract != nil:
		return "Extraer " + s.Extract.Src
	}
	return "Escribir " + s.Write.Dest
}

func (in *Installer) step(ctx context.Context, root *os.Root, t *template.Template, c template.Context, s template.Step) error {
	switch {
	case s.Download != nil:
		d := s.Download
		return in.Fetch(ctx, root, File{URL: d.URL, Algorithm: "sha256", Sum: d.SHA256, Dest: d.Dest, Max: int64(d.MaxMB) << 20})
	case s.Extract != nil:
		return in.extract(ctx, root, *s.Extract)
	}
	return write(root, t, c, *s.Write)
}

// WriteOnStart reescribe los archivos marcados con each_start, antes de encender.
func WriteOnStart(dir string, t *template.Template, c template.Context) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("abrir la carpeta de la instancia: %w", err)
	}
	defer root.Close()
	for _, s := range t.Install {
		if s.Write == nil || !s.Write.EachStart {
			continue
		}
		if err := write(root, t, c, *s.Write); err != nil {
			return fmt.Errorf("%s: %w", describe(s), err)
		}
	}
	return nil
}

func write(root *os.Root, t *template.Template, c template.Context, w template.Write) error {
	content, err := t.Expand(w.Content, c)
	if err != nil {
		return err
	}
	name, err := prepare(root, w.Dest)
	if err != nil {
		return err
	}
	// Si el juego cambió el archivo por una tubería, escribir en ella esperaría para siempre.
	if info, err := root.Lstat(name); err == nil && !info.IsDir() && !info.Mode().IsRegular() {
		if err := root.Remove(name); err != nil {
			return err
		}
	}
	return root.WriteFile(name, []byte(content), filePerm)
}

// prepare valida el destino y crea su carpeta.
func prepare(root *os.Root, dest string) (string, error) {
	name, err := safepath.Clean(dest)
	if err != nil {
		return "", err
	}
	return name, root.MkdirAll(path.Dir(name), dirPerm)
}

func (in *Installer) extract(ctx context.Context, root *os.Root, e template.Extract) error {
	src, err := safepath.Clean(e.Src)
	if err != nil {
		return err
	}
	dest := "."
	if e.Dest != "" {
		if dest, err = safepath.Clean(e.Dest); err != nil {
			return err
		}
	}
	f, err := root.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return fmt.Errorf("leer el zip: %w", err)
	}
	if len(zr.File) > maxZipEntries {
		return fmt.Errorf("el zip tiene más de %d archivos", maxZipEntries)
	}
	remaining := in.maxZipContent
	for _, entry := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := extractEntry(root, dest, entry, remaining)
		if err != nil {
			return fmt.Errorf("%q: %w", entry.Name, err)
		}
		remaining -= n
	}
	return nil
}

func extractEntry(root *os.Root, dest string, entry *zip.File, limit int64) (n int64, err error) {
	clean, err := safepath.Clean(entry.Name)
	if err != nil {
		return 0, err
	}
	name := path.Join(dest, clean)
	mode := entry.Mode()
	if mode.IsDir() {
		return 0, root.MkdirAll(name, dirPerm)
	}
	if !mode.IsRegular() {
		return 0, errors.New("el zip contiene un enlace o archivo especial, no permitido")
	}
	if err := root.MkdirAll(path.Dir(name), dirPerm); err != nil {
		return 0, err
	}
	in, err := entry.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	perm := os.FileMode(filePerm)
	if mode&0o100 != 0 {
		perm = 0o750
	}
	out, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	// No se cree el tamaño que declara el zip: se cuenta lo que sale de verdad.
	n, err = io.Copy(out, io.LimitReader(in, limit+1))
	if err == nil && n > limit {
		err = errors.New("el zip descomprimido es demasiado grande")
	}
	return n, err
}
