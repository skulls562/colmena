// Package push manda avisos a los navegadores que cada usuario elija (Web Push), también con Colmena cerrada en el
// teléfono. Está apagado hasta que alguien lo activa en uno de sus navegadores.
//
// El aviso viaja cifrado por el servicio del fabricante del navegador (Google, Apple, Mozilla o Microsoft), que ve cuándo
// se manda y a quién, pero no qué dice. Quién puede recibir cada cosa se mira al mandarla.
package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/netguard"
	"github.com/skulls562/colmena/internal/store"
)

const (
	keySetting  = "push.vapid"
	maxDevices  = 10 // por cuenta
	maxParallel = 4
	sendTimeout = 15 * time.Second
	dbTimeout   = 10 * time.Second
	// keepFor es lo que guarda el aviso el servicio si el teléfono está apagado.
	keepFor = 12 * time.Hour
)

// Kind es de qué avisa.
type Kind string

// Avisos.
const (
	Crash  Kind = "crash"
	Access Kind = "access"
	Backup Kind = "backup"
	test   Kind = "test"
)

// Notice es un aviso. Player y Pending son de Access: quién pide entrar y cuántos esperan.
type Notice struct {
	Kind     Kind
	Instance string
	Player   string
	Pending  int
}

// message es lo que recibe el navegador, que escribe el texto en su idioma (web/src/lib/pwa/push.ts).
type message struct {
	Kind     Kind   `json:"kind"`
	Lang     string `json:"lang"`
	Instance string `json:"instance,omitempty"`
	Name     string `json:"name,omitempty"`
	Player   string `json:"player,omitempty"`
	Pending  int    `json:"pending,omitempty"`
}

// Sealer cifra secretos. Es auth.Service.
type Sealer interface {
	SealSecret(name, secret string) string
	OpenSecret(name, sealed string) (string, error)
}

// Options configura el servicio.
type Options struct {
	Store  *store.Store
	Sealer Sealer
	Log    *slog.Logger
	// Name es el nombre de una instancia; da error si ya no existe.
	Name func(id string) (string, error)
	// Allowed da error si esa cuenta no puede ver ahora mismo aquello de lo que se avisa.
	Allowed func(ctx context.Context, u store.User, k Kind, instance string) error
	// Client y Retries (las esperas antes de repetir un envío que falla) solo se cambian en pruebas.
	Client  *http.Client
	Retries []time.Duration
}

// Service manda los avisos.
type Service struct {
	Options
	ctx   context.Context
	stop  context.CancelFunc
	slots chan struct{}
	wg    sync.WaitGroup

	keyMu sync.Mutex
	key   *ecdsa.PrivateKey

	mu     sync.Mutex
	paces  map[string]*pace
	closed bool
}

// New prepara el servicio.
func New(o Options) *Service {
	if o.Client == nil {
		o.Client = policy.Client(sendTimeout)
	}
	// Ningún servicio redirige, y seguirlo llevaría el aviso a un sitio sin comprobar.
	client := *o.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	o.Client = &client
	if o.Retries == nil {
		o.Retries = []time.Duration{5 * time.Second, 30 * time.Second}
	}
	s := &Service{Options: o, slots: make(chan struct{}, maxParallel), paces: map[string]*pace{}}
	s.ctx, s.stop = context.WithCancel(context.Background())
	return s
}

// Shutdown corta los envíos en marcha.
func (s *Service) Shutdown() {
	s.mu.Lock()
	s.closed = true
	for _, p := range s.paces {
		if p.waiting != nil {
			p.waiting.Stop()
		}
	}
	s.mu.Unlock()
	s.stop()
	s.wg.Wait()
}

// PublicKey es la clave con la que un navegador reconoce a esta Colmena. La crea la primera vez.
func (s *Service) PublicKey(ctx context.Context) (string, error) {
	key, err := s.vapid(ctx)
	if err != nil {
		return "", err
	}
	raw, err := key.PublicKey.Bytes()
	return b64.EncodeToString(raw), err
}

