package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/google"
	"github.com/skulls562/colmena/internal/store"
)

// googleCookie guarda el intento en curso de este navegador.
const googleCookie = "colmena_google"

type googleStartView struct {
	// Con URL se elige la cuenta en el navegador; sin ella, se escribe UserCode en Google.
	URL             string    `json:"url,omitempty"`
	UserCode        string    `json:"user_code,omitempty"`
	VerificationURL string    `json:"verification_url,omitempty"`
	Interval        int       `json:"interval"`
	ExpiresAt       time.Time `json:"expires_at"`
}

type googleStepView struct {
	Status   string    `json:"status"`
	Interval int       `json:"interval,omitempty"`
	Need     []string  `json:"need,omitempty"`
	Email    string    `json:"email,omitempty"`
	User     *selfBody `json:"user,omitempty"`
}

type googleAccountView struct {
	Linked bool   `json:"linked"`
	Email  string `json:"email,omitempty"`
	Drive  string `json:"drive,omitempty"`
}

type googleSettingsView struct {
	Source    string `json:"source"`
	ClientID  string `json:"client_id"`
	SecretSet bool   `json:"secret_set"`
}

func viewStep(step auth.GoogleStep) googleStepView {
	return googleStepView{Status: step.Status, Interval: int(step.Interval / time.Second), Need: step.Need, Email: step.Email}
}

