// Package feed consulta las fuentes oficiales de Minecraft y de Java: HTTPS, copia en disco con
// caducidad, reintentos, tope de tamaño y, sin conexión, lo último que se guardó.
package feed

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha1" //nolint:gosec // es la huella que publica Mojang
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/netguard"
)

const (
	timeout      = time.Minute
	maxBody      = 16 << 20
	maxAttempts  = 3
	maxRedirects = 5
	firstDelay   = 500 * time.Millisecond
	maxDelay     = 10 * time.Second
	// downFor es cuánto se deja de insistir a un servidor que no contesta si hay copia guardada.
	downFor = 30 * time.Second

	// pruneEvery es cada cuántas respuestas nuevas se mira si sobran.
	pruneEvery = 50

	dirPerm  = 0o750
	filePerm = 0o640
)

// ErrMissing es un 404: la respuesta es firme y no se tapa con una copia vieja.
var ErrMissing = errors.New("no existe")

var errRedirect = errors.New("redirección rechazada")

// Request es una consulta. Con body es un POST (GraphQL).
type Request struct {
	URL  string
	Body []byte
	TTL  time.Duration
	// SHA1, si no está vacío, debe coincidir con lo recibido.
	SHA1 string
	// AllowedHosts, si no está vacío, limita los dominios permitidos en la consulta y en sus
	// redirecciones (siempre por HTTPS).
	AllowedHosts []string
	// MaxBody es lo más que puede ocupar la respuesta; 0, el tope de siempre.
	MaxBody int64
}

func (r Request) key() string {
	sum := sha256.Sum256(append([]byte(r.URL+"\x00"), r.Body...))
	return hex.EncodeToString(sum[:16])
}

// Origin dice de cuándo es una respuesta y si se usó una copia guardada por falta de red.
type Origin struct {
	At      time.Time
	Offline bool
}

// And combina el origen de dos respuestas: vale la más vieja.
func (o Origin) And(other Origin) Origin {
	if o.At.IsZero() || (!other.At.IsZero() && other.At.Before(o.At)) {
		o.At = other.At
	}
	o.Offline = o.Offline || other.Offline
	return o
}

// Options configura un Client.
type Options struct {
	// CacheDir guarda las respuestas.
	CacheDir string
	// UserAgent identifica a Colmena; varias fuentes lo exigen.
	UserAgent string
	// HTTP hace las peticiones; nil usa uno solo HTTPS que no puede alcanzar la red local.
	HTTP *http.Client
	// MaxFiles limita cuántas respuestas se guardan, borrando las más viejas; 0 no lo limita. Es
	// para consultas con texto libre, como las búsquedas.
	MaxFiles int
	// Now y Sleep solo se cambian en pruebas.
	Now   func() time.Time
	Sleep func(context.Context, time.Duration) error
}

// Client consulta las fuentes con copia en disco, reintentos y límite de tamaño.
type Client struct {
	client    *http.Client
	userAgent string
	dir       string
	now       func() time.Time
	sleep     func(context.Context, time.Duration) error
	maxFiles  int

	mu     sync.Mutex
	down   map[string]time.Time // servidor → hasta cuándo no insistir
	writes int
}

// Get pide r y se lo pasa a decode. Solo se guarda lo que decode acepta.
func (f *Client) Get(ctx context.Context, r Request, decode func([]byte) error) (Origin, error) {
	name := filepath.Join(f.dir, r.key())
	cached, at := readCache(name)
	if cached != nil && f.now().Sub(at) < r.TTL && decode(cached) == nil {
		return Origin{At: at}, nil
	}
	host := hostOf(r.URL)
	err := error(errDown)
	if cached == nil || !f.isDown(host) {
		var body []byte
		if body, err = f.download(ctx, r); err == nil {
			if err = decode(body); err == nil {
				// Sin copia se funciona igual, solo que más despacio y sin modo sin conexión.
				_ = writeCache(name, body)
				f.prune()
				return Origin{At: f.now()}, nil
			}
			err = fmt.Errorf("respuesta no válida: %w", err)
		} else if !errors.Is(err, ErrMissing) && !errors.Is(ctx.Err(), context.Canceled) {
			f.markDown(host)
		}
	}
	// Si quien pregunta se fue, nada; si se le acabó el tiempo, aún sirve lo guardado.
	if errors.Is(err, ErrMissing) || errors.Is(ctx.Err(), context.Canceled) {
		return Origin{}, err
	}
	if cached != nil && decode(cached) == nil {
		return Origin{At: at, Offline: true}, nil
	}
	return Origin{}, fault.Unavailable("no se pudo consultar %s; revisa la conexión a Internet e inténtalo otra vez (%v)", host, err)
}

var errDown = errors.New("no contestó hace un momento")

func (f *Client) isDown(host string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now().Before(f.down[host])
}

func (f *Client) markDown(host string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down[host] = f.now().Add(downFor)
}

