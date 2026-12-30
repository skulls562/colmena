package api

import (
	"net/http"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/fault"
)

// Copias en la nube (docs/API.md). La clave de recuperación solo sale a la cuenta de la nube cuando acaba de
// confirmar quién es, y no se anota en ninguna parte.

type cloudView struct {
	cloud.Status
	// Google indica si hay credencial con la que conectar Drive.
	Google bool `json:"google"`
}

type cloudKeyView struct {
	Key string `json:"key"`
}

type serverCloudView struct {
	Ready   bool         `json:"ready"`
	Backups []cloud.Copy `json:"backups"`
}

// De momento un equipo usa una sola nube, la de quien la conectó: sirve para sus servidores y nadie más la ve.

var errCloudTaken = fault.WithCode(fault.Conflict("la nube de este equipo es de otra cuenta; todavía solo se puede conectar una"), "cloud.taken", nil)

// needCloud deja usar la nube a quien la conectó o creó su clave, o a cualquiera si está libre.
func (s *Server) needCloud(r *http.Request) error {
	id, err := s.Store.CloudOwner(r.Context())
	if err == nil && id != "" && id != currentUser(r).ID {
		return errCloudTaken
	}
	return err
}

// hasCloud indica si la nube conectada es la del dueño de esa instancia.
func (s *Server) hasCloud(r *http.Request, instanceID string) (bool, error) {
	inst, err := s.Manager.Get(instanceID)
	if err != nil {
		return false, err
	}
	id, err := s.Auth.DriveOwner(r.Context())
	return id != "" && id == inst.Owner(), err
}

// cloudOf falla si la instancia no puede usar la nube conectada.
func (s *Server) cloudOf(r *http.Request, instanceID string) error {
	ok, err := s.hasCloud(r, instanceID)
	if err == nil && !ok {
		return auth.ErrNoDrive
	}
	return err
}

func (s *Server) writeCloud(w http.ResponseWriter, r *http.Request) error {
	st, err := s.Cloud.Status(r.Context())
	if err != nil {
		return err
	}
	ready, err := s.Auth.GoogleReady(r.Context())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, cloudView{st, ready})
	return nil
}

func (s *Server) getCloud(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(r); err != nil {
		return err
	}
	return s.writeCloud(w, r)
}

// cloudKey lee la prueba de identidad, hace lo que se pide con la clave y la enseña.
func (s *Server) cloudKey(w http.ResponseWriter, r *http.Request, action string, get func() (cloud.Key, error)) error {
	if err := s.needCloud(r); err != nil {
		return err
	}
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
	return s.cloudKey(w, r, "cloud.key.create", func() (cloud.Key, error) {
		uid := currentUser(r).ID
		if err := s.Store.ClaimCloud(r.Context(), uid); err != nil {
			return "", err
		}
		k, err := s.Cloud.CreateKey(r.Context())
		if err != nil {
			_ = s.Store.ReleaseCloud(r.Context(), uid)
		}
		return k, err
	})
}

func (s *Server) showCloudKey(w http.ResponseWriter, r *http.Request) error {
	return s.cloudKey(w, r, "cloud.key.show", func() (cloud.Key, error) {
		if err := s.needCloud(r); err != nil {
			return "", err
		}
		return s.Cloud.RevealKey(r.Context())
	})
}

func (s *Server) importCloudKey(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(r); err != nil {
		return err
	}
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
	uid := currentUser(r).ID
	if err := s.Store.ClaimCloud(r.Context(), uid); err != nil {
		return err
	}
	if err := s.Cloud.ImportKey(r.Context(), in.Key); err != nil {
		_ = s.Store.ReleaseCloud(r.Context(), uid)
		return err
	}
	s.audited(r, "cloud.key.import", "", "", nil)
	return s.writeCloud(w, r)
}

func (s *Server) disconnectDrive(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(r); err != nil {
		return err
	}
	uid := currentUser(r).ID
	if err := s.Store.ClaimCloud(r.Context(), uid); err != nil {
		return err
	}
	if err := s.Cloud.Disconnect(r.Context()); err != nil {
		_ = s.Store.ReleaseCloud(r.Context(), uid)
		return err
	}
	if err := s.Store.ReleaseCloud(r.Context(), uid); err != nil {
		return err
	}
	s.audited(r, "cloud.disconnect", "", "", nil)
	return s.writeCloud(w, r)
}

func (s *Server) listCloud(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(r); err != nil {
		return err
	}
	list, err := s.Cloud.List(r.Context(), "")
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *Server) recoverCloud(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(r); err != nil {
		return err
	}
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
	id := r.PathValue("id")
	mine, err := s.hasCloud(r, id)
	if err != nil {
		return err
	}
	st, err := s.Cloud.Status(r.Context())
	if err != nil {
		return err
	}
	out := serverCloudView{Ready: mine && st.Ready(), Backups: []cloud.Copy{}}
	if out.Ready {
		if out.Backups, err = s.Cloud.List(r.Context(), id); err != nil {
			return err
		}
	}
	s.writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) uploadBackup(w http.ResponseWriter, r *http.Request) error {
	if err := s.cloudOf(r, r.PathValue("id")); err != nil {
		return err
	}
	id := r.PathValue("backup")
	t, err := s.Cloud.Upload(r.Context(), r.PathValue("id"), id, currentUser(r).Username)
	return s.accepted(w, r, "backup.upload", id, t, err)
}

func (s *Server) fetchCloud(w http.ResponseWriter, r *http.Request) error {
	if err := s.cloudOf(r, r.PathValue("id")); err != nil {
		return err
	}
	id := r.PathValue("copy")
	t, err := s.Cloud.Fetch(r.Context(), r.PathValue("id"), id, currentUser(r).Username)
	return s.accepted(w, r, "backup.fetch", id, t, err)
}
