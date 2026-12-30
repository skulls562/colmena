package api

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/store"
)

// errOwnAccount: por las rutas de usuarios no se pide la contraseña, así que una sesión robada
// podría quedarse con la cuenta.
var errOwnAccount = fault.Conflict("para tu propia cuenta usa las opciones de «mi cuenta», que piden tu contraseña")

// recordAuth anota un cambio delicado de la propia cuenta, también si falló por la contraseña
// o el código. Los intentos ya bloqueados no: llenarían la auditoría.
func (s *Server) recordAuth(r *http.Request, action string, err error) {
	var input *auth.InputError
	detail := ""
	if err != nil {
		if !errors.As(err, &input) {
			return
		}
		detail = input.Message
	}
	name := currentUser(r).Username
	s.record(r, name, action, name, detail, err)
}

// adminProof es la prueba de identidad de quien actúa, que piden las acciones delicadas:
// la contraseña actual de quien actúa y, si tiene verificación en dos pasos, un código.
type adminProof struct {
	AdminPassword string `json:"admin_password"`
	AdminCode     string `json:"admin_code"`
}

// confirmActor comprueba la prueba de quien actúa. Un fallo de contraseña o de
// código es un 400 con field admin_password o admin_code (nunca un 401: no es la sesión).
// Lo que falla por esos motivos queda en la auditoría con la acción y la cuenta afectada.
func (s *Server) confirmActor(r *http.Request, p adminProof, action, target string) error {
	err := s.Auth.Reauth(r.Context(), s.clientIP(r), currentUser(r), p.AdminPassword, p.AdminCode)
	var input *auth.InputError
	if errors.As(err, &input) {
		err = &auth.InputError{Field: "admin_" + input.Field, Message: input.Message}
		s.audited(r, action, target, "falta la contraseña o el código de quien actúa, o son incorrectos", err)
	}
	return err
}

func (s *Server) sessionValue(r *http.Request) string {
	cookie, err := r.Cookie(s.sessionCookieName(r))
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Password    string `json:"password"`
		NewPassword string `json:"new_password"`
		Code        string `json:"code"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	cookie, err := s.Auth.ChangePassword(r.Context(), s.clientIP(r), currentUser(r), in.Password, in.NewPassword, in.Code)
	s.recordAuth(r, "password.change", err)
	if err != nil {
		return err
	}
	s.unlinkDiscord(r.Context(), currentUser(r).ID)
	s.recheckAccounts()
	s.setSession(w, r, cookie)
	// Las cookies de navegador conocido van atadas a la contraseña anterior: este vuelve a quedar anotado.
	changed, err := s.Store.UserByID(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	s.rememberBrowser(w, r, changed)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) beginTOTP(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	secret, address, err := s.Auth.BeginTOTP(r.Context(), s.clientIP(r), currentUser(r), in.Password)
	s.recordAuth(r, "totp.begin", err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"secret": secret, "otpauth_url": address})
	return nil
}

func (s *Server) confirmTOTP(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Code string `json:"code"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	codes, err := s.Auth.ConfirmTOTP(r.Context(), currentUser(r), s.sessionValue(r), in.Code)
	s.recordAuth(r, "totp.enable", err)
	if err != nil {
		return err
	}
	s.recheckAccounts()
	s.writeJSON(w, http.StatusOK, map[string][]string{"recovery_codes": codes})
	return nil
}

type reauthInput struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (s *Server) disableTOTP(w http.ResponseWriter, r *http.Request) error {
	var in reauthInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	err := s.Auth.DisableTOTP(r.Context(), s.clientIP(r), currentUser(r), s.sessionValue(r), in.Password, in.Code)
	s.recordAuth(r, "totp.disable", err)
	if err != nil {
		return err
	}
	s.recheckAccounts()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) renewCodes(w http.ResponseWriter, r *http.Request) error {
	var in reauthInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	codes, err := s.Auth.RenewRecoveryCodes(r.Context(), s.clientIP(r), currentUser(r), in.Password, in.Code)
	s.recordAuth(r, "totp.codes", err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string][]string{"recovery_codes": codes})
	return nil
}

type securityView struct {
	TOTPRequiredRoles  []store.Role        `json:"totp_required_roles"`
	RequireConfinement bool                `json:"require_confinement"`
	Confinement        isolate.Confinement `json:"confinement"`
	// SignupOpen: se pueden crear cuentas también desde fuera de este equipo.
	SignupOpen bool `json:"signup_open"`
}

func (s *Server) getSecurity(w http.ResponseWriter, r *http.Request) error {
	open, err := s.SignupOpen(r.Context())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, securityView{append([]store.Role{}, s.Auth.RequiredRoles()...), s.RequireConfined.Load(), s.Confinement, open})
	return nil
}

func (s *Server) putSecurity(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		TOTPRequiredRoles  []store.Role `json:"totp_required_roles"`
		RequireConfinement *bool        `json:"require_confinement"` // sin él, se queda como está
		SignupOpen         *bool        `json:"signup_open"`         // igual
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.TOTPRequiredRoles == nil {
		return badRequest("totp_required_roles", "es obligatorio (usa [] para no exigirla)")
	}
	before := s.RequireConfined.Load()
	confined := before
	if in.RequireConfinement != nil {
		confined = *in.RequireConfinement
	}
	if err := s.checkRequireConfined(confined); err != nil {
		return err
	}
	wasOpen, err := s.SignupOpen(r.Context())
	if err != nil {
		return err
	}
	open := wasOpen
	if in.SignupOpen != nil {
		open = *in.SignupOpen
	}
	// Exigir más solo suma protección; dejar de exigir algo es lo que abre la puerta.
	if (before && !confined) || (open && !wasOpen) || slices.ContainsFunc(s.Auth.RequiredRoles(), func(role store.Role) bool { return !slices.Contains(in.TOTPRequiredRoles, role) }) {
		if err := s.confirmActor(r, in.adminProof, "settings.security", ""); err != nil {
			return err
		}
	}
	if err := s.Auth.SetRequiredRoles(r.Context(), currentUser(r), in.TOTPRequiredRoles); err != nil {
		return err
	}
	s.recheckAccounts()
	if confined != before {
		if err := s.setRequireConfined(r.Context(), confined); err != nil {
			return err
		}
	}
	if open != wasOpen {
		if err := s.setSignupOpen(r.Context(), open); err != nil {
			return err
		}
	}
	names := []string{}
	for _, role := range s.Auth.RequiredRoles() {
		names = append(names, string(role))
	}
	detail := "verificación en dos pasos obligatoria: " + strings.Join(names, ", ") + "; exigir juegos confinados: "
	detail += yesNo(confined) + "; crear cuentas desde fuera del equipo: " + yesNo(open)
	s.audited(r, "settings.security", "", detail, nil)
	return s.getSecurity(w, r)
}

func yesNo(v bool) string {
	if v {
		return "sí"
	}
	return "no"
}