func (s *Service) vapid(ctx context.Context) (*ecdsa.PrivateKey, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if s.key != nil {
		return s.key, nil
	}
	sealed, err := s.Store.Setting(ctx, keySetting)
	if err != nil {
		return nil, err
	}
	if sealed != "" {
		if s.key, err = s.openKey(sealed); err == nil {
			return s.key, nil
		}
		// Cambió session.key: ni la clave ni las suscripciones, cifradas con ella, sirven ya.
		s.Log.Warn("la clave de los avisos no se puede leer; se crea otra y habrá que activarlos de nuevo en cada navegador", "error", err)
		if err := s.Store.DeletePushSubscriptions(ctx); err != nil {
			return nil, err
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	raw, err := key.Bytes()
	if err != nil {
		return nil, err
	}
	if err := s.Store.SetSetting(ctx, keySetting, s.Sealer.SealSecret(keySetting, b64.EncodeToString(raw))); err != nil {
		return nil, err
	}
	s.key = key
	return key, nil
}

func (s *Service) openKey(sealed string) (*ecdsa.PrivateKey, error) {
	text, err := s.Sealer.OpenSecret(keySetting, sealed)
	if err != nil {
		return nil, err
	}
	raw, err := b64.DecodeString(text)
	if err != nil {
		return nil, err
	}
	return ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
}

// Subscribe apunta un navegador a los avisos de una cuenta. created es false si ya lo estaba; host, el servicio que usa.
func (s *Service) Subscribe(ctx context.Context, userID string, sub Subscription) (created bool, host string, err error) {
	t, err := sub.check()
	if err != nil {
		return false, "", err
	}
	id := identify(sub.Endpoint)
	created, err = s.Store.PutPushSubscription(ctx, store.PushSubscription{ID: id, UserID: userID, Sealed: s.seal(id, sub), SeenAt: time.Now()}, maxDevices)
	return created, t.url.Host, err
}

// Unsubscribe deja de avisar a un navegador de esa cuenta. known es false si no estaba.
func (s *Service) Unsubscribe(ctx context.Context, userID, endpoint string) (known bool, err error) {
	err = s.Store.DeletePushSubscription(ctx, userID, identify(endpoint))
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Test manda un aviso de prueba a un navegador de esa cuenta y espera la respuesta.
func (s *Service) Test(ctx context.Context, userID, endpoint string) error {
	p, err := s.Store.PushSubscription(ctx, userID, identify(endpoint))
	if errors.Is(err, store.ErrNotFound) {
		return fault.NotFound("este navegador no tiene los avisos activados")
	}
	if err != nil {
		return err
	}
	err = s.send(ctx, p, message{Kind: test})
	var refused *refusedError
	switch {
	case errors.As(err, &refused):
		return fault.Conflict("el servicio de avisos de tu navegador respondió %d; apágalos y vuelve a activarlos", refused.status)
	case err != nil:
		s.Log.Warn("aviso de prueba no entregado", "error", withoutURL(err))
		return fault.Unavailable("no se pudo hablar con el servicio de avisos de tu navegador: comprueba que el equipo de Colmena tiene Internet")
	}
	return nil
}

// Observe avisa si un servidor se cayó. Es para instance.Manager.Observe.
func (s *Service) Observe(e instance.Event) {
	if e.Kind == instance.EventCrashed {
		s.Notify(Notice{Kind: Crash, Instance: e.Instance})
	}
}

// BackupFailed avisa de que una copia de esa instancia no se hizo.
func (s *Service) BackupFailed(id string) { s.Notify(Notice{Kind: Backup, Instance: id}) }

// Notify avisa a quien pueda verlo. No espera a nada: se puede llamar con una instancia bloqueada.
func (s *Service) Notify(n Notice) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	id := string(n.Kind) + "-" + n.Instance
	p := s.paces[id]
	if p == nil {
		p = &pace{}
		s.paces[id] = p
	}
	p.latest = n
	if p.waiting != nil {
		return
	}
	wait := p.take(time.Now())
	if wait == 0 {
		s.wg.Go(func() { s.deliver(n) })
		return
	}
	p.waiting = time.AfterFunc(wait, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		p.waiting = nil
		if !s.closed {
			p.take(time.Now())
			late := p.latest
			s.wg.Go(func() { s.deliver(late) })
		}
	})
}

// deliver manda un aviso a todos los navegadores de quienes pueden verlo.
func (s *Service) deliver(n Notice) {
	name, err := s.Name(n.Instance)
	if err != nil {
		return // la borraron mientras tanto
	}
	list, err := s.recipients(n)
	if err != nil {
		if s.ctx.Err() == nil {
			s.Log.Error("leer a quién avisar", "error", err)
		}
		return
	}
	m := message{Kind: n.Kind, Instance: n.Instance, Name: name, Player: n.Player, Pending: n.Pending}
	for _, p := range list {
		s.wg.Go(func() { s.insist(p, m) })
	}
}

// recipients son los navegadores de las cuentas que ahora mismo pueden ver ese aviso.
func (s *Service) recipients(n Notice) ([]store.PushSubscription, error) {
	ctx, cancel := context.WithTimeout(s.ctx, dbTimeout)
	defer cancel()
	list, err := s.Store.PushSubscriptions(ctx)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	users, err := s.Store.Users(ctx)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, u := range users {
		allowed[u.ID] = s.Allowed(ctx, u, n.Kind, n.Instance) == nil
	}
	var out []store.PushSubscription
	for _, p := range list {
		if allowed[p.UserID] {
			out = append(out, p)
		}
	}
	return out, nil
}

// insist manda un aviso y lo repite si el fallo parece pasajero.
func (s *Service) insist(p store.PushSubscription, m message) {
	for try := 0; ; try++ {
		err := s.send(s.ctx, p, m)
		var refused *refusedError
		if err == nil || s.ctx.Err() != nil {
			return
		}
		if (errors.As(err, &refused) && !refused.temporary()) || try == len(s.Retries) {
			s.Log.Warn("aviso no entregado", "kind", m.Kind, "error", withoutURL(err))
			return
		}
		select {
		case <-time.After(s.Retries[try]):
		case <-s.ctx.Done():
			return
		}
	}
}

// refusedError es una respuesta del servicio que no es un sí.
type refusedError struct {
	host   string
	status int
}

func (e *refusedError) Error() string { return fmt.Sprintf("%s respondió %d", e.host, e.status) }

func (e *refusedError) temporary() bool {
	return e.status == http.StatusTooManyRequests || e.status >= 500
}

func (s *Service) send(ctx context.Context, p store.PushSubscription, m message) error {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	key, err := s.vapid(ctx)
	if err != nil {
		return err
	}
	t, err := s.unseal(p.ID, p.Sealed)
	if err != nil {
		return errors.Join(fmt.Errorf("la suscripción no se puede leer y se olvida: %w", err), s.forget(ctx, p))
	}
	m.Lang = t.lang
	req, err := request(ctx, t, key, m)
	if err != nil {
		return err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode <= 299:
		return nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		// Ese navegador quitó el permiso o ya no existe.
		return errors.Join(&refusedError{t.url.Host, resp.StatusCode}, s.forget(ctx, p))
	}
	return &refusedError{t.url.Host, resp.StatusCode}
}

func (s *Service) forget(ctx context.Context, p store.PushSubscription) error {
	if err := s.Store.DeletePushSubscription(ctx, p.UserID, p.ID); !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

func request(ctx context.Context, t target, key *ecdsa.PrivateKey, m message) (*http.Request, error) {
	text, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	body, err := encrypt(text, t.key, t.secret)
	if err != nil {
		return nil, err
	}
	auth, err := authorization(key, "https://"+t.url.Host, time.Now())
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", strconv.Itoa(int(keepFor.Seconds())))
	req.Header.Set("Urgency", "high")
	// Con el teléfono apagado, uno nuevo de lo mismo reemplaza al que esperaba. Va sin cifrar: que no diga de qué es.
	topic := sha256.Sum256([]byte(string(m.Kind) + "-" + m.Instance))
	req.Header.Set("Topic", b64.EncodeToString(topic[:16]))
	req.Header.Set("User-Agent", "colmena")
	return req, nil
}

// withoutURL quita de un error la dirección del navegador: con ella y las claves se le puede escribir.
func withoutURL(err error) error {
	var ue *url.Error
	switch {
	case errors.Is(err, netguard.ErrBlocked):
		return netguard.ErrBlocked
	case errors.As(err, &ue):
		return ue.Err
	}
	return err
}
