package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

func body(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

type m = map[string]any

func (c *client) upload(path string, named map[string]string) reply {
	c.h.t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	for name, content := range named {
		w, _ := form.CreateFormFile("file", name)
		_, _ = w.Write([]byte(content))
	}
	form.Close()
	return c.request("POST", path, buf.String(), func(r *http.Request) { r.Header.Set("Content-Type", form.FormDataContentType()) })
}

// finish espera a que termine la tarea de una respuesta 202.
func (c *client) finish(instance string, r reply) task.Task {
	c.h.t.Helper()
	if r.status != http.StatusAccepted {
		c.h.t.Fatalf("%d %s", r.status, r.body)
	}
	var t task.Task
	r.into(c.h.t, &t)
	for deadline := time.Now().Add(patience); ; time.Sleep(10 * time.Millisecond) {
		c.want(200, "GET", "/api/instances/"+instance+"/tasks/"+t.ID, "").into(c.h.t, &t)
		if t.Finished() {
			return t
		}
		if time.Now().After(deadline) {
			c.h.t.Fatalf("la tarea no termina: %+v", t)
		}
	}
}

func TestFilesFlow(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	base := "/api/instances/" + id
	op, view := h.editor(adm, "opera"), h.member(adm, "mira", store.RoleViewer)

	op.want(201, "POST", base+"/files/mkdir", `{"path":"mods"}`)
	if r := op.upload(base+"/files/upload?path=mods", map[string]string{"a.jar": "contenido", "ñu.txt": "hola"}); r.status != 201 || !strings.Contains(r.body, `"mods/ñu.txt"`) {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if r := op.upload(base+"/files/upload?path=mods", map[string]string{"a.jar": "x"}); r.status != 409 {
		t.Errorf("reemplazó sin permiso: %d", r.status)
	}
	if r := op.upload(base+"/files/upload?path=mods&overwrite=true", map[string]string{"a.jar": "nuevo"}); r.status != 201 {
		t.Errorf("%d %s", r.status, r.body)
	}
	var list files.Listing
	view.want(200, "GET", base+"/files?path=mods", "").into(t, &list)
	if len(list.Entries) != 2 || list.Entries[0].Name != "a.jar" {
		t.Errorf("%+v", list)
	}
	var text struct {
		Content, SHA256 string
		Redacted        bool
	}
	op.want(200, "GET", base+"/files/content?path=mods/a.jar", "").into(t, &text)
	op.want(200, "PUT", base+"/files/content", body(m{"path": "mods/a.jar", "content": "dos\n", "sha256": text.SHA256}))
	if r := op.want(409, "PUT", base+"/files/content", body(m{"path": "mods/a.jar", "content": "tres", "sha256": text.SHA256})); r.code() != "conflict" {
		t.Error(r.body)
	}
	op.want(400, "PUT", base+"/files/content", `{"path":"x"}`)
	op.want(200, "PUT", base+"/files/content", body(m{"path": "grande.txt", "content": strings.Repeat("a", 1<<20)}))
	op.want(413, "PUT", base+"/files/content", body(m{"path": "grande.txt", "content": strings.Repeat("a", maxContentBody)}))
	op.want(200, "POST", base+"/files/move", `{"from":"mods/a.jar","to":"mods/b.jar"}`)

	for _, x := range []struct{ path, body string }{
		{"/files/copy", `{"from":"mods","to":"mods2"}`}, {"/files/compress", `{"paths":["mods"],"to":"mods.zip"}`}, {"/files/extract", `{"path":"mods.zip","to":"salida"}`},
	} {
		if done := op.finish(id, op.do("POST", base+x.path, x.body)); done.Status != task.Done || done.User != "opera" {
			t.Errorf("%s: %+v", x.path, done)
		}
	}
	if r := op.want(200, "GET", base+"/files/content?path=salida/mods/b.jar", ""); !strings.Contains(r.body, `"dos\n"`) {
		t.Error(r.body)
	}
	if failed := op.finish(id, op.do("POST", base+"/files/extract", `{"path":"mods/b.jar"}`)); failed.Status != task.Failed || failed.Error == "" {
		t.Errorf("%+v", failed)
	}

	var gone files.TrashEntry
	op.want(200, "DELETE", base+"/files?path=mods", "").into(t, &gone)
	op.want(404, "GET", base+"/files?path=mods", "")
	if r := view.want(200, "GET", base+"/trash", ""); !strings.Contains(r.body, `"deleted_by":"opera"`) {
		t.Error(r.body)
	}
	op.want(200, "POST", base+"/trash/"+gone.ID+"/restore", "")
	op.want(200, "DELETE", base+"/files?path=mods", "")
	if done := adm.finish(id, adm.do("DELETE", base+"/trash", "")); done.Status != task.Done {
		t.Errorf("%+v", done)
	}
	if r := adm.want(200, "GET", base+"/trash", ""); strings.TrimSpace(r.body) != "[]" {
		t.Error(r.body)
	}
	adm.want(404, "GET", base+"/tasks/nada", "")
	adm.want(404, "POST", base+"/tasks/nada/cancel", "")
	adm.want(200, "GET", base+"/tasks", "")

	audit := adm.want(200, "GET", "/api/audit?limit=500", "").body
	for _, want := range []string{"file.mkdir", "file.upload", "file.write", "file.move", "file.copy", "file.compress", "file.extract", "file.extract.end", "file.delete", "file.restore", "file.empty_trash"} {
		if !strings.Contains(audit, `"`+want+`"`) {
			t.Errorf("la auditoría no tiene %s", want)
		}
	}
}

func TestUploadRejects(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	id := c.instance()
	up := "/api/instances/" + id + "/files/upload"
	for path, want := range map[string]int{up + "?path=../fuera": 400, up + "?path=" + url.QueryEscape(`C:\Windows`): 400, up + "?path=.colmena": 400, "/api/instances/noexiste00/files/upload": 404} {
		if r := c.upload(path, map[string]string{"a": "x"}); r.status != want {
			t.Errorf("%s = %d %s", path, r.status, r.body)
		}
	}
	for _, name := range []string{"NUL", "a?b", "..", "a."} {
		if r := c.upload(up, map[string]string{name: "x"}); r.status != 400 {
			t.Errorf("%q = %d %s", name, r.status, r.body)
		}
	}
	if r := c.upload(up, map[string]string{"grande": strings.Repeat("a", 5<<20)}); r.status != 413 || r.code() != "too_large" {
		t.Errorf("enorme: %d %s", r.status, r.body)
	}
	if r := c.upload(up, nil); r.status != 400 {
		t.Errorf("vacío: %d", r.status)
	}
	if r := c.do("POST", up, "{}"); r.status != 415 {
		t.Errorf("JSON: %d", r.status)
	}
	cut := func(body string) reply {
		return c.request("POST", up, body, func(r *http.Request) { r.Header.Set("Content-Type", "multipart/form-data; boundary=x") })
	}
	if r := cut("--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a\"\r\n\r\ncorta"); r.status != 400 {
		t.Errorf("cortado: %d %s", r.status, r.body)
	}
	if r := cut("--x\r\nContent-Disposition: form-data; name=\"otro\"\r\n\r\nx\r\n--x--\r\n"); r.status != 400 {
		t.Errorf("campo raro: %d", r.status)
	}
	c.want(404, "GET", "/api/instances/"+id+"/files/content?path=a", "")
}

func TestDownloadsAreAttachments(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	id := c.instance()
	base := "/api/instances/" + id
	c.want(200, "PUT", base+"/files/content", body(m{"path": "web/ñ.html", "content": "<script>alert(1)</script>"}))
	r := c.want(200, "GET", base+"/files/download?path="+url.QueryEscape("web/ñ.html"), "")
	if r.header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(r.header.Get("Content-Disposition"), "attachment") ||
		!strings.Contains(r.header.Get("Content-Security-Policy"), "sandbox") || r.header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("%v", r.header)
	}
	part := c.request("GET", base+"/files/download?path="+url.QueryEscape("web/ñ.html"), "", func(r *http.Request) { r.Header.Set("Range", "bytes=0-7") })
	if part.status != 206 || part.body != "<script>" {
		t.Errorf("%d %q", part.status, part.body)
	}
	folder := c.want(200, "GET", base+"/files/download?path=web", "")
	zr, err := zip.NewReader(strings.NewReader(folder.body), int64(len(folder.body)))
	if err != nil || len(zr.File) != 1 || zr.File[0].Name != "ñ.html" || !strings.Contains(folder.header.Get("Content-Disposition"), "web.zip") {
		t.Errorf("%v %v", err, folder.header)
	}
	if all := c.want(200, "GET", base+"/files/download", ""); !strings.Contains(all.header.Get("Content-Disposition"), "Mundo.zip") || strings.Contains(all.body, ".colmena") {
		t.Errorf("%v", all.header)
	}
	if head := c.request("HEAD", base+"/files/download?path=web", "", nil); head.status != 200 {
		t.Errorf("HEAD = %d", head.status)
	}
	c.want(404, "GET", base+"/files/download?path=nada", "")
	c.want(400, "GET", base+"/files/download?path=../../colmena.db", "")
}

// TestViewersNeverSeeSecrets: el juego escribe sus claves en sus archivos.
func TestViewersNeverSeeSecrets(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance() // lleva token=supersecreto
	base := "/api/instances/" + id
	adm.want(200, "PUT", base+"/files/content", body(m{"path": "config/rcon.txt", "content": "clave=supersecreto"}))
	view := h.member(adm, "mira", store.RoleViewer)
	// Los juegos y sus plugins guardan claves en archivos que no se pueden adivinar: un viewer no lee ninguno.
	for _, path := range []string{"config/rcon.txt", "plugins/DiscordSRV/config.yml", "logs/latest.log"} {
		if r := view.want(403, "GET", base+"/files/content?path="+path, ""); strings.Contains(r.body, "supersecreto") {
			t.Errorf("%s: %s", path, r.body)
		}
	}
	for _, path := range []string{"config/rcon.txt", "config", "."} {
		view.want(403, "GET", base+"/files/download?path="+path, "")
	}
	if r := h.member(adm, "opera", store.RoleOperator).want(200, "GET", base+"/files/content?path=config/rcon.txt", ""); !strings.Contains(r.body, "supersecreto") {
		t.Error("un operador necesita editar el archivo de verdad")
	}
	adm.want(200, "PATCH", base, `{"variables":{"token":null}}`)
	view.want(200, "GET", base+"/files/download?path=config/rcon.txt", "")
	view.want(200, "GET", base+"/files/content?path=config/rcon.txt", "") // sin claves posibles, la lectura vuelve
	// ... pero sin las direcciones de los jugadores, que un viewer no ve.
	const joined = "Ana[/203.0.113.7:51234] logged in"
	adm.want(200, "PUT", base+"/files/content", body(m{"path": "logs/latest.log", "content": joined}))
	if r := view.want(200, "GET", base+"/files/content?path=logs/latest.log", ""); strings.Contains(r.body, "203.0.113.7") || !strings.Contains(r.body, "[ip]") {
		t.Error(r.body)
	}
	if r := adm.want(200, "GET", base+"/files/content?path=logs/latest.log", ""); !strings.Contains(r.body, "203.0.113.7") {
		t.Error(r.body)
	}
}

func TestFetch(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	path := "/api/instances/" + id + "/files/fetch"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/falta":
			w.WriteHeader(404)
		case "/enorme":
			w.Header().Set("Content-Length", "99999999999")
		case "/sin-fin":
			for r.Context().Err() == nil {
				if _, err := w.Write(make([]byte, 1<<20)); err != nil {
					return
				}
			}
		case "/corta":
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte("poco"))
		default:
			_, _ = w.Write([]byte("abc"))
		}
	}))
	defer srv.Close()
	_, port, _ := strings.Cut(strings.TrimPrefix(srv.URL, "http://"), ":")

	op := h.editor(adm, "opera")
	for _, bad := range []string{srv.URL, "http://[::1]:" + port, "http://10.0.0.1/", "file:///etc/passwd", "ftp://a.example/x", "http://u:p@a.example/"} {
		if r := op.want(400, "POST", path, body(m{"url": bad, "to": "x"})); !strings.Contains(r.body, `"field":"url"`) {
			t.Errorf("%s: %s", bad, r.body)
		}
	}
	op.want(400, "POST", path, body(m{"url": "https://a.example/x", "to": "x", "sha256": "zz"}))
	// El nombre pasa la revisión del texto y se detiene al conectar.
	if got := op.finish(id, op.do("POST", path, body(m{"url": "http://localhost:" + port + "/clavesecreta?token=clavesecreta", "to": "x"}))); got.Status != task.Failed || !strings.Contains(got.Error, "no está permitida") {
		t.Errorf("%+v", got)
	}
	op.want(403, "POST", path, body(m{"url": srv.URL, "to": "x", "allow_private": true}))

	const abc = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	get := func(p string, extra m) task.Task {
		in := m{"url": srv.URL + p, "to": "bajado/x.bin", "allow_private": true}
		for k, v := range extra {
			in[k] = v
		}
		return adm.finish(id, adm.do("POST", path, body(in)))
	}
	if got := get("/ok?token=clavesecreta", m{"sha256": abc}); got.Status != task.Done || got.Done != 3 {
		t.Errorf("%+v", got)
	}
	for p, extra := range map[string]m{"/ok": nil, "/falta": nil, "/enorme": nil, "/sin-fin": {"overwrite": true}, "/corta": {"overwrite": true}, "/hash": {"overwrite": true, "sha256": strings.Repeat("0", 64)}} {
		if got := get(p, extra); got.Status != task.Failed || got.Error == errInternal.Message {
			t.Errorf("%s: %+v", p, got)
		}
	}
	if r := adm.want(200, "GET", "/api/instances/"+id+"/files/content?path=bajado/x.bin", ""); !strings.Contains(r.body, `"abc"`) {
		t.Errorf("una descarga fallida cambió el archivo: %s", r.body)
	}
	audit := adm.want(200, "GET", "/api/audit?limit=500", "").body
	if !strings.Contains(audit, "file.fetch") || strings.Contains(audit, "clavesecreta") || strings.Contains(h.log.String(), "clavesecreta") {
		t.Error("la dirección completa quedó registrada")
	}
}

