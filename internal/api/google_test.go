package api

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/google"
	"github.com/skulls562/colmena/internal/store"
)

const (
	googleID     = "123-abc.apps.googleusercontent.com"
	googleSecret = "GOCSPX-secreto_1"
)

// fakeGoogle aprueba los códigos que se le digan y lleva su propio reloj, para no esperar los intervalos.
type fakeGoogle struct {
	t   *testing.T
	key *rsa.PrivateKey

	mu     sync.Mutex
	ahead  time.Duration
	codes  int
	scope  string
	answer map[string]string // device_code → sub aprobado, o el campo error
	// revoked hace que renovar el permiso falle; refreshed cuenta las renovaciones.
	revoked   bool
	refreshed int
	issued    []string
	// Flujo de navegador: lo que llevaba la dirección de Google y con qué cliente se cambió y renovó.
	challenge, redirect, browserSub string
	exchanged, refreshedBy          string
}

// newFakeGoogleAlone no configura nada en el panel: todavía puede no haber ninguna cuenta.
func newFakeGoogleAlone(t *testing.T, h *harness) *fakeGoogle {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeGoogle{t: t, key: key, answer: map[string]string{}}
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	g := h.api.Auth.Google
	g.HTTP, g.DeviceURL, g.TokenURL, g.CertsURL = s.Client(), s.URL+"/device", s.URL+"/token", s.URL+"/certs"
	g.Now = func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return time.Now().Add(f.ahead)
	}
	h.openSignup()
	h.api.TrustProxy = true // cada navegador de la prueba entra desde su dirección
	return f
}

func newFakeGoogle(t *testing.T, h *harness, admin *client) *fakeGoogle {
	t.Helper()
	f := newFakeGoogleAlone(t, h)
	admin.want(200, "PUT", "/api/settings/google", body(m{"client_id": googleID, "client_secret": googleSecret, "admin_password": password}))
	return f
}

func (f *fakeGoogle) wait() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ahead += 6 * time.Second
}

// approve aprueba el último código pedido con la cuenta de Google sub.
func (f *fakeGoogle) approve(sub string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer["device-secreto-"+strconv.Itoa(f.codes)] = sub
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b64 := base64.RawURLEncoding.EncodeToString
	switch r.URL.Path {
	case "/certs":
		_ = json.NewEncoder(w).Encode(m{"keys": []m{{"kid": "k1", "kty": "RSA", "n": b64(f.key.N.Bytes()), "e": b64(big.NewInt(int64(f.key.E)).Bytes())}}})
	case "/device":
		f.codes++
		_ = json.NewEncoder(w).Encode(m{"device_code": "device-secreto-" + strconv.Itoa(f.codes), "user_code": "ABCD-EFGH",
			"verification_url": "https://www.google.com/device", "expires_in": 1800, "interval": 5})
	default:
		if r.PostFormValue("grant_type") == "refresh_token" {
			if f.revoked || r.PostFormValue("refresh_token") != "renovar-secreto" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(m{"error": "invalid_grant"})
				return
			}
			f.refreshed++
			f.refreshedBy = r.PostFormValue("client_id")
			_ = json.NewEncoder(w).Encode(m{"access_token": "acceso-secreto", "expires_in": 3600})
			return
		}
		audience, sub := googleID, f.answer[r.PostFormValue("device_code")]
		if r.PostFormValue("grant_type") == "authorization_code" {
			proof := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
			if r.PostFormValue("code") != "codigo-secreto" || b64(proof[:]) != f.challenge || r.PostFormValue("redirect_uri") != f.redirect ||
				r.PostFormValue("client_id") != desktopID || r.PostFormValue("client_secret") != desktopSecret {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(m{"error": "invalid_grant"})
				return
			}
			f.exchanged, audience, sub = r.PostFormValue("code"), desktopID, f.browserSub
		}
		if sub == "" || sub == "access_denied" {
			w.WriteHeader(http.StatusBadRequest)
			if sub == "" {
				sub = "authorization_pending"
			}
			_ = json.NewEncoder(w).Encode(m{"error": sub})
			return
		}
		header, _ := json.Marshal(m{"alg": "RS256", "kid": "k1"})
		claims, _ := json.Marshal(m{"iss": "https://accounts.google.com", "aud": audience, "sub": sub, "email": sub + "@ejemplo.com",
			"email_verified": true, "iat": time.Now().Add(f.ahead).Unix(), "exp": time.Now().Add(f.ahead + time.Hour).Unix()})
		input := b64(header) + "." + b64(claims)
		digest := sha256.Sum256([]byte(input))
		sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
		if err != nil {
			f.t.Error(err)
		}
		token := input + "." + b64(sig)
		f.issued = append(f.issued, token)
		scope := f.scope
		if scope == "" {
			scope = "openid email profile"
		}
		_ = json.NewEncoder(w).Encode(m{"access_token": "acceso-secreto", "refresh_token": "renovar-secreto", "id_token": token, "scope": scope})
	}
}

