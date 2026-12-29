package api

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/store"
)

// from hace la petición como si viniera de esa dirección (con TrustProxy).
func from(ip string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("X-Forwarded-For", ip) }
}

func (h *harness) users(admin *client) []userView {
	h.t.Helper()
	var users []userView
	admin.want(200, "GET", "/api/users", "").into(h.t, &users)
	return users
}

func TestRegisterIsBornWithNothing(t *testing.T) {
	h := setup(t, "")
	// Sin administrador no hay registro: la primera cuenta se quedaría con el sitio del administrador.
	if r := (&client{h: h}).want(409, "POST", "/api/register", creds("ana", password)); r.code() != "conflict" {
		t.Fatal(r.body)
	}
	if has, err := h.api.Store.HasUsers(ctx); err != nil || has {
		t.Fatal("se creó una cuenta antes que la del administrador", err)
	}
	adm := h.admin()
	for _, name := range []string{"Nueva", "Ana.Perez+juegos@Ejemplo.com"} {
		c := &client{h: h}
		r := c.want(201, "POST", "/api/register", creds(name, password))
		if !strings.Contains(r.body, `"role":"viewer"`) || !strings.Contains(r.body, `"can_modify":false`) || strings.Contains(r.body, "argon2") {
			t.Fatal(r.body)
		}
		c.want(200, "GET", "/api/me", "")
		(&client{h: h}).want(200, "POST", "/api/login", creds(name, password))
		u := h.account(strings.ToLower(name))
		if u.Role != store.RoleViewer || u.Modify || u.DefaultCaps != 0 || len(u.Grants) != 0 {
			t.Errorf("%+v", u)
		}
	}
	if got := len(h.users(adm)); got != 3 {
		t.Errorf("%d cuentas", got)
	}
	audit := adm.want(200, "GET", "/api/audit", "").body
	if !strings.Contains(audit, `"action":"register"`) || !strings.Contains(audit, "ana.perez+juegos@ejemplo.com") || strings.Contains(audit, password) {
		t.Error(audit)
	}
}

func TestRegisterRefuses(t *testing.T) {
	h := setup(t, "")
	h.admin()
	h.api.TrustProxy = true
	try := func(ip, payload string) reply {
		t.Helper()
		return (&client{h: h}).request("POST", "/api/register", payload, from(ip))
	}
	// Un nombre cogido se rechaza sin decir de quién es ni qué rol tiene.
	if r := try("10.1.0.1", creds("ADMIN", password)); r.status != 409 || !strings.Contains(r.body, "no está disponible") || strings.Contains(r.body, `"role"`) {
		t.Errorf("%d %s", r.status, r.body)
	}
	for _, name := range []string{"", "ab", "con espacio", "a@b", "dos@@ejemplo.com", "a@ejemplo.com ñ", strings.Repeat("a", 33), strings.Repeat("a", 250) + "@ejemplo.com"} {
		if r := try("10.1.0.2", creds(name, password)); r.status != 400 || !strings.Contains(r.body, `"field":"username"`) {
			t.Errorf("%q = %d %s", name, r.status, r.body)
		}
	}
	for _, pass := range []string{"corta", "usuario-nuevo", strings.Repeat("x", 129)} {
		if r := try("10.1.0.3", creds("usuario-nuevo", pass)); r.status != 400 || !strings.Contains(r.body, `"field":"password"`) {
			t.Errorf("%q = %d %s", pass, r.status, r.body)
		}
	}
	// Nadie elige su rol ni sus permisos.
	for _, extra := range []string{`"role":"admin"`, `"can_modify":true`, `"permissions":{"default":["view"],"servers":{}}`} {
		if r := try("10.1.0.4", `{"username":"listo","password":"`+password+`",`+extra+`}`); r.status != 400 {
			t.Errorf("%s = %d %s", extra, r.status, r.body)
		}
	}
	for _, origin := range []string{"", "http://evil.example"} {
		r := (&client{h: h}).request("POST", "/api/register", creds("intruso", password), func(r *http.Request) {
			r.Header.Del("Origin")
			if origin != "" {
				r.Header.Set("Origin", origin)
			}
		})
		if r.status != 403 {
			t.Errorf("Origin %q = %d", origin, r.status)
		}
	}
	if users, err := h.api.Store.Users(ctx); err != nil || len(users) != 1 {
		t.Errorf("%d cuentas, %v", len(users), err)
	}
}

