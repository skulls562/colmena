package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// openSignup deja crear cuentas desde cualquier sitio, como si la dueña del equipo lo hubiera permitido.
func (h *harness) openSignup() {
	h.t.Helper()
	if err := h.api.setSignupOpen(ctx, true); err != nil {
		h.t.Fatal(err)
	}
}

// signup es lo que la pantalla de entrada sabe de si ahí se puede crear una cuenta.
func offersSignup(c *client, edit func(*http.Request)) bool {
	c.h.t.Helper()
	r := c.request("GET", "/api/health", "", edit)
	var v struct {
		Signup bool `json:"signup"`
	}
	if r.status == 200 {
		if err := json.Unmarshal([]byte(r.body), &v); err != nil {
			c.h.t.Fatal(err)
		}
	}
	return v.Signup
}

// Desde fuera del equipo no se crean cuentas por ningún camino, y la pantalla de entrada no lo ofrece.
func TestSignupIsClosedFromOutside(t *testing.T) {
	header := func(key, value string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set(key, value) }
	}
	host := func(host string) func(*http.Request) {
		return func(r *http.Request) {
			r.Host = host
			r.Header.Set("Origin", "http://"+host)
		}
	}
	for name, edit := range map[string]func(*http.Request){
		"tailscale serve":  header("Tailscale-User-Login", "ana@ejemplo.com"),
		"cloudflare":       header("CF-Connecting-IP", "203.0.113.7"),
		"nginx o caddy":    header("X-Forwarded-For", "203.0.113.7"),
		"vacía delante":    func(r *http.Request) { r.Header["X-Forwarded-For"] = []string{"", "203.0.113.7"} },
		"vía sin decir":    func(r *http.Request) { r.Header["Via"] = []string{""} },
		"se hace local":    header("X-Forwarded-For", "127.0.0.1"),
		"túnel sin rastro": host("192.168.1.20:8420"),
		"puerto cambiado":  host("127.0.0.1:1"),
		"sin puerto":       host("localhost"),
	} {
		h := setup(t, "")
		h.admin()
		c := &client{h: h}
		if offersSignup(c, edit) {
			t.Errorf("%s: la pantalla de entrada lo ofrece", name)
		}
		for _, path := range []string{"/api/register", "/api/register/code", "/api/register/google", "/api/register/google/finish"} {
			if r := c.request("POST", path, creds("ana", password), edit); r.status != 403 || !strings.Contains(r.body, "api.signup_closed") {
				t.Errorf("%s, %s: %d %s", name, path, r.status, r.body)
			}
		}
		// Visto uno, tampoco se cree a quien parece local: el siguiente puede venir por el mismo sitio sin señales.
		if r := c.do("POST", "/api/register", creds("ana", password)); r.status != 403 || offersSignup(c, nil) {
			t.Errorf("%s, después sin señales: %d %s", name, r.status, r.body)
		}
		// Quien ya tiene cuenta entra igual.
		if r := c.request("POST", "/api/login", creds("admin", password), edit); r.status != 200 {
			t.Errorf("%s, entrar: %d %s", name, r.status, r.body)
		}
		h.openSignup()
		if r := c.request("POST", "/api/register", creds("ana", password), edit); r.status != 201 || !offersSignup(c, edit) {
			t.Errorf("%s, abierto: %d %s", name, r.status, r.body)
		}
	}
}

// Con un proxy declarado no se cree a nadie: el de nginx cambia el Host por el de aquí y no añade nada.
func TestSignupIsClosedBehindADeclaredProxy(t *testing.T) {
	for name, set := range map[string]func(*Server){
		"--public-url":  func(s *Server) { s.PublicURL = &url.URL{Scheme: "https", Host: "juegos.ejemplo.com"} },
		"--trust-proxy": func(s *Server) { s.TrustProxy = true },
	} {
		h := setup(t, "")
		h.admin()
		set(h.api)
		if ok, err := h.api.signupAllowed(localRequest(h)); ok || err != nil {
			t.Errorf("%s: %v %v", name, ok, err)
		}
	}
	h := setup(t, "")
	r := localRequest(h)
	r.RemoteAddr = "192.168.1.30:50000" // la red, sin nada en medio
	h.admin()
	if ok, err := h.api.signupAllowed(r); ok || err != nil {
		t.Errorf("la red: %v %v", ok, err)
	}
	if h.api.relayed.Load() {
		t.Error("alguien de la red no es un proxy de este equipo")
	}
}

func localRequest(h *harness) *http.Request {
	r, err := http.NewRequest("POST", h.server.URL+"/api/register", nil)
	if err != nil {
		h.t.Fatal(err)
	}
	r.RemoteAddr = "127.0.0.1:50000"
	return r
}

