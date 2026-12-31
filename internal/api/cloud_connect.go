package api

import (
	"net/http"
	"time"

	"github.com/skulls562/colmena/internal/cloudauth"
	"github.com/skulls562/colmena/internal/fault"
)

// Conectar Dropbox u OneDrive (docs/API.md). Drive se conecta por las rutas de Google. Los tokens no salen nunca.

var errCloudSynced = fault.WithCode(fault.Conflict("tienes servidores sincronizados, que solo funcionan con Google Drive: deja de sincronizarlos antes de cambiar de nube"), "cloud.sync_on", nil)

type cloudStartView struct {
	// Con URL se autoriza y se pega el código; sin ella se escribe UserCode en VerificationURL.
	URL             string    `json:"url,omitempty"`
	UserCode        string    `json:"user_code,omitempty"`
	VerificationURL string    `json:"verification_url,omitempty"`
	Interval        int       `json:"interval,omitempty"`
	ExpiresAt       time.Time `json:"expires_at"`
}

type cloudPollView struct {
	Status   string `json:"status"` // pending o done
	Interval int    `json:"interval,omitempty"`
}

type cloudAppView struct {
	Source   string `json:"source"`
	ClientID string `json:"client_id"`
}

func (s *Server) startCloudLink(w http.ResponseWriter, r *http.Request) error {
	var in adminProof
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	provider, user := r.PathValue("provider"), currentUser(r)
	if err := s.confirmActor(r, in, "cloud.connect.begin", provider); err != nil {
		return err
	}
	for _, id := range s.Sync.IDs() {
		if user.Owns(id) {
			return errCloudSynced
		}
	}
	g, err := s.Auth.StartCloudLink(r.Context(), user, provider)
	s.audited(r, "cloud.connect.begin", "", cloudauth.Name(provider), err)
	if err != nil {
		return s.cloudFailure(err)
	}
	s.writeJSON(w, http.StatusOK, cloudStartView{g.URL, g.UserCode, g.VerificationURL, int(g.Interval / time.Second), g.Expires.UTC()})
	return nil
}

// cloudFailure deja en el registro por qué no se pudo hablar con la nube; los errores no llevan secretos.
func (s *Server) cloudFailure(err error) error {
	if fault.Is(err, fault.KindUnavailable) {
		s.Log.Warn("nube", "error", err)
	}
	return err
}

func (s *Server) finishCloudLink(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Code string `json:"code"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	provider := r.PathValue("provider")
	if err := s.Auth.FinishCloudLink(r.Context(), currentUser(r).ID, provider, in.Code); err != nil {
		return s.cloudFailure(err)
	}
	s.connectedCloud(r, provider)
	return s.writeCloud(w, r)
}

func (s *Server) pollCloudLink(w http.ResponseWriter, r *http.Request) error {
	provider := r.PathValue("provider")
	done, interval, err := s.Auth.PollCloudLink(r.Context(), currentUser(r).ID, provider)
	if err != nil {
		return s.cloudFailure(err)
	}
	if !done {
		s.writeJSON(w, http.StatusOK, cloudPollView{"pending", int(interval / time.Second)})
		return nil
	}
	s.connectedCloud(r, provider)
	s.writeJSON(w, http.StatusOK, cloudPollView{Status: "done"})
	return nil
}

func (s *Server) connectedCloud(r *http.Request, provider string) {
	s.Cloud.Forget(currentUser(r).ID)
	s.audited(r, "cloud.connect", "", cloudauth.Name(provider), nil)
}

func (s *Server) getCloudApp(w http.ResponseWriter, r *http.Request) error {
	id, source, err := s.Auth.CloudCredential(r.Context(), r.PathValue("provider"))
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, cloudAppView{source, id})
	return nil
}

func (s *Server) putCloudApp(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ClientID string `json:"client_id"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.ClientID == "" {
		return badRequestCoded("client_id", "falta la app", "cloud.app_empty")
	}
	return s.changeCloudApp(w, r, in.adminProof, in.ClientID, "app propia")
}

func (s *Server) deleteCloudApp(w http.ResponseWriter, r *http.Request) error {
	var in adminProof
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.changeCloudApp(w, r, in, "", "se quitó la app propia")
}

func (s *Server) changeCloudApp(w http.ResponseWriter, r *http.Request, p adminProof, id, detail string) error {
	if err := s.confirmActor(r, p, "settings.cloud", ""); err != nil {
		return err
	}
	provider := r.PathValue("provider")
	if err := s.Auth.SetCloudCredential(r.Context(), provider, id); err != nil {
		return err
	}
	s.audited(r, "settings.cloud", "", cloudauth.Name(provider)+": "+detail, nil)
	return s.getCloudApp(w, r)
}