func TestRegisterIsLimitedPerAddress(t *testing.T) {
	h := setup(t, "")
	h.admin()
	h.api.TrustProxy = true
	c := &client{h: h}
	for i := range 5 {
		c.cookie = ""
		if r := c.request("POST", "/api/register", creds("persona"+strconv.Itoa(i), password), from("10.2.0.1")); r.status != 201 {
			t.Fatal(i, r.status, r.body)
		}
	}
	r := c.request("POST", "/api/register", creds("otra", password), from("10.2.0.1"))
	if r.status != 429 || r.header.Get("Retry-After") == "" {
		t.Errorf("%d %s", r.status, r.body)
	}
	if r := c.request("POST", "/api/register", creds("otra", password), from("10.2.0.2")); r.status != 201 {
		t.Errorf("otra dirección no debe pagar: %d %s", r.status, r.body)
	}
}

// openToNoGrants son las únicas rutas, además de las de la cuenta propia, que alcanza quien no tiene permisos en
// ningún servidor. La lista de servidores le llega vacía.
var openToNoGrants = []string{"GET /api/instances"}

// TestAnAccountWithoutGrantsSeesNothing: una cuenta recién registrada no ve ni toca nada que no se le haya dado.
func TestAnAccountWithoutGrantsSeesNothing(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	c := &client{h: h}
	c.want(201, "POST", "/api/register", creds("recien", password))
	for _, rt := range routes {
		if rt.access == public || rt.access == anySession {
			continue
		}
		for _, instanceID := range []string{id, "noexiste00"} {
			path := strings.Replace(rt.path, "{id}", instanceID, 1)
			path = pathValue.ReplaceAllString(path, "x")
			r := c.do(rt.method, path, "")
			open := false
			for _, allowed := range openToNoGrants {
				open = open || allowed == rt.method+" "+rt.path
			}
			switch {
			case open:
				if r.status != 200 || strings.TrimSpace(r.body) != "[]" {
					t.Errorf("%s %s = %d %s; quería una lista vacía", rt.method, path, r.status, r.body)
				}
			case r.status == 403 && r.code() == "forbidden":
			case rt.area.onServer() && r.status == 404:
			default:
				t.Errorf("%s %s = %d %s", rt.method, path, r.status, r.body)
			}
			if !isInstanceRoute(rt.path) {
				break
			}
		}
	}
	for _, instanceID := range []string{id, "noexiste00"} {
		if conn, resp, err := c.dial(instanceID, h.server.URL); err == nil {
			_ = conn.CloseNow()
			t.Error("abrió la consola de", instanceID)
		} else if resp == nil || resp.StatusCode != 404 {
			t.Error(resp, err)
		}
	}
	if r := c.want(200, "GET", "/api/me", ""); strings.Contains(r.body, id) || strings.Contains(r.body, "warning") {
		t.Error(r.body)
	}
	// Con acceso a un servidor, ya lo ve, y con él las páginas generales de su rol.
	adm.want(200, "PATCH", "/api/users/"+h.account("recien").ID, body(m{"permissions": m{"default": []string{}, "servers": m{id: []string{"view"}}}, "admin_password": password}))
	if r := c.want(200, "GET", "/api/instances", ""); !strings.Contains(r.body, id) {
		t.Error(r.body)
	}
	c.want(200, "GET", "/api/instances/"+id, "")
	c.want(200, "GET", "/api/host", "")
	c.want(200, "GET", "/api/templates", "")
	c.want(403, "GET", "/api/users", "")
}