func TestTasksCanBeWatchedAndCanceled(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	id := c.instance()
	inst, _ := h.api.Manager.Get(id)
	big := filepath.Join(inst.Dir(), "grande.bin")
	if err := os.WriteFile(big, bytes.Repeat([]byte("datos que tardan un poco "), 4<<20), 0o640); err != nil {
		t.Fatal(err)
	}
	conn := c.dialConsole(id)
	r := c.want(202, "POST", "/api/instances/"+id+"/files/compress", `{"paths":["grande.bin"],"to":"g.tar.gz"}`)
	c.want(409, "POST", "/api/instances/"+id+"/files/copy", `{"from":"grande.bin","to":"otro"}`)
	c.want(409, "DELETE", "/api/instances/"+id, "")
	var running task.Task
	r.into(t, &running)
	c.want(204, "POST", "/api/instances/"+id+"/tasks/"+running.ID+"/cancel", "")
	limit, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	for {
		_, data, err := conn.Read(limit)
		if err != nil {
			t.Fatal(err)
		}
		var e struct {
			Type string
			Task task.Task
		}
		_ = json.Unmarshal(data, &e)
		if e.Type == "task" && e.Task.ID == running.ID && e.Task.Finished() {
			if e.Task.Status != task.Canceled {
				t.Errorf("%+v", e.Task)
			}
			break
		}
	}
	c.want(404, "GET", "/api/instances/"+id+"/files/content?path=g.tar.gz", "")
	c.want(409, "POST", "/api/instances/"+id+"/tasks/"+running.ID+"/cancel", "")
}

