package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

// Compartir un servidor: solo su dueño, con cuentas que ya existen y escribiendo su nombre exacto. Quien lo recibe no
// lo puede volver a compartir y se puede salir.

const (
	sharesPerMinute = 10
	// settingReviewShares guarda qué cuenta tiene sin mirar quién entraba a sus servidores antes de tener dueño.
	settingReviewShares = "shares.review"
	// settingReviewAccounts guarda, en JSON, las cuentas que al actualizar pasaron a poder crear servidores.
	settingReviewAccounts = "accounts.review"
)

type shareView struct {
	UserID   string      `json:"user_id"`
	Username string      `json:"username"`
	Areas    []string    `json:"areas"`
	Level    store.Level `json:"level"`
	Modify   bool        `json:"modify"`
}

// errShareWho no dice si la cuenta no existe, está suspendida o es la propia.
var errShareWho = &apiError{Status: http.StatusNotFound, Code: "not_found", Field: "username", MessageCode: "api.share_who",
	Message: "no se pudo compartir con ese nombre: revisa que esté escrito igual y que esa persona ya tenga cuenta en este equipo"}

func (s *Server) writeShares(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Store.Shares(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	out := make([]shareView, 0, len(list))
	for _, x := range list {
		out = append(out, shareView{x.UserID, x.Username, x.Caps.Names(), x.Level, x.Modify})
	}
	s.writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) listShares(w http.ResponseWriter, r *http.Request) error { return s.writeShares(w, r) }

// putShare comparte el servidor o cambia lo que ya se compartía con esa cuenta.
func (s *Server) putShare(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username string      `json:"username"`
		Areas    []string    `json:"areas"`
		Level    store.Level `json:"level"`
		Modify   bool        `json:"modify"`
		reauthInput
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	caps, err := store.ParseCaps(in.Areas)
	switch {
	case err != nil:
		return badRequest("areas", err.Error())
	case caps == 0:
		return badRequest("areas", "elige al menos una área")
	case !in.Level.Valid():
		return badRequest("level", "debe ser viewer o operator")
	case in.Modify && (in.Level != store.LevelOperator || caps&store.CapFiles == 0):
		return badRequest("modify", "para instalar y cambiar archivos hace falta el nivel operator y el área files")
	}
	id, name := r.PathValue("id"), strings.ToLower(strings.TrimSpace(in.Username))
	if ok, wait := s.shareTries.allow(currentUser(r).ID); !ok { // si no, serviría para probar nombres de cuentas
		secs := strconv.Itoa(int(wait/time.Second) + 1)
		w.Header().Set("Retry-After", secs)
		return &apiError{Status: http.StatusTooManyRequests, Code: "too_many_requests", MessageCode: "api.share_rate_limit",
			Message: "has cambiado con quién compartes demasiadas veces; espera " + secs + " s", MessageParams: map[string]string{"seconds": secs}}
	}
	// Con archivos se leen claves y con modify se ejecutan programas: una sesión robada no basta.
	if caps&store.CapFiles != 0 || in.Modify {
		err := s.Auth.Reauth(r.Context(), s.clientIP(r), currentUser(r), in.Password, in.Code)
		var input *auth.InputError
		if errors.As(err, &input) {
			s.audited(r, "share.save", id, "falta la contraseña o el código de quien comparte, o son incorrectos", err)
		}
		if err != nil {
			return err
		}
	}
	target, err := s.Store.UserByName(r.Context(), name)
	if err == nil && target.Removing {
		err = store.ErrNotFound
	}
	if err == nil {
		err = s.Store.SaveShare(r.Context(), id, target.ID, store.Grant{Caps: caps, Level: in.Level, Modify: in.Modify})
	}
	if errors.Is(err, store.ErrNotFound) {
		return errShareWho
	}
	if err != nil {
		return err
	}
	s.recheckAccounts()
	detail := "con " + target.Username + ": " + string(in.Level) + ", " + strings.Join(caps.Names(), "+")
	if in.Modify {
		detail += ", puede instalar y cambiar archivos"
	}
	s.audited(r, "share.save", id, shorten(detail), nil)
	return s.writeShares(w, r)
}

func (s *Server) deleteShare(w http.ResponseWriter, r *http.Request) error {
	id, userID := r.PathValue("id"), r.PathValue("user")
	target, err := s.Store.UserByID(r.Context(), userID)
	if err == nil {
		err = s.Store.DeleteShare(r.Context(), id, userID)
	}
	if err != nil {
		return err
	}
	s.recheckAccounts()
	s.audited(r, "share.delete", id, "con "+target.Username, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// leaveShare saca a quien pide de un servidor que le comparten.
func (s *Server) leaveShare(w http.ResponseWriter, r *http.Request) error {
	id, user := r.PathValue("id"), currentUser(r)
	if user.Owns(id) {
		return fault.WithCode(fault.Conflict("este servidor es tuyo; si no lo quieres, bórralo"), "api.share_owner", nil)
	}
	if err := s.Store.DeleteShare(r.Context(), id, user.ID); err != nil {
		return err
	}
	s.recheckAccounts()
	s.audited(r, "share.leave", id, "", nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// reviewShares apaga los avisos de después de actualizar: quién entraba a los servidores antes de que tuvieran dueño y, a
// la dueña del equipo, qué cuentas pueden ahora crear los suyos.
func (s *Server) reviewShares(w http.ResponseWriter, r *http.Request) error {
	owner, err := s.Store.Setting(r.Context(), settingReviewShares)
	if err == nil && owner != "" && owner == currentUser(r).ID {
		err = s.Store.SetSetting(r.Context(), settingReviewShares, "")
	}
	if err == nil && currentUser(r).Role == store.RoleOwner {
		err = s.Store.SetSetting(r.Context(), settingReviewAccounts, "")
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// instanceAudit es lo que ha pasado en un servidor, para su dueño. La dirección desde la que entra otra persona no
// se dice.
func (s *Server) instanceAudit(w http.ResponseWriter, r *http.Request) error {
	limit, err := auditLimit(r)
	if err != nil {
		return err
	}
	entries, err := s.Store.AuditOf(r.Context(), r.PathValue("id"), limit)
	if err != nil {
		return err
	}
	entries = slices.DeleteFunc(entries, func(e store.AuditEntry) bool { return slices.Contains(machineActions, e.Action) })
	me := currentUser(r).Username
	for i := range entries {
		if entries[i].User != me {
			entries[i].IP = ""
		}
	}
	s.writeJSON(w, http.StatusOK, entries)
	return nil
}
