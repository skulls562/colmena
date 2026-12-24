package gate

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

const (
	idLength = 10
	// codeLength da 50 bits: con asksPerSecond no se puede adivinar.
	codeLength   = 10
	maxLabel     = 40
	retryRefresh = time.Minute

	// Retention es cuánto se recuerdan las visitas y las solicitudes sin contestar.
	Retention = 90 * 24 * time.Hour

	minInvite = time.Hour
	maxInvite = 30 * 24 * time.Hour
	// DefaultInvite es lo que dura un código si no se dice otra cosa.
	DefaultInvite = 7 * 24 * time.Hour
)

var (
	errNoRequest = fault.NotFound("esa solicitud ya no existe")
	errNoPlayer  = fault.NotFound("ese jugador no está en la lista")

	// invited reconoce un código delante de la dirección: «k7f3q2ztab.amigos.ejemplo.com».
	invited = regexp.MustCompile(`^([a-z2-7]{10})\.`)
)

// Request es una solicitud pendiente, con lo que ayuda a decidir.
type Request struct {
	store.AccessRequest
	// NameKnown avisa de que ese nombre ya está aprobado desde otra dirección: puede ser el mismo
	// amigo desde otro sitio o alguien haciéndose pasar por él.
	NameKnown bool
}

// Allowed es un nombre aprobado y las direcciones desde las que puede entrar.
type Allowed struct {
	Name string
	// Addresses, la más reciente primero.
	Addresses []string
	By        string
	Since     time.Time
	Online    bool
}

// Session es una visita.
type Session struct {
	store.AccessSession
	Online bool
}

// Requests devuelve quién espera, el último primero.
func (s *Service) Requests(ctx context.Context, instance string) ([]Request, error) {
	list, err := s.opts.Store.AccessRequests(ctx, instance)
	if err != nil {
		return nil, err
	}
	allowed, err := s.opts.Store.AllowedAccess(ctx, instance)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, e := range allowed {
		known[strings.ToLower(e.Name)] = true // sin comprobar cuentas, «ana» imita bien a «Ana»
	}
	out := []Request{}
	for _, r := range list {
		out = append(out, Request{r, known[strings.ToLower(r.Name)]})
	}
	return out, nil
}

// refresh aplica un cambio de las listas a quien está conectado.
func (s *Service) refresh(ctx context.Context, instance string) error {
	if d := s.door(instance); d != nil && d.Gated {
		return d.reload(ctx)
	}
	return nil
}

// Approve deja entrar a quien hizo una solicitud: ese nombre, solo desde esa dirección.
func (s *Service) Approve(ctx context.Context, instance, request, by string) (store.AccessEntry, error) {
	e, err := s.opts.Store.ApproveAccess(ctx, instance, request, by, time.Now(), maxIPs)
	if err != nil {
		return e, missing(err, errNoRequest)
	}
	return e, s.refresh(ctx, instance)
}

// Reject rechaza una solicitud. Esa pareja de nombre y dirección no vuelve a aparecer.
func (s *Service) Reject(ctx context.Context, instance, request string) (store.AccessEntry, error) {
	e, err := s.opts.Store.RejectAccess(ctx, instance, request, time.Now(), maxDenied)
	if err != nil {
		return e, missing(err, errNoRequest)
	}
	return e, s.refresh(ctx, instance)
}

// Revoke quita a un aprobado y lo echa si está dentro.
func (s *Service) Revoke(ctx context.Context, instance, name string) error {
	if err := s.opts.Store.RevokeAccess(ctx, instance, name); err != nil {
		return missing(err, errNoPlayer)
	}
	return s.refresh(ctx, instance)
}

// Forgive olvida que se rechazó a un nombre, que podrá volver a pedir entrada.
func (s *Service) Forgive(ctx context.Context, instance, name string) error {
	if err := s.opts.Store.ForgiveAccess(ctx, instance, name); err != nil {
		return missing(err, errNoPlayer)
	}
	return s.refresh(ctx, instance)
}

func missing(err, explained error) error {
	if errors.Is(err, store.ErrNotFound) {
		return explained
	}
	return err
}

// Allowed devuelve los aprobados, por nombre.
func (s *Service) Allowed(ctx context.Context, instance string) ([]Allowed, error) {
	entries, err := s.opts.Store.AllowedAccess(ctx, instance)
	if err != nil {
		return nil, err
	}
	online := map[string]bool{}
	for _, p := range s.inside(instance) {
		online[p.name] = true
	}
	out := []Allowed{}
	for _, e := range entries {
		if n := len(out); n > 0 && out[n-1].Name == e.Name {
			out[n-1].Addresses = append(out[n-1].Addresses, e.IP)
			out[n-1].Since = e.CreatedAt // vienen de la más nueva a la más vieja
			continue
		}
		out = append(out, Allowed{Name: e.Name, Addresses: []string{e.IP}, By: e.By, Since: e.CreatedAt, Online: online[e.Name]})
	}
	return out, nil
}

