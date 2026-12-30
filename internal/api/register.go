package api

import (
	"errors"
	"net/http"

	"github.com/skulls562/colmena/internal/auth"
)

// registered anota el alta, deja la sesión abierta y recuerda el navegador, que acaba de ver la contraseña.
func (s *Server) registered(w http.ResponseWriter, r *http.Request, e auth.Entry, how string) {
	s.record(r, e.User.Username, "register", e.User.Username, how, nil)
	s.setSession(w, r, e.Cookie)
	s.rememberBrowser(w, r, e.User)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) error {
	if err := s.checkSignup(r); err != nil {
		return err
	}
	var in struct {
		credentials
		Code string `json:"code"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	e, err := s.Auth.Register(r.Context(), s.clientIP(r), in.Username, in.Password, in.Code)
	if err != nil {
		return err
	}
	s.registered(w, r, e, "")
	return s.writeSelf(w, r, http.StatusCreated, e.User)
}

func (s *Server) registerCode(w http.ResponseWriter, r *http.Request) error {
	if err := s.checkSignup(r); err != nil {
		return err
	}
	var in credentials
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.Auth.RegisterCode(r.Context(), s.clientIP(r), in.Username, in.Password); err != nil {
		return s.mailFailure(err)
	}
	s.writeJSON(w, http.StatusAccepted, map[string]bool{"sent": true})
	return nil
}

// mailFailure deja en el registro por qué no salió un correo; el error no lleva el código ni la contraseña.
func (s *Server) mailFailure(err error) error {
	if errors.Is(err, auth.ErrMailSend) {
		s.Log.Warn("correo", "error", err)
	}
	return err
}

func (s *Server) recoverCode(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username string `json:"username"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	sendErr, err := s.Auth.RecoverCode(r.Context(), s.clientIP(r), in.Username)
	if err != nil {
		return err
	}
	if sendErr != nil { // decirlo delataría qué correos tienen cuenta
		s.Log.Warn("correo", "error", sendErr)
	}
	s.writeJSON(w, http.StatusAccepted, map[string]bool{"sent": true})
	return nil
}

func (s *Server) recoverPassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		credentials
		Code string `json:"code"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	u, err := s.Auth.Recover(r.Context(), s.clientIP(r), in.Username, in.Code, in.Password)
	if err != nil {
		return err
	}
	s.unlinkDiscord(r.Context(), u.ID)
	s.recheckAccounts()
	s.record(r, u.Username, "password.recover", u.Username, "con un código por correo", nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) startGoogleSignup(w http.ResponseWriter, r *http.Request) error {
	if err := s.checkSignup(r); err != nil {
		return err
	}
	o, err := s.googleOptions(w, r)
	if err != nil {
		return err
	}
	g, err := s.Auth.StartGoogleSignup(r.Context(), s.clientIP(r), s.googleAttemptID(r), o)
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
	if err := s.checkSignup(r); err != nil {
		return err
	}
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
	if step.First {
		s.Manager.AdoptOwnerless(step.Entry.User.ID)
		s.record(r, step.Entry.User.Username, "setup", step.Entry.User.Username, "con Google", nil)
		s.setSession(w, r, step.Entry.Cookie)
		s.rememberBrowser(w, r, step.Entry.User)
	} else {
		s.registered(w, r, step.Entry, "con Google")
	}
	v, err := s.selfView(r.Context(), step.Entry.User)
	if err != nil {
		return err
	}
	out := viewStep(step)
	out.User = &v
	s.writeJSON(w, http.StatusOK, out)
	return nil
}
