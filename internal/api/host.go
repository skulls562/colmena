package api

import (
	"net/http"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/playit"
)

// hostUsage es el uso del equipo entero; el disco es el de la carpeta de datos.
func (s *Server) hostUsage(w http.ResponseWriter, _ *http.Request) error {
	s.writeJSON(w, http.StatusOK, s.host.Usage(s.DataDir))
	return nil
}

// instanceHost es lo mismo con el disco donde vive esta instancia.
func (s *Server) instanceHost(w http.ResponseWriter, r *http.Request) error {
	i, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, s.host.Usage(i.Dir()))
	return nil
}

// ---- playit ----

func (s *Server) playitState(id string) playit.State {
	if s.Playit == nil {
		return playit.State{Status: playit.StatusOff}
	}
	return s.Playit.State(id)
}

func (s *Server) getPlayit(w http.ResponseWriter, r *http.Request) error {
	i, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, s.playitState(i.ID()))
	return nil
}

func (s *Server) connectPlayit(w http.ResponseWriter, r *http.Request) error {
	i, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	if !s.playitState(i.ID()).Supported {
		return fault.Conflict("Playit no tiene agente para este sistema: sigue la guía y pega la dirección a mano")
	}
	err = s.Playit.Connect(r.Context(), i.ID())
	s.audited(r, "playit.connect", i.ID(), "", err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, s.playitState(i.ID()))
	return nil
}

func (s *Server) disconnectPlayit(w http.ResponseWriter, r *http.Request) error {
	i, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	if s.Playit != nil {
		err = s.Playit.Disconnect(r.Context(), i.ID())
		s.audited(r, "playit.disconnect", i.ID(), "", err)
		if err != nil {
			return err
		}
	}
	s.writeJSON(w, http.StatusOK, s.playitState(i.ID()))
	return nil
}