// Desde el propio equipo se sigue entrando sin código, y abrirlo fuera pide la contraseña de la dueña.
func TestSignupSwitch(t *testing.T) {
	h := setup(t, "")
	c := &client{h: h}
	if !offersSignup(c, nil) {
		t.Error("sin cuentas, la primera se crea")
	}
	adm := h.admin()
	if !offersSignup(c, nil) {
		t.Error("desde el equipo se puede crear una cuenta")
	}
	c.want(201, "POST", "/api/register", creds("ana", password))
	c.want(403, "PUT", "/api/settings/security", `{"totp_required_roles":[],"signup_open":true}`)

	open := func() bool {
		return strings.Contains(adm.want(200, "GET", "/api/settings/security", "").body, `"signup_open":true`)
	}
	if open() {
		t.Error("viene cerrado")
	}
	if r := adm.do("PUT", "/api/settings/security", `{"totp_required_roles":[],"signup_open":true}`); r.status == 200 || open() {
		t.Errorf("se abrió sin contraseña: %d %s", r.status, r.body)
	}
	adm.want(200, "PUT", "/api/settings/security", body(m{"totp_required_roles": []string{}, "signup_open": true, "admin_password": password}))
	adm.want(200, "PUT", "/api/settings/security", `{"totp_required_roles":[]}`) // sin decirlo, se queda como está
	if !open() {
		t.Error("no se abrió")
	}
	if audit := adm.want(200, "GET", "/api/audit", "").body; !strings.Contains(audit, "crear cuentas desde fuera del equipo: sí") {
		t.Error(audit)
	}
	adm.want(200, "PUT", "/api/settings/security", `{"totp_required_roles":[],"signup_open":false}`) // cerrar no la pide
	if open() {
		t.Error("no se cerró")
	}
}

// Sin cuentas todavía, la primera solo se crea desde este equipo (o por túnel SSH en el mismo puerto),
// nunca desde la red ni detrás de un proxy, tampoco con Google.
func TestFirstAccountOnlyAtHome(t *testing.T) {
	header := func(key, value string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set(key, value) }
	}
	host := func(host string) func(*http.Request) {
		return func(r *http.Request) {
			r.Host = host
			r.Header.Set("Origin", "http://"+host)
		}
	}
	for name, edit := range map[string]func(*http.Request){
		"tailscale serve": header("Tailscale-User-Login", "ana@ejemplo.com"),
		"cloudflare":      header("CF-Connecting-IP", "203.0.113.7"),
		"nginx o caddy":   header("X-Forwarded-For", "203.0.113.7"),
		"red local":       host("192.168.1.20:8420"),
		"puerto cambiado": host("127.0.0.1:1"),
	} {
		h := setup(t, "")
		h.openSignup() // incluso si existiera el ajuste, la primera cuenta solo desde el equipo
		c := &client{h: h}
		if offersSignup(c, edit) {
			t.Errorf("%s: ofrece el alta inicial desde fuera", name)
		}
		for _, path := range []string{"/api/setup", "/api/register/google", "/api/register/google/finish"} {
			if r := c.request("POST", path, creds("admin", password), edit); r.status != 403 || !strings.Contains(r.body, "api.setup_local") {
				t.Errorf("%s, %s: %d %s", name, path, r.status, r.body)
			}
		}
		if has, err := h.api.Store.HasUsers(ctx); err != nil || has {
			t.Fatalf("%s creó una cuenta: %v %v", name, has, err)
		}
	}

	// Con --public-url o --trust-proxy tampoco se crea la primera cuenta por la web.
	for name, set := range map[string]func(*Server){
		"--public-url":  func(s *Server) { s.PublicURL = &url.URL{Scheme: "https", Host: "juegos.ejemplo.com"} },
		"--trust-proxy": func(s *Server) { s.TrustProxy = true },
	} {
		h := setup(t, "")
		set(h.api)
		c := &client{h: h}
		if offersSignup(c, nil) {
			t.Errorf("%s: ofrece el alta inicial", name)
		}
		for _, path := range []string{"/api/setup", "/api/register/google", "/api/register/google/finish"} {
			if r := c.do("POST", path, creds("admin", password)); r.status != 403 || !strings.Contains(r.body, "api.setup_local") {
				t.Errorf("%s, %s: %d %s", name, path, r.status, r.body)
			}
		}
	}

	// Desde el propio equipo (y por túnel SSH al mismo puerto) sí funciona.
	h := setup(t, "")
	c := &client{h: h}
	if !offersSignup(c, nil) {
		t.Fatal("en local debe ofrecer crear la primera cuenta")
	}
	c.want(201, "POST", "/api/setup", creds("admin", password))
}
