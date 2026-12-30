package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	// friends son las cuentas con las que se comparte todo.
	friends map[string]*friend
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
	h := &harness{t: t, log: &logs, mc: mctest.New(t), dir: dir, pushed: &pushService{}, friends: map[string]*friend{}}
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
	// friend es su nombre si se comparte todo con esta cuenta.
	friend string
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
	if c.friend != "" {
		c.h.share(c.friend)
	}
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

// friend es una cuenta con la que se comparten todos los servidores, también los que se creen después.
type friend struct {
	id    string
	grant store.Grant
	// only cambia las áreas de algunos servidores; 0 es que ese no se comparte.
	only map[string]store.Caps
}

// signup crea una cuenta y entra con ella, como si se hubiera registrado hace tiempo.
func (h *harness) signup(u store.User) *client {
	h.t.Helper()
	u.ID, u.PasswordHash, u.CreatedAt = "id-"+u.Username, auth.Hash(password, auth.Params{MemoryKB: 64, Time: 1, Threads: 1}), time.Now()
	if err := h.api.Store.CreateUser(ctx, u); err != nil {
		h.t.Fatal(err)
	}
	c := &client{h: h}
	c.want(200, "POST", "/api/login", creds(u.Username, password))
	return c
}

// owner es una cuenta cualquiera que puede crear servidores, con los límites de las nuevas.
func (h *harness) owner(name string) *client {
	h.t.Helper()
	return h.signup(store.User{Username: name, Role: store.RoleMember, CanCreate: true, MaxServers: store.DefaultMaxServers, MaxRAMMB: store.DefaultMaxRAMMB})
}

// otherAdmin es alguien más que administra el equipo.
func (h *harness) otherAdmin(name string) *client {
	h.t.Helper()
	return h.signup(store.User{Username: name, Role: store.RoleAdmin})
}

func (h *harness) shareWith(name string, g store.Grant) *client {
	h.t.Helper()
	c := h.signup(store.User{Username: name, Role: store.RoleMember})
	c.friend = name
	h.friends[name] = &friend{id: "id-" + name, grant: g}
	h.share(name)
	return c
}

// member es una cuenta que no puede crear servidores y con la que se comparten todos con ese nivel. No administra.
func (h *harness) member(_ *client, name string, level store.Level) *client {
	h.t.Helper()
	return h.shareWith(name, store.Grant{Caps: store.CapsAll, Level: level})
}

// editor es member con permiso para instalar contenido y cambiar archivos.
func (h *harness) editor(_ *client, name string) *client {
	h.t.Helper()
	return h.shareWith(name, store.Grant{Caps: store.CapsAll, Level: store.LevelOperator, Modify: true})
}

// share pone al día lo que se comparte con una cuenta.
func (h *harness) share(name string) {
	h.t.Helper()
	f := h.friends[name]
	for _, v := range h.api.Manager.List() {
		g := f.grant
		if caps, ok := f.only[v.ID]; ok {
			g.Caps = caps
		}
		var err error
		if g.Caps == 0 {
			err = h.api.Store.DeleteShare(ctx, v.ID, f.id)
		} else {
			err = h.api.Store.SaveShare(ctx, v.ID, f.id, g)
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			h.t.Fatal(err)
		}
	}
}

func (c *client) instance() string {
	c.h.t.Helper()
	return c.named("Mundo")
}

// named crea un servidor de prueba con ese nombre.
func (c *client) named(name string) string {
	c.h.t.Helper()
	var v instance.View
	c.want(201, "POST", "/api/instances", body(m{"name": name, "template": "testgame", "limits": m{"ram_mb": 512},
		"variables": m{"bots": 0, "token": "supersecreto"}})).into(c.h.t, &v)
	c.until(v.ID, func(v instance.View) bool { return v.Install.Status == instance.InstallReady })
	return v.ID
}

