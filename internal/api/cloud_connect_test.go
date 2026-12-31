package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/store"
)

const (
	apiDropboxKey = "abcde12345fghij"
	apiClientID   = "11111111-2222-3333-4444-555555555555"
)

// fakeNubes pone en el lugar de Dropbox y Microsoft un servidor de 127.0.0.1.
func fakeNubes(t *testing.T, h *harness) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(data))
		switch {
		case r.URL.Path == "/account":
			_, _ = io.WriteString(w, `{"email":"ana@example.com"}`)
		case form.Get("grant_type") == "authorization_code" && form.Get("code") != "codigo-bueno-123":
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
		default:
			_, _ = io.WriteString(w, `{"access_token":"acceso-secreto","refresh_token":"renovar-secreto","expires_in":14400,"scope":"account_info.read files.metadata.read files.metadata.write files.content.read files.content.write"}`)
		}
	}))
	t.Cleanup(srv.Close)
	c := h.api.Auth.Cloud
	c.HTTP, c.DropboxTokenURL, c.DropboxAccountURL = srv.Client(), srv.URL+"/token", srv.URL+"/account"
	c.Builtin = map[string]string{}
}

func TestDropboxEndToEnd(t *testing.T) {
	h := setup(t, "")
	fakeNubes(t, h)
	adm := h.admin()
	id := adm.instance()
	adm.want(201, "POST", "/api/instances/"+id+"/files/mkdir", `{"path":"mundo"}`)
	copyID := makeBackup(adm, id)

	// Sin app: la opción dice qué falta.
	if r := adm.want(409, "POST", "/api/cloud/connect/dropbox", proof); !strings.Contains(r.body, "cloud.app_missing") {
		t.Error(r.body)
	}
	if r := adm.want(200, "GET", "/api/cloud", ""); !strings.Contains(r.body, `"dropbox":false`) {
		t.Error(r.body)
	}
	// La dueña pega la suya, confirmando quién es.
	adm.want(400, "PUT", "/api/settings/cloud/dropbox", body(m{"client_id": apiDropboxKey}))
	adm.want(400, "PUT", "/api/settings/cloud/dropbox", body(m{"client_id": "con espacios", "admin_password": password}))
	if r := adm.want(200, "PUT", "/api/settings/cloud/dropbox", body(m{"client_id": apiDropboxKey, "admin_password": password})); !strings.Contains(r.body, `"source":"custom"`) {
		t.Error(r.body)
	}

	// Conectar pide la contraseña.
	adm.want(400, "POST", "/api/cloud/connect/dropbox", "{}")
	var start cloudStartView
	adm.want(200, "POST", "/api/cloud/connect/dropbox", proof).into(t, &start)
	if !strings.Contains(start.URL, "code_challenge=") {
		t.Fatalf("%+v", start)
	}
	if r := adm.want(400, "POST", "/api/cloud/connect/dropbox/finish", `{"code":"codigo-malo-1234"}`); !strings.Contains(r.body, "cloud.paste_code") {
		t.Error(r.body)
	}
	status := adm.want(200, "POST", "/api/cloud/connect/dropbox/finish", `{"code":"codigo-bueno-123"}`).body
	if !strings.Contains(status, `"provider":"dropbox"`) || !strings.Contains(status, `"drive":"ok"`) || !strings.Contains(status, "ana@example.com") {
		t.Fatal(status)
	}

	adm.want(200, "POST", "/api/cloud/key", proof)
	adm.done(id, adm.want(202, "POST", "/api/instances/"+id+"/backups/"+copyID+"/upload", ""))
	var list serverCloudView
	adm.want(200, "GET", "/api/instances/"+id+"/cloud", "").into(t, &list)
	if !list.Ready || list.Sync || len(list.Backups) != 1 {
		t.Fatalf("%+v", list)
	}
	adm.done(id, adm.want(202, "POST", "/api/instances/"+id+"/cloud/"+copyID+"/fetch", ""))
	if r := adm.want(200, "GET", "/api/instances/"+id+"/backups", ""); !strings.Contains(r.body, `"name":"Dropbox `) {
		t.Error(r.body)
	}
	var made cloud.Recovering
	adm.want(202, "POST", "/api/cloud/backups/"+id+"/"+copyID+"/recover", `{"name":"Recuperado"}`).into(t, &made)
	adm.ended(made.Instance, made.Task.ID)

	// Sincronizar se niega y lo dice.
	for _, r := range []reply{
		adm.want(409, "PUT", "/api/instances/"+id+"/sync", ""),
		adm.want(409, "GET", "/api/cloud/servers", ""),
	} {
		if !strings.Contains(r.body, "sync.provider") {
			t.Error(r.body)
		}
	}

	// Ningún token ni la app de nadie quedan a la vista.
	for _, where := range []string{status, adm.audit().body, h.log.String()} {
		if strings.Contains(where, "acceso-secreto") || strings.Contains(where, "renovar-secreto") {
			t.Error("un token quedó a la vista")
		}
	}

	if r := adm.want(200, "DELETE", "/api/cloud/drive", ""); strings.Contains(r.body, "dropbox\",") || !strings.Contains(r.body, `"drive":"off"`) {
		t.Error(r.body)
	}
}

// Un intento abierto antes de sincronizar no conecta otra nube después; y lo de la nube se ve en la auditoría.
func TestCloudLinkRechecksSyncAndIsAudited(t *testing.T) {
	h := setup(t, "")
	fakeNubes(t, h)
	adm := h.admin()
	id := adm.instance()
	adm.want(200, "PUT", "/api/settings/cloud/dropbox", body(m{"client_id": apiDropboxKey, "admin_password": password}))
	adm.want(200, "POST", "/api/cloud/connect/dropbox", proof)
	doc := store.Doc{ID: id, InstanceID: id, Data: []byte("{}"), CreatedAt: time.Now()}
	if err := h.api.Store.PutDoc(ctx, store.SyncServers, doc); err != nil {
		t.Fatal(err)
	}
	if r := adm.want(409, "POST", "/api/cloud/connect/dropbox/finish", `{"code":"codigo-bueno-123"}`); !strings.Contains(r.body, "cloud.sync_on") {
		t.Error(r.body)
	}
	if r := adm.want(200, "GET", "/api/cloud", ""); !strings.Contains(r.body, `"drive":"off"`) {
		t.Error(r.body)
	}
	if err := h.api.Store.DeleteDoc(ctx, store.SyncServers, id); err != nil {
		t.Fatal(err)
	}
	adm.want(200, "POST", "/api/cloud/connect/dropbox", proof)
	adm.want(200, "POST", "/api/cloud/connect/dropbox/finish", `{"code":"codigo-bueno-123"}`)
	audit := adm.audit().body
	for _, action := range []string{"settings.cloud", "cloud.connect.begin", "cloud.connect"} {
		if !strings.Contains(audit, `"action":"`+action+`"`) {
			t.Errorf("falta %s: %s", action, audit)
		}
	}
}

func TestCloudAppsBelongToTheMachineOwner(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	adm.instance()
	op := h.member(adm, "opera", "operator")
	op.want(403, "GET", "/api/settings/cloud/dropbox", "")
	op.want(403, "PUT", "/api/settings/cloud/onedrive", body(m{"client_id": apiClientID, "admin_password": password}))
	adm.want(400, "GET", "/api/settings/cloud/otra", "")
}
