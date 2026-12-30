package api

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/push"
	"github.com/skulls562/colmena/internal/store"
)

// pushService hace de servicio de avisos de Google: apunta la dirección y el tema de cada uno.
type pushService struct {
	mu  sync.Mutex
	got []string
}

func (p *pushService) RoundTrip(r *http.Request) (*http.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// El aviso va cifrado y la cabecera no dice de qué es: se reconoce por el tema.
	p.got = append(p.got, strings.TrimPrefix(r.URL.Path, "/fcm/send/")+" "+r.Header.Get("Topic"))
	w := httptest.NewRecorder()
	w.WriteHeader(http.StatusCreated)
	return w.Result(), nil
}

func (p *pushService) has(device string, k push.Kind, id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	topic := sha256.Sum256([]byte(string(k) + "-" + id))
	return slices.Contains(p.got, device+" "+base64.RawURLEncoding.EncodeToString(topic[:16]))
}

func (p *pushService) all() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.got, ", ")
}

func endpoint(name string) string {
	return `"endpoint":"https://fcm.googleapis.com/fcm/send/` + name + `"`
}

func subscription(t *testing.T, name string) string {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	return fmt.Sprintf(`{%s,"keys":{"p256dh":%q,"auth":%q},"lang":"es"}`, endpoint(name), encode(key.PublicKey().Bytes()), encode(make([]byte, 16)))
}

func (h *harness) devices() (owners []string) {
	h.t.Helper()
	list, err := h.api.Store.PushSubscriptions(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, p := range list {
		u, err := h.api.Store.UserByID(ctx, p.UserID)
		if err != nil {
			h.t.Fatal(err)
		}
		owners = append(owners, u.Username)
	}
	slices.Sort(owners)
	return owners
}

func TestPushSubscription(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	adm.instance()
	mira := h.member(adm, "mira", store.LevelViewer)
	var key struct {
		PublicKey string `json:"public_key"`
	}
	mira.want(200, "GET", "/api/me/push", "").into(t, &key)
	if len(key.PublicKey) != 87 {
		t.Errorf("clave %q", key.PublicKey)
	}
	mira.want(204, "PUT", "/api/me/push", subscription(t, "movil"))
	mira.want(204, "PUT", "/api/me/push", subscription(t, "movil"))
	mira.want(204, "POST", "/api/me/push/test", "{"+endpoint("movil")+"}")
	if !h.pushed.has("movil", "test", "") {
		t.Error(h.pushed.all())
	}
	// Ni se prueba ni se quita el de otra cuenta.
	adm.want(404, "POST", "/api/me/push/test", "{"+endpoint("movil")+"}")
	adm.want(204, "DELETE", "/api/me/push", "{"+endpoint("movil")+"}")
	if got := h.devices(); !slices.Equal(got, []string{"mira"}) {
		t.Error(got)
	}
	for _, bad := range []string{
		`{}`, strings.Replace(subscription(t, "x"), "https://fcm.googleapis.com", "https://127.0.0.1:8420", 1),
		strings.Replace(subscription(t, "x"), "https://fcm.googleapis.com", "https://ejemplo.com", 1), strings.Replace(subscription(t, "x"), `"es"`, `"xx"`, 1),
	} {
		mira.want(400, "PUT", "/api/me/push", bad)
	}
	for range pushTestsPerMinute - 1 {
		mira.want(204, "POST", "/api/me/push/test", "{"+endpoint("movil")+"}")
	}
	if r := mira.want(429, "POST", "/api/me/push/test", "{"+endpoint("movil")+"}"); r.header.Get("Retry-After") == "" {
		t.Error("sin Retry-After")
	}
	// La dirección es lo que hace falta para escribirle: no se enseña a los administradores.
	audit := adm.audit().body
	if strings.Count(audit, "push.enable") != 1 || !strings.Contains(audit, "fcm.googleapis.com") || strings.Contains(audit, "movil") {
		t.Error(audit)
	}
	mira.want(204, "POST", "/api/me/password", `{"password":"`+password+`","new_password":"otra-clave-larga-1"}`)
	if got := h.devices(); len(got) != 0 {
		t.Errorf("tras cambiar la contraseña siguen %v", got)
	}
	mira.want(204, "PUT", "/api/me/push", subscription(t, "movil"))
	mira.want(204, "DELETE", "/api/me/push", "{"+endpoint("movil")+"}")
	if got := h.devices(); len(got) != 0 {
		t.Error(got)
	}
}

func TestPushNotices(t *testing.T) {
	h, adm, id, _, player := gatedServer(t)
	op, mira := h.member(adm, "opera", store.LevelOperator), h.member(adm, "mira", store.LevelViewer)
	adm.want(204, "PUT", "/api/me/push", subscription(t, "jefe"))
	op.want(204, "PUT", "/api/me/push", subscription(t, "op"))
	mira.want(204, "PUT", "/api/me/push", subscription(t, "mira"))
	if _, err := player.Join("Ana"); err != nil {
		t.Fatal(err)
	}
	soon(t, "la petición de entrada", func() bool { return h.pushed.has("op", push.Access, id) && h.pushed.has("mira", push.Access, id) })

	// Con la verificación en dos pasos obligatoria para su rol y sin tenerla, no ve nada: tampoco avisos.
	adm.want(200, "PUT", "/api/settings/security", `{"totp_required_roles":["member"]}`)
	mira.want(403, "GET", "/api/instances/"+id, "")
	h.api.Push.Observe(instance.Event{Instance: id, Kind: instance.EventCrashed})
	h.api.Push.BackupFailed(id)
	soon(t, "la caída y la copia", func() bool { return h.pushed.has("jefe", push.Crash, id) && h.pushed.has("jefe", push.Backup, id) })
	if h.pushed.has("mira", push.Crash, id) || h.pushed.has("mira", push.Backup, id) {
		t.Error(h.pushed.all())
	}
	u, err := h.api.Store.UserByName(ctx, "mira")
	if err != nil {
		t.Fatal(err)
	}
	for k := range noticeRoutes {
		if NoticeAllowed(h.api.Auth)(ctx, u, k, id) == nil {
			t.Errorf("recibiría %s", k)
		}
	}
}
