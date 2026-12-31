package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/backup"
)

func multipartFile(t *testing.T, data []byte) (string, func(*http.Request)) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	f, err := w.CreateFormFile("file", "s.zip")
	if err != nil {
		t.Fatal(err)
	}
	f.Write(data)
	w.Close()
	return body.String(), func(r *http.Request) { r.Header.Set("Content-Type", w.FormDataContentType()) }
}

func TestExportAndImportAServer(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	ana := h.editor(adm, "ana")

	ana.want(403, "GET", "/api/instances/"+id+"/export", "") // compartido no es dueño
	got := adm.want(200, "GET", "/api/instances/"+id+"/export", "")
	if !strings.HasPrefix(got.body, "PK") || !strings.Contains(got.header.Get("Content-Disposition"), ".colmena.zip") {
		t.Fatalf("%v", got.header)
	}
	body, typ := multipartFile(t, []byte(got.body))
	res := adm.request("POST", "/api/instances/import?accept=true&name=Otra", body, typ)
	if res.status != 202 {
		t.Fatalf("%d %s", res.status, res.body)
	}
	var out backup.Imported
	res.into(t, &out)
	if err := h.api.Tasks.Wait(ctx, out.Instance, out.Task.ID); err != nil {
		t.Fatal(err)
	}
	if list := adm.want(200, "GET", "/api/instances", "").body; !strings.Contains(list, `"Otra"`) {
		t.Error(list)
	}
	body, typ = multipartFile(t, []byte("basura"))
	if res = adm.request("POST", "/api/instances/import", body, typ); res.status != 400 {
		t.Errorf("%d %s", res.status, res.body)
	}
	for server, actions := range map[string][]string{id: {"server.export"}, out.Instance: {"server.import", "server.import_end"}} {
		audit := h.recorded(server)
		for _, action := range actions {
			if !strings.Contains(audit, action) {
				t.Errorf("sin auditoría de %s: %s", action, audit)
			}
		}
	}
	// El tope por cuenta: cada descarga o importación cuenta.
	var last int
	for range transfersPerMinute + 1 {
		last = adm.request("GET", "/api/instances/"+id+"/export", "", nil).status
	}
	if last != 429 {
		t.Errorf("sin tope: %d", last)
	}
}
