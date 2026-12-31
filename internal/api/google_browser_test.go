package api

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/google"
	"github.com/skulls562/colmena/internal/store"
)

const (
	desktopID     = "456-def.apps.googleusercontent.com"
	desktopSecret = "GOCSPX-escritorio_1"
)

// picker prepara un Google simulado que además tiene el cliente de escritorio.
func picker(t *testing.T) (*harness, *client, *fakeGoogle) {
	t.Helper()
	h := setup(t, "")
	admin := h.admin()
	f := newFakeGoogle(t, h, admin)
	// Con credencial propia no se usa la de escritorio incluida: aquí hace de incluida la misma.
	admin.want(200, "DELETE", "/api/settings/google", body(m{"admin_password": password}))
	useBuiltins(h)
	return h, admin, f
}

func useBuiltins(h *harness) {
	g := h.api.Auth.Google
	g.Builtin = google.Credential{ClientID: googleID, ClientSecret: googleSecret}
	g.Desktop = google.Credential{ClientID: desktopID, ClientSecret: desktopSecret}
	g.AuthURL = "https://accounts.google.test/auth"
}

// local es un navegador de este mismo equipo: entra por 127.0.0.1 y sin proxy.
func (h *harness) local() *browser { return &browser{h: h, jar: map[string]string{}} }

func (b *browser) startPicker(path, payload string) googleStartView {
	b.h.t.Helper()
	r := b.do("POST", path, payload)
	if r.status != 200 {
		b.h.t.Fatalf("%s = %d %s", path, r.status, r.body)
	}
	var v googleStartView
	r.into(b.h.t, &v)
	if v.URL == "" || v.UserCode != "" {
		b.h.t.Fatalf("se esperaba el selector de cuentas: %s", r.body)
	}
	return v
}

// open abre una dirección de Colmena como una navegación, sin seguir redirecciones.
func (b *browser) open(path string, edit ...func(*http.Request)) reply {
	b.h.t.Helper()
	r := (&client{h: b.h}).request("GET", path, "", func(req *http.Request) {
		req.Header.Del("Origin")
		for name, value := range b.jar {
			req.AddCookie(&http.Cookie{Name: name, Value: value})
		}
		for _, e := range edit {
			e(req)
		}
	})
	for _, c := range (&http.Response{Header: r.header}).Cookies() {
		if c.MaxAge >= 0 {
			b.jar[c.Name] = c.Value
		}
	}
	return r
}

// toGoogle pasa por Colmena hasta la dirección de Google y devuelve sus parámetros.
func (b *browser) toGoogle(f *fakeGoogle, start googleStartView) url.Values {
	b.h.t.Helper()
	r := b.open(start.URL)
	to, err := url.Parse(r.header.Get("Location"))
	if r.status != http.StatusSeeOther || err != nil || to.Host != "accounts.google.test" {
		b.h.t.Fatalf("go = %d %s %s", r.status, r.header.Get("Location"), r.body)
	}
	q := to.Query()
	f.mu.Lock()
	f.challenge, f.redirect = q.Get("code_challenge"), q.Get("redirect_uri")
	f.mu.Unlock()
	return q
}

func (b *browser) callback(q url.Values, extra string) reply {
	b.h.t.Helper()
	return b.open("/api/google/callback?state=" + url.QueryEscape(q.Get("state")) + "&" + extra)
}

// approvePicker hace todo el viaje aprobando con la cuenta de Google sub.
func (b *browser) approvePicker(f *fakeGoogle, start googleStartView, sub string) reply {
	b.h.t.Helper()
	q := b.toGoogle(f, start)
	f.mu.Lock()
	f.browserSub = sub
	f.mu.Unlock()
	return b.callback(q, "code=codigo-secreto")
}

