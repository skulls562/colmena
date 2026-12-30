// Package heads saca la cabeza de un jugador de Minecraft de su skin, preguntando a Mojang. Es el único sitio por el
// que salen nombres de jugadores, y todo lo que vuelve se trata como contenido de un desconocido.
package heads

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/netguard"
)

const (
	// Cuánto vale lo guardado: una cabeza, un «no tiene» y un fallo pasajero.
	hitTTL   = 24 * time.Hour
	missTTL  = 6 * time.Hour
	errorTTL = 5 * time.Minute

	// lookupsPerMinute deja holgura bajo el tope de Mojang (unas 200 peticiones cada 2 minutos a cada servicio).
	lookupsPerMinute = 40
	// lookupsPerUser evita que una sola cuenta agote el cupo de Mojang de todas las demás.
	lookupsPerUser = 25
	// maxConcurrent acota cuántas consultas salen a la vez hacia Mojang.
	maxConcurrent = 4
	// cooldown es la pausa de todas las consultas cuando Mojang dice que ya basta.
	cooldown = 2 * time.Minute
	// timeout es para los tres pasos juntos: quien mira la web está esperando.
	timeout = 8 * time.Second

	maxEntries = 2000
)

var validName = regexp.MustCompile(`^[A-Za-z0-9_]{3,16}$`)

// ValidName dice si un texto puede ser el nombre de una cuenta de Minecraft Java.
func ValidName(name string) bool { return validName.MatchString(name) }

// Options son las piezas que necesita.
type Options struct {
	// Dir es la carpeta de la caché, dentro de la de datos.
	Dir       string
	UserAgent string
	// HTTP es el cliente; nil usa uno que solo sale a Internet por HTTPS. Las redirecciones nunca se siguen.
	HTTP *http.Client
	// Context se cancela al apagar Colmena.
	Context context.Context
	// Log recibe los fallos al preguntar, sin el nombre del jugador; nil no los anota.
	Log *slog.Logger
	// MaxEntries es el tope de la caché; 0 usa el normal.
	MaxEntries int
	Now        func() time.Time
}

// Service busca y guarda cabezas.
type Service struct {
	o      Options
	client http.Client
	slots  chan struct{}

	mu      sync.Mutex
	flights map[string]*flight
	recent  []time.Time            // consultas del último minuto
	byUser  map[string][]time.Time // consultas por usuario del último minuto
	paused  time.Time
}

// flight es una consulta en marcha; data se lee después de done.
type flight struct {
	done chan struct{}
	data []byte
}

// New crea un Service.
func New(o Options) *Service {
	if o.HTTP == nil {
		o.HTTP = netguard.Policy{HTTPSOnly: true}.Client(timeout)
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Context == nil {
		o.Context = context.Background()
	}
	if o.MaxEntries <= 0 {
		o.MaxEntries = maxEntries
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	s := &Service{
		o: o, client: *o.HTTP, slots: make(chan struct{}, maxConcurrent),
		flights: map[string]*flight{}, byUser: map[string][]time.Time{},
	}
	s.client.Jar = nil
	s.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return s
}

// Head devuelve el PNG de la cabeza, o nil si no hay: nombre que no vale, jugador sin skin o que no existe, sin red o
// con el límite de consultas agotado. ctx solo deja de esperar; la consulta sigue para los demás.
func (s *Service) Head(ctx context.Context, name string) []byte {
	return s.HeadFor(ctx, "", name)
}

// HeadFor funciona como Head y, cuando caller no está vacío, aplica además un tope por usuario para que una sola
// cuenta no agote las consultas a Mojang de las demás.
func (s *Service) HeadFor(ctx context.Context, caller, name string) []byte {
	if !ValidName(name) || ctx.Err() != nil {
		return nil
	}
	key := strings.ToLower(name) // Mojang no distingue mayúsculas
	s.mu.Lock()
	f := s.flights[key]
	if f == nil {
		data, fresh := s.cached(key)
		if fresh || !s.allow(caller) {
			s.mu.Unlock()
			return bytes.Clone(data) // la caducada vale mientras no se pueda preguntar
		}
		f = &flight{done: make(chan struct{})}
		s.flights[key] = f
		go s.fly(f, key, name, data)
	}
	s.mu.Unlock()
	select {
	case <-f.done:
		return bytes.Clone(f.data)
	case <-ctx.Done():
		return nil
	}
}

// allow apunta una consulta si cabe en el límite global y, si se indica usuario, en el suyo. Se llama con mu cerrado.
func (s *Service) allow(caller string) bool {
	now := s.o.Now()
	s.recent = pruneRecent(s.recent, now)
	if now.Before(s.paused) || len(s.recent) >= lookupsPerMinute {
		return false
	}
	if caller != "" {
		for u, times := range s.byUser {
			if len(times) == 0 || now.Sub(times[len(times)-1]) >= time.Minute {
				delete(s.byUser, u)
			}
		}
		userRecent := pruneRecent(s.byUser[caller], now)
		if len(userRecent) >= lookupsPerUser {
			s.byUser[caller] = userRecent
			return false
		}
		s.byUser[caller] = append(userRecent, now)
	}
	s.recent = append(s.recent, now)
	return true
}

func pruneRecent(times []time.Time, now time.Time) []time.Time {
	for len(times) > 0 && now.Sub(times[0]) >= time.Minute {
		times = times[1:]
	}
	if len(times) == 0 {
		return nil
	}
	return times
}

func (s *Service) fly(f *flight, key, name string, stale []byte) {
	data := stale
	done := false
	defer func() {
		if !done {
			s.mu.Lock()
			f.data = data
			delete(s.flights, key)
			close(f.done)
			s.mu.Unlock()
		}
	}()

	ctx, cancel := context.WithTimeout(s.o.Context, timeout)
	defer cancel()
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return
	}

	s.mu.Lock()
	paused := s.o.Now().Before(s.paused)
	s.mu.Unlock()
	if paused {
		return
	}

	fetched, err := s.fetch(ctx, name)
	if err != nil && s.o.Context.Err() != nil {
		return // Colmena se está apagando: no ensuciar la caché con un fallo pasajero
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case err == nil:
		data = fetched
		s.keep(key, data, hitTTL)
	case errors.Is(err, errNone):
		data = nil
		s.keep(key, nil, missTTL)
	default:
		var network *url.Error // su texto lleva la dirección, y con ella el nombre
		for errors.As(err, &network) {
			err = network.Err
		}
		s.o.Log.Warn("no se pudo sacar la cabeza de un jugador", "error", err)
		if errors.Is(err, errLimited) {
			s.paused = s.o.Now().Add(cooldown)
		}
		data = stale
		s.keep(key, stale, errorTTL)
	}
	f.data = data
	delete(s.flights, key)
	close(f.done)
	done = true
}