func hostOf(text string) string {
	u, err := url.Parse(text)
	if err != nil {
		return text
	}
	return u.Host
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

// download hace la petición y la repite, esperando cada vez más, si el fallo es temporal.
func (f *Client) download(ctx context.Context, r Request) ([]byte, error) {
	delay := firstDelay
	for attempt := 1; ; attempt++ {
		body, wait, err := f.once(ctx, r)
		if err == nil || wait < 0 || attempt == maxAttempts || ctx.Err() != nil {
			return body, err
		}
		if serr := f.sleep(ctx, min(max(delay, wait), maxDelay)); serr != nil {
			return nil, serr
		}
		delay *= 2
	}
}

// once hace un intento. wait negativo indica que no sirve repetir; si no, es lo que pide el
// servidor que se espere.
func (f *Client) once(ctx context.Context, r Request) (body []byte, wait time.Duration, err error) {
	method, payload := http.MethodGet, io.Reader(http.NoBody)
	if r.Body != nil {
		method, payload = http.MethodPost, bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.URL, payload)
	if err != nil {
		return nil, -1, err
	}
	req.Header.Set("User-Agent", f.userAgent)
	req.Header.Set("Accept", "application/json, */*;q=0.5")
	if r.Body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := f.client
	if len(r.AllowedHosts) > 0 {
		if !allowedURL(req.URL, r.AllowedHosts) {
			return nil, -1, fmt.Errorf("%w: el servidor %q no está permitido", errRedirect, req.URL.Hostname())
		}
		restricted := *f.client
		baseRedirect := restricted.CheckRedirect
		restricted.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			if baseRedirect != nil {
				if err := baseRedirect(next, via); err != nil {
					return err
				}
			}
			if len(via) >= maxRedirects {
				return fmt.Errorf("%w: hay demasiadas redirecciones", errRedirect)
			}
			if !allowedURL(next.URL, r.AllowedHosts) {
				return fmt.Errorf("%w: el servidor %q no está permitido", errRedirect, next.URL.Hostname())
			}
			return nil
		}
		client = &restricted
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errRedirect) {
			return nil, -1, err
		}
		return nil, 0, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, -1, ErrMissing
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After")) // sin número, 0
		return nil, time.Duration(max(seconds, 0)) * time.Second, fmt.Errorf("respondió %s", resp.Status)
	case resp.StatusCode != http.StatusOK:
		return nil, -1, fmt.Errorf("respondió %s", resp.Status)
	}
	limit := cmp.Or(r.MaxBody, maxBody)
	body, err = io.ReadAll(io.LimitReader(resp.Body, limit+1))
	switch {
	case err != nil:
		return nil, 0, err
	case int64(len(body)) > limit:
		return nil, -1, fmt.Errorf("la respuesta supera %d KB", limit>>10)
	}
	if sum := sha1.Sum(body); r.SHA1 != "" && hex.EncodeToString(sum[:]) != r.SHA1 { //nolint:gosec // ver el import
		return nil, 0, errors.New("la huella de la respuesta no coincide")
	}
	return body, 0, nil
}

// prune borra de vez en cuando las respuestas más viejas que no caben en maxFiles.
func (f *Client) prune() {
	if f.maxFiles == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writes++; f.writes%pruneEvery != 1 {
		return
	}
	items, err := os.ReadDir(f.dir)
	if err != nil || len(items) <= f.maxFiles {
		return
	}
	age := func(e os.DirEntry) time.Time {
		info, err := e.Info()
		if err != nil {
			return time.Time{}
		}
		return info.ModTime()
	}
	slices.SortFunc(items, func(a, b os.DirEntry) int { return age(a).Compare(age(b)) })
	for _, e := range items[:len(items)-f.maxFiles] {
		_ = os.Remove(filepath.Join(f.dir, e.Name())) // si queda, se borra la próxima vez
	}
}

func readCache(name string) ([]byte, time.Time) {
	info, err := os.Stat(name)
	if err != nil || info.Size() > maxBody {
		return nil, time.Time{}
	}
	body, err := os.ReadFile(name)
	if err != nil {
		return nil, time.Time{}
	}
	return body, info.ModTime().UTC().Truncate(time.Second)
}

func writeCache(name string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), dirPerm); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(name), "tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // tras renombrar ya no existe
	_, err = tmp.Write(body)
	if err = errors.Join(err, tmp.Chmod(filePerm), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), name)
}

// JSON pide un documento JSON.
func JSON[T any](ctx context.Context, f *Client, r Request) (T, Origin, error) {
	var out T
	o, err := f.Get(ctx, r, func(body []byte) error {
		var v T
		if err := json.Unmarshal(body, &v); err != nil {
			return err
		}
		out = v
		return nil
	})
	return out, o, err
}

func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// New crea un Client.
func New(o Options) *Client {
	f := &Client{client: o.HTTP, userAgent: cmp.Or(o.UserAgent, "Colmena"), dir: o.CacheDir, maxFiles: o.MaxFiles, now: o.Now, sleep: o.Sleep, down: map[string]time.Time{}}
	if f.client == nil {
		f.client = netguard.Policy{HTTPSOnly: true}.Client(timeout)
	}
	if f.now == nil {
		f.now = time.Now
	}
	if f.sleep == nil {
		f.sleep = pause
	}
	return f
}