func TestGooglePickerSignsIn(t *testing.T) {
	h, _, f := picker(t)
	h.link("admin", "sub-jefa")
	health := h.local().do("GET", "/api/health", "").body
	if !strings.Contains(health, `"google":true`) || !strings.Contains(health, `"google_picker":true`) {
		t.Fatal(health)
	}
	b := h.local()
	start := b.startPicker("/api/login/google", "")
	q := b.toGoogle(f, start)
	if q.Get("prompt") != "select_account" || q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" || q.Get("state") == "" ||
		q.Get("client_id") != desktopID || q.Get("redirect_uri") != h.server.URL+"/api/google/callback" || q.Get("access_type") != "" ||
		strings.Contains(q.Get("scope"), "drive") {
		t.Fatal(q)
	}
	f.browserSub = "sub-jefa"
	if r := b.callback(q, "code=codigo-secreto"); r.status != http.StatusSeeOther || r.header.Get("Location") != "/login?google=back" {
		t.Fatalf("callback = %d %s %s", r.status, r.header.Get("Location"), r.body)
	}
	// La primera vez en un navegador sigue pidiendo la contraseña: la protección no cambia.
	v := b.step(200, "/api/login/google/poll", "")
	if v.Status != "need" || len(v.Need) != 1 || v.Need[0] != "password" || b.signedIn() {
		t.Fatalf("%+v", v)
	}
	if v = b.step(200, "/api/login/google/finish", body(m{"password": password})); v.Status != "done" || !b.signedIn() {
		t.Fatalf("%+v", v)
	}
	if strings.Contains(h.log.String(), "codigo-secreto") {
		t.Error("el código de Google quedó en el registro")
	}
}

// link vincula directamente en la base.
func (h *harness) link(name, sub string) {
	h.t.Helper()
	err := h.api.Store.LinkGoogle(ctx, store.GoogleAccount{UserID: h.account(name).ID, Subject: sub, Email: sub + "@ejemplo.com", DriveState: store.DriveOff})
	if err != nil {
		h.t.Fatal(err)
	}
}

func TestGooglePickerNeverCreatesAccountsFromSignIn(t *testing.T) {
	h, admin, f := picker(t)
	b := h.local()
	b.approvePicker(f, b.startPicker("/api/login/google", ""), "sub-nadie")
	if v := b.step(200, "/api/login/google/poll", ""); v.Status != "unlinked" || len(h.users(admin)) != 1 {
		t.Fatalf("%+v", v)
	}
}

func TestGooglePickerOnlyOnThisComputer(t *testing.T) {
	lan := "192.168.1.20:8420"
	for name, edit := range map[string]func(port string) func(*http.Request){
		"detrás de un proxy": func(string) func(*http.Request) { return from("10.0.0.9") },
		"proxy sin X-Forwarded-For": func(string) func(*http.Request) {
			return func(r *http.Request) { r.Header.Set("Forwarded", "for=10.0.0.9") }
		},
		"Tailscale Serve": func(string) func(*http.Request) {
			return func(r *http.Request) { r.Header.Set("Tailscale-User-Login", "ana@ejemplo.com") }
		},
		"Cloudflare Tunnel": func(string) func(*http.Request) {
			return func(r *http.Request) { r.Header.Set("CF-Connecting-IP", "203.0.113.1") }
		},
		"otro puerto en loopback": func(string) func(*http.Request) {
			return func(r *http.Request) { r.Host = "127.0.0.1:9999"; r.Header.Set("Origin", "http://127.0.0.1:9999") }
		},
		"IPv4 en IPv6": func(port string) func(*http.Request) {
			return func(r *http.Request) {
				r.Host = "[::ffff:127.0.0.1]:" + port
				r.Header.Set("Origin", "http://[::ffff:127.0.0.1]:"+port)
			}
		},
		"nombre de la red": func(string) func(*http.Request) {
			return func(r *http.Request) { r.Host = lan; r.Header.Set("Origin", "http://"+lan) }
		},
		"otro Origin": func(string) func(*http.Request) {
			return func(r *http.Request) { r.Header.Del("Origin"); r.Header.Set("Origin", "http://"+lan); r.Host = lan }
		},
	} {
		h, _, _ := picker(t)
		_, port, _ := strings.Cut(strings.TrimPrefix(h.server.URL, "http://"), ":")
		r := (&client{h: h}).request("POST", "/api/login/google", "", edit(port))
		if r.status != 200 || !strings.Contains(r.body, `"user_code"`) || strings.Contains(r.body, `"url"`) {
			t.Errorf("%s = %d %s", name, r.status, r.body)
		}
		r = (&client{h: h}).request("GET", "/api/health", "", edit(port))
		if !strings.Contains(r.body, `"google_picker":false`) {
			t.Errorf("%s = %s", name, r.body)
		}
	}
	// Un puerto que no es numérico se rechaza ya en Host (421).
	h, _, _ := picker(t)
	for _, bad := range []string{"127.0.0.1:abc", "127.0.0.1:8420;x", "localhost:08420", "127.0.0.1:99999"} {
		r := (&client{h: h}).request("GET", "/api/health", "", func(r *http.Request) { r.Host = bad })
		if r.status != http.StatusMisdirectedRequest {
			t.Errorf("Host %q = %d %s", bad, r.status, r.body)
		}
	}
}

