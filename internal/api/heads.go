package api

import (
	"context"
	"net/http"

	"github.com/skulls562/colmena/internal/mc/heads"
)

// Cabezas con la skin de cada jugador. El nombre sale hacia Mojang: la dueña del equipo puede apagarlo.

const settingPlayerHeads = "player_heads"

type headsView struct {
	Enabled bool `json:"enabled"`
}

func (s *Server) headsEnabled(ctx context.Context) (bool, error) {
	text, err := s.Store.Setting(ctx, settingPlayerHeads)
	if err != nil {
		return false, err
	}
	return text != "false", nil
}

// playerHead contesta 204 cuando no hay cabeza: la web enseña la dibujada y el navegador no anota ningún error.
func (s *Server) playerHead(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	if !heads.ValidName(name) {
		return badRequest("name", "no es un nombre de jugador")
	}
	on, err := s.headsEnabled(r.Context())
	if err != nil {
		return err
	}
	var data []byte
	if on && s.Heads != nil {
		data = s.Heads.HeadFor(r.Context(), currentUser(r).ID, name)
	}
	if data == nil {
		w.Header().Set("Cache-Control", "private, max-age=60")
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data) // si el navegador se fue, no hay a quién avisar
	return nil
}

func (s *Server) getHeads(w http.ResponseWriter, r *http.Request) error {
	on, err := s.headsEnabled(r.Context())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, headsView{Enabled: on})
	return nil
}

func (s *Server) putHeads(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Enabled == nil {
		return badRequest("enabled", "es obligatorio")
	}
	text, detail := "true", "cabezas con la skin del jugador: sí"
	if !*in.Enabled {
		text, detail = "false", "cabezas con la skin del jugador: no"
	}
	err := s.Store.SetSetting(r.Context(), settingPlayerHeads, text)
	s.audited(r, "settings.player_heads", "", detail, err)
	if err != nil {
		return err
	}
	return s.getHeads(w, r)
}
