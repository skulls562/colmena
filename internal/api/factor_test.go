package api

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/store"
)

// appCode hace lo que la aplicación del teléfono, sin usar el código que se prueba. ahead
// adelanta pasos: cada código vale una sola vez.
func appCode(t *testing.T, secret string, ahead int64) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha1.New, key)
	_ = binary.Write(mac, binary.BigEndian, time.Now().Unix()/30+ahead)
	sum := mac.Sum(nil)
	at := sum[19] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[at:])&0x7fffffff)%1_000_000)
}

func TestTwoFactorFlow(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	const pass = `"password":"` + password + `"`
	for _, path := range []string{"/api/me", "/api/me/password", "/api/me/totp", "/api/me/totp/confirm", "/api/me/totp/disable", "/api/me/totp/recovery-codes"} {
		method := "POST"
		if path == "/api/me" {
			method = "GET"
		}
		(&client{h: h}).want(401, method, path, "")
	}
	adm.want(409, "PUT", "/api/settings/security", `{"totp_required_roles":["admin"]}`)
	if r := adm.want(400, "POST", "/api/me/totp", `{"password":"mala mala mala"}`); !strings.Contains(r.body, `"field":"password"`) {
		t.Error(r.body)
	}
	var begun struct {
		Secret  string
		Address string `json:"otpauth_url"`
	}
	adm.want(200, "POST", "/api/me/totp", "{"+pass+"}").into(t, &begun)
	if !strings.HasPrefix(begun.Address, "otpauth://totp/Colmena:admin?") {
		t.Error(begun.Address)
	}
	adm.want(400, "POST", "/api/me/totp/confirm", `{"code":"000000"}`)
	var codes struct {
		List []string `json:"recovery_codes"`
	}
	adminSecret := begun.Secret
	first := appCode(t, adminSecret, -1)
	adm.want(200, "POST", "/api/me/totp/confirm", `{"code":"`+first+`"}`).into(t, &codes)
	if len(codes.List) != 10 {
		t.Fatalf("%v", codes)
	}
	if r := adm.want(200, "GET", "/api/me", ""); !strings.Contains(r.body, `"totp":{"enabled":true,"required":false,"recovery_codes_left":10}`) {
		t.Error(r.body)
	}

	adminCodes := append([]string{}, codes.List...)
	in := &client{h: h}
	if r := in.want(401, "POST", "/api/login", creds("admin", password)); r.code() != "totp_required" || r.header.Get("Set-Cookie") != "" {
		t.Errorf("%s", r.body)
	}
	if r := in.want(401, "POST", "/api/login", `{"username":"admin",`+pass+`,"code":"`+first+`"}`); r.code() != "totp_invalid" {
		t.Errorf("repetir un código: %s", r.body)
	}
	in.want(200, "POST", "/api/login", `{"username":"admin",`+pass+`,"code":"`+codes.List[0]+`"}`)

	// Exigirlo a las cuentas que no administran las deja solo con las rutas para activarlo.
	op := h.member(adm, "opera", store.LevelOperator)
	id := adm.instance()
	op.want(200, "GET", "/api/instances", "")
	adm.want(400, "PUT", "/api/settings/security", `{}`)
	adm.want(400, "PUT", "/api/settings/security", `{"totp_required_roles":["dios"]}`)
	if r := adm.want(200, "PUT", "/api/settings/security", `{"totp_required_roles":["admin","member"]}`); !strings.Contains(r.body, `["admin","member"]`) {
		t.Error(r.body)
	}
	for _, path := range []string{"/api/instances", "/api/instances/" + id + "/files", "/api/templates"} {
		if r := op.want(403, "GET", path, ""); r.code() != "totp_setup_required" {
			t.Errorf("%s: %s", path, r.body)
		}
	}
	if r := op.want(200, "GET", "/api/me", ""); !strings.Contains(r.body, `"enabled":false,"required":true`) {
		t.Error(r.body)
	}
	op.want(200, "POST", "/api/me/totp", "{"+pass+"}").into(t, &begun)
	op.want(200, "POST", "/api/me/totp/confirm", `{"code":"`+appCode(t, begun.Secret, 0)+`"}`).into(t, &codes)
	op.want(200, "GET", "/api/instances", "")
	op.want(409, "POST", "/api/me/totp/disable", "{"+pass+`,"code":"`+codes.List[0]+`"}`)

	var users []userView
	adm.want(200, "GET", "/api/users", "").into(t, &users)
	other := users[1]
	if !other.TOTP.Enabled || !other.TOTP.Required {
		t.Errorf("%+v", other)
	}
	op.want(403, "DELETE", "/api/users/"+other.ID+"/totp", "")
	resetPath := "/api/users/" + other.ID + "/totp"
	adm.want(400, "DELETE", resetPath, "{}") // sin la prueba de quien actúa no se toca la cuenta
	if r := adm.want(400, "DELETE", resetPath, `{"admin_password":"mala mala mala"}`); !strings.Contains(r.body, `"field":"admin_password"`) {
		t.Error(r.body)
	}
	if r := adm.want(400, "DELETE", resetPath, `{"admin_`+pass[1:]+`}`); !strings.Contains(r.body, `"field":"admin_code"`) {
		t.Errorf("con 2FA falta el código: %s", r.body)
	}
	if r := adm.want(400, "DELETE", resetPath, `{"admin_`+pass[1:]+`,"admin_code":"000000"}`); !strings.Contains(r.body, `"field":"admin_code"`) {
		t.Errorf("código incorrecto: %s", r.body)
	}
	if r := adm.want(200, "GET", "/api/users", ""); !strings.Contains(r.body, `"enabled":true`) {
		t.Error("un intento fallido no puede quitar el segundo factor")
	}
	adm.want(204, "DELETE", resetPath, `{"admin_`+pass[1:]+`,"admin_code":"`+adminCodes[1]+`"}`) // vale un código de recuperación
	adm.want(409, "DELETE", resetPath, `{"admin_`+pass[1:]+`,"admin_code":"`+adminCodes[2]+`"}`)
	adm.want(404, "DELETE", "/api/users/nadie/totp", "{}")
	op.want(401, "GET", "/api/me", "")

	// Dejar de exigir el segundo factor a un rol es quitar una protección: pide la prueba de quien actúa.
	adm.want(400, "PUT", "/api/settings/security", `{"totp_required_roles":[]}`)
	adm.want(400, "PUT", "/api/settings/security", `{"totp_required_roles":["admin"]}`) // quitarlo solo a las demás también
	if r := adm.want(400, "PUT", "/api/settings/security", `{"totp_required_roles":[],"admin_`+pass[1:]+`}`); !strings.Contains(r.body, `"field":"admin_code"`) {
		t.Errorf("con 2FA falta el código: %s", r.body)
	}
	if r := adm.want(200, "GET", "/api/settings/security", ""); !strings.Contains(r.body, `["admin","member"]`) {
		t.Errorf("un intento sin prueba cambió los roles: %s", r.body)
	}
	adm.want(200, "PUT", "/api/settings/security", `{"totp_required_roles":["admin","member"]}`) // no quita nada: sin prueba
	adm.want(200, "PUT", "/api/settings/security", `{"totp_required_roles":[],"admin_`+pass[1:]+`,"admin_code":"`+adminCodes[5]+`"}`)

	// Hacer administradora a otra cuenta le da el mismo poder que quien actúa: pide contraseña y código.
	otherPath, promote := "/api/users/"+other.ID, `{"role":"admin","admin_`+pass[1:]
	adm.want(400, "PATCH", otherPath, `{"role":"admin"}`)
	for _, code := range []string{"", `,"admin_code":"000000"`, `,"admin_code":"` + adminCodes[1] + `"`} { // el último ya se usó
		if r := adm.want(400, "PATCH", otherPath, promote+code+"}"); r.code() != "invalid_request" || !strings.Contains(r.body, `"field":"admin_code"`) {
			t.Errorf("%q: %s", code, r.body)
		}
	}
	adm.want(200, "PATCH", otherPath, promote+`,"admin_code":"`+appCode(t, adminSecret, 0)+`"}`)
	adm.want(400, "POST", "/api/me/totp/recovery-codes", "{"+pass+"}")
	var renewed struct {
		List []string `json:"recovery_codes"`
	}
	adm.want(200, "POST", "/api/me/totp/recovery-codes", "{"+pass+`,"code":"`+appCode(t, adminSecret, 1)+`"}`).into(t, &renewed)
	adm.want(204, "POST", "/api/me/totp/disable", "{"+pass+`,"code":"`+renewed.List[0]+`"}`)
	in.want(401, "GET", "/api/me", "") // las otras sesiones se cierran

	audit := adm.audit().body
	for _, want := range []string{"totp.begin", "totp.enable", "totp.disable", "totp.codes", "totp.reset", "user.update", "settings.security", "con un código de recuperación", "código de verificación incorrecto"} {
		if !strings.Contains(audit, want) {
			t.Errorf("la auditoría no tiene %s", want)
		}
	}
	for _, secret := range append(append(codes.List, renewed.List...), begun.Secret, adminSecret, password, first) {
		if strings.Contains(audit, secret) || strings.Contains(h.log.String(), secret) {
			t.Errorf("%q quedó registrado", secret)
		}
	}
}

func TestChangeOwnPassword(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	other := &client{h: h}
	other.want(200, "POST", "/api/login", creds("admin", password))
	const next = "otra clave larga"
	if r := c.want(400, "POST", "/api/me/password", body(m{"password": "mala mala mala", "new_password": next})); !strings.Contains(r.body, `"field":"password"`) {
		t.Error(r.body)
	}
	if r := c.want(400, "POST", "/api/me/password", body(m{"password": password, "new_password": "corta"})); !strings.Contains(r.body, `"field":"new_password"`) {
		t.Error(r.body)
	}
	c.want(204, "POST", "/api/me/password", body(m{"password": password, "new_password": next}))
	c.want(200, "GET", "/api/me", "") // recibe una sesión nueva
	other.want(401, "GET", "/api/me", "")
	other.want(401, "POST", "/api/login", creds("admin", password))
	other.want(200, "POST", "/api/login", creds("admin", next))
	if audit := c.audit().body; strings.Count(audit, "password.change") != 3 || strings.Contains(audit, next) {
		t.Error(audit)
	}
}