func TestGoogleCallbackIsBoundAndSingleUse(t *testing.T) {
	h, _, f := picker(t)
	h.link("admin", "sub-jefa")
	b, other := h.local(), h.local()
	start := b.startPicker("/api/login/google", "")

	// El paso hacia Google solo lo da el navegador que lo pidió, desde aquí y sin venir de otra web.
	if r := other.open(start.URL); r.header.Get("Location") != "/login?google=invalid" {
		t.Fatalf("otro navegador: %d %s", r.status, r.header.Get("Location"))
	}
	_, port, _ := strings.Cut(strings.TrimPrefix(h.server.URL, "http://"), ":")
	for _, edit := range []func(*http.Request){
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Mode", "no-cors") },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Dest", "image") },
		func(r *http.Request) { r.Host = "localhost:" + port }, // empezó en 127.0.0.1
		from("10.0.0.9"),
	} {
		if r := b.open(start.URL, edit); r.header.Get("Location") != "/login?google=invalid" {
			t.Fatalf("go: %d %s", r.status, r.header.Get("Location"))
		}
	}
	q := b.toGoogle(f, start)
	if r := b.open(start.URL); r.header.Get("Location") != "/login?google=invalid" {
		t.Fatal("el paso se usó dos veces")
	}
	f.browserSub = "sub-jefa"
	invalid := func(name string, r reply) {
		t.Helper()
		if r.header.Get("Location") != "/login?google=invalid" || f.exchanged != "" {
			t.Fatalf("%s: %d %s", name, r.status, r.header.Get("Location"))
		}
		if v := b.step(200, "/api/login/google/poll", ""); v.Status != "pending" {
			t.Fatalf("%s dejó el intento en %+v", name, v)
		}
	}
	invalid("sin cookie", other.callback(q, "code=codigo-secreto"))
	other.jar["colmena_google_cb"] = "inventada"
	invalid("cookie ajena", other.callback(q, "code=codigo-secreto"))
	invalid("state ajeno", b.open("/api/google/callback?state=otro&code=codigo-secreto"))
	invalid("otro host", b.open("/api/google/callback?state="+url.QueryEscape(q.Get("state"))+"&code=codigo-secreto", func(r *http.Request) { r.Host = "localhost:" + port }))
	invalid("subrecurso", b.open("/api/google/callback?state="+url.QueryEscape(q.Get("state"))+"&code=codigo-secreto", func(r *http.Request) { r.Header.Set("Sec-Fetch-Dest", "image") }))

	if r := b.callback(q, "code=codigo-secreto"); r.header.Get("Location") != "/login?google=back" || !strings.Contains(r.header.Get("Set-Cookie"), "Max-Age=0") {
		t.Fatal(r.header.Get("Location"), r.header.Get("Set-Cookie"))
	}
	f.exchanged = ""
	if r := b.callback(q, "code=codigo-secreto"); r.header.Get("Location") != "/login?google=invalid" || f.exchanged != "" {
		t.Fatal("el callback se usó dos veces")
	}
}

