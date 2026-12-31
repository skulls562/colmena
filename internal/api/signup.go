package api

import (
	"context"
	"net/http"

	"github.com/skulls562/colmena/internal/fault"
)

// Crear una cuenta es poder ejecutar programas en este equipo, así que solo se puede desde él. Desde fuera (la red, un
// túnel, un proxy) hace falta que la dueña del equipo lo abra en Administración, con su contraseña.

const (
	settingSignupOpen = "signup.open"
	signupIsOpen      = "1"
)

var (
	errSignupClosed = fault.WithCode(fault.Forbidden("las cuentas se crean desde el mismo equipo donde está Colmena; para crearlas desde aquí, su dueña tiene que permitirlo en Administración, Seguridad"),
		"api.signup_closed", nil)
	errSetupLocal = fault.WithCode(fault.Forbidden("la primera cuenta solo se crea desde el mismo equipo donde está Colmena, o en la terminal con «colmena init»"),
		"api.setup_local", nil)
)

// SignupOpen dice si la dueña del equipo dejó crear cuentas desde fuera.
func (s *Server) SignupOpen(ctx context.Context) (bool, error) {
	v, err := s.Store.Setting(ctx, settingSignupOpen)
	return v == signupIsOpen, err
}

func (s *Server) setSignupOpen(ctx context.Context, open bool) error {
	value := ""
	if open {
		value = signupIsOpen
	}
	return s.Store.SetSetting(ctx, settingSignupOpen, value)
}

// signupAllowed dice si quien pide puede crear una cuenta. Sin cuentas todavía, la primera solo desde este equipo.
func (s *Server) signupAllowed(r *http.Request) (bool, error) {
	if s.atHome(r) {
		return true, nil
	}
	has, err := s.Store.HasUsers(r.Context())
	if err != nil || !has {
		return false, err
	}
	return s.SignupOpen(r.Context())
}

func (s *Server) checkSignup(r *http.Request) error {
	if s.atHome(r) {
		return nil
	}
	has, err := s.Store.HasUsers(r.Context())
	if err != nil {
		return err
	}
	if !has {
		return errSetupLocal
	}
	open, err := s.SignupOpen(r.Context())
	if err != nil {
		return err
	}
	if open {
		return nil
	}
	return errSignupClosed
}

// atHome dice si quien pide está sentado en este equipo. Un proxy o un túnel de este equipo también llega desde aquí, y no
// todos se delatan en cada petición: si se declaró uno, o se vio uno desde que se abrió Colmena, ya no se cree a nadie.
func (s *Server) atHome(r *http.Request) bool {
	return s.PublicURL == nil && !s.TrustProxy && !s.relayed.Load() && sameDesk(r)
}

// noticeRelay recuerda que algo de este equipo trae peticiones de fuera: vienen de aquí, pero con señales de proxy o
// preguntando por otra dirección.
func (s *Server) noticeRelay(r *http.Request) {
	if loopback(remoteIP(r)) && !sameDesk(r) && !s.relayed.Swap(true) {
		s.Log.Info("hay un proxy o un túnel en este equipo: ya no se pueden crear cuentas sin que lo permitas en Administración, Seguridad")
	}
}