// browser es un navegador con todas sus cookies.
type browser struct {
	h    *harness
	ip   string
	jar  map[string]string
	seen strings.Builder
}

var browsers int

func (h *harness) browser() *browser {
	browsers++
	return &browser{h: h, ip: "10.0.0." + strconv.Itoa(browsers%250+1), jar: map[string]string{}}
}

func (b *browser) do(method, path, payload string) reply {
	b.h.t.Helper()
	r := (&client{h: b.h}).request(method, path, payload, func(req *http.Request) {
		if b.ip != "" {
			req.Header.Set("X-Forwarded-For", b.ip)
		}
		for name, value := range b.jar {
			req.AddCookie(&http.Cookie{Name: name, Value: value})
		}
	})
	for _, c := range (&http.Response{Header: r.header}).Cookies() {
		if c.MaxAge < 0 {
			delete(b.jar, c.Name)
		} else {
			b.jar[c.Name] = c.Value
		}
	}
	b.seen.WriteString(r.body)
	return r
}

func (b *browser) step(status int, path, payload string) googleStepView {
	b.h.t.Helper()
	r := b.do("POST", path, payload)
	if r.status != status {
		b.h.t.Fatalf("%s = %d %s; quería %d", path, r.status, r.body, status)
	}
	var v googleStepView
	if status == 200 {
		r.into(b.h.t, &v)
	}
	return v
}

func (b *browser) signedIn() bool { return b.do("GET", "/api/me", "").status == 200 }

// approved empieza a entrar con Google y lo aprueba como sub; devuelve en qué queda.
func (b *browser) approved(f *fakeGoogle, sub string) googleStepView {
	b.h.t.Helper()
	b.step(200, "/api/login/google", "")
	f.approve(sub)
	f.wait()
	return b.step(200, "/api/login/google/poll", "")
}

// link entra con contraseña y vincula sub.
func (b *browser) link(f *fakeGoogle, user, sub string) {
	b.h.t.Helper()
	if r := b.do("POST", "/api/login", creds(user, password)); r.status != 200 {
		b.h.t.Fatal(r.body)
	}
	b.step(200, "/api/me/google", body(m{"password": password}))
	f.approve(sub)
	f.wait()
	if v := b.step(200, "/api/me/google/poll", ""); v.Status != "confirm" || v.Email != sub+"@ejemplo.com" {
		b.h.t.Fatalf("%+v", v)
	}
	b.step(200, "/api/me/google/confirm", "")
}