func (s *Server) googleAttemptID(r *http.Request) string {
	cookie, err := r.Cookie(s.cookieNameFor(r, googleCookie))
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (s *Server) writeGoogleStart(w http.ResponseWriter, r *http.Request, g auth.GoogleStart) {
	// Dura algo más que el código: aprobado, todavía hay que escribir la contraseña o confirmar el correo.
	http.SetCookie(w, s.cookie(r, s.cookieNameFor(r, googleCookie), g.ID, int(time.Until(g.Expires)/time.Second)+600))
	s.writeJSON(w, http.StatusOK, googleStartView{g.URL, g.UserCode, g.VerificationURL, int(g.Interval / time.Second), g.Expires.UTC()})
}

// googleOptions lee el cuerpo, que puede faltar, y mira si el navegador está en este equipo.
func (s *Server) googleOptions(w http.ResponseWriter, r *http.Request) (auth.GoogleOptions, error) {
	var in struct {
		App   bool `json:"app"`
		Drive bool `json:"drive"`
	}
	if r.ContentLength != 0 {
		if err := readJSON(w, r, &in); err != nil {
			return auth.GoogleOptions{}, err
		}
	}
	return auth.GoogleOptions{Redirect: s.loopbackRedirect(r), App: in.App, Drive: in.Drive}, nil
}

// googleFailure deja en el registro por qué no se pudo hablar con Google; los errores no llevan secretos.
func (s *Server) googleFailure(err error) error {
	if errors.Is(err, auth.ErrGoogleUnreachable) || errors.Is(err, google.ErrIDToken) || errors.Is(err, google.ErrClock) {
		s.Log.Warn("Google", "error", err)
	}
	return err
}

func (s *Server) startGoogleLogin(w http.ResponseWriter, r *http.Request) error {
	o, err := s.googleOptions(w, r)
	if err != nil {
		return err
	}
	g, err := s.Auth.StartGoogleLogin(r.Context(), s.clientIP(r), s.googleAttemptID(r), o)
	if err != nil {
		return s.googleFailure(err)
	}
	s.writeGoogleStart(w, r, g)
	return nil
}

// knownBrowser da la cookie de navegador conocido que manda la petición para una cuenta.
func (s *Server) knownBrowser(r *http.Request) func(string) string {
	return func(userID string) string {
		cookie, err := r.Cookie(s.cookieNameFor(r, knownCookiePrefix+userID))
		if err != nil {
			return ""
		}
		return cookie.Value
	}
}

// rememberBrowser anota que en este navegador u ya demostró su contraseña.
func (s *Server) rememberBrowser(w http.ResponseWriter, r *http.Request, u store.User) {
	http.SetCookie(w, s.cookie(r, s.cookieNameFor(r, knownCookiePrefix+u.ID), s.Auth.KnownBrowser(u), int(auth.KnownBrowserLife/time.Second)))
}

func (s *Server) pollGoogleLogin(w http.ResponseWriter, r *http.Request) error {
	step, err := s.Auth.PollGoogleLogin(r.Context(), s.clientIP(r), s.googleAttemptID(r), s.knownBrowser(r))
	if step.Status == auth.GoogleUnlinked {
		s.record(r, unknownUser, "login", unknownUser, "con Google: esa cuenta de Google no está vinculada", auth.ErrCredentials)
	}
	return s.writeGoogleLogin(w, r, step, err)
}

func (s *Server) finishGoogleLogin(w http.ResponseWriter, r *http.Request) error {
	var in reauthInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	step, err := s.Auth.FinishGoogleLogin(r.Context(), s.clientIP(r), s.googleAttemptID(r), in.Password, in.Code, s.knownBrowser(r))
	return s.writeGoogleLogin(w, r, step, err)
}

func (s *Server) writeGoogleLogin(w http.ResponseWriter, r *http.Request, step auth.GoogleStep, err error) error {
	name := step.Entry.User.Username
	if err != nil {
		if name != "" {
			s.record(r, name, "login", name, "con Google", err)
		}
		return s.googleFailure(err)
	}
	out := viewStep(step)
	if step.Status == auth.GoogleDone {
		detail := "con Google"
		if step.Entry.Recovery {
			detail += " y un código de recuperación"
		}
		s.record(r, name, "login", name, detail, nil)
		s.setSession(w, r, step.Entry.Cookie)
		if step.Proved {
			s.rememberBrowser(w, r, step.Entry.User)
		}
		v, err := s.selfView(r.Context(), step.Entry.User)
		if err != nil {
			return err
		}
		out.User = &v
	}
	s.writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) googleAccount(ctx context.Context, userID string) (googleAccountView, error) {
	g, err := s.Store.GoogleByUser(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return googleAccountView{}, nil
	}
	return googleAccountView{Linked: true, Email: g.Email, Drive: g.DriveState}, err
}

func (s *Server) getGoogleAccount(w http.ResponseWriter, r *http.Request) error {
	v, err := s.googleAccount(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) startGoogleLink(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		reauthInput
		Drive bool `json:"drive"`
		App   bool `json:"app"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	g, err := s.Auth.StartGoogleLink(r.Context(), s.clientIP(r), s.googleAttemptID(r), currentUser(r), s.sessionValue(r), in.Password, in.Code,
		auth.GoogleOptions{Redirect: s.loopbackRedirect(r), App: in.App, Drive: in.Drive})
	s.recordAuth(r, "google.link.begin", err)
	if err != nil {
		return s.googleFailure(err)
	}
	s.writeGoogleStart(w, r, g)
	return nil
}

func (s *Server) pollGoogleLink(w http.ResponseWriter, r *http.Request) error {
	step, err := s.Auth.PollGoogleLink(r.Context(), s.googleAttemptID(r), currentUser(r), s.sessionValue(r))
	if err != nil {
		return s.googleFailure(err)
	}
	s.writeJSON(w, http.StatusOK, viewStep(step))
	return nil
}

func (s *Server) confirmGoogleLink(w http.ResponseWriter, r *http.Request) error {
	g, err := s.Auth.ConfirmGoogleLink(r.Context(), s.googleAttemptID(r), currentUser(r), s.sessionValue(r))
	if err != nil {
		return err
	}
	name := currentUser(r).Username
	s.record(r, name, "google.link", name, g.Email, nil)
	s.writeJSON(w, http.StatusOK, googleAccountView{Linked: true, Email: g.Email, Drive: g.DriveState})
	return nil
}

// unlinkGoogle borra lo local. No llama a /revoke de Google: anularía también los permisos de esa persona en
// sus otras Colmenas.
func (s *Server) unlinkGoogle(w http.ResponseWriter, r *http.Request) error {
	removed, err := s.Auth.UnlinkGoogle(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	s.Cloud.Forget(currentUser(r).ID)
	if removed {
		name := currentUser(r).Username
		s.record(r, name, "google.unlink", name, "", nil)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) getGoogleSettings(w http.ResponseWriter, r *http.Request) error {
	c, source, err := s.Auth.GoogleCredential(r.Context())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, googleSettingsView{source, c.ClientID, c.ClientSecret != ""})
	return nil
}

func (s *Server) putGoogleSettings(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	c := google.Credential{ClientID: in.ClientID, ClientSecret: in.ClientSecret}
	if err := c.Validate(); err != nil {
		return badRequestCoded("client_id", err.Error(), "google.credential")
	}
	return s.changeGoogleSettings(w, r, in.adminProof, c, "credencial propia")
}

func (s *Server) deleteGoogleSettings(w http.ResponseWriter, r *http.Request) error {
	var in adminProof
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.changeGoogleSettings(w, r, in, google.Credential{}, "se quitó la credencial propia")
}

func (s *Server) changeGoogleSettings(w http.ResponseWriter, r *http.Request, p adminProof, c google.Credential, detail string) error {
	if err := s.confirmActor(r, p, "settings.google", ""); err != nil {
		return err
	}
	if err := s.Auth.SetGoogleCredential(r.Context(), c); err != nil {
		return err
	}
	s.audited(r, "settings.google", "", detail, nil)
	return s.getGoogleSettings(w, r)
}
