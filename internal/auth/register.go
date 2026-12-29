package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"

	"github.com/skulls562/colmena/internal/store"
)

// Registro abierto: cualquiera que llegue a la página puede crear una cuenta, que nace como viewer y sin permisos en
// ningún servidor. El nombre puede ser un correo, pero solo identifica: no se comprueba ni se envía nada.

const (
	maxEmail = 254
	// maxPendingAccounts acota cuántas cuentas sin permisos se acumulan esperando a un administrador.
	maxPendingAccounts = 50
	// suffixLength y maxSuggested arman un nombre libre para quien entra con Google y ya tiene su correo cogido.
	suffixLength = 6
	maxSuggested = 23
)

// ErrNameTaken no dice de quién es el nombre ni qué cuenta hay detrás.
var ErrNameTaken = errors.New("ese nombre no está disponible; elige otro")

// Register crea una cuenta sin permisos y abre su sesión. Solo funciona cuando ya hay un administrador.
func (s *Service) Register(ctx context.Context, ip, username, password string) (Entry, error) {
	if err := s.canRegister(ctx); err != nil {
		return Entry{}, err
	}
	username = normalize(username)
	// Lo que se puede rechazar sin mirar las cuentas no gasta intentos ni memoria.
	if err := checkNewAccount(username, password); err != nil {
		return Entry{}, err
	}
	if err := s.takeSignup(ip); err != nil {
		return Entry{}, err
	}
	u, err := s.newRegistered(ctx, username, password)
	if err != nil {
		return Entry{}, err
	}
	if err := s.store.CreateRegisteredUser(ctx, u, nil, maxPendingAccounts); errors.Is(err, store.ErrDuplicate) {
		return Entry{}, ErrNameTaken
	} else if err != nil {
		return Entry{}, err
	}
	cookie, err := s.OpenSession(ctx, u)
	return Entry{User: u, Cookie: cookie, Known: true}, err
}

func (s *Service) canRegister(ctx context.Context) error {
	has, err := s.store.HasUsers(ctx)
	if err != nil {
		return err
	}
	if !has {
		return store.ErrNotSetUp
	}
	waiting, err := s.store.WaitingUsers(ctx)
	if err == nil && waiting >= maxPendingAccounts {
		return store.ErrTooManyUsers
	}
	return err
}

// takeSignup cuenta un alta por dirección y en total: el tope global no se libra cambiando de dirección.
func (s *Service) takeSignup(ip string) error {
	wait := s.limiter.takeKeys([]limitKey{
		{key: "r|" + addressKey(ip), max: maxPerSignup},
		{key: "r", max: maxSignupGlobal, protected: true},
	}, s.now())
	if wait > 0 {
		return &ThrottledError{wait}
	}
	return nil
}

func (s *Service) newRegistered(ctx context.Context, username, password string) (store.User, error) {
	u, err := s.newUser(ctx, username, password, store.RoleViewer)
	u.DefaultCaps = 0 // ningún servidor hasta que un administrador lo dé
	return u, err
}

// StartGoogleSignup pide un código de Google para crear una cuenta. Es el único camino que la crea con Google.
func (s *Service) StartGoogleSignup(ctx context.Context, ip, old string) (GoogleStart, error) {
	if err := s.canRegister(ctx); err != nil {
		return GoogleStart{}, err
	}
	return s.startGoogle(ctx, ip, old, &googleAttempt{signup: true}, false)
}

// signupAttempt devuelve, con su candado tomado, el intento de registro de ese identificador.
func (s *Service) signupAttempt(id string) *googleAttempt {
	a := s.pending.get(id)
	if a == nil || !a.signup {
		return nil
	}
	a.mu.Lock()
	return a
}

// PollGoogleSignup pregunta por un registro. Aprobado en Google, falta elegir la contraseña: sin ella no se podría
// entrar desde otro navegador.
func (s *Service) PollGoogleSignup(ctx context.Context, id string) (GoogleStep, error) {
	a := s.signupAttempt(id)
	if a == nil {
		return GoogleStep{Status: GoogleExpired}, nil
	}
	defer a.mu.Unlock()
	status, err := s.ask(ctx, id, a)
	if err != nil || status != "" {
		return GoogleStep{Status: status, Interval: a.interval}, err
	}
	_, err = s.store.GoogleBySubject(ctx, a.identity.Subject)
	if err == nil {
		s.pending.drop(id, a)
		return GoogleStep{Status: GoogleExists}, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return GoogleStep{}, err
	}
	return GoogleStep{Status: GoogleNeed, Need: []string{"password"}, Email: a.identity.Email, Interval: a.interval}, nil
}

// FinishGoogleSignup crea la cuenta con la contraseña elegida, ya vinculada, y abre su sesión.
func (s *Service) FinishGoogleSignup(ctx context.Context, ip, id, password string) (GoogleStep, error) {
	a := s.signupAttempt(id)
	if a == nil {
		return GoogleStep{}, ErrGoogleAttempt
	}
	defer a.mu.Unlock()
	if a.gone.Load() || a.identity == nil || s.Google.Now().After(a.expires) {
		if !a.gone.Load() && s.Google.Now().After(a.expires) {
			s.pending.drop(id, a)
		}
		return GoogleStep{}, ErrGoogleAttempt
	}
	username := normalize(a.identity.Email)
	if !validName(username) {
		username = suggestName(username)
	}
	if err := checkPassword(username, password); err != nil {
		return GoogleStep{}, err
	}
	if err := s.takeSignup(ip); err != nil {
		return GoogleStep{}, err
	}
	u, err := s.newRegistered(ctx, username, password)
	if err != nil {
		return GoogleStep{}, err
	}
	link := store.GoogleAccount{UserID: u.ID, Subject: a.identity.Subject, Email: a.identity.Email, DriveState: store.DriveOff, LinkedAt: s.now()}
	err = s.store.CreateRegisteredUser(ctx, u, &link, maxPendingAccounts)
	if errors.Is(err, store.ErrDuplicate) {
		// Alguien registró ese correo como nombre. Nunca se vincula a su cuenta: nace otra.
		u.Username = suggestName(username)
		err = s.store.CreateRegisteredUser(ctx, u, &link, maxPendingAccounts)
	}
	if errors.Is(err, store.ErrGoogleLinked) {
		s.pending.drop(id, a)
		return GoogleStep{}, ErrGoogleTaken
	}
	if err != nil {
		return GoogleStep{}, err
	}
	s.pending.drop(id, a) // antes de abrir la sesión: no se puede repetir
	cookie, err := s.OpenSession(ctx, u)
	if err != nil {
		return GoogleStep{}, err
	}
	return GoogleStep{Status: GoogleDone, Proved: true, Entry: Entry{User: u, Cookie: cookie, Known: true}}, nil
}

// suggestName saca de un correo un nombre de usuario válido y distinto.
func suggestName(email string) string {
	local, _, _ := strings.Cut(email, "@")
	local = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			return r
		}
		return -1
	}, local)
	if local == "" {
		local = "cuenta"
	}
	return local[:min(len(local), maxSuggested)] + "-" + strings.ToLower(rand.Text()[:suffixLength])
}
