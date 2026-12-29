package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/gate"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/library"
	"github.com/skulls562/colmena/internal/mc/mctest"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/push"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/internal/testgame"
	"github.com/skulls562/colmena/internal/tunnel"
	"github.com/skulls562/colmena/templates"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	testgame.MaybeRun()
	maybeRunFakeInstaller()
	maybeRunFakeJava()
	os.Exit(m.Run())
}

const (
	password = "una clave larga"
	patience = 15 * time.Second
)

var ctx = context.Background()

type harness struct {
	t      *testing.T
	api    *Server
	server *httptest.Server
	cloud  *fakeCloud
	stop   context.CancelFunc
	log    *safeBuffer
	// mc son las fuentes de Minecraft de mentira y javas, los Java que se encuentran.
	mc    *mctest.Fake
	javas []string
	// dir es la carpeta de datos del servidor de prueba.
	dir string
	// pushed son los avisos que se mandaron, a qué dirección.
	pushed *pushService
	// port es el del último servidor de Minecraft creado con paper.
	port int
}

// safeBuffer es un registro que se puede leer mientras el servidor escribe.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func setup(t *testing.T, publicURL string) *harness {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := template.LoadCatalog(templates.FS)
	if err != nil {
		t.Fatal(err)
	}
	iso, err := isolate.New(isolate.Options{Confine: true})
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	var logs safeBuffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := &harness{t: t, log: &logs, mc: mctest.New(t), dir: dir, pushed: &pushService{}}
	installer := install.New(h.mc.Client(), "Colmena/prueba")
	minecraft := server.New(server.Options{
		DataDir: dir, UserAgent: "Colmena/prueba", Installer: installer, Isolator: iso, HTTP: h.mc.Client(),
		JavaHomes: func() []string { return h.javas },
	})
	guard := gate.New(gate.Options{Store: db, Log: log, ListenHost: "127.0.0.1"})
	m, err := instance.NewManager(ctx, instance.Options{
		Doors: Doors(guard), Sleepers: Sleepers(guard),
		Store: db, Catalog: catalog, Isolator: iso, Installer: installer, Log: log, DataDir: dir, Exe: exe,
		SampleEvery: 50 * time.Millisecond, StoreEvery: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	var public *url.URL
	if publicURL != "" {
		public, _ = url.Parse(publicURL)
	}
	accounts, err := auth.New(db, bytes.Repeat([]byte{1}, 32), auth.Params{MemoryKB: 64, Time: 1, Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	shop, err := library.New(ctx, library.Options{DataDir: dir, UserAgent: "Colmena/prueba", Fetcher: installer, Settings: db, Sealer: accounts, HTTP: h.mc.Client()})
	if err != nil {
		t.Fatal(err)
	}
	audit := func(user, action, target, detail string, err error) {
		Audit(db, log, "", user, action, target, detail, err)
	}
	tasks := task.NewRunner(log, m.PublishTask)
	notices := push.New(push.Options{Store: db, Sealer: accounts, Log: log, Name: m.Name, Allowed: NoticeAllowed(accounts), Client: &http.Client{Transport: h.pushed}})
	backups, err := backup.New(backup.Options{Store: db, Manager: m, Tasks: tasks, Log: log, Dir: filepath.Join(dir, "copias"), Audit: audit, Failed: notices.BackupFailed})
	if err != nil {
		t.Fatal(err)
	}
	clouds := &fakeCloud{files: map[string][]byte{}}
	copies, err := cloud.New(cloud.Options{Store: db, Sealer: accounts, Accounts: accounts, Backups: backups, Manager: m,
		Tasks: tasks, Log: log, Dir: filepath.Join(dir, "nube"), Audit: audit, Connect: clouds.connect})
	if err != nil {
		t.Fatal(err)
	}
	h.cloud = clouds
	engine := schedule.New(schedule.Options{Store: db, Sealer: accounts, Log: log, Audit: audit,
		Actions: schedule.Live{Manager: m, Backups: backups, Notifier: schedule.Notifier{Store: db, Sealer: accounts}}})
	m.Observe(func(e instance.Event) { engine.Handle(e); notices.Observe(e) })
	access, err := NewAccess(ctx, guard, m, notices, tunnel.Options{Store: db, Sealer: accounts, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	c, cancel := context.WithCancel(ctx)
	s, err := New(Options{
		Manager: m, Minecraft: minecraft, Library: shop, Auth: accounts, Tasks: tasks, Backups: backups, Cloud: copies, Schedules: engine, MaxUpload: 4 << 20, Access: access, Push: notices,
		Store: db, Catalog: catalog, Log: log, Version: "prueba", PublicURL: public, Context: c,
		UI: fstest.MapFS{
			"index.html":        {Data: []byte("<html><script>\r\nlet a=1\r\n</script><script src=x.js></script></html>")},
			"_app/a.js":         {Data: []byte("x")},
			"carpeta.d/dentro":  {Data: []byte("x")},
			"_app/fuente.woff2": {Data: []byte("x")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.sessionCheck = 100 * time.Millisecond
	h.api, h.server, h.stop = s, httptest.NewServer(s), cancel
	t.Cleanup(func() {
		cancel()
		down, done := context.WithTimeout(ctx, patience)
		defer done()
		engine.Shutdown()
		tasks.Shutdown()
		access.Tunnel.Stop()
		m.Shutdown(down)
		guard.Shutdown(down)
		notices.Shutdown()
		h.server.Close()
		db.Close()
	})
	return h
}

// client es un navegador simulado con su propia cookie.
type client struct {
	h      *harness
	cookie string
}

type reply struct {
	status int
	header http.Header
	body   string
}

func (r reply) into(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(r.body), v); err != nil {
		t.Fatalf("%v en %s", err, r.body)
	}
}

func (r reply) code() string {
	var e struct{ Error apiError }
	_ = json.Unmarshal([]byte(r.body), &e)
	return e.Error.Code
}

func (c *client) request(method, path, body string, edit func(*http.Request)) reply {
	c.h.t.Helper()
	req, err := http.NewRequest(method, c.h.server.URL+path, strings.NewReader(body))
	if err != nil {
		c.h.t.Fatal(err)
	}
	req.Header.Set("Origin", c.h.server.URL)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", cookieName+"="+c.cookie)
	}
	if edit != nil {
		edit(req)
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		c.h.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	for _, ck := range resp.Cookies() {
		if ck.Name == cookieName {
			c.cookie = ck.Value
		}
	}
	return reply{resp.StatusCode, resp.Header, string(data)}
}

func (c *client) do(method, path, body string) reply {
	c.h.t.Helper()
	return c.request(method, path, body, nil)
}

func (c *client) want(status int, method, path, body string) reply {
	c.h.t.Helper()
	r := c.do(method, path, body)
	if r.status != status {
		c.h.t.Fatalf("%s %s = %d %s; quería %d", method, path, r.status, r.body, status)
	}
	return r
}

func creds(user, pass string) string {
	b, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	return string(b)
}

// admin crea el primer administrador y devuelve su sesión.
func (h *harness) admin() *client {
	h.t.Helper()
	c := &client{h: h}
	c.want(201, "POST", "/api/setup", creds("admin", password))
	return c
}

// member crea una cuenta con un rol y entra con ella.
func (h *harness) member(admin *client, name string, role store.Role) *client {
	h.t.Helper()
	proof := ""
	if role.AtLeast(store.RoleOperator) { // un operador o un administrador nuevo piden la contraseña de quien actúa
		proof = `,"admin_password":"` + password + `"`
	}
	admin.want(201, "POST", "/api/users", `{"username":"`+name+`","password":"`+password+`","role":"`+string(role)+`"`+proof+`}`)
	c := &client{h: h}
	c.want(200, "POST", "/api/login", creds(name, password))
	return c
}

// editor crea un operador con el permiso de instalar y cambiar archivos, y entra con él.
func (h *harness) editor(admin *client, name string) *client {
	h.t.Helper()
	admin.want(201, "POST", "/api/users", body(m{"username": name, "password": password, "role": "operator", "can_modify": true, "admin_password": password}))
	c := &client{h: h}
	c.want(200, "POST", "/api/login", creds(name, password))
	return c
}

func (c *client) instance() string {
	c.h.t.Helper()
	var v instance.View
	c.want(201, "POST", "/api/instances", `{"name":"Mundo","template":"testgame","variables":{"bots":0,"token":"supersecreto"}}`).into(c.h.t, &v)
	c.until(v.ID, func(v instance.View) bool { return v.Install.Status == instance.InstallReady })
	return v.ID
}

func (c *client) until(id string, cond func(instance.View) bool) instance.View {
	c.h.t.Helper()
	deadline := time.Now().Add(patience)
	for {
		var v instance.View
		c.want(200, "GET", "/api/instances/"+id, "").into(c.h.t, &v)
		if cond(v) {
			return v
		}
		if time.Now().After(deadline) {
			c.h.t.Fatalf("no llegó: %+v", v)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (c *client) state(id string, s instance.State) instance.View {
	c.h.t.Helper()
	return c.until(id, func(v instance.View) bool { return v.State == s })
}

// areaName es como docs/API.md escribe un área.
func areaName(a area) string {
	switch a {
	case global:
		return "global"
	case filtered:
		return "filtered"
	}
	names := store.Caps(a).Names()
	if len(names) > 1 { // view va incluida en las demás
		names = names[1:]
	}
	if a == inBackups|inFiles {
		return "backups+files"
	}
	return strings.Join(names, "+")
}

func TestDocumentacionCubreTodasLasRutas(t *testing.T) {
	doc, err := os.ReadFile("../../docs/API.md")
	if err != nil {
		t.Fatal(err)
	}
	names := map[access]string{public: "público", anySession: "sesión", viewer: "viewer", operator: "operator", editor: "operator con permiso", admin: "admin"}
	for _, r := range routes {
		found := false
		for line := range strings.Lines(string(doc)) {
			cells := strings.Split(line, "|")
			if len(cells) < 4 {
				continue
			}
			path, _, _ := strings.Cut(strings.Trim(strings.TrimSpace(cells[1]), "`"), "?")
			if path == r.method+" "+r.path {
				found = true
				if !strings.HasPrefix(strings.TrimSpace(cells[2]), names[r.access]) {
					t.Errorf("%s %s: la documentación dice rol %q", r.method, r.path, cells[2])
				}
				if got := strings.TrimSpace(cells[3]); got != areaName(r.area) {
					t.Errorf("%s %s: la documentación dice área %q y es %q", r.method, r.path, got, areaName(r.area))
				}
			}
		}
		if !found {
			t.Errorf("docs/API.md no documenta %s %s", r.method, r.path)
		}
	}
}

func TestEveryRouteEnforcesItsRole(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	people := []struct {
		name  string
		c     *client
		reach access
	}{
		{"nadie", &client{h: h}, public}, {"viewer", h.member(adm, "mira", store.RoleViewer), viewer},
		{"operator", h.member(adm, "opera", store.RoleOperator), operator}, {"operator con permiso", h.editor(adm, "edita"), editor},
	}
	for _, rt := range routes {
		if rt.access == public || rt.access == anySession {
			continue
		}
		path := strings.Replace(rt.path, "{id}", "noexiste00", 1)
		for _, p := range people {
			r := p.c.do(rt.method, path, "")
			switch {
			case p.reach == public && r.status != 401:
				t.Errorf("%s %s sin sesión = %d", rt.method, path, r.status)
			case p.reach != public && p.reach < rt.access && (r.status != 403 || r.code() != "forbidden"):
				t.Errorf("%s %s como %s = %d %s", rt.method, path, p.name, r.status, r.body)
			case p.reach >= rt.access && (r.status == 403 || r.status == 401):
				t.Errorf("%s %s como %s debía permitirse: %d", rt.method, path, p.name, r.status)
			}
		}
	}
	(&client{h: h}).want(401, "POST", "/api/logout", "")
}

// operatorWrites es lo que puede cambiar un operador sin el permiso de archivos. Nada de esto introduce ni
// cambia código que se ejecute: una ruta nueva entra aquí solo si se comprobó.
var operatorWrites = []string{
	"POST /api/instances/{id}/start", "POST /api/instances/{id}/stop", "POST /api/instances/{id}/restart", "POST /api/instances/{id}/kill",
	"POST /api/instances/{id}/sleep", // apaga y deja el puerto atendido
	"POST /api/instances/{id}/tasks/{task}/cancel",
	"POST /api/instances/{id}/backups/{backup}/upload", // sube una copia ya hecha al Drive del administrador
	"POST /api/instances/{id}/backups", "PATCH /api/instances/{id}/backups/{backup}", "POST /api/instances/{id}/backups/{backup}/verify",
	"POST /api/instances/{id}/schedules/{schedule}/run", // solo adelanta lo que programó un administrador
	"PUT /api/instances/{id}/minecraft/properties", "PUT /api/instances/{id}/minecraft/worlds/seed",
	"PUT /api/instances/{id}/minecraft/icon", "DELETE /api/instances/{id}/minecraft/icon", // una imagen que se vuelve a codificar
	"POST /api/instances/{id}/minecraft/restart", "DELETE /api/instances/{id}/minecraft/restart", // con «update», solo un administrador
	"POST /api/instances/{id}/minecraft/invite", "POST /api/instances/{id}/minecraft/performance/profile",
	"POST /api/instances/{id}/minecraft/actions/run", "PUT /api/instances/{id}/minecraft/actions/preferences",
	"POST /api/instances/{id}/minecraft/incidents/{incident}/dismiss",
	"POST /api/instances/{id}/access/requests/{request}/approve", "POST /api/instances/{id}/access/requests/{request}/reject",
	"DELETE /api/instances/{id}/access/allowed/{name}", "DELETE /api/instances/{id}/access/denied/{name}", "POST /api/instances/{id}/access/invites",
}

func TestOperatorsWithoutThePermissionCannotChangeCode(t *testing.T) {
	var got []string
	for _, rt := range routes {
		if rt.access != public && rt.access != anySession && rt.access < editor && rt.method != "GET" {
			got = append(got, rt.method+" "+rt.path)
		}
	}
	// Dos consultas que usan POST por llevar cuerpo.
	want := append([]string{"POST /api/instances/{id}/minecraft/preflight", "POST /api/instances/{id}/minecraft/actions/preview"}, operatorWrites...)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("rutas que cambian algo sin el permiso de archivos:\n%s\nse esperaban:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestModifyPermissionOverTheAPI(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	op := h.member(adm, "opera", store.RoleOperator)
	file := "/api/instances/" + id + "/files/content"
	write := body(m{"path": "a.txt", "content": "x"})
	if r := op.want(403, "PUT", file, write); !strings.Contains(r.body, "administrador") || r.code() != "forbidden" {
		t.Errorf("debe decir a quién pedirlo: %s", r.body)
	}
	op.want(200, "GET", "/api/instances/"+id+"/files?path=.", "")
	var me, target userView
	op.want(200, "GET", "/api/me", "").into(t, &me)
	if me.CanModify || me.ModifyInherited {
		t.Errorf("%+v", me)
	}
	one := "/api/users/" + me.ID
	for _, wrong := range []m{{"can_modify": true}, {"can_modify": true, "admin_password": "mala mala mala"}} {
		if r := adm.want(400, "PATCH", one, body(wrong)); !strings.Contains(r.body, `"field":"admin_password"`) {
			t.Errorf("%v: %s", wrong, r.body)
		}
	}
	op.want(403, "PATCH", one, body(m{"can_modify": true, "admin_password": password}))
	op.want(403, "PUT", file, write)
	adm.want(200, "PATCH", one, body(m{"can_modify": true, "admin_password": password})).into(t, &target)
	if !target.CanModify {
		t.Errorf("%+v", target)
	}
	op.want(200, "PUT", file, write) // con la misma sesión
	adm.want(200, "PATCH", one, body(m{"can_modify": false, "admin_password": password}))
	op.want(403, "PUT", file, write)
	if r := adm.want(400, "POST", "/api/users", body(m{"username": "mira", "password": password, "role": "viewer", "can_modify": true, "admin_password": password})); !strings.Contains(r.body, `"field":"can_modify"`) {
		t.Error(r.body)
	}
	if audit := adm.want(200, "GET", "/api/audit", "").body; !strings.Contains(audit, "con permiso para instalar y cambiar archivos") || !strings.Contains(audit, "sin permiso para instalar y cambiar archivos") {
		t.Error(audit)
	}
}

// Mientras quede algún operador con el permiso heredado de una versión anterior, los administradores lo saben.
func TestInheritedPermissionIsAnnounced(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	if r := adm.want(200, "GET", "/api/me", ""); strings.Contains(r.body, "modify_inherited_users") {
		t.Errorf("nadie lo heredó: %s", r.body)
	}
	if err := h.api.Store.CreateUser(ctx, store.User{ID: "viejo", Username: "viejo", PasswordHash: auth.Hash(password, auth.Params{MemoryKB: 64, Time: 1, Threads: 1}), Role: store.RoleOperator, Modify: true, ModifyInherited: true, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if r := adm.want(200, "GET", "/api/me", ""); !strings.Contains(r.body, `"modify_inherited_users":["viejo"]`) {
		t.Error(r.body)
	}
	old := &client{h: h}
	if r := old.want(200, "POST", "/api/login", creds("viejo", password)); strings.Contains(r.body, "modify_inherited_users") || !strings.Contains(r.body, `"can_modify":true`) {
		t.Error(r.body)
	}
	adm.want(200, "PATCH", "/api/users/viejo", body(m{"can_modify": true, "admin_password": password}))
	if r := adm.want(200, "GET", "/api/me", ""); strings.Contains(r.body, "modify_inherited_users") {
		t.Errorf("ya se revisó: %s", r.body)
	}
	old.want(200, "GET", "/api/instances", "") // confirmar no le echa
}

func TestSetupLoginLogout(t *testing.T) {
	h := setup(t, "")
	c := &client{h: h}
	if r := c.want(200, "GET", "/api/health", ""); !strings.Contains(r.body, `"setup_required":true`) || !strings.Contains(r.body, `"version":"prueba"`) {
		t.Error(r.body)
	}
	if r := c.want(400, "POST", "/api/setup", creds("admin", "corta")); !strings.Contains(r.body, `"field":"password"`) {
		t.Error(r.body)
	}
	r := c.want(201, "POST", "/api/setup", creds("Admin", password))
	set := r.header.Get("Set-Cookie")
	for _, want := range []string{"HttpOnly", "SameSite=Strict", "Path=/", "Max-Age="} {
		if !strings.Contains(set, want) {
			t.Errorf("a la cookie le falta %s: %s", want, set)
		}
	}
	if strings.Contains(r.body, "hash") || strings.Contains(r.body, "argon2") {
		t.Errorf("la respuesta filtra la huella: %s", r.body)
	}
	if r := (&client{h: h}).want(409, "POST", "/api/setup", creds("otro", password)); r.code() != "conflict" {
		t.Error(r.body)
	}
	if r := c.want(200, "GET", "/api/me", ""); !strings.Contains(r.body, `"role":"admin"`) || r.header.Get("Cache-Control") != "no-store" {
		t.Error(r.body)
	}
	old := c.cookie
	if r := c.want(204, "POST", "/api/logout", ""); !strings.Contains(r.header.Get("Set-Cookie"), "Max-Age=0") {
		t.Error("debe borrar la cookie")
	}
	c.cookie = old
	c.want(401, "GET", "/api/me", "")
	other := &client{h: h}
	bad := other.want(401, "POST", "/api/login", creds("admin", "contraseña mala"))
	unknown := other.want(401, "POST", "/api/login", creds("nadie", "contraseña mala"))
	if bad.body != unknown.body {
		t.Error("la respuesta revela si el usuario existe")
	}
	other.want(200, "POST", "/api/login", creds("admin", password))
	other.want(200, "GET", "/api/me", "")
}

// TestWarningIsForAdmins: el aviso del equipo no se enseña sin sesión ni a otros roles.
func TestWarningIsForAdmins(t *testing.T) {
	h := setup(t, "")
	h.api.Warning = "carpeta abierta"
	admin := &client{h: h}
	if strings.Contains(admin.want(200, "GET", "/api/health", "").body, h.api.Warning) {
		t.Error("el aviso se enseña sin sesión")
	}
	const field = `"warning":"carpeta abierta"`
	for _, r := range []reply{
		admin.want(201, "POST", "/api/setup", creds("admin", password)),
		admin.want(200, "POST", "/api/login", creds("admin", password)),
		admin.want(200, "GET", "/api/me", ""),
	} {
		if !strings.Contains(r.body, field) {
			t.Error(r.body)
		}
	}
	admin.want(201, "POST", "/api/users", `{"username":"operador","password":"`+password+`","role":"operator","admin_password":"`+password+`"}`)
	other := &client{h: h}
	other.want(200, "POST", "/api/login", creds("operador", password))
	if r := other.want(200, "GET", "/api/me", ""); strings.Contains(r.body, "warning") {
		t.Error(r.body)
	}
	h.api.Warning = ""
	if r := admin.want(200, "GET", "/api/me", ""); strings.Contains(r.body, "warning") {
		t.Error(r.body)
	}
}

func TestLoginLimit(t *testing.T) {
	h := setup(t, "")
	h.admin()
	c := &client{h: h}
	for range 5 {
		c.want(401, "POST", "/api/login", creds("admin", "contraseña mala"))
	}
	if r := c.want(429, "POST", "/api/login", creds("admin", password)); r.header.Get("Retry-After") == "" || r.code() != "too_many_requests" {
		t.Errorf("%v %s", r.header, r.body)
	}
	entries, err := h.api.Store.Audit(ctx, 100)
	if err != nil || len(entries) != 6 {
		t.Errorf("los intentos bloqueados no deben llenar la auditoría: %d entradas, %v", len(entries), err)
	}
}

// TestSetupOnlyFromThisSite: sin código de configuración, lo que impide que otra web abierta en el navegador cree el
// administrador son el Origin y el Host.
func TestSetupOnlyFromThisSite(t *testing.T) {
	h := setup(t, "")
	c := &client{h: h}
	body := creds("admin", password)
	for _, origin := range []string{"", "null", "http://evil.example"} {
		r := c.request("POST", "/api/setup", body, func(r *http.Request) {
			r.Header.Del("Origin")
			if origin != "" {
				r.Header.Set("Origin", origin)
			}
		})
		if r.status != 403 || r.code() != "bad_origin" {
			t.Errorf("Origin %q = %d %s", origin, r.status, r.body)
		}
	}
	rebound := c.request("POST", "/api/setup", body, func(r *http.Request) { r.Host = "evil.example" })
	if rebound.status != 421 {
		t.Errorf("Host ajeno = %d %s", rebound.status, rebound.body)
	}
	if has, err := h.api.Store.HasUsers(ctx); err != nil || has {
		t.Fatalf("se creó una cuenta: %v %v", has, err)
	}
	c.want(201, "POST", "/api/setup", body)
}

// TestSetupOnlyOnce: dos altas a la vez no dejan dos administradores.
func TestSetupOnlyOnce(t *testing.T) {
	h := setup(t, "")
	const n = 8
	status := make(chan int, n)
	for i := range n {
		go func() {
			status <- (&client{h: h}).do("POST", "/api/setup", creds(fmt.Sprintf("admin%d", i), password)).status
		}()
	}
	created := 0
	for range n {
		switch got := <-status; got {
		case 201:
			created++
		case 409:
		default:
			t.Errorf("estado %d", got)
		}
	}
	users, err := h.api.Store.Users(ctx)
	if err != nil || created != 1 || len(users) != 1 {
		t.Errorf("%d altas, %d cuentas, %v", created, len(users), err)
	}
}

func TestHostAndOriginChecks(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	host := strings.TrimPrefix(h.server.URL, "http://")
	_, port, _ := strings.Cut(host, ":")
	hosts := map[string]int{"evil.example": 421, "127.0.0.1.evil.example:" + port: 421, "localhost:" + port: 200, "[::1]:" + port: 200, "192.168.1.5": 200}
	for name, want := range hosts {
		if r := c.request("GET", "/api/me", "", func(r *http.Request) { r.Host = name }); r.status != want {
			t.Errorf("Host %q = %d; quería %d", name, r.status, want)
		}
	}
	origins := map[string]int{"": 403, "null": 403, "http://evil.example": 403, "http://127.0.0.1:1": 403, "file://" + host: 403, "http://" + host + ".evil.example": 403, h.server.URL: 204}
	for origin, want := range origins {
		clone := &client{h: h}
		clone.want(200, "POST", "/api/login", creds("admin", password))
		r := clone.request("POST", "/api/logout", "", func(r *http.Request) {
			r.Header.Del("Origin")
			if origin != "" {
				r.Header.Set("Origin", origin)
			}
		})
		if r.status != want {
			t.Errorf("Origin %q = %d; quería %d", origin, r.status, want)
		}
	}
	// La lectura normal no necesita Origin.
	if r := c.request("GET", "/api/me", "", func(r *http.Request) { r.Header.Del("Origin") }); r.status != 200 {
		t.Errorf("GET sin Origin = %d", r.status)
	}
}

func TestBehindAProxy(t *testing.T) {
	h := setup(t, "https://juegos.example")
	c := &client{h: h}
	via := func(r *http.Request) { r.Host = "juegos.example"; r.Header.Set("Origin", "https://juegos.example") }
	// Desde la dirección pública también se puede configurar.
	if r := c.request("POST", "/api/setup", creds("admin", password), via); r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	r := c.request("POST", "/api/login", creds("admin", password), via)
	if r.status != 200 || !strings.Contains(r.header.Get("Set-Cookie"), "Secure") {
		t.Errorf("%d %s", r.status, r.header.Get("Set-Cookie"))
	}
	if r := c.request("POST", "/api/logout", "", func(r *http.Request) { via(r); r.Header.Set("Origin", "http://juegos.example") }); r.status != 403 {
		t.Errorf("Origin sin HTTPS = %d", r.status)
	}
}

// TestCookieBehindHTTPS: con HTTPS la cookie lleva el prefijo __Host-, que ningún otro subdominio
// puede poner, y no vale con el nombre corriente. Entrando por la IP, sin HTTPS, sigue el de siempre.
func TestCookieBehindHTTPS(t *testing.T) {
	h := setup(t, "https://juegos.example")
	c := &client{h: h}
	c.want(201, "POST", "/api/setup", creds("admin", password))
	c.want(200, "GET", "/api/me", "")

	as := func(name, value string) func(*http.Request) {
		return func(r *http.Request) {
			r.Host = "JUEGOS.example"
			r.Header.Set("Origin", "https://juegos.example")
			r.Header.Set("Cookie", name+"="+value)
		}
	}
	r := c.request("POST", "/api/login", creds("admin", password), as("nada", "x"))
	set := r.header.Get("Set-Cookie")
	value, _, _ := strings.Cut(strings.TrimPrefix(set, "__Host-colmena_session="), ";")
	if r.status != 200 || !strings.HasPrefix(set, "__Host-colmena_session=") || !strings.Contains(set, "; Secure") || !strings.Contains(set, "Path=/;") || strings.Contains(set, "Domain") {
		t.Fatalf("%d %s", r.status, set)
	}
	if r := c.request("GET", "/api/me", "", as(cookieName, value)); r.status != 401 {
		t.Errorf("con el nombre que otro subdominio puede poner = %d", r.status)
	}
	if r := c.request("GET", "/api/me", "", as(hostCookieName, value)); r.status != 200 {
		t.Errorf("%d %s", r.status, r.body)
	}
	if r := c.request("POST", "/api/logout", "", as(hostCookieName, value)); r.status != 204 || !strings.HasPrefix(r.header.Get("Set-Cookie"), "__Host-colmena_session=; ") {
		t.Errorf("%d %s", r.status, r.header.Get("Set-Cookie"))
	}
	if r := c.request("GET", "/api/me", "", as(hostCookieName, value)); r.status != 401 {
		t.Errorf("tras salir = %d", r.status)
	}
}

// TestProxyWithoutTrustIsWarned: sin --trust-proxy, 20 contraseñas malas de cualquiera dejan a
// todos sin poder entrar. El dueño tiene que saberlo.
func TestProxyWithoutTrustIsWarned(t *testing.T) {
	forwarded := func(r *http.Request) { r.Header.Set("X-Forwarded-For", "8.8.8.8") }
	h := setup(t, "")
	admin := h.admin()
	if r := admin.want(200, "GET", "/api/me", ""); strings.Contains(r.body, "warning") {
		t.Error(r.body)
	}
	h.api.Warning = "Carpeta abierta."
	for range 3 {
		(&client{h: h}).request("GET", "/api/health", "", forwarded)
	}
	if r := admin.want(200, "GET", "/api/me", ""); !strings.Contains(r.body, "Carpeta abierta. ") || !strings.Contains(r.body, "--trust-proxy") {
		t.Error(r.body)
	}
	if n := strings.Count(h.log.String(), "no se arrancó con --trust-proxy"); n != 1 {
		t.Errorf("se anotó %d veces", n)
	}

	// Con una dirección pública HTTPS hay un proxy seguro: se avisa sin esperar a nadie.
	if r := setup(t, "https://juegos.example").admin().want(200, "GET", "/api/me", ""); !strings.Contains(r.body, "--trust-proxy") {
		t.Error(r.body)
	}
	if r := setup(t, "http://servidor:8420").admin().want(200, "GET", "/api/me", ""); strings.Contains(r.body, "warning") {
		t.Errorf("un nombre en la red local no es un proxy: %s", r.body)
	}
}

func TestProxyWarningOnlyWhenItIsOne(t *testing.T) {
	for _, c := range []struct {
		trust          bool
		remote, header string
		want           bool
	}{
		{false, "127.0.0.1:1", "8.8.8.8", true},
		{false, "[::1]:1", "8.8.8.8", true},
		{true, "127.0.0.1:1", "8.8.8.8", false},
		{false, "127.0.0.1:1", "", false},
		{false, "192.168.1.9:1", "8.8.8.8", false}, // cualquiera de la red puede inventarlo
	} {
		s := &Server{Options: Options{TrustProxy: c.trust, Log: slog.New(slog.DiscardHandler)}}
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.header != "" {
			r.Header.Set("X-Forwarded-For", c.header)
		}
		s.noticeProxy(r)
		if got := s.untrustedProxy.Load(); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// TestOwnHTTPSIsNotAProxy: con HTTPS propio y un nombre en --public-url no hay proxy del que avisar.
func TestOwnHTTPSIsNotAProxy(t *testing.T) {
	public := &url.URL{Scheme: "https", Host: "juegos.example:8420"}
	for _, own := range []bool{true, false} {
		h := setup(t, "")
		o := h.api.Options
		o.PublicURL, o.TLS = public, own
		s, err := New(o)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.untrustedProxy.Load(); got == own {
			t.Errorf("HTTPS propio %v: aviso %v", own, got)
		}
	}
}

func TestClientIP(t *testing.T) {
	cases := []struct {
		trust                bool
		remote, header, want string
	}{
		{false, "127.0.0.1:1", "8.8.8.8", "127.0.0.1"},
		{true, "127.0.0.1:1", "1.1.1.1, 8.8.8.8", "8.8.8.8"},
		{true, "127.0.0.1:1", "", "127.0.0.1"},
		{true, "127.0.0.1:1", "8.8.8.8, basura", "127.0.0.1"},
		{true, "192.168.1.9:1", "8.8.8.8", "192.168.1.9"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		r.Header.Set("X-Forwarded-For", c.header)
		if got := (&Server{Options: Options{TrustProxy: c.trust}}).clientIP(r); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestBodiesAreStrict(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	cases := []struct {
		body, code, field string
		status            int
	}{
		{`{`, "invalid_request", "", 400},
		{`[]`, "invalid_request", "", 400},
		{`{"name":"a"} {}`, "invalid_request", "", 400},
		{`{"name":5}`, "invalid_request", "name", 400},
		{`{"exe":"C:/"}`, "invalid_request", "exe", 400},
		{`{"command":"rm"}`, "invalid_request", "command", 400},
		{`{"name":"a","template":"testgame","ports":{"game":1}}`, "invalid_request", "ports.game", 400},
		{`{"name":"a","template":"testgame","variables":{"motd":{"a":1}}}`, "invalid_request", "variables.motd", 400},
		{`{"name":"` + strings.Repeat("a", maxBody) + `"}`, "too_large", "", 413},
	}
	for _, x := range cases {
		r := c.do("POST", "/api/instances", x.body)
		var e struct{ Error apiError }
		r.into(t, &e)
		if r.status != x.status || e.Error.Code != x.code || e.Error.Field != x.field || e.Error.Message == "" {
			t.Errorf("%.60s = %d %s", x.body, r.status, r.body)
		}
	}
	if r := c.request("POST", "/api/instances", `{}`, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }); r.status != 415 {
		t.Errorf("text/plain = %d", r.status)
	}
	if r := c.want(404, "GET", "/api/nada", ""); r.code() != "not_found" {
		t.Error(r.body)
	}
	for _, id := range []string{"..", "%2e%2e%2f%2e%2e", "..%5c..", "a%00b"} {
		if r := c.do("GET", "/api/instances/"+id, ""); r.status == 200 && strings.Contains(r.header.Get("Content-Type"), "json") {
			t.Errorf("id %q = %d %s", id, r.status, r.body)
		}
	}
}

func TestInstanceFlow(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	if r := c.want(200, "GET", "/api/instances", ""); strings.TrimSpace(r.body) != "[]" {
		t.Error(r.body)
	}
	h.api.ShowTestTemplate = true
	r := c.want(200, "GET", "/api/templates", "")
	for _, want := range []string{`"id":"testgame"`, `"supported":true`, `"type":"secret"`, `"max_attempts":3`} {
		if !strings.Contains(r.body, want) {
			t.Errorf("falta %s en %s", want, r.body)
		}
	}
	if strings.Contains(r.body, "sys.colmena") {
		t.Error("las plantillas no deben mostrar el comando")
	}
	id := c.instance()
	path := "/api/instances/" + id
	view := h.member(c, "mira", store.RoleViewer)
	raw := view.want(200, "GET", path, "").body
	for _, leak := range []string{"supersecreto", `"dir"`} {
		if strings.Contains(raw, leak) {
			t.Errorf("un viewer ve %s: %s", leak, raw)
		}
	}
	for _, want := range []string{`"metrics":null`, `"exit_code":null`, `"players":[]`, `"warnings":[]`, `"secrets_set":["token"]`, `"category":"demo"`} {
		if !strings.Contains(raw, want) {
			t.Errorf("falta %s en %s", want, raw)
		}
	}
	if !strings.Contains(c.want(200, "GET", path, "").body, `"dir"`) {
		t.Error("un admin debe ver la carpeta")
	}
	c.want(200, "PATCH", path, `{"name":"Otro","variables":{"token":"nuevosecreto","max_players":3}}`)

	c.want(202, "POST", path+"/start", "")
	c.want(409, "POST", path+"/start", "")
	c.want(409, "DELETE", path, "")
	c.state(id, instance.StateRunning)
	c.until(id, func(v instance.View) bool { return v.Metrics != nil && v.Metrics.RAMMB > 0 })
	time.Sleep(250 * time.Millisecond)
	c.want(202, "POST", path+"/restart", "")
	c.state(id, instance.StateRunning)
	c.want(202, "POST", path+"/stop", "")
	c.state(id, instance.StateStopped)
	c.want(202, "POST", path+"/install", "")
	c.until(id, func(v instance.View) bool { return v.Install.Status == instance.InstallReady })

	for _, rng := range []string{"", "?range=1h", "?range=24h", "?range=7d"} {
		var m struct {
			Range  string
			StepS  int `json:"step_s"`
			Points []store.MetricPoint
		}
		c.want(200, "GET", path+"/metrics"+rng, "").into(t, &m)
		if len(m.Points) == 0 || m.StepS == 0 || m.Range == "" {
			t.Errorf("métricas %s: %+v", rng, m)
		}
	}
	c.want(400, "GET", path+"/metrics?range=1y", "")
	c.want(404, "GET", "/api/instances/noexiste00/metrics", "")

	c.want(204, "DELETE", path, "")
	c.want(404, "GET", path, "")

	audit := c.want(200, "GET", "/api/audit?limit=500", "").body
	for _, want := range []string{"setup", "user.create", "instance.create", "instance.update", "instance.start", "instance.restart", "instance.stop", "instance.install", "instance.delete", "variables.token"} {
		if !strings.Contains(audit, want) {
			t.Errorf("la auditoría no tiene %s", want)
		}
	}
	for _, secret := range []string{"supersecreto", "nuevosecreto", password, c.cookie} {
		if strings.Contains(audit, secret) || strings.Contains(h.log.String(), secret) {
			t.Errorf("%q quedó registrado", secret)
		}
	}
	for _, bad := range []string{"0", "501", "x"} {
		c.want(400, "GET", "/api/audit?limit="+bad, "")
	}
}

func TestUsersFlow(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	ana := h.member(c, "ana", store.RoleViewer)
	var users []userView
	c.want(200, "GET", "/api/users", "").into(t, &users)
	if len(users) != 2 {
		t.Fatalf("%+v", users)
	}
	me, other := "/api/users/"+users[0].ID, "/api/users/"+users[1].ID
	c.want(409, "POST", "/api/users", `{"username":"ana","password":"`+password+`","role":"viewer"}`)
	c.want(400, "POST", "/api/users", `{"username":"leo","password":"`+password+`","role":"dios"}`)
	const proof = `"admin_password":"` + password + `"`
	c.want(200, "PATCH", other, `{"role":"operator","password":"otra clave larga",`+proof+`}`)
	ana.want(401, "GET", "/api/me", "") // sus sesiones se cierran
	ana.want(200, "POST", "/api/login", creds("ana", "otra clave larga"))
	c.want(409, "PATCH", me, `{"role":"viewer",`+proof+`}`)
	c.want(409, "PATCH", me, `{"password":"otra clave larga"}`) // sin pedir la actual, no
	c.want(409, "DELETE", me+"/totp", "{}")
	c.want(409, "DELETE", me, "{"+proof+"}")
	c.want(204, "DELETE", other, "{"+proof+"}")
	c.want(404, "DELETE", other, "{"+proof+"}")
	ana.want(401, "GET", "/api/me", "")
	if audit := c.want(200, "GET", "/api/audit", "").body; !strings.Contains(audit, "rol operator, contraseña") || strings.Contains(audit, "otra clave") {
		t.Error(audit)
	}
}

// Crear administradores, cambiar roles o contraseñas y quitar el segundo factor de otro pide la
// contraseña de quien actúa: una sesión robada no basta para dejarse una puerta abierta.
func TestAdminActionsNeedTheActorsPassword(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	ana := h.member(c, "ana", store.RoleViewer)
	var users []userView
	c.want(200, "GET", "/api/users", "").into(t, &users)
	other := "/api/users/" + users[1].ID
	const proof = `"admin_password":"` + password + `"`
	newAdmin := `{"username":"jefe","password":"` + password + `","role":"admin"`
	for _, body := range []string{`{"role":"operator"}`, `{"role":"operator","admin_password":"mala mala mala"}`, `{"role":"operator","admin_password":""}`} {
		if r := c.want(400, "PATCH", other, body); r.code() != "invalid_request" || !strings.Contains(r.body, `"field":"admin_password"`) {
			t.Errorf("%s: %s", body, r.body)
		}
	}
	if r := c.want(400, "POST", "/api/users", newAdmin+"}"); !strings.Contains(r.body, `"field":"admin_password"`) {
		t.Error(r.body)
	}
	c.want(404, "PATCH", "/api/users/nadie", `{"role":"viewer",`+proof+`}`)
	if r := c.want(200, "GET", "/api/users", ""); strings.Contains(r.body, `"jefe"`) || strings.Contains(r.body, `"operator"`) {
		t.Errorf("una petición sin prueba cambió algo: %s", r.body)
	}
	ana.want(200, "GET", "/api/me", "") // y no cerró su sesión

	c.want(201, "POST", "/api/users", newAdmin+","+proof+"}")
	c.want(201, "POST", "/api/users", `{"username":"mira","password":"`+password+`","role":"viewer"}`) // un viewer no suma poder: sin prueba
	c.want(200, "PATCH", other, `{"role":"operator",`+proof+`}`)
	c.want(400, "PATCH", other, `{"password":"otra clave larga"}`) // con otra contraseña se entra en esa cuenta
	c.want(400, "DELETE", other+"/totp", "{}")

	audit := c.want(200, "GET", "/api/audit", "").body
	for _, want := range []string{"user.create", "user.update", "falta la contraseña o el código de quien actúa"} {
		if !strings.Contains(audit, want) {
			t.Errorf("la auditoría no tiene %q: %s", want, audit)
		}
	}
	if strings.Contains(audit, "mala mala") || strings.Contains(audit, password) {
		t.Error("la contraseña quedó en la auditoría")
	}
}

// Borrar a otro usuario también pide la contraseña de quien actúa: con una sesión robada se
// borrarían los demás administradores.
func TestDeletingUsersNeedsTheActorsPassword(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	ana := h.member(c, "ana", store.RoleViewer)
	var users []userView
	c.want(200, "GET", "/api/users", "").into(t, &users)
	other := "/api/users/" + users[1].ID
	for _, in := range []string{"{}", `{"admin_password":""}`} {
		if r := c.want(400, "DELETE", other, in); r.code() != "invalid_request" || !strings.Contains(r.body, `"field":"admin_password"`) {
			t.Errorf("%s: %s", in, r.body)
		}
	}
	ana.want(200, "GET", "/api/me", "") // y no se borró
	c.want(404, "DELETE", "/api/users/nadie", "{}")
	c.want(204, "DELETE", other, `{"admin_password":"`+password+`"}`)
	ana.want(401, "GET", "/api/me", "")
	if audit := c.want(200, "GET", "/api/audit", "").body; !strings.Contains(audit, "user.delete") || strings.Contains(audit, password) {
		t.Error(audit)
	}
}

// Un operador puede ejecutar programas en el equipo con el usuario de Colmena: crearlo o
// ascender a alguien pide la contraseña de quien actúa, igual que un administrador.
func TestOperatorsNeedTheActorsPassword(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	ana := h.member(c, "ana", store.RoleViewer)
	var users []userView
	c.want(200, "GET", "/api/users", "").into(t, &users)
	newOperator := `{"username":"opera","password":"` + password + `","role":"operator"`
	for _, extra := range []string{"", `,"admin_password":""`} {
		if r := c.want(400, "POST", "/api/users", newOperator+extra+"}"); r.code() != "invalid_request" || !strings.Contains(r.body, `"field":"admin_password"`) {
			t.Errorf("%q: %s", extra, r.body)
		}
	}
	if r := c.want(200, "GET", "/api/users", ""); strings.Contains(r.body, `"opera"`) {
		t.Errorf("una petición sin prueba creó la cuenta: %s", r.body)
	}
	c.want(201, "POST", "/api/users", newOperator+`,"admin_password":"`+password+`"}`)
	c.want(201, "POST", "/api/users", `{"username":"mira","password":"`+password+`","role":"viewer"}`) // un viewer no suma poder: sin prueba
	ana.want(200, "GET", "/api/me", "")
}

// Poner otra contraseña a una cuenta es quedarse con ella: también pide la de quien actúa.
func TestChangingAnotherPasswordNeedsTheActorsPassword(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	ana := h.member(c, "ana", store.RoleViewer)
	var users []userView
	c.want(200, "GET", "/api/users", "").into(t, &users)
	other := "/api/users/" + users[1].ID
	const next = "otra clave larga"
	good := body(m{"password": next, "admin_password": password})

	for _, in := range []m{{}, {"admin_password": ""}, {"admin_password": "mala mala mala"}, {"admin_password": next}} {
		in["password"] = next
		if r := c.want(400, "PATCH", other, body(in)); r.code() != "invalid_request" || !strings.Contains(r.body, `"field":"admin_password"`) {
			t.Errorf("%v: %s", in, r.body)
		}
	}
	ana.want(200, "GET", "/api/me", "") // nada cambió
	ana.want(401, "POST", "/api/login", creds("ana", next))
	ana.want(403, "PATCH", other, good)
	c.want(404, "PATCH", "/api/users/nadie", good)

	// Con la prueba, un error de la contraseña nueva se marca en su propio campo.
	if r := c.want(400, "PATCH", other, body(m{"password": "corta", "admin_password": password})); !strings.Contains(r.body, `"field":"password"`) {
		t.Error(r.body)
	}
	c.want(200, "PATCH", other, good)
	ana.want(401, "GET", "/api/me", "")
	ana.want(401, "POST", "/api/login", creds("ana", password))
	ana.want(200, "POST", "/api/login", creds("ana", next))

	// Los intentos comparten el límite del inicio de sesión.
	for range 5 {
		c.want(400, "PATCH", other, body(m{"password": password, "admin_password": "mala mala mala"}))
	}
	if r := c.want(429, "PATCH", other, body(m{"password": password, "admin_password": password})); r.header.Get("Retry-After") == "" || r.code() != "too_many_requests" {
		t.Errorf("%v %s", r.header, r.body)
	}
	ana.want(200, "GET", "/api/me", "")

	entries, err := h.api.Store.Audit(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	failed, done := 0, 0
	for _, e := range entries {
		if e.Action != "user.update" {
			continue
		}
		if e.User != "admin" || e.Target != "ana" || strings.Contains(e.Detail, next) || strings.Contains(e.Detail, "mala") {
			t.Errorf("%+v", e)
		}
		if e.OK {
			done++
		} else {
			failed++
		}
	}
	if failed != 9 || done != 1 { // el intento bloqueado no se anota
		t.Errorf("auditoría: %d fallos y %d cambios", failed, done)
	}
}

func TestUnknownLoginNamesAreNotRecorded(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	(&client{h: h}).want(401, "POST", "/api/login", creds("miclavesecreta", "x"))
	if audit := c.want(200, "GET", "/api/audit", "").body; strings.Contains(audit, "miclavesecreta") || !strings.Contains(audit, "(desconocido)") {
		t.Error(audit)
	}
}

func TestUI(t *testing.T) {
	h := setup(t, "")
	c := &client{h: h}
	index := c.want(200, "GET", "/", "")
	if !strings.Contains(index.body, "<html>") || index.header.Get("Cache-Control") != "no-cache" {
		t.Errorf("%v", index.header)
	}
	csp := index.header.Get("Content-Security-Policy")
	if strings.Count(csp, "sha256-") != 1 || strings.Contains(strings.Split(csp, ";")[1], "unsafe") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP: %s", csp)
	}
	if index.header.Get("X-Content-Type-Options") != "nosniff" || index.header.Get("X-Frame-Options") != "DENY" {
		t.Error("faltan encabezados de seguridad")
	}
	for _, path := range []string{"/instancias/abc", "/login", "/etc/passwd"} {
		if r := c.do("GET", path, ""); r.body != index.body {
			t.Errorf("%s no devuelve la interfaz: %d %s", path, r.status, r.body)
		}
	}
	if r := c.want(200, "GET", "/_app/a.js", ""); !strings.HasPrefix(r.header.Get("Content-Type"), "text/javascript") {
		t.Errorf("%v", r.header)
	}
	c.want(404, "GET", "/_app/falta.js", "")
	c.want(404, "GET", "/carpeta.d", "")
	c.want(405, "POST", "/", "")
	if r := c.request("GET", "/", "", func(r *http.Request) { r.Header.Set("If-None-Match", index.header.Get("ETag")) }); r.status != 304 {
		t.Errorf("con ETag = %d", r.status)
	}
	if _, err := newUI(fstest.MapFS{}); err == nil {
		t.Error("una interfaz sin index.html debe fallar")
	}
}

func TestPanicsBecomeCleanErrors(t *testing.T) {
	h := setup(t, "")
	boom := h.api.recoverPanics(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("detalle interno") }))
	w := httptest.NewRecorder()
	boom.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
	if w.Code != 500 || strings.Contains(w.Body.String(), "detalle") || !strings.Contains(h.log.String(), "detalle interno") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	h.api.writeError(w, io.ErrUnexpectedEOF)
	if w.Code != 500 || strings.Contains(w.Body.String(), "EOF") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
