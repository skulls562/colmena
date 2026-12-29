package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/store"
)

const (
	// InviteLifetime es lo que dura una invitación si no se dice otra cosa, y MaxInviteLifetime, lo más.
	InviteLifetime    = 72 * time.Hour
	MaxInviteLifetime = 168 * time.Hour
	// InviteRetention es cuánto se conservan las caducadas antes de borrarlas.
	InviteRetention = 30 * 24 * time.Hour

	maxPendingInvites = 20
	maxInviteLabel    = 60
)

// ErrInvite no aclara si la invitación no existe, se usó, caducó o se revocó.
var ErrInvite = errors.New("esta invitación no vale: ya se usó, caducó o la retiraron; pide otra")

// NewInvite es lo que un administrador elige al invitar. Areas en nil son todas las de todos los servidores.
type NewInvite struct {
	Label  string
	Role   store.Role
	Modify bool
	Areas  *store.Permissions
	// Lifetime en 0 es InviteLifetime.
	Lifetime time.Duration
}

// CreateInvite crea un enlace para una cuenta nueva y devuelve su token, que no se vuelve a poder leer. Nunca
// crea administradores: un enlace reenviado no debe dar el equipo entero.
func (s *Service) CreateInvite(ctx context.Context, by store.User, n NewInvite) (store.AccountInvite, string, error) {
	n.Label = strings.TrimSpace(n.Label)
	if n.Lifetime == 0 {
		n.Lifetime = InviteLifetime
	}
	switch {
	case n.Role != store.RoleViewer && n.Role != store.RoleOperator:
		return store.AccountInvite{}, "", &InputError{"role", "una invitación solo puede ser de operator o viewer"}
	case n.Modify && n.Role != store.RoleOperator:
		return store.AccountInvite{}, "", errModifyRole
	case utf8.RuneCountInString(n.Label) > maxInviteLabel || strings.ContainsFunc(n.Label, unicode.IsControl):
		return store.AccountInvite{}, "", &InputError{"label", "la etiqueta admite hasta 60 caracteres en una sola línea"}
	case n.Lifetime < time.Hour || n.Lifetime > MaxInviteLifetime:
		return store.AccountInvite{}, "", &InputError{"hours", "la invitación dura de 1 a 168 horas"}
	}
	now := s.now().UTC().Truncate(time.Millisecond)
	v := store.AccountInvite{
		ID: strings.ToLower(rand.Text()[:idLength]), Label: n.Label, Role: n.Role, Modify: n.Modify,
		Permissions: store.Permissions{Default: store.CapsAll}, CreatedBy: by.ID, CreatedAt: now, ExpiresAt: now.Add(n.Lifetime),
	}
	if n.Areas != nil {
		v.Permissions = *n.Areas
	}
	token := rand.Text()
	return v, token, s.store.CreateInvite(ctx, v, tokenHash(token), maxPendingInvites)
}

// CheckInvite devuelve la invitación de un token que todavía vale, con límite por dirección.
func (s *Service) CheckInvite(ctx context.Context, ip, token string) (store.AccountInvite, error) {
	if wait := s.limiter.takeKeys([]limitKey{{key: "ic|" + addressKey(ip), max: maxPerInviteCheck}}, s.now()); wait > 0 {
		return store.AccountInvite{}, &ThrottledError{wait}
	}
	return s.checkInvite(ctx, token)
}

func (s *Service) checkInvite(ctx context.Context, token string) (store.AccountInvite, error) {
	v, err := s.store.InviteByToken(ctx, tokenHash(token), s.now())
	if errors.Is(err, store.ErrNotFound) {
		return v, ErrInvite
	}
	return v, err
}

// Accepted es el resultado de AcceptInvite.
type Accepted struct {
	User     store.User
	InviteID string
	Cookie   string
}

// AcceptInvite crea la cuenta de una invitación y abre su sesión.
func (s *Service) AcceptInvite(ctx context.Context, ip, token, username, password string) (Accepted, error) {
	if wait := s.limiter.takeKeys([]limitKey{{key: "i|" + addressKey(ip), max: maxPerInvite}}, s.now()); wait > 0 {
		return Accepted{}, &ThrottledError{wait}
	}
	// Se mira antes de calcular la huella para que un token inventado no cueste memoria.
	v, err := s.checkInvite(ctx, token)
	if err != nil {
		return Accepted{}, err
	}
	// Tope global por invitación: con un enlace en la mano, rotar direcciones no debe servir para sondear
	// nombres repetidos ni gastar memoria de Argon2 sin límite.
	if wait := s.limiter.takeProtected("it|"+v.ID, maxPerAccountGlobal, s.now()); wait > 0 {
		return Accepted{}, &ThrottledError{wait}
	}
	u, err := s.newUser(ctx, username, password, v.Role)
	if err != nil {
		return Accepted{}, err
	}
	var out Accepted
	out.User, out.InviteID, err = s.store.AcceptInvite(ctx, tokenHash(token), u, s.now())
	if errors.Is(err, store.ErrNotFound) {
		return Accepted{}, ErrInvite // otro la gastó mientras tanto
	}
	if err != nil {
		return Accepted{}, err
	}
	out.Cookie, err = s.OpenSession(ctx, out.User)
	return out, err
}
