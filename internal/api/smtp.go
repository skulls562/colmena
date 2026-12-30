package api

import (
	"net/http"

	"github.com/skulls562/colmena/internal/mail"
)

// El envío de correos es de la máquina: lo configura su dueña. La contraseña se guarda cifrada y no sale nunca.

type smtpView struct {
	Configured  bool   `json:"configured"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Security    string `json:"security"`
	Username    string `json:"username"`
	From        string `json:"from"`
	PasswordSet bool   `json:"password_set"`
}

func (s *Server) getSMTP(w http.ResponseWriter, r *http.Request) error {
	c, ok, err := s.Auth.SMTP(r.Context())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, smtpView{ok, c.Host, c.Port, c.Security, c.Username, c.From, c.Password != ""})
	return nil
}

func (s *Server) putSMTP(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Security string `json:"security"`
		Username string `json:"username"`
		Password string `json:"password"`
		From     string `json:"from"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	c := mail.Config{Host: in.Host, Port: in.Port, Security: in.Security, Username: in.Username, Password: in.Password, From: in.From}
	if c == (mail.Config{}) {
		return badRequest("host", "escribe el servidor de correo")
	}
	return s.changeSMTP(w, r, in.adminProof, c, in.Host)
}

func (s *Server) deleteSMTP(w http.ResponseWriter, r *http.Request) error {
	var in adminProof
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.changeSMTP(w, r, in, mail.Config{}, "se quitó el envío de correos")
}

func (s *Server) changeSMTP(w http.ResponseWriter, r *http.Request, p adminProof, c mail.Config, detail string) error {
	if err := s.confirmActor(r, p, "settings.smtp", ""); err != nil {
		return err
	}
	if err := s.Auth.SetSMTP(r.Context(), c); err != nil {
		return err
	}
	s.audited(r, "settings.smtp", "", detail, nil)
	return s.getSMTP(w, r)
}
