package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/cloudauth"
)

// cloudListsPerMinute es cuántas consultas a los listados de la nube puede hacer cada usuario por minuto.
const cloudListsPerMinute = 20

func (s *Server) limitCloudLists(w http.ResponseWriter, r *http.Request) error {
	ok, wait := s.cloudLists.allow(currentUser(r).ID)
	if ok {
		return nil
	}
	secs := strconv.Itoa(int(wait/time.Second) + 1)
	w.Header().Set("Retry-After", secs)
	return &apiError{
		Status:        http.StatusTooManyRequests,
		Code:          "too_many_requests",
		Message:       "has consultado la nube demasiadas veces; espera " + secs + " s y vuelve a probar",
		MessageCode:   "api.cloud_rate_limit",
		MessageParams: map[string]string{"seconds": secs},
	}
}

// Copias en la nube (docs/API.md). Cada cuenta tiene la suya (nube y clave) y aquí nunca se usa la de otra, salvo en
// un servidor compartido, que usa la de su dueña. La clave de recuperación solo sale a su cuenta cuando acaba de
// confirmar quién es, y no se anota en ninguna parte.

type cloudView struct {
	cloud.Status
	// Google indica si hay credencial con la que conectar Drive; Dropbox y OneDrive, si hay app de cada uno.
	Google   bool `json:"google"`
	Dropbox  bool `json:"dropbox"`
	OneDrive bool `json:"onedrive"`
}

type cloudKeyView struct {
	Key string `json:"key"`
}

type serverCloudView struct {
	Ready bool `json:"ready"`
	// Sync indica si la nube de la dueña sirve para sincronizar entre equipos (solo Google Drive).
	Sync    bool         `json:"sync"`
	Backups []cloud.Copy `json:"backups"`
}

func (s *Server) writeCloud(w http.ResponseWriter, r *http.Request) error {
	st, err := s.Cloud.Status(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	ready, err := s.Auth.GoogleReady(r.Context())
	if err != nil {
		return err
	}
	view := cloudView{Status: st, Google: ready}
	for provider, has := range map[string]*bool{cloudauth.Dropbox: &view.Dropbox, cloudauth.OneDrive: &view.OneDrive} {
		id, _, err := s.Auth.CloudCredential(r.Context(), provider)
		if err != nil {
			return err
		}
		*has = id != ""
	}
	s.writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) getCloud(w http.ResponseWriter, r *http.Request) error { return s.writeCloud(w, r) }

// cloudKey lee la prueba de identidad, hace lo que se pide con la clave y la enseña.
func (s *Server) cloudKey(w http.ResponseWriter, r *http.Request, action string, get func() (cloud.Key, error)) error {
	var in adminProof
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.confirmActor(r, in, action, ""); err != nil {
		return err
	}
	k, err := get()
	if err != nil {
		return err
	}
	s.audited(r, action, "", "", nil)
	s.writeJSON(w, http.StatusOK, cloudKeyView{k.String()})
	return nil
}

func (s *Server) createCloudKey(w http.ResponseWriter, r *http.Request) error {
	return s.cloudKey(w, r, "cloud.key.create", func() (cloud.Key, error) { return s.Cloud.CreateKey(r.Context(), currentUser(r).ID) })
}

func (s *Server) showCloudKey(w http.ResponseWriter, r *http.Request) error {
	return s.cloudKey(w, r, "cloud.key.show", func() (cloud.Key, error) { return s.Cloud.RevealKey(r.Context(), currentUser(r).ID) })
}

func (s *Server) importCloudKey(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Key string `json:"key"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.confirmActor(r, in.adminProof, "cloud.key.import", ""); err != nil {
		return err
	}
	if err := s.Cloud.ImportKey(r.Context(), currentUser(r).ID, in.Key); err != nil {
		return err
	}
	s.audited(r, "cloud.key.import", "", "", nil)
	return s.writeCloud(w, r)
}

func (s *Server) disconnectDrive(w http.ResponseWriter, r *http.Request) error {
	if err := s.Cloud.Disconnect(r.Context(), currentUser(r).ID); err != nil {
		return err
	}
	s.audited(r, "cloud.disconnect", "", "", nil)
	return s.writeCloud(w, r)
}

func (s *Server) listCloud(w http.ResponseWriter, r *http.Request) error {
	if err := s.limitCloudLists(w, r); err != nil {
		return err
	}
	list, err := s.Cloud.List(r.Context(), currentUser(r).ID, "")
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *Server) recoverCloud(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	server, id := r.PathValue("server"), r.PathValue("copy")
	out, err := s.Cloud.Recover(r.Context(), currentUser(r).ID, server, id, in.Name, currentUser(r).Username)
	if err != nil {
		return err
	}
	s.audited(r, "backup.recover", out.Instance, server+"/"+id, nil)
	s.writeJSON(w, http.StatusAccepted, out)
	return nil
}

func (s *Server) listServerCloud(w http.ResponseWriter, r *http.Request) error {
	inst, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := s.limitCloudLists(w, r); err != nil {
		return err
	}
	st, err := s.Cloud.Status(r.Context(), inst.Owner())
	if err != nil {
		return err
	}
	out := serverCloudView{Ready: st.Ready(), Sync: st.Provider != cloudauth.Dropbox && st.Provider != cloudauth.OneDrive, Backups: []cloud.Copy{}}
	if out.Ready {
		if out.Backups, err = s.Cloud.List(r.Context(), inst.Owner(), inst.ID()); err != nil {
			return err
		}
	}
	s.writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) uploadBackup(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("backup")
	t, err := s.Cloud.Upload(r.Context(), r.PathValue("id"), id, currentUser(r).Username)
	return s.accepted(w, r, "backup.upload", id, t, err)
}

func (s *Server) fetchCloud(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("copy")
	t, err := s.Cloud.Fetch(r.Context(), r.PathValue("id"), id, currentUser(r).Username)
	return s.accepted(w, r, "backup.fetch", id, t, err)
}
