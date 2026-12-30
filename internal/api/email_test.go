package api

import (
	"regexp"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/mail"
	"github.com/skulls562/colmena/internal/mail/mailtest"
	"github.com/skulls562/colmena/internal/store"
)

const smtpPassword = "clave-del-smtp"

func smtpBody(port int, extra m) string {
	in := m{"host": "127.0.0.1", "port": port, "security": "starttls", "username": "colmena", "password": smtpPassword,
		"from": "colmena@ejemplo.com", "admin_password": password}
	for k, v := range extra {
		in[k] = v
	}
	return body(in)
}

// mailer pone un SMTP de mentira en el panel.
func mailer(t *testing.T) (*harness, *client, *mailtest.Server) {
	t.Helper()
	h := setup(t, "")
	admin := h.admin()
	s := mailtest.New(t, mailtest.StartTLS)
	h.api.Auth.Mail = mail.Sender{Roots: s.Roots}
	admin.want(200, "PUT", "/api/settings/smtp", smtpBody(s.Port, nil))
	return h, admin, s
}

var sixDigits = regexp.MustCompile(`(?m)^(\d{6})\r?$`)

func lastCode(t *testing.T, s *mailtest.Server, to string) string {
	t.Helper()
	got := s.Messages()
	if len(got) == 0 || got[len(got)-1].To != to {
		t.Fatalf("no llegó el correo a %s: %+v", to, got)
	}
	found := sixDigits.FindStringSubmatch(got[len(got)-1].Data)
	if found == nil {
		t.Fatal(got[len(got)-1].Data)
	}
	return found[1]
}

func wrong(code string) string {
	if code == "000000" {
		return "000001"
	}
	return "000000"
}

func emailBody(name, pass, code string) string {
	in := m{"username": name, "password": pass}
	if code != "" {
		in["code"] = code
	}
	return body(in)
}

func TestWithoutSMTPThereIsNoEmailSignup(t *testing.T) {
	h := setup(t, "")
	// La primera cuenta tampoco: todavía no hay cómo comprobar el correo.
	if r := (&client{h: h}).want(400, "POST", "/api/setup", creds("jefa@ejemplo.com", password)); !strings.Contains(r.body, `"field":"username"`) {
		t.Fatal(r.body)
	}
	h.admin()
	c := &client{h: h}
	if r := c.want(200, "GET", "/api/health", ""); !strings.Contains(r.body, `"email":false`) {
		t.Fatal(r.body)
	}
	for _, path := range []string{"/api/register", "/api/register/code"} {
		if r := c.want(409, "POST", path, creds("ana@ejemplo.com", password)); !strings.Contains(r.body, "mail.off") {
			t.Error(path, r.body)
		}
	}
	c.want(409, "POST", "/api/recover/code", body(m{"username": "ana@ejemplo.com"}))
	(&client{h: h}).want(201, "POST", "/api/register", creds("ana", password))
}

func TestEmailSignupNeedsTheCode(t *testing.T) {
	h, admin, s := mailer(t)
	h.openSignup()
	h.api.TrustProxy = true
	c := &client{h: h}
	if r := c.want(200, "GET", "/api/health", ""); !strings.Contains(r.body, `"email":true`) {
		t.Fatal(r.body)
	}
	try := func(status int, path, payload, ip string) reply {
		t.Helper()
		r := c.request("POST", path, payload, from(ip))
		if r.status != status {
			t.Fatalf("%s = %d %s", path, r.status, r.body)
		}
		return r
	}
	try(400, "/api/register", emailBody("ana@ejemplo.com", password, ""), "10.0.1.1")
	try(400, "/api/register/code", emailBody("ana@ejemplo.com", "corta", ""), "10.0.1.1")
	try(202, "/api/register/code", emailBody("Ana@Ejemplo.com", password, ""), "10.0.1.1")
	code := lastCode(t, s, "ana@ejemplo.com")
	if !s.Messages()[0].Secure {
		t.Fatal("sin cifrar")
	}
	// Cinco fallos queman el código.
	for range 5 {
		try(400, "/api/register", emailBody("ana@ejemplo.com", password, wrong(code)), "10.0.1.1")
	}
	try(400, "/api/register", emailBody("ana@ejemplo.com", password, code), "10.0.1.1")

	try(202, "/api/register/code", emailBody("ana@ejemplo.com", password, ""), "10.0.1.1")
	code = lastCode(t, s, "ana@ejemplo.com")
	try(400, "/api/register", emailBody("otra@ejemplo.com", password, code), "10.0.1.1") // el código es de un correo
	try(201, "/api/register", emailBody("ana@ejemplo.com", password, code), "10.0.1.1")
	// La cuenta propia dice que su correo está comprobado; una sin correo no dice nada.
	if r := c.want(200, "GET", "/api/me", ""); !strings.Contains(r.body, `"email_verified":true`) {
		t.Error(r.body)
	}
	if r := admin.want(200, "GET", "/api/me", ""); strings.Contains(r.body, "email_verified") {
		t.Error(r.body)
	}
	try(409, "/api/register/code", emailBody("ana@ejemplo.com", password, ""), "10.0.1.2")
	// Tres correos por dirección de correo y cuarto de hora, venga de donde venga.
	for i, status := range []int{202, 202, 202, 429} {
		try(status, "/api/register/code", emailBody("beto@ejemplo.com", password, ""), "10.0.2."+string(rune('1'+i)))
	}
	audit := admin.want(200, "GET", "/api/audit", "").body
	if strings.Contains(audit, code) || strings.Contains(h.log.String(), code) {
		t.Error("el código quedó anotado")
	}
}