// Denied devuelve los rechazados, el último primero.
func (s *Service) Denied(ctx context.Context, instance string) ([]store.AccessEntry, error) {
	return s.opts.Store.DeniedAccess(ctx, instance)
}

// inside son los jugadores que están pasando por la portería ahora.
func (s *Service) inside(instance string) []player {
	d := s.door(instance)
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []player
	for p := range d.players {
		out = append(out, player{name: p.name, ip: p.ip, via: p.via, since: p.since})
	}
	slices.SortFunc(out, func(a, b player) int { return cmp.Or(a.since.Compare(b.since), cmp.Compare(a.name, b.name)) })
	return out
}

// Inside cuenta los jugadores que están pasando por la portería ahora.
func (s *Service) Inside(instance string) int { return len(s.inside(instance)) }

// Sessions devuelve las últimas visitas.
func (s *Service) Sessions(ctx context.Context, instance string, limit int) ([]Session, error) {
	list, err := s.opts.Store.AccessSessions(ctx, instance, limit)
	if err != nil {
		return nil, err
	}
	type visit struct {
		pair
		at int64
	}
	online := map[visit]bool{}
	for _, p := range s.inside(instance) {
		online[visit{pair{p.name, p.ip}, p.since.UnixMilli()}] = true
	}
	out := []Session{}
	for _, v := range list {
		out = append(out, Session{v, v.EndedAt == nil && online[visit{pair{v.Name, v.IP}, v.StartedAt.UnixMilli()}]})
	}
	return out, nil
}

// Invite crea un código de un solo uso. El amigo lo pone delante de la dirección del servidor
// (Host) y su solicitud llega marcada con label; alguien tiene que aprobarla igual.
func (s *Service) Invite(ctx context.Context, instance, label, by string, lasts time.Duration) (code string, v store.AccessInvite, err error) {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > maxLabel || !utf8.ValidString(label) || strings.ContainsFunc(label, unicode.IsControl) {
		return "", v, fault.Invalid("label", "para quién es: hasta %d caracteres, en una línea", maxLabel)
	}
	if lasts < minInvite || lasts > maxInvite {
		return "", v, fault.Invalid("hours", "el código dura entre 1 hora y 30 días")
	}
	code = strings.ToLower(rand.Text()[:codeLength])
	now := time.Now().UTC().Truncate(time.Millisecond)
	v = store.AccessInvite{ID: strings.ToLower(rand.Text()[:idLength]), CodeHash: hash(code), Label: label, By: by, CreatedAt: now, ExpiresAt: now.Add(lasts)}
	err = s.opts.Store.AddAccessInvite(ctx, instance, v, maxInvites)
	return code, v, missing(err, fault.Conflict("ya hay %d invitaciones sin usar; espera a que se usen o venzan", maxInvites))
}

// Invites devuelve las invitaciones que todavía sirven.
func (s *Service) Invites(ctx context.Context, instance string) ([]store.AccessInvite, error) {
	return s.opts.Store.AccessInvites(ctx, instance, time.Now())
}

func hash(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// inviteCode es el código que viene delante de la dirección, vacío si no trae ninguno.
func inviteCode(host string) string {
	if m := invited.FindStringSubmatch(strings.ToLower(host)); m != nil {
		return m[1]
	}
	return ""
}

// redeem gasta el código que venga delante de la dirección con la que se conectó el jugador.
func (s *Service) redeem(ctx context.Context, instance, host string, now time.Time) (label string, ok bool) {
	code := inviteCode(host)
	if code == "" {
		return "", false
	}
	label, err := s.opts.Store.UseAccessInvite(ctx, instance, hash(code), now)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.opts.Log.Error("canjear una invitación", "instance", instance, "error", err)
	}
	return label, err == nil
}

func (s *Service) announce(ctx context.Context, instance string, r store.AccessRequest) {
	s.mu.Lock()
	fn := s.notify
	s.mu.Unlock()
	if fn == nil {
		return
	}
	list, err := s.opts.Store.AccessRequests(ctx, instance)
	if err != nil {
		return // la solicitud está guardada: se verá al abrir la lista
	}
	fn(Event{Instance: instance, Request: r.ID, Name: r.Name, Invited: r.Invited, Pending: len(list)})
}