func TestGooglePickerDeniedAndExpired(t *testing.T) {
	h, _, f := picker(t)
	b := h.local()
	q := b.toGoogle(f, b.startPicker("/api/login/google", ""))
	b.callback(q, "error=access_denied")
	if v := b.step(200, "/api/login/google/poll", ""); v.Status != "denied" {
		t.Fatalf("%+v", v)
	}
	q = b.toGoogle(f, b.startPicker("/api/login/google", ""))
	for range 60 { // 6 minutos
		f.wait()
	}
	if r := b.callback(q, "code=codigo-secreto"); r.header.Get("Location") != "/login?google=invalid" || f.exchanged != "" {
		t.Fatal("valió un intento caducado")
	}
}

// La aplicación de Windows abre el navegador del sistema, que no tiene la cookie del intento.
func TestGooglePickerFromTheApp(t *testing.T) {
	h, _, f := picker(t)
	h.link("admin", "sub-jefa")
	window, system := h.local(), h.local()
	start := window.startPicker("/api/login/google", body(m{"app": true}))
	r := system.approvePicker(f, start, "sub-jefa")
	if r.status != 200 || !strings.Contains(r.header.Get("Content-Type"), "text/html") || !strings.Contains(r.body, "Colmena") || system.signedIn() {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if v := window.step(200, "/api/login/google/finish", body(m{"password": password})); v.Status != "done" || !window.signedIn() {
		t.Fatalf("%+v", v)
	}
}

func TestFirstAccountWithGoogle(t *testing.T) {
	h := setup(t, "")
	f := newFakeGoogleAlone(t, h)
	h.api.TrustProxy = false
	useBuiltins(h)
	b := h.local()
	start := b.startPicker("/api/register/google", body(m{"drive": true}))
	q := b.toGoogle(f, start)
	if !strings.Contains(q.Get("scope"), google.ScopeDrive) || q.Get("access_type") != "offline" || q.Get("prompt") != "consent select_account" {
		t.Fatal(q)
	}
	f.browserSub, f.scope = "sub-primera", "openid email profile "+google.ScopeDrive
	if r := b.callback(q, "code=codigo-secreto"); r.header.Get("Location") != "/setup?google=back" {
		t.Fatal(r.header.Get("Location"))
	}
	if v := b.step(200, "/api/register/google/poll", ""); v.Status != "need" || v.Email != "sub-primera@ejemplo.com" {
		t.Fatalf("%+v", v)
	}
	v := b.step(200, "/api/register/google/finish", body(m{"password": password}))
	if v.Status != "done" || v.User == nil || v.User.Role != store.RoleOwner {
		t.Fatalf("%+v", v)
	}
	u := h.account("sub-primera@ejemplo.com")
	if g, err := h.api.Store.GoogleByUser(ctx, u.ID); err != nil || g.DriveState != store.DriveOK {
		t.Fatal("la nube no quedó conectada", g.DriveState, err)
	}
	access, err := h.api.Auth.DriveToken(ctx, u.ID)
	if err != nil || access.Refresh != "renovar-secreto" || f.refreshedBy != desktopID {
		t.Fatal("el permiso de Drive se renueva con otro cliente", f.refreshedBy, err)
	}

	// La nube es de cada cuenta: a la segunda también se le pide la suya.
	second := h.local()
	start = second.startPicker("/api/register/google", body(m{"drive": true}))
	q = second.toGoogle(f, start)
	if !strings.Contains(q.Get("scope"), google.ScopeDrive) {
		t.Fatal(q)
	}
	f.browserSub = "sub-segunda"
	second.callback(q, "code=codigo-secreto")
	v = second.step(200, "/api/register/google/finish", body(m{"password": password}))
	if v.Status != "done" || v.User.Role != store.RoleMember {
		t.Fatalf("%+v", v)
	}
	two := h.account("sub-segunda@ejemplo.com")
	if g, err := h.api.Store.GoogleByUser(ctx, two.ID); err != nil || g.DriveState != store.DriveOK {
		t.Fatalf("la segunda no quedó con su Drive: %+v %v", g, err)
	}
	if g, err := h.api.Store.GoogleByUser(ctx, u.ID); err != nil || g.DriveState != store.DriveOK {
		t.Fatalf("la primera perdió el suyo: %+v %v", g, err)
	}
}