func TestEmailRecovery(t *testing.T) {
	h, admin, s := mailer(t)
	h.openSignup()
	h.api.TrustProxy = true
	ana := &client{h: h}
	ana.want(202, "POST", "/api/register/code", emailBody("ana@ejemplo.com", password, ""))
	ana.want(201, "POST", "/api/register", emailBody("ana@ejemplo.com", password, lastCode(t, s, "ana@ejemplo.com")))
	// Una cuenta con nombre de correo que nadie comprobó no se recupera por correo: no se sabe de quién es el buzón.
	if _, err := h.api.Auth.Setup(ctx, "x@ejemplo.com", password); err == nil {
		t.Fatal("dos primeras cuentas")
	}
	unverified := h.signupUnverified("sin@ejemplo.com")

	c := &client{h: h}
	ask := func(name, ip string) reply {
		t.Helper()
		return c.request("POST", "/api/recover/code", body(m{"username": name}), from(ip))
	}
	sent := len(s.Messages())
	nobody, plain := ask("nadie@ejemplo.com", "10.0.3.1"), ask(unverified, "10.0.3.2")
	known := ask("ANA@ejemplo.com", "10.0.3.3")
	if nobody.status != 202 || plain.body != nobody.body || known.body != nobody.body || len(s.Messages()) != sent+1 {
		t.Fatalf("%d %s / %s / %s, %d correos", nobody.status, nobody.body, plain.body, known.body, len(s.Messages())-sent)
	}
	code := lastCode(t, s, "ana@ejemplo.com")
	fix := func(status int, name, code, pass string) reply {
		t.Helper()
		r := c.request("POST", "/api/recover", body(m{"username": name, "code": code, "password": pass}), from("10.0.3.4"))
		if r.status != status {
			t.Fatalf("recover = %d %s", r.status, r.body)
		}
		return r
	}
	a := fix(400, "nadie@ejemplo.com", code, "una clave nueva y larga")
	b := fix(400, "ana@ejemplo.com", wrong(code), "una clave nueva y larga")
	if a.body != b.body {
		t.Fatal(a.body, b.body)
	}
	fix(400, "ana@ejemplo.com", code, "corta") // no gasta el código
	fix(204, "ana@ejemplo.com", code, "una clave nueva y larga")
	ana.want(401, "GET", "/api/me", "") // sus sesiones se cierran
	(&client{h: h}).want(200, "POST", "/api/login", creds("ana@ejemplo.com", "una clave nueva y larga"))
	fix(400, "ana@ejemplo.com", code, "otra clave nueva y larga") // un solo uso
	if audit := admin.want(200, "GET", "/api/audit", "").body; !strings.Contains(audit, "password.recover") {
		t.Error(audit)
	}
}

// signupUnverified deja una cuenta con nombre de correo sin comprobar, como las de antes de pedir el código.
func (h *harness) signupUnverified(email string) string {
	h.t.Helper()
	u := h.account("admin")
	u.ID, u.Username, u.Role = "sinverificar", email, store.RoleMember
	if err := h.api.Store.CreateUser(ctx, u); err != nil {
		h.t.Fatal(err)
	}
	return email
}

func TestSMTPSettingsAreTheOwnersAndSealed(t *testing.T) {
	h, admin, s := mailer(t)
	member := &client{h: h}
	member.want(201, "POST", "/api/register", creds("ana", password))
	member.want(403, "GET", "/api/settings/smtp", "")
	member.want(403, "PUT", "/api/settings/smtp", smtpBody(s.Port, nil))
	for _, r := range []reply{admin.want(200, "GET", "/api/settings/smtp", ""), admin.want(200, "PUT", "/api/settings/smtp", smtpBody(s.Port, m{"password": ""}))} {
		if strings.Contains(r.body, smtpPassword) || !strings.Contains(r.body, `"password_set":true`) {
			t.Fatal(r.body)
		}
	}
	sealed, err := h.api.Store.Setting(ctx, "smtp")
	if err != nil || sealed == "" || strings.Contains(sealed, smtpPassword) || strings.Contains(sealed, "127.0.0.1") {
		t.Fatal(sealed, err)
	}
	// Cambiar de servidor sin volver a escribir la contraseña la mandaría a otro sitio.
	admin.want(400, "PUT", "/api/settings/smtp", smtpBody(s.Port, m{"password": "", "host": "correo.ejemplo.com"}))
	admin.want(400, "PUT", "/api/settings/smtp", smtpBody(s.Port, m{"admin_password": "mala clave larga"}))
	admin.want(400, "PUT", "/api/settings/smtp", smtpBody(s.Port, m{"security": "none"}))
	admin.want(200, "DELETE", "/api/settings/smtp", body(m{"admin_password": password}))
	if r := admin.want(200, "GET", "/api/health", ""); !strings.Contains(r.body, `"email":false`) {
		t.Fatal(r.body)
	}
	if strings.Contains(h.log.String(), smtpPassword) || strings.Contains(admin.want(200, "GET", "/api/audit", "").body, smtpPassword) {
		t.Error("la contraseña quedó anotada")
	}
}