// recorded es lo registrado de un servidor, aunque ya se haya borrado, y lo que no es de ninguno.
func (h *harness) recorded(id string) string {
	h.t.Helper()
	list, err := h.api.Store.AuditOf(ctx, id, 500)
	if err != nil {
		h.t.Fatal(err)
	}
	loose, err := h.api.Store.Audit(ctx, []string{"instance.delete", "webhook.create", "webhook.delete"}, 500)
	if err != nil {
		h.t.Fatal(err)
	}
	return body(append(list, loose...))
}

// audit junta lo que registran el equipo y cada servidor de esta persona.
func (c *client) audit() reply {
	c.h.t.Helper()
	all := c.want(200, "GET", "/api/audit?limit=500", "")
	var list []instance.View
	c.want(200, "GET", "/api/instances", "").into(c.h.t, &list)
	for _, v := range list {
		if v.Access == "owner" {
			all.body += c.want(200, "GET", "/api/instances/"+v.ID+"/audit?limit=500", "").body
		}
	}
	return all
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
	names := map[access]string{public: "público", anySession: "sesión", viewer: "viewer", operator: "operator", editor: "operator con permiso", owner: "dueño", ownerAdmin: "dueño y admin", creator: "con servidores", admin: "admin"}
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

// Quién pasa por cada ruta, mirando la regla y no lo que hace la ruta: un dueño pasa también por las que borran.
func TestEveryRouteEnforcesItsAccess(t *testing.T) {
	h := setup(t, "")
	h.admin()
	const id = "servidor00"
	shared := func(level store.Level, modify bool) store.User {
		return store.User{Role: store.RoleMember, Grants: map[string]store.Grant{id: {Caps: store.CapsAll, Level: level, Modify: modify}}}
	}
	owned := map[string]bool{id: true}
	people := map[string]struct {
		user store.User
		// may son las clases de ruta que se le abren.
		may []access
	}{
		"recién registrada":   {store.User{Role: store.RoleMember, CanCreate: true}, []access{creator}},
		"sin nada":            {store.User{Role: store.RoleMember}, nil},
		"mira":                {shared(store.LevelViewer, false), []access{viewer}},
		"mira, con modify":    {shared(store.LevelViewer, true), []access{viewer}},
		"usa":                 {shared(store.LevelOperator, false), []access{viewer, operator}},
		"edita":               {shared(store.LevelOperator, true), []access{viewer, operator, editor}},
		"dueña":               {store.User{Role: store.RoleMember, Owned: owned}, []access{viewer, operator, editor, owner, creator}},
		"administra":          {store.User{Role: store.RoleAdmin}, []access{creator, admin}},
		"dueña y administra":  {store.User{Role: store.RoleAdmin, Owned: owned}, []access{viewer, operator, editor, owner, ownerAdmin, creator, admin}},
		"administra, y mira":  {store.User{Role: store.RoleAdmin, Grants: shared(store.LevelViewer, false).Grants}, []access{viewer, creator, admin}},
		"suspendida con todo": {store.User{Role: store.RoleMember, CanCreate: true, Suspended: true}, nil},
	}
	for name, who := range people {
		for _, rt := range routes {
			if rt.access == public || rt.access == anySession {
				continue
			}
			may := slices.Contains(who.may, rt.access)
			if !isInstanceRoute(rt.path) && rt.access == viewer {
				may = rt.path == instancesPath || len(who.may) > 0
			}
			err := permit(ctx, h.api.Auth, who.user, rt, id)
			if (err == nil) != may {
				t.Errorf("%s en %s %s: %v", name, rt.method, rt.path, err)
			}
			if err != nil && isInstanceRoute(rt.path) && who.user.CapsOn(id) == 0 && err != instance.ErrNotFound {
				t.Errorf("%s en %s %s: debía no existir, dio %v", name, rt.method, rt.path, err)
			}
		}
	}
	nobody := &client{h: h}
	for _, rt := range routes {
		if rt.access == public {
			continue
		}
		if r := nobody.do(rt.method, strings.Replace(rt.path, "{id}", "noexiste00", 1), ""); r.status != 401 {
			t.Errorf("%s %s sin sesión = %d", rt.method, rt.path, r.status)
		}
	}
}

// El servidor de otra persona no existe: ni para quien administra el equipo ni para otra cuenta con los suyos, en
// ninguna ruta de la tabla. Lo que contestan las generales tampoco lo nombra.
func TestNobodyReachesAnothersServer(t *testing.T) {
	h := setup(t, "")
	h.api.sessionCheck = time.Hour
	adm, ana, beto := h.admin(), h.owner("ana"), h.owner("beto")
	const secret = "Mundo privado de Ana"
	id := ana.named(secret)
	other := beto.named("De Beto")
	before := ana.want(200, "GET", "/api/instances/"+id, "").body

	for name, c := range map[string]*client{"admin": adm, "otra cuenta": beto} {
		for _, rt := range routes {
			if !isInstanceRoute(rt.path) {
				if rt.method != "GET" || rt.access == public {
					continue
				}
				r := c.do(rt.method, pathValue.ReplaceAllString(rt.path, "x"), "")
				if strings.Contains(r.body, id) || strings.Contains(r.body, secret) {
					t.Errorf("%s %s como %s lo nombra: %s", rt.method, rt.path, name, r.body)
				}
				continue
			}
			real := pathValue.ReplaceAllString(strings.Replace(rt.path, "{id}", id, 1), "x")
			unknown := pathValue.ReplaceAllString(strings.Replace(rt.path, "{id}", "noexiste00", 1), "x")
			for _, in := range []string{"", "{}"} {
				got, none := c.do(rt.method, real, in), c.do(rt.method, unknown, in)
				if got.status != 404 || got.status != none.status || got.body != none.body {
					t.Errorf("%s %s como %s = %d %s; inventado = %d %s", rt.method, real, name, got.status, got.body, none.status, none.body)
				}
			}
		}
		if _, resp, err := c.dial(id, h.server.URL); err == nil || resp == nil || resp.StatusCode != 404 {
			t.Errorf("la consola se abrió como %s: %v", name, err)
		}
		c.want(404, "GET", "/api/minecraft/content/modrinth/x?instance="+id, "")
	}
	if now := ana.want(200, "GET", "/api/instances/"+id, "").body; now != before {
		t.Errorf("algo cambió el servidor:\n%s\n%s", before, now)
	}
	for c, want := range map[*client]string{ana: id, beto: other, adm: ""} {
		var list []instance.View
		c.want(200, "GET", "/api/instances", "").into(t, &list)
		if (want == "" && len(list) != 0) || (want != "" && (len(list) != 1 || list[0].ID != want || list[0].Access != "owner" || list[0].Dir != "")) {
			t.Errorf("lista: %+v; quería solo %q", list, want)
		}
	}
	// Los avisos siguen la misma regla.
	allowed := NoticeAllowed(h.api.Auth)
	if allowed(ctx, h.account("admin"), push.Crash, id) == nil || allowed(ctx, h.account("beto"), push.Crash, id) == nil {
		t.Error("alguien recibiría avisos de un servidor que no es suyo")
	}
	if err := allowed(ctx, h.account("ana"), push.Crash, id); err != nil {
		t.Error(err)
	}
}

// operatorWrites es lo que puede cambiar un operador sin el permiso de archivos. Nada de esto introduce ni
// cambia código que se ejecute: una ruta nueva entra aquí solo si se comprobó.
var operatorWrites = []string{
	"POST /api/instances/{id}/start", "POST /api/instances/{id}/stop", "POST /api/instances/{id}/restart", "POST /api/instances/{id}/kill",
	"POST /api/instances/{id}/sleep", // apaga y deja el puerto atendido
	"POST /api/instances/{id}/tasks/{task}/cancel",
	"POST /api/instances/{id}/backups/{backup}/upload", // sube una copia ya hecha al Drive del dueño
	"POST /api/instances/{id}/backups", "PATCH /api/instances/{id}/backups/{backup}", "POST /api/instances/{id}/backups/{backup}/verify",
	"POST /api/instances/{id}/schedules/{schedule}/run", // solo adelanta lo que programó su dueño
	"PUT /api/instances/{id}/minecraft/properties", "PUT /api/instances/{id}/minecraft/worlds/seed",
	"PUT /api/instances/{id}/minecraft/icon", "DELETE /api/instances/{id}/minecraft/icon", // una imagen que se vuelve a codificar
	"POST /api/instances/{id}/minecraft/restart", "DELETE /api/instances/{id}/minecraft/restart", // con «update», solo su dueño
	"POST /api/instances/{id}/minecraft/invite", "POST /api/instances/{id}/minecraft/performance/profile",
	"POST /api/instances/{id}/minecraft/actions/run", "PUT /api/instances/{id}/minecraft/actions/preferences",
	"POST /api/instances/{id}/minecraft/incidents/{incident}/dismiss",
	"POST /api/instances/{id}/access/requests/{request}/approve", "POST /api/instances/{id}/access/requests/{request}/reject",
	"DELETE /api/instances/{id}/access/allowed/{name}", "DELETE /api/instances/{id}/access/denied/{name}", "POST /api/instances/{id}/access/invites",
}

func TestOperatorsWithoutThePermissionCannotChangeCode(t *testing.T) {
	var got []string
	for _, rt := range routes {
		if (rt.access == viewer || rt.access == operator) && rt.method != "GET" {
			got = append(got, rt.method+" "+rt.path)
		}
	}
	// Dos consultas que usan POST por llevar cuerpo, y dejar de ver un servidor compartido.
	want := append([]string{"POST /api/instances/{id}/minecraft/preflight", "POST /api/instances/{id}/minecraft/actions/preview",
		"DELETE /api/instances/{id}/shares/me"}, operatorWrites...)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("rutas que cambian algo sin el permiso de archivos:\n%s\nse esperaban:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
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
	h.owner("operador")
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
	entries, err := h.api.Store.Audit(ctx, machineActions, 100)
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
	view := h.member(c, "mira", store.LevelViewer)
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

	audit := h.recorded(id)
	for _, want := range []string{"instance.create", "instance.update", "instance.start", "instance.restart", "instance.stop", "instance.install", "instance.delete", "variables.token"} {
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
	ana := h.owner("ana")
	id := ana.instance()
	var users []userView
	r := c.want(200, "GET", "/api/users", "")
	r.into(t, &users)
	if len(users) != 2 || users[1].Username != "ana" || users[1].Role != store.RoleMember || !users[1].CanCreate || users[1].Suspended ||
		users[1].Usage != (usageView{Servers: 1, RAMMB: 512}) || strings.Contains(r.body, id) || strings.Contains(r.body, "Mundo") {
		t.Fatalf("%s", r.body)
	}
	me, other := "/api/users/"+users[0].ID, "/api/users/"+users[1].ID
	const proof = `"admin_password":"` + password + `"`
	c.want(404, "POST", "/api/users", `{}`) // nadie crea una cuenta con una contraseña que sabe
	for _, bad := range []string{`{"password":"otra clave larga",` + proof + `}`, `{"role":"dios",` + proof + `}`, `{"max_servers":-1,` + proof + `}`,
		`{"max_ram_mb":-1,` + proof + `}`} {
		c.want(400, "PATCH", other, bad)
	}
	c.want(200, "PATCH", other, `{"can_create":false,"max_servers":5,"max_ram_mb":8192,`+proof+`}`).into(t, &users[1])
	if users[1].CanCreate || users[1].MaxServers != 5 || users[1].MaxRAMMB != 8192 {
		t.Errorf("%+v", users[1])
	}
	ana.want(403, "POST", "/api/instances", `{"name":"Otro","template":"testgame","limits":{"ram_mb":512}}`) // con la misma sesión
	c.want(200, "PATCH", other, `{"role":"admin",`+proof+`}`)
	ana.want(401, "GET", "/api/me", "") // sus sesiones se cierran
	c.want(200, "PATCH", other, `{"role":"member",`+proof+`}`)
	c.want(409, "PATCH", me, `{"role":"member",`+proof+`}`)
	c.want(409, "PATCH", me, `{"suspended":true,`+proof+`}`)
	c.want(409, "DELETE", me+"/totp", "{}")
	c.want(409, "DELETE", me, "{"+proof+"}")
	if audit := c.want(200, "GET", "/api/audit", "").body; !strings.Contains(audit, "no puede crear servidores, hasta 5 servidores, hasta 8192 MB") {
		t.Error(audit)
	}
}

// Suspender cierra sus sesiones, apaga sus servidores y no deja entrar ni encender.
func TestSuspendedAccounts(t *testing.T) {
	h := setup(t, "")
	c, ana := h.admin(), h.owner("ana")
	id := ana.instance()
	ana.want(202, "POST", "/api/instances/"+id+"/start", "")
	ana.state(id, instance.StateRunning)
	path := "/api/users/" + h.account("ana").ID
	c.want(400, "PATCH", path, `{"suspended":true}`)
	c.want(200, "PATCH", path, body(m{"suspended": true, "admin_password": password}))
	ana.want(401, "GET", "/api/me", "")
	if r := ana.want(403, "POST", "/api/login", creds("ana", password)); !strings.Contains(r.body, "auth.suspended") {
		t.Error(r.body)
	}
	ana.want(401, "POST", "/api/login", creds("ana", "no es la suya")) // sin la contraseña no se dice nada
	inst, err := h.api.Manager.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(patience); inst.View().State != instance.StateStopped; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no se apagó: %+v", inst.View())
		}
	}
	if _, err := h.api.Manager.Start(id); err == nil {
		t.Error("se encendió un servidor de una cuenta suspendida")
	}
	c.want(200, "PATCH", path, body(m{"suspended": false, "admin_password": password}))
	ana.want(200, "POST", "/api/login", creds("ana", password))
	ana.want(202, "POST", "/api/instances/"+id+"/start", "")
}

// Borrar una cuenta con servidores pide decir cuántos son; se apagan y se van con ella.
func TestDeletingAnAccountWithServers(t *testing.T) {
	h := setup(t, "")
	c, ana := h.admin(), h.owner("ana")
	id := ana.instance()
	mine := c.instance()
	ana.want(202, "POST", "/api/instances/"+id+"/start", "")
	ana.state(id, instance.StateRunning)
	path := "/api/users/" + h.account("ana").ID
	if r := c.want(409, "DELETE", path, body(m{"admin_password": password})); !strings.Contains(r.body, `"count":"1"`) || strings.Contains(r.body, "Mundo") {
		t.Error(r.body)
	}
	c.want(409, "DELETE", path, body(m{"admin_password": password, "servers": 2}))
	ana.want(200, "GET", "/api/instances/"+id, "") // nada cambió
	c.want(204, "DELETE", path, body(m{"admin_password": password, "servers": 1}))
	if _, err := h.api.Manager.Get(id); err == nil {
		t.Error("su servidor sigue ahí")
	}
	ana.want(401, "GET", "/api/me", "")
	c.want(404, "DELETE", path, body(m{"admin_password": password}))
	// Al único administrador no se le borra nada.
	c.want(409, "DELETE", "/api/users/"+h.account("admin").ID, body(m{"admin_password": password, "servers": 1}))
	c.want(200, "GET", "/api/instances/"+mine, "")
}

// Cambiar una cuenta y borrarla piden la contraseña de quien actúa: una sesión robada no basta para dejarse una
// puerta abierta. Los intentos comparten el límite del inicio de sesión.
func TestAdminActionsNeedTheActorsPassword(t *testing.T) {
	h := setup(t, "")
	c, ana := h.admin(), h.owner("ana")
	other := "/api/users/" + h.account("ana").ID
	good := m{"role": "admin", "admin_password": password}
	for _, change := range []m{{"role": "admin"}, {"can_create": false}, {"max_servers": 9}, {"suspended": true}} {
		for _, wrong := range []any{nil, "", "mala mala mala"} {
			in := m{}
			for k, v := range change {
				in[k] = v
			}
			if wrong != nil {
				in["admin_password"] = wrong
			}
			if r := c.want(400, "PATCH", other, body(in)); r.code() != "invalid_request" || !strings.Contains(r.body, `"field":"admin_password"`) {
				t.Errorf("%v: %s", in, r.body)
			}
		}
		c.want(200, "PATCH", other, body(m{"can_create": true, "admin_password": password})) // el límite de intentos se mira abajo
	}
	for _, in := range []string{"{}", `{"admin_password":""}`} {
		if r := c.want(400, "DELETE", other, in); !strings.Contains(r.body, `"field":"admin_password"`) {
			t.Errorf("%s: %s", in, r.body)
		}
	}
	c.want(400, "DELETE", other+"/totp", "{}")
	ana.want(200, "GET", "/api/me", "") // nada cambió, ni se cerró su sesión
	if u := h.account("ana"); u.Role != store.RoleMember || !u.CanCreate || u.MaxServers != store.DefaultMaxServers || u.Suspended {
		t.Errorf("una petición sin prueba cambió algo: %+v", u)
	}
	ana.want(403, "PATCH", other, body(good))
	c.want(404, "PATCH", "/api/users/nadie", body(good))
	c.want(404, "DELETE", "/api/users/nadie", "{}")
	c.want(200, "PATCH", other, body(good))
	c.want(204, "DELETE", other, body(m{"admin_password": password}))
	ana.want(401, "GET", "/api/me", "")

	audit := c.want(200, "GET", "/api/audit", "").body
	for _, want := range []string{"user.update", "user.delete", "falta la contraseña o el código de quien actúa"} {
		if !strings.Contains(audit, want) {
			t.Errorf("la auditoría no tiene %q: %s", want, audit)
		}
	}
	if strings.Contains(audit, "mala mala") || strings.Contains(audit, password) {
		t.Error("la contraseña quedó en la auditoría")
	}
	h.owner("beto")
	path := "/api/users/" + h.account("beto").ID
	for range 5 {
		c.want(400, "PATCH", path, body(m{"role": "admin", "admin_password": "mala mala mala"}))
	}
	if r := c.want(429, "PATCH", path, body(good)); r.header.Get("Retry-After") == "" || r.code() != "too_many_requests" {
		t.Errorf("%v %s", r.header, r.body)
	}
}

// Quien administra ve en la auditoría las cuentas y los ajustes, no lo que pasa en los servidores: eso lo ve su dueño.
func TestAuditIsSplit(t *testing.T) {
	h := setup(t, "")
	adm, ana := h.admin(), h.owner("ana")
	id := ana.named("Mundo privado")
	ana.want(200, "PATCH", "/api/instances/"+id, `{"name":"Otro privado"}`)
	gone := ana.named("Para borrar")
	ana.want(204, "DELETE", "/api/instances/"+gone, "")
	if r := adm.want(200, "GET", "/api/audit?limit=500", "").body; strings.Contains(r, "instance.") || strings.Contains(r, "privado") || strings.Contains(r, "Para borrar") ||
		strings.Contains(r, id) || !strings.Contains(r, `"login"`) {
		t.Error(r)
	}
	if r := ana.want(200, "GET", "/api/instances/"+id+"/audit", "").body; !strings.Contains(r, "instance.create") || !strings.Contains(r, "instance.update") || strings.Contains(r, gone) {
		t.Error(r)
	}
	ana.want(400, "GET", "/api/instances/"+id+"/audit?limit=0", "")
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