func TestRegisterWithGoogle(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	if r := h.browser().do("POST", "/api/register/google", ""); r.status != 409 {
		t.Fatal("sin credencial de Google:", r.status, r.body)
	}
	f := newFakeGoogle(t, h, adm)

	signup := func(b *browser, sub string) googleStepView {
		t.Helper()
		b.step(200, "/api/register/google", "")
		f.approve(sub)
		f.wait()
		return b.step(200, "/api/register/google/poll", "")
	}

	// «Entrar con Google» sigue sin crear cuentas, ni terminando como si fuera un registro.
	plain := h.browser()
	if v := plain.approved(f, "sub-nueva"); v.Status != "unlinked" || plain.signedIn() {
		t.Fatalf("%+v", v)
	}
	plain.step(200, "/api/login/google", "")
	f.approve("sub-nueva")
	f.wait()
	plain.step(409, "/api/register/google/finish", body(m{"password": password}))
	if v := plain.step(200, "/api/register/google/poll", ""); v.Status != "expired" {
		t.Fatalf("un intento de entrar no sirve para registrar: %+v", v)
	}

	b := h.browser()
	v := signup(b, "sub-nueva")
	if v.Status != "need" || len(v.Need) != 1 || v.Need[0] != "password" || v.Email != "sub-nueva@ejemplo.com" || b.signedIn() {
		t.Fatalf("%+v", v)
	}
	// Un intento de registro no sirve para entrar.
	b.step(409, "/api/login/google/finish", body(m{"password": password}))
	if v := b.step(200, "/api/login/google/poll", ""); v.Status != "expired" {
		t.Fatalf("%+v", v)
	}
	b.step(400, "/api/register/google/finish", `{"password":"corta"}`)
	attempt := b.jar[googleCookie]
	v = b.step(200, "/api/register/google/finish", body(m{"password": password}))
	if v.Status != "done" || v.User == nil || v.User.Username != "sub-nueva@ejemplo.com" || v.User.Role != store.RoleViewer || !b.signedIn() {
		t.Fatalf("%+v", v)
	}
	if u := h.account("sub-nueva@ejemplo.com"); u.DefaultCaps != 0 || len(u.Grants) != 0 || u.Modify {
		t.Errorf("%+v", u)
	}
	b.jar[googleCookie] = attempt
	b.step(409, "/api/register/google/finish", body(m{"password": password}))
	// Desde este navegador ya entra solo con Google; desde otro, con su contraseña.
	if v := b.approved(f, "sub-nueva"); v.Status != "done" {
		t.Fatalf("%+v", v)
	}
	if v := h.browser().approved(f, "sub-nueva"); v.Status != "need" {
		t.Fatalf("%+v", v)
	}
	// La misma cuenta de Google no crea otra.
	if v := signup(h.browser(), "sub-nueva"); v.Status != "exists" {
		t.Fatalf("%+v", v)
	}
	// Si alguien ya registró ese correo como nombre, no se toca su cuenta: nace otra con otro nombre.
	(&client{h: h}).want(201, "POST", "/api/register", creds("sub-ocupada@ejemplo.com", "otra clave larga"))
	taken := h.account("sub-ocupada@ejemplo.com")
	other := h.browser()
	signup(other, "sub-ocupada")
	v = other.step(200, "/api/register/google/finish", body(m{"password": password}))
	if v.User == nil || v.User.Username == taken.Username || !strings.HasPrefix(v.User.Username, "sub-ocupada-") {
		t.Fatalf("%+v", v)
	}
	if _, err := h.api.Store.GoogleByUser(ctx, taken.ID); err == nil {
		t.Error("la cuenta que ya existía quedó vinculada")
	}
	audit := adm.want(200, "GET", "/api/audit", "").body
	if !strings.Contains(audit, `"action":"register"`) || !strings.Contains(audit, "con Google") {
		t.Error(audit)
	}
}

// Una cuenta sin permisos no puede activar ni probar avisos push, ni llenar la auditoría desvinculando Google en vacío.
func TestAccountWithoutGrantsCannotUsePushOrFloodGoogleUnlink(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	c := &client{h: h}
	c.want(201, "POST", "/api/register", creds("recien", password))

	for _, req := range []struct{ method, path, body string }{
		{"GET", "/api/me/push", ""},
		{"PUT", "/api/me/push", subscription(t, "intruso")},
		{"POST", "/api/me/push/test", "{" + endpoint("intruso") + "}"},
	} {
		r := c.want(403, req.method, req.path, req.body)
		if !strings.Contains(r.body, "api.no_access") {
			t.Errorf("%s %s = %s", req.method, req.path, r.body)
		}
	}
	for range 5 {
		c.want(204, "DELETE", "/api/me/google", "")
	}
	if audit := adm.want(200, "GET", "/api/audit", "").body; strings.Contains(audit, "google.unlink") {
		t.Errorf("DELETE /api/me/google sin vínculo llenó la auditoría: %s", audit)
	}
}

// Llenar enlaces de Google con cuentas recién registradas no bloquea al administrador para conectar Google Drive.
func TestAdminGoogleLinkSurvivesNonAdminFlood(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	newFakeGoogle(t, h, adm)

	for i := range 10 {
		ip := "10.3.0." + strconv.Itoa(i/5+1)
		c := &client{h: h}
		r := c.request("POST", "/api/register", creds("invitado"+strconv.Itoa(i), password), from(ip))
		if r.status != 201 {
			t.Fatal(i, r.status, r.body)
		}
		linkIP := "10.4.0." + strconv.Itoa(i/5+1)
		if r := c.request("POST", "/api/me/google", body(m{"password": password}), from(linkIP)); r.status != 200 {
			t.Fatal(i, r.status, r.body)
		}
	}
	if r := adm.request("POST", "/api/me/google", body(m{"password": password, "drive": true}), from("10.5.0.1")); r.status != 200 {
		t.Fatalf("el administrador quedó bloqueado para vincular Drive: %d %s", r.status, r.body)
	}
}
