package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/store"
)

// Registro abierto: cualquiera que llegue a la página puede crear una cuenta, que nace sin servidores
// de nadie y puede crear los suyos. Si el nombre es un correo, se comprueba con un código (email.go).

const (
	maxEmail = 254
	// maxDailyAccounts frena el alta masiva sin que nadie tenga que revisar: cuántas cuentas nuevas caben en un día.
	// Se cuenta en la base, así que reiniciar Colmena no lo borra.
	maxDailyAccounts = 20
	// suffixLength y maxSuggested arman un nombre libre para quien entra con Google y ya tiene su correo cogido.
	suffixLength = 6
	maxSuggested = 23
)

// ErrNameTaken no dice de quién es el nombre ni qué cuenta hay detrás.
var ErrNameTaken = errors.New("ese nombre no está disponible; elige otro")

// Register crea una cuenta y abre su sesión. Solo funciona cuando ya existe la primera. Si el nombre es un correo,
// code es el que se le mandó con RegisterCode.
func (s *Service) Register(ctx context.Context, ip, username, password, code string) (Entry, error) {
	if err := s.canRegister(ctx); err != nil {
		return Entry{}, err
	}
	username = normalize(username)
	// Lo que se puede rechazar sin mirar las cuentas no gasta intentos ni memoria.
	if err := checkNewAccount(username, password); err != nil {
		return Entry{}, err
	}
	email := isEmail(username)
	if email {
		if err := s.useMailCode(ctx, ip, codeSignup, username, code); err != nil {
			return Entry{}, err
		}
	}
	if err := s.takeSignup(ip); err != nil {
		return Entry{}, err
	}
	u, err := s.newUser(ctx, username, password, store.RoleMember)
	if err != nil {
		return Entry{}, err
	}
	if err := s.store.CreateRegisteredUser(ctx, u, nil, maxDailyAccounts); errors.Is(err, store.ErrDuplicate) {
		return Entry{}, ErrNameTaken
	} else if err != nil {
		return Entry{}, err
	}
	if email {
		if err := s.store.SetEmailVerified(ctx, u.ID); err != nil {
			return Entry{}, err
		}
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
	recent, err := s.store.RecentAccounts(ctx, s.now().Add(-24*time.Hour))
	if err == nil && recent >= maxDailyAccounts {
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

// StartGoogleSignup abre un intento de crear una cuenta con Google. Es el único camino que la crea con Google. Sin
// ninguna todavía, crea la primera.
func (s *Service) StartGoogleSignup(ctx context.Context, ip, old string, o GoogleOptions) (GoogleStart, error) {
	has, err := s.store.HasUsers(ctx)
	if err != nil {
		return GoogleStart{}, err
	}
	if has {
		if err := s.canRegister(ctx); err != nil {
			return GoogleStart{}, err
		}
	}
	if o.Drive { // la nube es una por equipo: si ya es de alguien, no se pide un permiso que no se va a usar
		owner, err := s.store.CloudOwner(ctx)
		if err != nil {
			return GoogleStart{}, err
		}
		o.Drive = owner == ""
	}
	return s.startGoogle(ctx, ip, old, &googleAttempt{signup: true, first: !has, owner: !has}, o)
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
	role := store.RoleMember
	if a.first {
		role = store.RoleOwner
	}
	u, err := s.newUser(ctx, username, password, role)
	if err != nil {
		return GoogleStep{}, err
	}
	link := store.GoogleAccount{UserID: u.ID, Subject: a.identity.Subject, Email: a.identity.Email, DriveState: store.DriveOff, LinkedAt: s.now()}
	// Con la verificación en dos pasos obligatoria, Drive espera a que la cuenta la active.
	if a.refresh != "" && s.Enforce(ctx, u) == nil {
		link.SealedRefresh, link.DriveState = s.SealSecret("google.refresh."+u.ID, a.refresh), store.DriveOK
	}
	if a.first {
		err = s.store.CreateFirstUser(ctx, u, &link)
	} else {
		err = s.store.CreateRegisteredUser(ctx, u, &link, maxDailyAccounts)
		if errors.Is(err, store.ErrDuplicate) {
			// Alguien registró ese correo como nombre. Nunca se vincula a su cuenta: nace otra.
			u.Username = suggestName(username)
			err = s.store.CreateRegisteredUser(ctx, u, &link, maxDailyAccounts)
		}
	}
	if errors.Is(err, store.ErrGoogleLinked) {
		s.pending.drop(id, a)
		return GoogleStep{}, ErrGoogleTaken
	}
	if err != nil {
		return GoogleStep{}, err
	}
	s.pending.drop(id, a) // antes de abrir la sesión: no se puede repetir
	if u.Username == normalize(a.identity.Email) {
		if err := s.store.SetEmailVerified(ctx, u.ID); err != nil {
			return GoogleStep{}, err
		}
	}
	cookie, err := s.OpenSession(ctx, u)
	if err != nil {
		return GoogleStep{}, err
	}
	return GoogleStep{Status: GoogleDone, Proved: true, First: a.first, Entry: Entry{User: u, Cookie: cookie, Known: true}}, nil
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
