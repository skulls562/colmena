package google

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var testCred = Credential{ClientID: "123-abc.apps.googleusercontent.com", ClientSecret: "GOCSPX-secreto_1"}

var testKey, otherKey = newKey(), newKey()

func newKey() *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return k
}

type fake struct {
	status      int
	body        string
	form        map[string]string
	kids        []string
	certLoads   int
	redirected  bool
	redirectAll bool
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/elsewhere":
		f.redirected = true
	case f.redirectAll:
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	case r.URL.Path == "/certs":
		f.certLoads++
		keys := []map[string]string{}
		for _, kid := range f.kids {
			keys = append(keys, map[string]string{
				"kid": kid, "kty": "RSA", "alg": "RS256",
				"n": b64(testKey.N.Bytes()), "e": b64(big.NewInt(int64(testKey.E)).Bytes()),
			})
		}
		w.Header().Set("Cache-Control", "public, max-age=3600, must-revalidate")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	default:
		_ = r.ParseForm()
		f.form = map[string]string{}
		for k := range r.PostForm {
			f.form[k] = r.PostForm.Get(k)
		}
		if f.status != 0 {
			w.WriteHeader(f.status)
		}
		_, _ = w.Write([]byte(f.body))
	}
}

func setup(t *testing.T) (*Client, *fake) {
	t.Helper()
	f := &fake{kids: []string{"k1"}}
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	c := New()
	c.HTTP, c.DeviceURL, c.TokenURL, c.CertsURL = s.Client(), s.URL+"/device", s.URL+"/token", s.URL+"/certs"
	return c, f
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func sign(t *testing.T, key *rsa.PrivateKey, header, claims map[string]any) string {
	t.Helper()
	h, _ := json.Marshal(header)
	p, _ := json.Marshal(claims)
	input := b64(h) + "." + b64(p)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + b64(sig)
}

func goodClaims() map[string]any {
	return map[string]any{
		"iss": "https://accounts.google.com", "aud": testCred.ClientID, "sub": "42", "email": "a@b.co",
		"email_verified": true, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	}
}

func rs256(kid string) map[string]any { return map[string]any{"alg": "RS256", "kid": kid} }

func TestRequestCode(t *testing.T) {
	c, f := setup(t)
	f.body = `{"device_code":"dev-secreto","user_code":"ABCD-EFGH","verification_url":"https://www.google.com/device","expires_in":1800,"interval":5}`
	d, err := c.RequestCode(context.Background(), testCred, false)
	if err != nil || d.UserCode != "ABCD-EFGH" || d.Interval != 5*time.Second || d.ExpiresIn != 30*time.Minute {
		t.Fatalf("%+v %v", d, err)
	}
	if f.form["scope"] != ScopeSignIn || f.form["client_id"] != testCred.ClientID || f.form["client_secret"] != "" {
		t.Fatal(f.form)
	}
	if out, _ := json.Marshal(d); strings.Contains(string(out), "dev-secreto") {
		t.Fatal("device_code serializado")
	}
	if _, err = c.RequestCode(context.Background(), testCred, true); err != nil || f.form["scope"] != ScopeSignIn+" "+ScopeDrive {
		t.Fatal(f.form, err)
	}
	for _, bad := range []string{"http://www.google.com/device", "https://google.com.evil.test/device", "https://www.google.com/device?x=1", ""} {
		f.body = fmt.Sprintf(`{"device_code":"d","user_code":"u","verification_url":%q}`, bad)
		if _, err := c.RequestCode(context.Background(), testCred, false); !errors.Is(err, ErrVerificationURL) {
			t.Fatal(bad, err)
		}
	}
	f.status, f.body = 403, `{"error_code":"rate_limit_exceeded"}`
	var api *APIError
	if _, err := c.RequestCode(context.Background(), testCred, false); !errors.As(err, &api) || api.Code != "rate_limit_exceeded" {
		t.Fatal(err)
	}
}

func TestPollAndRefresh(t *testing.T) {
	c, f := setup(t)
	ctx := context.Background()
	for code, want := range map[string]error{
		"authorization_pending": ErrPending, "slow_down": ErrSlowDown, "access_denied": ErrDenied,
		"expired_token": ErrExpired, "invalid_grant": ErrExpired,
	} {
		// El estado HTTP no decide nada: manda el campo «error».
		f.status, f.body = 400, `{"error":"`+code+`"}`
		if _, err := c.Poll(ctx, testCred, "dev-secreto"); !errors.Is(err, want) {
			t.Fatal(code, err)
		}
	}
	f.status, f.body = 401, `{"error":"invalid_client","error_description":"GOCSPX-secreto_1 dev-secreto"}`
	_, err := c.Poll(ctx, testCred, "dev-secreto")
	if err == nil || strings.Contains(err.Error(), "secreto") {
		t.Fatal(err)
	}
	f.status, f.body = 200, `{"access_token":"acc-secreto","refresh_token":"ref-secreto","id_token":"id-secreto","expires_in":3599,"scope":"openid `+ScopeDrive+`"}`
	tk, err := c.Poll(ctx, testCred, "dev-secreto")
	if err != nil || tk.Access != "acc-secreto" || tk.Refresh != "ref-secreto" || !tk.HasDrive() {
		t.Fatal(err)
	}
	if f.form["grant_type"] != "urn:ietf:params:oauth:grant-type:device_code" || f.form["client_secret"] != testCred.ClientSecret {
		t.Fatal(f.form)
	}
	if out, _ := json.Marshal(tk); strings.Contains(string(out), "secreto") {
		t.Fatal("tokens serializados")
	}
	if _, err := c.Refresh(ctx, testCred, "ref-secreto"); err != nil || f.form["grant_type"] != "refresh_token" || f.form["refresh_token"] != "ref-secreto" {
		t.Fatal(f.form, err)
	}
	f.status, f.body = 400, `{"error":"invalid_grant"}`
	if _, err := c.Refresh(ctx, testCred, "ref-secreto"); !errors.Is(err, ErrInvalidGrant) {
		t.Fatal(err)
	}
}

func TestNoRedirectsNorHugeBodies(t *testing.T) {
	c, f := setup(t)
	f.redirectAll = true
	if _, err := c.Poll(context.Background(), testCred, "d"); err == nil || f.redirected {
		t.Fatal(err, f.redirected)
	}
	f.redirectAll = false
	f.body = `{"access_token":"` + strings.Repeat("a", maxBody) + `"}`
	if _, err := c.Refresh(context.Background(), testCred, "r"); err == nil {
		t.Fatal("aceptó una respuesta enorme")
	}
}

func TestVerifyIDToken(t *testing.T) {
	c, _ := setup(t)
	ctx := context.Background()
	id, err := c.VerifyIDToken(ctx, testCred.ClientID, sign(t, testKey, rs256("k1"), goodClaims()))
	if err != nil || id.Subject != "42" || id.Email != "a@b.co" {
		t.Fatal(id, err)
	}
	with := func(k string, v any) map[string]any {
		m := goodClaims()
		m[k] = v
		return m
	}
	payload, _ := json.Marshal(goodClaims())
	none := b64([]byte(`{"alg":"none","kid":"k1"}`)) + "." + b64(payload) + "."
	hsInput := b64([]byte(`{"alg":"HS256","kid":"k1"}`)) + "." + b64(payload)
	mac := hmac.New(sha256.New, testKey.N.Bytes())
	mac.Write([]byte(hsInput))
	for name, tc := range map[string]struct {
		token string
		want  error
	}{
		"alg none":     {none, ErrIDToken},
		"HS256":        {hsInput + "." + b64(mac.Sum(nil)), ErrIDToken},
		"firma ajena":  {sign(t, otherKey, rs256("k1"), goodClaims()), ErrIDToken},
		"aud":          {sign(t, testKey, rs256("k1"), with("aud", "otro")), ErrIDToken},
		"iss":          {sign(t, testKey, rs256("k1"), with("iss", "https://accounts.google.com.evil.test")), ErrIDToken},
		"sub":          {sign(t, testKey, rs256("k1"), with("sub", "")), ErrIDToken},
		"email":        {sign(t, testKey, rs256("k1"), with("email_verified", false)), ErrIDToken},
		"email vacío":  {sign(t, testKey, rs256("k1"), with("email", "")), ErrIDToken},
		"caducado":     {sign(t, testKey, rs256("k1"), with("exp", time.Now().Add(-10*time.Minute).Unix())), ErrClock},
		"iat futuro":   {sign(t, testKey, rs256("k1"), with("iat", time.Now().Add(10*time.Minute).Unix())), ErrClock},
		"nbf futuro":   {sign(t, testKey, rs256("k1"), with("nbf", time.Now().Add(10*time.Minute).Unix())), ErrClock},
		"nbf enorme":   {sign(t, testKey, rs256("k1"), with("nbf", 1e30)), ErrIDToken},
		"exp enorme":   {sign(t, testKey, rs256("k1"), with("exp", 1e30)), ErrIDToken},
		"exp negativo": {sign(t, testKey, rs256("k1"), with("exp", -1)), ErrIDToken},
		"sin exp":      {sign(t, testKey, rs256("k1"), with("exp", nil)), ErrIDToken},
		"no es un jwt": {"a.b", ErrIDToken},
	} {
		if _, err := c.VerifyIDToken(ctx, testCred.ClientID, tc.token); !errors.Is(err, tc.want) {
			t.Error(name, err)
		}
	}
	// Dentro del margen de 5 minutos vale.
	if _, err := c.VerifyIDToken(ctx, testCred.ClientID, sign(t, testKey, rs256("k1"), with("exp", time.Now().Add(-4*time.Minute).Unix()))); err != nil {
		t.Fatal(err)
	}
}

func TestKeysCache(t *testing.T) {
	c, f := setup(t)
	now := time.Now()
	c.Now = func() time.Time { return now }
	verify := func(kid string) error {
		_, err := c.VerifyIDToken(context.Background(), testCred.ClientID, sign(t, testKey, rs256(kid), goodClaims()))
		return err
	}
	step := func(kid string, ok bool, loads int) {
		t.Helper()
		if err := verify(kid); (err == nil) != ok || f.certLoads != loads {
			t.Fatal(kid, err, f.certLoads)
		}
	}
	step("k1", true, 1)
	step("k1", true, 1)
	step("k2", false, 2) // kid nuevo: una recarga
	f.kids = []string{"k1", "k2"}
	step("k2", false, 2) // y no otra hasta pasados 5 minutos
	now = now.Add(forcedReload)
	step("k2", true, 3)
	now = now.Add(2 * time.Hour) // caducó la caché
	c.Now = func() time.Time { return now }
	_ = verify("k1")
	if f.certLoads != 4 {
		t.Fatal(f.certLoads)
	}
}

func TestCredential(t *testing.T) {
	if testCred.Validate() != nil {
		t.Fatal("buena rechazada")
	}
	for _, c := range []Credential{
		{}, {testCred.ClientID, ""}, {"abc.apps.googleusercontent.com", "s"},
		{testCred.ClientID + "\n", "s"}, {testCred.ClientID, "con espacio"},
	} {
		if c.Validate() == nil {
			t.Error("aceptada", c.ClientID)
		}
	}
	if builtin() != (Credential{}) || builtinDesktop() != (Credential{}) {
		t.Fatal("las pruebas no llevan credencial")
	}
	clientID, clientSecret = testCred.ClientID, testCred.ClientSecret
	desktopClientID, desktopClientSecret = testCred.ClientID, "con espacio"
	defer func() { clientID, clientSecret, desktopClientID, desktopClientSecret = "", "", "", "" }()
	if c := New(); c.Builtin != testCred || c.Desktop != (Credential{}) {
		t.Fatal(c.Builtin.ClientID, c.Desktop.ClientID)
	}
}

func TestLoadKeysRejectsWrongUseAndAlg(t *testing.T) {
	for name, entry := range map[string]map[string]string{
		"use enc":   {"kid": "k1", "kty": "RSA", "use": "enc", "alg": "RS256", "n": b64(testKey.N.Bytes()), "e": b64(big.NewInt(int64(testKey.E)).Bytes())},
		"alg RS384": {"kid": "k1", "kty": "RSA", "use": "sig", "alg": "RS384", "n": b64(testKey.N.Bytes()), "e": b64(big.NewInt(int64(testKey.E)).Bytes())},
		"e par":     {"kid": "k1", "kty": "RSA", "use": "sig", "alg": "RS256", "n": b64(testKey.N.Bytes()), "e": b64([]byte{4})},
	} {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{entry}})
			}))
			t.Cleanup(s.Close)
			c := New()
			c.HTTP, c.CertsURL = s.Client(), s.URL
			if _, err := c.VerifyIDToken(context.Background(), testCred.ClientID, sign(t, testKey, rs256("k1"), goodClaims())); err == nil {
				t.Fatalf("aceptó clave JWKS inválida (%s)", name)
			}
		})
	}
}