func (c *client) dialConsole(id string) *websocket.Conn {
	c.h.t.Helper()
	header := http.Header{"Origin": {c.h.server.URL}, "Cookie": {cookieName + "=" + c.cookie}}
	conn, _, err := websocket.Dial(ctx, c.h.server.URL+"/api/instances/"+id+"/console", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		c.h.t.Fatal(err)
	}
	c.h.t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

// TestSlowTransfersOutliveServerTimeouts: los plazos del servidor protegen de clientes parados,
// pero no deben cortar una subida o una bajada que avanza despacio.
func TestSlowTransfersOutliveServerTimeouts(t *testing.T) {
	h := setup(t, "")
	h.server.Close()
	h.server = httptest.NewUnstartedServer(h.api)
	h.server.Config.ReadTimeout, h.server.Config.WriteTimeout = 300*time.Millisecond, 300*time.Millisecond
	h.server.Start()
	c := h.admin()
	id := c.instance()
	r, w := io.Pipe()
	form := multipart.NewWriter(w)
	go func() {
		part, _ := form.CreateFormFile("file", "lento.txt")
		for range 5 {
			_, _ = part.Write([]byte("trozo "))
			time.Sleep(150 * time.Millisecond)
		}
		_ = form.Close()
		_ = w.Close()
	}()
	req, _ := http.NewRequest("POST", h.server.URL+"/api/instances/"+id+"/files/upload", r)
	req.Header.Set("Origin", h.server.URL)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Cookie", cookieName+"="+c.cookie)
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Errorf("subida lenta = %d", resp.StatusCode)
	}
	if r := c.want(200, "GET", "/api/instances/"+id+"/files/content?path=lento.txt", ""); !strings.Contains(r.body, strings.Repeat("trozo ", 5)) {
		t.Error(r.body)
	}
}

