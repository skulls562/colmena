package api

import (
	"net/http"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/store"
)

// registered anota el alta, deja la sesión abierta y recuerda el navegador, que acaba de ver la contraseña.
func (s *Server) registered(w http.ResponseWriter, r *http.Request, e auth.Entry, how string) {
	s.record(r, e.User.Username, "register", e.User.Username, "rol "+string(store.RoleViewer)+", sin permisos"+how, nil)
	s.setSession(w, r, e.Cookie)
	s.rememberBrowser(w, r, e.User)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) error {
	var in credentials
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	e, err := s.Auth.Register(r.Context(), s.clientIP(r), in.Username, in.Password)
	if err != nil {
		return err
	}
	s.registered(w, r, e, "")
	return s.writeSelf(w, r, http.StatusCreated, e.User)
}

func (s *Server) startGoogleSignup(w http.ResponseWriter, r *http.Request) error {
	g, err := s.Auth.StartGoogleSignup(r.Context(), s.clientIP(r), s.googleAttemptID(r))
	if err != nil {
		return s.googleFailure(err)
	}
	s.writeGoogleStart(w, r, g)
	return nil
}

func (s *Server) pollGoogleSignup(w http.ResponseWriter, r *http.Request) error {
	step, err := s.Auth.PollGoogleSignup(r.Context(), s.googleAttemptID(r))
	if err != nil {
		return s.googleFailure(err)
	}
	s.writeJSON(w, http.StatusOK, viewStep(step))
	return nil
}

func (s *Server) finishGoogleSignup(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	step, err := s.Auth.FinishGoogleSignup(r.Context(), s.clientIP(r), s.googleAttemptID(r), in.Password)
	if err != nil {
		return err
	}
	s.registered(w, r, step.Entry, ", con Google")
	v, err := s.selfView(r.Context(), step.Entry.User)
	if err != nil {
		return err
	}
	out := viewStep(step)
	out.User = &v
	s.writeJSON(w, http.StatusOK, out)
	return nil
}
