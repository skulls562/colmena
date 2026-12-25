package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/skulls562/colmena/internal/update"
)

const settingUpdateCheck = "update_check"

// Updates dice si hay una versión nueva de Colmena.
type Updates interface {
	// Latest es la versión nueva, o "" si no hay.
	Latest(ctx context.Context) (string, error)
	// Command es la orden que la instala, o "" si no se puede con una orden.
	Command() string
}

type updatesView struct {
	Check   bool   `json:"check"`
	Current string `json:"current"`
	Latest  string `json:"latest"`
	URL     string `json:"url,omitempty"`
	Command string `json:"command,omitempty"`
	Failed  bool   `json:"failed"`
}

// getUpdates pregunta a GitHub solo si alguien mira esta página y el aviso está encendido.
func (s *Server) getUpdates(w http.ResponseWriter, r *http.Request) error {
	text, err := s.Store.Setting(r.Context(), settingUpdateCheck)
	if err != nil {
		return err
	}
	v := updatesView{Check: text != "false", Current: s.Version}
	if v.Check && s.Updates != nil {
		latest, err := s.Updates.Latest(r.Context())
		if err != nil && !errors.Is(err, update.ErrNotReleased) {
			s.Log.Warn("no se pudo saber si hay una versión nueva", "error", err)
			v.Failed = true
		}
		if latest != "" {
			v.Latest, v.URL, v.Command = latest, update.PageURL(latest), s.Updates.Command()
		}
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) putUpdates(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Check *bool `json:"check"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Check == nil {
		return badRequest("check", "es obligatorio")
	}
	text, detail := "true", "avisar de versiones nuevas: sí"
	if !*in.Check {
		text, detail = "false", "avisar de versiones nuevas: no"
	}
	if err := s.Store.SetSetting(r.Context(), settingUpdateCheck, text); err != nil {
		return err
	}
	s.audited(r, "settings.updates", "", detail, nil)
	return s.getUpdates(w, r)
}
