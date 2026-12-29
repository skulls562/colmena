package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
)

func inviteBody(extra string) string {
	return fmt.Sprintf(`{"label":"para Ana","role":"viewer","admin_password":%q%s}`, password, extra)
}

// invite crea una invitación y devuelve su id y su token.
func (c *client) invite(extra string) (string, string) {
	c.h.t.Helper()
	var v struct{ ID, Token string }
	c.want(201, "POST", "/api/invites", inviteBody(extra)).into(c.h.t, &v)
	return v.ID, v.Token
}

func acceptBody(token, user string) string {
	return fmt.Sprintf(`{"token":%q,"username":%q,"password":%q}`, token, user, password)
}

func TestAccountInvites(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	anon := &client{h: h}

	for _, bad := range []string{
		`{"role":"viewer"}`,
		fmt.Sprintf(`{"role":"admin","admin_password":%q}`, password),
		fmt.Sprintf(`{"role":"viewer","can_modify":true,"admin_password":%q}`, password),
		fmt.Sprintf(`{"role":"viewer","hours":169,"admin_password":%q}`, password),
	} {
		adm.want(400, "POST", "/api/invites", bad)
	}

	_, token := adm.invite("")
	invented := anon.do("POST", "/api/invites/accept", acceptBody("NOEXISTE", "nadie"))
	if invented.status != 404 || invented.code() != "invite_invalid" {
		t.Fatalf("inventada = %d %s", invented.status, invented.body)
	}
	anon.want(200, "POST", "/api/invites/check", fmt.Sprintf(`{"token":%q}`, token))
	anon.want(409, "POST", "/api/invites/accept", acceptBody(token, "admin")) // nombre repetido: no la gasta
	ana := &client{h: h}
	ana.want(201, "POST", "/api/invites/accept", acceptBody(token, "ana"))
	ana.want(200, "GET", "/api/me", "")
	if u := h.account("ana"); u.Role != store.RoleViewer || u.DefaultCaps != store.CapsAll {
		t.Fatalf("cuenta = %+v", u)
	}

	revoked, revokedToken := adm.invite("")
	adm.want(204, "DELETE", "/api/invites/"+revoked, "")
	expiredToken := "CADUCADA"
	old := time.Now().Add(-time.Hour)
	err := h.api.Store.CreateInvite(ctx, store.AccountInvite{ID: "caducada00", Role: store.RoleViewer, CreatedBy: h.account("admin").ID,
		CreatedAt: old.Add(-time.Hour), ExpiresAt: old}, hashOf(expiredToken), 20)
	if err != nil {
		t.Fatal(err)
	}
	// De quien ya no es administrador.
	other := h.member(adm, "otra", store.RoleAdmin)
	_, exToken := other.invite("")
	adm.want(200, "PATCH", "/api/users/"+h.account("otra").ID, fmt.Sprintf(`{"role":"viewer","admin_password":%q}`, password))
	// Cada dirección tiene 10 intentos, así que estas se piden directamente al servicio con la suya.
	dead := map[string]string{"usada": token, "revocada": revokedToken, "caducada": expiredToken, "de un ex administrador": exToken}
	n := 0
	for what, tk := range dead {
		n++
		if _, err := h.api.Auth.AcceptInvite(ctx, fmt.Sprintf("10.0.1.%d", n), tk, "nadie", password); !errors.Is(err, auth.ErrInvite) {
			t.Errorf("%s: %v", what, err)
		}
		if r := anon.do("POST", "/api/invites/check", fmt.Sprintf(`{"token":%q}`, tk)); r.status != 404 || r.body != invented.body {
			t.Errorf("%s: check = %d %s", what, r.status, r.body)
		}
	}
	if r := anon.do("POST", "/api/invites/accept", acceptBody(token, "nadie")); r.status != 404 || r.body != invented.body {
		t.Errorf("usada = %d %s", r.status, r.body)
	}

	// 20 a la vez: una sola cuenta.
	_, race := adm.invite("")
	var won atomic.Int32
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			_, err := h.api.Auth.AcceptInvite(ctx, fmt.Sprintf("10.0.2.%d", i), race, fmt.Sprintf("carrera%d", i), password)
			switch {
			case err == nil:
				won.Add(1)
			case !errors.Is(err, auth.ErrInvite):
				t.Errorf("carrera: %v", err)
			}
		})
	}
	wg.Wait()
	users, err := h.api.Store.Users(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if won.Load() != 1 || len(users) != 4 { // admin, ana, otra y una de la carrera
		t.Fatalf("ganaron %d, cuentas %d", won.Load(), len(users))
	}

	// El token no queda en la base, en el registro ni en la auditoría.
	audit := adm.want(200, "GET", "/api/audit", "").body
	_, live := adm.invite("")
	for _, tk := range []string{token, race, live} {
		if strings.Contains(audit, tk) || strings.Contains(h.log.String(), tk) {
			t.Error("el token salió en la auditoría o en el registro")
		}
		err := filepath.WalkDir(h.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if data, err := os.ReadFile(path); err == nil && bytes.Contains(data, []byte(tk)) {
				t.Errorf("el token está en %s", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// El límite es propio: agotarlo no impide entrar.
	for range 10 {
		anon.do("POST", "/api/invites/accept", acceptBody("NOEXISTE", "nadie"))
	}
	anon.want(429, "POST", "/api/invites/accept", acceptBody(live, "tarde"))
	(&client{h: h}).want(200, "POST", "/api/login", creds("ana", password))

	// Máximo 20 pendientes.
	var list []json.RawMessage
	adm.want(200, "GET", "/api/invites", "").into(t, &list)
	for range 20 - len(list) {
		adm.invite("")
	}
	adm.want(409, "POST", "/api/invites", inviteBody(""))
}

func TestInviteGrantsFollowCopies(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	_, token := adm.invite(fmt.Sprintf(`,"permissions":{"default":["view"],"servers":{%q:[]}}`, id))

	copied, done, err := h.api.Manager.Duplicate(ctx, id, instance.Input{Name: ptr("copia")})
	if err != nil {
		t.Fatal(err)
	}
	done(nil)
	if _, err := h.api.Auth.AcceptInvite(ctx, "10.0.3.1", token, "ana", password); err != nil {
		t.Fatal(err)
	}
	ana := h.account("ana")
	if ana.CapsOn(id) != 0 || ana.CapsOn(copied.ID()) != 0 || ana.CapsOn("otro") != store.CapView {
		t.Fatalf("áreas = %v / %+v", ana.DefaultCaps, ana.Grants)
	}
}

// hashOf es la huella que se guarda de un token.
func hashOf(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func ptr(s string) *string { return &s }

// /api/invites/check tiene su propio límite por dirección: evita sondeos sin freno sin gastar los de accept ni login.
func TestInviteCheckRateLimit(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	_, token := adm.invite("")
	anon := &client{h: h}

	for range 20 {
		anon.want(404, "POST", "/api/invites/check", `{"token":"NOEXISTE"}`)
	}
	r := anon.want(429, "POST", "/api/invites/check", fmt.Sprintf(`{"token":%q}`, token))
	if r.code() != "too_many_requests" || r.header.Get("Retry-After") == "" {
		t.Fatalf("check bloqueado = %v %s", r.header, r.body)
	}
	// Agotar check no bloquea ni aceptar una invitación ni iniciar sesión.
	anon.want(201, "POST", "/api/invites/accept", acceptBody(token, "eva"))
	(&client{h: h}).want(200, "POST", "/api/login", creds("eva", password))
}

// Rotar direcciones con un enlace válido no permite sondear nombres ni gastar Argon2 sin límite.
func TestAcceptInviteGlobalPerTokenLimit(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	_, token := adm.invite("")

	for i := range 20 {
		ip := fmt.Sprintf("2001:db8:2:%x::1", i+1)
		if _, err := h.api.Auth.AcceptInvite(ctx, ip, token, "admin", password); !errors.Is(err, store.ErrDuplicate) {
			t.Fatalf("intento %d: %v", i, err)
		}
	}
	var te *auth.ThrottledError
	if _, err := h.api.Auth.AcceptInvite(ctx, "2001:db8:2:ffff::1", token, "admin", password); !errors.As(err, &te) {
		t.Fatalf("debía bloquear por invitación: %v", err)
	}
}