func TestCancelTaskEnforcesTaskRole(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	op := h.member(adm, "opera", store.RoleOperator)
	ed := h.editor(adm, "edita")

	startBlocking := func(kind string) task.Task {
		t.Helper()
		tk, err := h.api.Tasks.Start(task.Spec{
			Instance: id, Kind: kind, User: "admin",
			Run: func(ctx context.Context, _ *task.Progress) error {
				<-ctx.Done()
				return ctx.Err()
			},
		})
		if err != nil {
			t.Fatalf("iniciar tarea %s: %v", kind, err)
		}
		return tk
	}
	cancelURL := func(taskID string) string { return "/api/instances/" + id + "/tasks/" + taskID + "/cancel" }

	for _, kind := range []string{"backup_restore", taskMove, "file.empty_trash", "world.reset", "world.upload", "minecraft.update", "minecraft.update.revert", "minecraft.staging", "modpack.install", "minecraft.plan"} {
		tk := startBlocking(kind)
		op.want(403, "POST", cancelURL(tk.ID), "")
		ed.want(403, "POST", cancelURL(tk.ID), "")
		adm.want(204, "POST", cancelURL(tk.ID), "")
		_ = h.api.Tasks.Wait(ctx, id, tk.ID)
	}

	tk := startBlocking("file.copy")
	op.want(403, "POST", cancelURL(tk.ID), "")
	ed.want(204, "POST", cancelURL(tk.ID), "")
	_ = h.api.Tasks.Wait(ctx, id, tk.ID)

	tk = startBlocking("backup")
	op.want(204, "POST", cancelURL(tk.ID), "")
	_ = h.api.Tasks.Wait(ctx, id, tk.ID)
}