func TestGoogleSignIn(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	if r := adm.want(200, "GET", "/api/health", ""); !strings.Contains(r.body, `"google":false`) {
		t.Fatal(r.body)
	}
	if r := h.browser().do("POST", "/api/login/google", ""); r.status != 409 {
		t.Fatal(r.status, r.body)
	}
	f := newFakeGoogle(t, h, adm)
	if r := adm.want(200, "GET", "/api/health", ""); !strings.Contains(r.body, `"google":true`) {
		t.Fatal(r.body)
	}
	h.member(adm, "ana", store.LevelViewer)
	mine := h.browser()
	mine.link(f, "ana", "sub-ana")

	// Un navegador desconocido no entra solo con Google: es el ataque de mandar el código a la víctima.
	other := h.browser()
	v := other.approved(f, "sub-ana")
	if v.Status != "need" || len(v.Need) != 1 || v.Need[0] != "password" || v.User != nil || other.signedIn() {
		t.Fatalf("%+v", v)
	}
	if v := other.step(200, "/api/login/google/finish", `{}`); v.Status != "need" || other.signedIn() {
		t.Fatalf("%+v", v)
	}
	other.step(401, "/api/login/google/finish", `{"password":"mala mala mala"}`)
	// Con la cookie de otro navegador no hay nada que terminar.
	h.browser().step(409, "/api/login/google/finish", body(m{"password": password}))
	attempt := other.jar[googleCookie]
	if v := other.step(200, "/api/login/google/finish", body(m{"password": password})); v.Status != "done" || v.User == nil || v.User.Username != "ana" || !other.signedIn() {
		t.Fatalf("%+v", v)
	}
	// Repetido, nada.
	other.jar[googleCookie] = attempt
	other.step(409, "/api/login/google/finish", body(m{"password": password}))

	// Ya conocido, basta con Google; al cambiar la contraseña deja de serlo.
	if v := other.approved(f, "sub-ana"); v.Status != "done" {
		t.Fatalf("%+v", v)
	}
	if r := mine.do("POST", "/api/me/password", body(m{"password": password, "new_password": "otra clave larga"})); r.status != 204 {
		t.Fatal(r.body)
	}
	if v := other.approved(f, "sub-ana"); v.Status != "need" {
		t.Fatalf("%+v", v)
	}
	if v := mine.approved(f, "sub-ana"); v.Status != "done" {
		t.Fatalf("el que la cambió sigue siendo conocido: %+v", v)
	}

	// Sin vincular no hay cuenta nueva.
	stranger := h.browser()
	if v := stranger.approved(f, "sub-nadie"); v.Status != "unlinked" || stranger.signedIn() {
		t.Fatalf("%+v", v)
	}
	var users []userView
	adm.want(200, "GET", "/api/users", "").into(t, &users)
	if len(users) != 2 {
		t.Fatal(len(users))
	}
	// Denegado.
	stranger.step(200, "/api/login/google", "")
	f.approve("access_denied")
	f.wait()
	if v := stranger.step(200, "/api/login/google/poll", ""); v.Status != "denied" {
		t.Fatalf("%+v", v)
	}

	// Ni el device_code ni los tokens aparecen en respuestas, registro o auditoría.
	all := mine.seen.String() + other.seen.String() + stranger.seen.String() + h.log.String() + adm.audit().body
	for _, secret := range append([]string{"device-secreto", "acceso-secreto", "renovar-secreto", googleSecret}, f.issued...) {
		if strings.Contains(all, secret) {
			t.Errorf("aparece %q", secret)
		}
	}
}

func TestGoogleSecondFactorAlwaysAsked(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	h.member(adm, "ana", store.LevelViewer)
	mine := h.browser()
	mine.link(f, "ana", "sub-ana")
	var begin struct{ Secret string }
	mine.do("POST", "/api/me/totp", body(m{"password": password})).into(t, &begin)
	var done struct {
		Codes []string `json:"recovery_codes"`
	}
	mine.do("POST", "/api/me/totp/confirm", body(m{"code": appCode(t, begin.Secret, 0)})).into(t, &done)
	if len(done.Codes) == 0 {
		t.Fatal("sin códigos")
	}
	v := mine.approved(f, "sub-ana")
	if v.Status != "need" || len(v.Need) != 1 || v.Need[0] != "code" {
		t.Fatalf("%+v", v)
	}
	other := h.browser()
	if v := other.approved(f, "sub-ana"); v.Status != "need" || len(v.Need) != 2 {
		t.Fatalf("%+v", v)
	}
	// Con la contraseña pero sin código, tampoco.
	if v := other.step(200, "/api/login/google/finish", body(m{"password": password})); v.Status != "need" {
		t.Fatalf("%+v", v)
	}
	// Cinco fallos matan el intento.
	for range maxGoogleTries {
		other.step(401, "/api/login/google/finish", body(m{"password": password, "code": "zzzzz-zzzzz"}))
	}
	other.step(409, "/api/login/google/finish", body(m{"password": password, "code": done.Codes[0]}))
	if v := mine.step(200, "/api/login/google/finish", body(m{"code": done.Codes[1]})); v.Status != "done" {
		t.Fatalf("%+v", v)
	}
}

const maxGoogleTries = 5

func TestGoogleLinkBelongsToItsSession(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	h.member(adm, "ana", store.LevelViewer)
	h.member(adm, "beto", store.LevelViewer)
	ana, beto := h.browser(), h.browser()
	ana.do("POST", "/api/login", creds("ana", password))
	beto.do("POST", "/api/login", creds("beto", password))
	if r := ana.do("POST", "/api/me/google", `{"password":"mala mala mala"}`); r.status != 400 {
		t.Fatal(r.status, r.body)
	}
	ana.step(200, "/api/me/google", body(m{"password": password}))
	f.approve("sub-ana")
	f.wait()
	// Otra cuenta, u otra sesión de la misma, con la cookie del intento: nada.
	again := h.browser()
	again.do("POST", "/api/login", creds("ana", password))
	for _, thief := range []*browser{beto, again} {
		thief.jar[googleCookie] = ana.jar[googleCookie]
		if v := thief.step(200, "/api/me/google/poll", ""); v.Status != "expired" {
			t.Fatalf("%+v", v)
		}
		thief.step(409, "/api/me/google/confirm", "")
	}
	// Tampoco sirve para entrar.
	if v := again.step(200, "/api/login/google/poll", ""); v.Status != "expired" {
		t.Fatalf("%+v", v)
	}
	if v := ana.step(200, "/api/me/google/poll", ""); v.Status != "confirm" {
		t.Fatalf("%+v", v)
	}
	ana.step(200, "/api/me/google/confirm", "")
	ana.step(409, "/api/me/google/confirm", "")
	// La misma cuenta de Google no vale para otro usuario.
	beto.step(200, "/api/me/google", body(m{"password": password}))
	f.approve("sub-ana")
	f.wait()
	beto.step(200, "/api/me/google/poll", "")
	beto.step(409, "/api/me/google/confirm", "")
	if r := ana.do("DELETE", "/api/me/google", ""); r.status != 204 {
		t.Fatal(r.body)
	}
	if v := ana.approved(f, "sub-ana"); v.Status != "unlinked" {
		t.Fatalf("%+v", v)
	}
}

