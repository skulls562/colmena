package install

import (
	"context"
	"crypto/md5"  //nolint:gosec // única huella que publica Purpur
	"crypto/sha1" //nolint:gosec // única huella que publica Mojang
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
)

const (
	fetchAttempts = 3
	// stallTimeout corta una descarga que deja de avanzar.
	stallTimeout = time.Minute
)

// File es una descarga. Sin huella no se descarga nada.
type File struct {
	URL string
	// Algorithm es sha512, sha256, sha1 o md5; las dos últimas, solo para fuentes que no dan otra.
	Algorithm string
	Sum       string
	// Dest es la ruta dentro de la carpeta de destino.
	Dest string
	// Max es el tamaño máximo en bytes.
	Max int64
	// AllowedHosts, si no está vacío, limita los dominios permitidos en la URL y en cualquier
	// redirección (siempre por HTTPS).
	AllowedHosts []string
}

func (f File) hash() (hash.Hash, error) {
	switch f.Algorithm {
	case "sha512":
		return sha512.New(), nil
	case "sha256":
		return sha256.New(), nil
	case "sha1":
		return sha1.New(), nil //nolint:gosec // ver el import
	case "md5":
		return md5.New(), nil //nolint:gosec // ver el import
	}
	return nil, fmt.Errorf("huella no admitida: %q", f.Algorithm)
}

// passing es un fallo que puede arreglarse insistiendo.
type passing struct{ error }

func (p passing) Unwrap() error { return p.error }

// Fetch descarga un archivo dentro de root y comprueba su huella. Si ya estaba, no lo repite.
// Hasta que no está completo y comprobado no aparece en su sitio.
func (in *Installer) Fetch(ctx context.Context, root *os.Root, f File) error {
	name, err := prepare(root, f.Dest)
	if err != nil {
		return err
	}
	if sum, err := hashFile(root, name, f); err == nil && sum == f.Sum {
		return nil
	}
	delay := in.retryDelay
	for attempt := 1; ; attempt++ {
		err = in.fetchOnce(ctx, root, name, f)
		var again passing
		if err == nil || attempt == fetchAttempts || ctx.Err() != nil || !errors.As(err, &again) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay *= 2
	}
}

func (in *Installer) fetchOnce(ctx context.Context, root *os.Root, name string, f File) error {
	h, err := f.hash()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", in.userAgent)
	client := in.client
	if len(f.AllowedHosts) > 0 {
		if !allowedURL(req.URL, f.AllowedHosts) {
			return fmt.Errorf("descargar: %w: el servidor %q no está permitido", errRedirect, req.URL.Hostname())
		}
		restricted := *in.client
		baseRedirect := restricted.CheckRedirect
		restricted.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			if baseRedirect != nil {
				if err := baseRedirect(next, via); err != nil {
					return err
				}
			}
			if !allowedURL(next.URL, f.AllowedHosts) {
				return fmt.Errorf("%w: el servidor %q no está permitido", errRedirect, next.URL.Hostname())
			}
			return nil
		}
		client = &restricted
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errRedirect) {
			return fmt.Errorf("descargar: %w", err)
		}
		return passing{fmt.Errorf("descargar: %w", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("descargar: el servidor respondió %s", resp.Status)
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			return passing{err}
		}
		return err
	}
	part := name + partSuffix
	defer root.Remove(part) //nolint:errcheck // tras renombrar ya no existe
	stall := time.AfterFunc(stallTimeout, func() { cancel(errors.New("la descarga dejó de avanzar")) })
	defer stall.Stop()
	err = save(root, part, &alive{resp.Body, stall}, h, f.Max)
	if cause := context.Cause(ctx); err != nil && cause != nil {
		return passing{fmt.Errorf("descargar: %w", cause)}
	}
	if err != nil {
		return err
	}
	if sum := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(sum, f.Sum) {
		return fmt.Errorf("la huella %s no coincide (esperada %s, recibida %s); el archivo se descartó", strings.ToUpper(f.Algorithm), f.Sum, sum)
	}
	return root.Rename(part, name)
}

// alive retrasa el corte por inactividad con cada dato que llega.
type alive struct {
	r     io.Reader
	stall *time.Timer
}

func (a *alive) Read(b []byte) (int, error) {
	n, err := a.r.Read(b)
	if n > 0 {
		a.stall.Reset(stallTimeout)
	}
	return n, err
}

// save escribe como mucho limit bytes, sumándolos a h.
func save(root *os.Root, name string, r io.Reader, h hash.Hash, limit int64) (err error) {
	if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, filePerm)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, limit+1))
	if err != nil {
		return passing{fmt.Errorf("guardar la descarga: %w", err)}
	}
	if n > limit {
		if limit < 1<<20 {
			return fmt.Errorf("el archivo supera el máximo de %d bytes", limit)
		}
		return fmt.Errorf("el archivo supera el máximo de %d MB", limit>>20)
	}
	return nil
}

func hashFile(root *os.Root, name string, spec File) (string, error) {
	h, err := spec.hash()
	if err != nil {
		return "", err
	}
	f, _, err := archive.OpenRegular(root, name) // el juego pudo dejar ahí una tubería
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func allowedURL(u *url.URL, hosts []string) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return false
	}
	if port := u.Port(); port != "" && port != "443" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, allowed := range hosts {
		if host == strings.ToLower(allowed) {
			return true
		}
	}
	return false
}
