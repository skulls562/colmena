package api

import (
	"net/http"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/store"
)

// Invitaciones para crear una cuenta. Las de la portería del juego están en access.go.

type accountInviteView struct {
	ID          string           `json:"id"`
	Label       string           `json:"label"`
	Role        store.Role       `json:"role"`
	CanModify   bool             `json:"can_modify"`
	Permissions *permissionsBody `json:"permissions"`
	CreatedAt   time.Time        `json:"created_at"`
	ExpiresAt   time.Time        `json:"expires_at"`
}

func viewAccountInvite(v store.AccountInvite) accountInviteView {
	return accountInviteView{v.ID, v.Label, v.Role, v.Modify,
		viewPermissions(store.User{Role: v.Role, DefaultCaps: v.Permissions.Default, Grants: v.Permissions.Servers}),
		v.CreatedAt, v.ExpiresAt}
}

func (s *Server) listAccountInvites(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Store.PendingInvites(r.Context(), time.Now())
	if err != nil {
		return err
	}
	out := make([]accountInviteView, 0, len(list))
	for _, v := range list {
		out = append(out, viewAccountInvite(v))
	}
	s.writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) createAccountInvite(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Label     string     `json:"label"`
		Role      store.Role `json:"role"`
		CanModify bool       `json:"can_modify"`
		// Permissions, si falta, son todas las áreas de todos los servidores.
		Permissions *permissionsBody `json:"permissions"`
		Hours       int              `json:"hours"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.confirmActor(r, in.adminProof, "invite.create", ""); err != nil {
		return err
	}
	areas, err := s.readPermissions(in.Permissions)
	if err != nil {
		return err
	}
	if in.Hours < 0 || in.Hours > int(auth.MaxInviteLifetime/time.Hour) {
		return badRequest("hours", "la invitación dura de 1 a 168 horas")
	}
	v, token, err := s.Auth.CreateInvite(r.Context(), currentUser(r), auth.NewInvite{
		Label: in.Label, Role: in.Role, Modify: in.CanModify, Areas: areas, Lifetime: time.Duration(in.Hours) * time.Hour,
	})
	if err != nil {
		return err
	}
	detail := "rol " + string(v.Role)
	if v.Label != "" {
		detail = "«" + v.Label + "», " + detail
	}
	if v.Role == store.RoleOperator {
		detail += ", " + modifyDetail(v.Modify)
	}
	if areas != nil {
		detail += ", " + s.permissionsDetail(areas)
	}
	s.audited(r, "invite.create", v.ID, shorten(detail), nil)
	// El token solo sale aquí: en la base queda su huella.
	s.writeJSON(w, http.StatusCreated, struct {
		accountInviteView
		Token string `json:"token"`
	}{viewAccountInvite(v), token})
	return nil
}

func (s *Server) revokeAccountInvite(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("invite")
	if err := s.Store.DeleteInvite(r.Context(), id); err != nil {
		return err
	}
	s.audited(r, "invite.revoke", id, "", nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) checkAccountInvite(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token string `json:"token"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	v, err := s.Auth.CheckInvite(r.Context(), s.clientIP(r), in.Token)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"role": v.Role, "expires_at": v.ExpiresAt})
	return nil
}

func (s *Server) acceptAccountInvite(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token string `json:"token"`
		credentials
		DisplayName string `json:"display_name"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	name, err := displayName(in.DisplayName) // antes de gastar la invitación
	if err != nil {
		return err
	}
	a, err := s.Auth.AcceptInvite(r.Context(), s.clientIP(r), in.Token, in.Username, in.Password)
	if err != nil {
		return err
	}
	s.record(r, a.User.Username, "invite.use", a.InviteID, "rol "+string(a.User.Role), nil)
	if name != "" {
		if err := s.Store.SaveProfile(r.Context(), a.User.ID, store.Profile{DisplayName: name}); err != nil {
			s.Log.Warn("guardar el nombre visible", "error", err)
		}
	}
	s.setSession(w, r, a.Cookie)
	s.rememberBrowser(w, r, a.User)
	return s.writeSelf(w, r, http.StatusCreated, a.User)
}