func TestGoogleDriveNotSavedWithoutRequestOrAdmin(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	// Aunque Google devuelva el scope de Drive de un permiso previo, sin pedir drive no se guarda el token.
	f.mu.Lock()
	f.scope = google.ScopeSignIn + " " + google.ScopeDrive
	f.mu.Unlock()
	b := h.browser()
	b.link(f, "admin", "sub-admin")
	adminUser, err := h.api.Store.UserByName(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.api.Store.GoogleByUser(ctx, adminUser.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DriveState != store.DriveOff || got.SealedRefresh != "" {
		t.Fatalf("guardó Drive sin pedirlo: %+v", got)
	}
}

func TestGoogleCredentialChangeClearsPending(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	f.mu.Lock()
	f.scope = google.ScopeSignIn + " " + google.ScopeDrive
	f.mu.Unlock()
	h.member(adm, "ana", store.LevelViewer)
	mine := h.browser()
	mine.link(f, "ana", "sub-ana")

	// Un login aprobado y un vínculo con Drive a punto de confirmarse.
	other := h.browser()
	if v := other.approved(f, "sub-ana"); v.Status != "need" {
		t.Fatalf("%+v", v)
	}
	admBrowser := h.browser()
	if r := admBrowser.do("POST", "/api/login", creds("admin", password)); r.status != 200 {
		t.Fatal(r.body)
	}
	admBrowser.step(200, "/api/me/google", body(m{"password": password, "drive": true}))
	f.approve("sub-admin")
	f.wait()
	if v := admBrowser.step(200, "/api/me/google/poll", ""); v.Status != "confirm" {
		t.Fatalf("%+v", v)
	}

	// Quitar la credencial invalida los intentos en vuelo.
	adm.want(200, "DELETE", "/api/settings/google", body(m{"admin_password": password}))
	other.step(409, "/api/login/google/finish", body(m{"password": password}))
	if other.signedIn() {
		t.Fatal("entró tras desactivar Google")
	}
	admBrowser.step(409, "/api/me/google/confirm", "")
}

func TestGoogleFinishRaceAndReplacement(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	h.member(adm, "ana", store.LevelViewer)
	mine := h.browser()
	mine.link(f, "ana", "sub-ana")

	// Doce finish simultáneos sobre el mismo intento: solo uno puede abrir sesión.
	other := h.browser()
	if v := other.approved(f, "sub-ana"); v.Status != "need" {
		t.Fatalf("%+v", v)
	}
	attempt := other.jar[googleCookie]
	const workers = 12
	results := make(chan int, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r := (&client{h: h}).request("POST", "/api/login/google/finish", body(m{"password": password}), func(req *http.Request) {
				req.Header.Set("X-Forwarded-For", other.ip)
				req.AddCookie(&http.Cookie{Name: googleCookie, Value: attempt})
			})
			results <- r.status
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	ok, conflict := 0, 0
	for code := range results {
		switch code {
		case 200:
			ok++
		case 409:
			conflict++
		default:
			t.Errorf("estado inesperado en carrera: %d", code)
		}
	}
	if ok != 1 || conflict != workers-1 {
		t.Fatalf("ok=%d conflict=%d; quería 1 y %d", ok, conflict, workers-1)
	}

	// Empezar un intento nuevo invalida el anterior del mismo navegador.
	second := h.browser()
	if v := second.approved(f, "sub-ana"); v.Status != "need" {
		t.Fatalf("%+v", v)
	}
	oldAttempt := second.jar[googleCookie]
	second.step(200, "/api/login/google", "")
	second.jar[googleCookie] = oldAttempt
	second.step(409, "/api/login/google/finish", body(m{"password": password}))
}
