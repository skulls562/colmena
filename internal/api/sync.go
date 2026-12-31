package api

import (
	"net/http"

	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/tandem"
)

// Sincronización entre los equipos de una persona (docs/API.md). Va siempre a la nube de la dueña del servidor. Quien lo
// usa compartido ve que está en otro equipo, pero no en cuál, y no puede quitarle el turno.

// syncView quita lo que solo le toca a su dueña.
func syncView(user store.User, id string, st tandem.Status) tandem.Status {
	if !user.Owns(id) {
		// El problema es de su Drive: solo ella puede arreglarlo.
		st.Device, st.Copies, st.Problem = "", nil, nil
	}
	return st
}

func (s *Server) getSync(w http.ResponseWriter, r *http.Request) error {
	id, user := r.PathValue("id"), currentUser(r)
	s.writeJSON(w, http.StatusOK, syncView(user, id, s.Sync.Status(id, user.Owns(id))))
	return nil
}

func (s *Server) enableSync(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	err := s.Sync.Enable(r.Context(), id)
	s.audited(r, "sync.enable", id, "", err)
	if err != nil {
		return err
	}
	return s.getSync(w, r)
}

func (s *Server) disableSync(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	err := s.Sync.Disable(r.Context(), id)
	s.audited(r, "sync.disable", id, "", err)
	if err != nil {
		return err
	}
	return s.getSync(w, r)
}

func (s *Server) startSync(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Force string `json:"force"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	t, err := s.Sync.Start(r.PathValue("id"), in.Force, currentUser(r).Username)
	return s.accepted(w, r, "sync.start", in.Force, t, err)
}

func (s *Server) listSync(w http.ResponseWriter, r *http.Request) error {
	user := currentUser(r)
	out := map[string]tandem.Status{}
	for _, id := range s.Sync.IDs() {
		if s.sees(user, id, store.CapView) {
			out[id] = syncView(user, id, s.Sync.Status(id, user.Owns(id)))
		}
	}
	s.writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) getDevice(w http.ResponseWriter, r *http.Request) error {
	d, err := s.Sync.Me(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, d)
	return nil
}

func (s *Server) putDevice(w http.ResponseWriter, r *http.Request) error {
	var in tandem.Device
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	d, err := s.Sync.SetMe(r.Context(), currentUser(r).ID, in)
	if err != nil {
		return err
	}
	s.audited(r, "sync.device", "", d.Name, nil)
	s.writeJSON(w, http.StatusOK, d)
	return nil
}

func (s *Server) listCloudServers(w http.ResponseWriter, r *http.Request) error {
	if err := s.limitCloudLists(w, r); err != nil {
		return err
	}
	list, err := s.Sync.Servers(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *Server) useCloudServer(w http.ResponseWriter, r *http.Request) error {
	u, server := currentUser(r), r.PathValue("server")
	out, err := s.Sync.Use(r.Context(), u.ID, server, u.Username)
	if err != nil {
		return err
	}
	s.audited(r, "sync.use", out.Instance, server, nil)
	s.writeJSON(w, http.StatusAccepted, out)
	return nil
}

func (s *Server) deleteCloudServer(w http.ResponseWriter, r *http.Request) error {
	server := r.PathValue("server")
	err := s.Sync.Remove(r.Context(), currentUser(r).ID, server)
	s.audited(r, "sync.delete", "", server, err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
