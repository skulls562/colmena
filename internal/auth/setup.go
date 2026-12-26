package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"

	"github.com/skulls562/colmena/internal/store"
)

const setupCodeLength = 12

// ErrSetupCode indica que el código de configuración inicial no es el que se mostró.
var ErrSetupCode = errors.New("el código de configuración no es correcto; míralo en la ventana donde arrancaste Colmena")

// NewSetupCode crea el código que permite crear el primer administrador. Solo vive en memoria
// y solo se muestra donde se arrancó Colmena: demuestra que quien configura tiene acceso al
// equipo, aunque llegue a través de un proxy. Uno nuevo invalida el anterior.
func (s *Service) NewSetupCode() string {
	code := rand.Text()[:setupCodeLength]
	sum := sha256.Sum256([]byte(code))
	s.setupCode.Store(&sum)
	return code[:4] + "-" + code[4:8] + "-" + code[8:]
}

// SetupWithCode crea el primer administrador si el código es bueno. El código deja de valer en
// cuanto hay un usuario.
func (s *Service) SetupWithCode(ctx context.Context, ip, code, username, password string) (store.User, error) {
	if has, err := s.store.HasUsers(ctx); err != nil {
		return store.User{}, err
	} else if has {
		return store.User{}, store.ErrAlreadySetup
	}
	const account = "(configuración)"
	if wait := s.limiter.takeLogin(ip, account, "setup", s.now()); wait > 0 {
		return store.User{}, &ThrottledError{wait}
	}
	want := s.setupCode.Load()
	got := sha256.Sum256([]byte(compact(code)))
	if want == nil || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
		return store.User{}, ErrSetupCode
	}
	s.limiter.succeedLogin(ip, account, "setup")
	u, err := s.Setup(ctx, username, password)
	if err == nil {
		s.setupCode.Store(nil)
	}
	return u, err
}
