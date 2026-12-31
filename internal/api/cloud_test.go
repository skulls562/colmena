package api

import (
	"context"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// fakeCloud es la nube cifrada en memoria: cada cuenta de Google tiene la suya y con otra clave no se ve nada, como
// con rclone crypt.
type fakeCloud struct {
	mu    sync.Mutex
	files map[string][]byte // "drive/clave/ruta"
	// drive dice qué cuenta de Google usa una cuenta de Colmena.
	drive func(ctx context.Context, user string) (string, error)
	// extra añade bytes a lo que se baja, para probar que no se admite más de lo anunciado.
	extra     int
	onConnect func(ctx context.Context, user string, k cloud.Key) error
}

type fakeRemote struct {
	f     *fakeCloud
	drive string
	key   cloud.Key
}

func (r fakeRemote) prefix() string { return r.drive + "/" + string(r.key) + "/" }

func (f *fakeCloud) connect(ctx context.Context, user string, k cloud.Key) (cloud.Remote, error) {
	// Como rclone: primero el acceso y luego lo demás.
	drive, err := f.drive(ctx, user)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	hook := f.onConnect
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, user, k); err != nil {
			return nil, err
		}
	}
	return fakeRemote{f, drive, k}, nil
}

func (r fakeRemote) Stored(context.Context) (int, error) {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	n := 0
	for name := range r.f.files {
		if strings.HasPrefix(name, r.drive+"/") {
			n++
		}
	}
	return n, nil
}

func (r fakeRemote) List(context.Context) ([]cloud.Entry, error) {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	out := []cloud.Entry{}
	for _, name := range slices.Sorted(maps.Keys(r.f.files)) {
		if path, ok := strings.CutPrefix(name, r.prefix()); ok {
			out = append(out, cloud.Entry{Path: path, Size: int64(len(r.f.files[name]))})
		}
	}
	return out, nil
}

func (r fakeRemote) Put(_ context.Context, file, name string) error {
	data, err := os.ReadFile(file)
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	r.f.files[r.prefix()+name] = data
	return err
}

func (r fakeRemote) Get(_ context.Context, name string, w io.Writer) error {
	r.f.mu.Lock()
	data := slices.Clone(r.f.files[r.prefix()+name])
	data = append(data, make([]byte, r.f.extra)...)
	r.f.mu.Unlock()
	_, err := w.Write(data)
	return err
}

func (r fakeRemote) Folder(ctx context.Context, dir string) ([]cloud.Entry, error) {
	list, err := r.List(ctx)
	out := []cloud.Entry{}
	for _, e := range list {
		if rel, ok := strings.CutPrefix(e.Path, dir+"/"); ok {
			out = append(out, cloud.Entry{Path: rel, Size: e.Size, At: time.Now()})
		}
	}
	return out, err
}

func (r fakeRemote) Send(ctx context.Context, file, name string, _ int64) error {
	return r.Put(ctx, file, name)
}

func (r fakeRemote) Delete(_ context.Context, names []string, _ bool) error {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	for _, n := range names {
		delete(r.f.files, r.prefix()+n)
	}
	return nil
}

func (r fakeRemote) Free(context.Context) (int64, bool, error) { return 0, false, nil }

func (c *client) ended(id, taskID string) task.Task {
	c.h.t.Helper()
	for deadline := time.Now().Add(patience); ; time.Sleep(10 * time.Millisecond) {
		var v task.Task
		c.want(200, "GET", "/api/instances/"+id+"/tasks/"+taskID, "").into(c.h.t, &v)
		if v.Finished() {
			return v
		}
		if time.Now().After(deadline) {
			c.h.t.Fatalf("la tarea no terminó: %+v", v)
		}
	}
}

func (c *client) done(id string, r reply) task.Task {
	c.h.t.Helper()
	var v task.Task
	r.into(c.h.t, &v)
	v = c.ended(id, v.ID)
	if v.Status != task.Done {
		c.h.t.Fatalf("%+v", v)
	}
	return v
}

var proof = body(m{"admin_password": password})

// connectDrive vincula la cuenta con permiso de Drive.
func connectDrive(t *testing.T, h *harness, f *fakeGoogle, adm *client) {
	t.Helper()
	connectDriveAs(t, h, f, adm, "sub-admin")
}

// connectDriveAs vincula la cuenta con el Drive de la cuenta de Google subject.
func connectDriveAs(t *testing.T, h *harness, f *fakeGoogle, adm *client, subject string) {
	t.Helper()
	b := h.browser()
	b.jar[cookieName] = adm.cookie
	f.scope = "openid email profile https://www.googleapis.com/auth/drive.file"
	if r := b.do("POST", "/api/me/google", body(m{"password": password, "drive": true})); r.status != 200 {
		t.Fatal(r.body)
	}
	f.approve(subject)
	f.wait()
	if v := b.step(200, "/api/me/google/poll", ""); v.Status != "confirm" {
		t.Fatalf("%+v", v)
	}
	if r := b.do("POST", "/api/me/google/confirm", ""); r.status != 200 || !strings.Contains(r.body, `"drive":"ok"`) {
		t.Fatal(r.body)
	}
}

func uploaded(h *harness) string {
	h.cloud.mu.Lock()
	defer h.cloud.mu.Unlock()
	out := ""
	for _, name := range slices.Sorted(maps.Keys(h.cloud.files)) {
		out += name + string(h.cloud.files[name])
	}
	return out
}

func makeBackup(c *client, id string) string {
	c.h.t.Helper()
	return c.done(id, c.want(202, "POST", "/api/instances/"+id+"/backups", "{}")).Ref
}

func TestCloudUploadFetchAndRecover(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	id := adm.instance()
	adm.want(201, "POST", "/api/instances/"+id+"/files/mkdir", `{"path":"mundo"}`)
	adm.want(200, "PUT", "/api/instances/"+id+"/files/content", `{"path":"mundo/nivel.dat","content":"de la nube"}`)
	copyID := makeBackup(adm, id)

	// Sin Drive o sin clave no hay nada que subir.
	adm.want(409, "POST", "/api/instances/"+id+"/backups/"+copyID+"/upload", "")
	connectDrive(t, h, f, adm)
	adm.want(409, "POST", "/api/instances/"+id+"/backups/"+copyID+"/upload", "")

	// La clave pide confirmar quién eres, se crea una sola vez y no queda en la auditoría ni en el registro.
	adm.want(400, "POST", "/api/cloud/key", "{}")
	var made cloudKeyView
	adm.want(200, "POST", "/api/cloud/key", proof).into(t, &made)
	if len(strings.ReplaceAll(made.Key, "-", "")) != 26 {
		t.Fatalf("clave %q", made.Key)
	}
	adm.want(409, "POST", "/api/cloud/key", proof)
	var shown cloudKeyView
	adm.want(200, "POST", "/api/cloud/key/show", proof).into(t, &shown)
	status := adm.want(200, "GET", "/api/cloud", "").body
	audit := adm.audit().body
	sealed, _ := h.api.Store.Setting(ctx, store.CloudKeySetting(h.account("admin").ID))
	plain := strings.ReplaceAll(made.Key, "-", "")
	for _, where := range []string{status, audit, sealed, h.log.String()} {
		if strings.Contains(where, made.Key) || strings.Contains(where, plain) {
			t.Error("la clave quedó a la vista")
		}
	}
	if shown.Key != made.Key || !strings.Contains(status, `"drive":"ok"`) || !strings.Contains(status, `"key":"ready"`) {
		t.Fatalf("%q %s", shown.Key, status)
	}

	up := adm.done(id, adm.want(202, "POST", "/api/instances/"+id+"/backups/"+copyID+"/upload", ""))
	if up.Kind != "backup_upload" {
		t.Errorf("%+v", up)
	}
	if strings.Contains(uploaded(h), "supersecreto") {
		t.Error("salió una variable secreta")
	}
	var list serverCloudView
	adm.want(200, "GET", "/api/instances/"+id+"/cloud", "").into(t, &list)
	if !list.Ready || len(list.Backups) != 1 || list.Backups[0].ID != copyID || list.Backups[0].Server != id {
		t.Fatalf("%+v", list)
	}

	// Traerla: aparece como una copia más, que se restaura como cualquiera.
	adm.done(id, adm.want(202, "POST", "/api/instances/"+id+"/cloud/"+copyID+"/fetch", ""))
	var local []backup.Backup
	adm.want(200, "GET", "/api/instances/"+id+"/backups", "").into(t, &local)
	if len(local) != 2 || local[0].Reason != backup.ReasonCloud {
		t.Fatalf("%+v", local)
	}
	adm.want(200, "PUT", "/api/instances/"+id+"/files/content", `{"path":"mundo/nivel.dat","content":"estropeado"}`)
	adm.done(id, adm.want(202, "POST", "/api/instances/"+id+"/backups/"+local[0].ID+"/restore", "{}"))
	if r := adm.want(200, "GET", "/api/instances/"+id+"/files/content?path=mundo/nivel.dat", ""); !strings.Contains(r.body, "de la nube") {
		t.Error(r.body)
	}

	// Recuperarla como servidor nuevo, como en otro equipo.
	var made2 cloud.Recovering
	adm.want(202, "POST", "/api/cloud/backups/"+id+"/"+copyID+"/recover", `{"name":"Recuperado"}`).into(t, &made2)
	if got := adm.ended(made2.Instance, made2.Task.ID); got.Status != task.Done {
		t.Fatalf("%+v", got)
	}
	var v instance.View
	adm.want(200, "GET", "/api/instances/"+made2.Instance, "").into(t, &v)
	if v.Name != "Recuperado" || v.Install.Status != instance.InstallReady || v.Autostart || v.Restart.Enabled {
		t.Errorf("%+v", v)
	}
	if r := adm.want(200, "GET", "/api/instances/"+made2.Instance+"/files/content?path=mundo/nivel.dat", ""); !strings.Contains(r.body, "de la nube") {
		t.Error(r.body)
	}

	// Una clave que no abre lo que hay no sustituye a la buena.
	if r := adm.want(409, "PUT", "/api/cloud/key", body(m{"key": "AAAAA-AAAAA-AAAAA-AAAAA-AAAAA-A", "admin_password": password})); !strings.Contains(r.body, "cloud.wrong_key") {
		t.Error(r.body)
	}
	adm.want(200, "POST", "/api/cloud/key/show", proof).into(t, &shown)
	if shown.Key != made.Key {
		t.Errorf("la clave cambió: %q", shown.Key)
	}
	adm.want(400, "PUT", "/api/cloud/key", body(m{"key": "corta", "admin_password": password}))
}

func TestCloudDownloadsAreNotTrusted(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	id := adm.instance()
	connectDrive(t, h, f, adm)
	adm.want(200, "POST", "/api/cloud/key", proof)
	copyID := makeBackup(adm, id)
	adm.done(id, adm.want(202, "POST", "/api/instances/"+id+"/backups/"+copyID+"/upload", ""))
	instances := func() int {
		var list []instance.View
		adm.want(200, "GET", "/api/instances", "").into(t, &list)
		return len(list)
	}

	// Manda más de lo que anunció.
	h.cloud.extra = 1 << 20
	var started task.Task
	adm.want(202, "POST", "/api/instances/"+id+"/cloud/"+copyID+"/fetch", "").into(t, &started)
	if got := adm.ended(id, started.ID); got.Status != task.Failed {
		t.Errorf("%+v", got)
	}
	h.cloud.extra = 0

	// El archivo de la nube no es una copia: no queda ni la ficha ni el servidor a medio crear.
	h.cloud.mu.Lock()
	for name := range h.cloud.files {
		if strings.HasSuffix(name, ".tar.zst") {
			h.cloud.files[name] = []byte("basura")
		}
	}
	h.cloud.mu.Unlock()
	var made cloud.Recovering
	adm.want(202, "POST", "/api/cloud/backups/"+id+"/"+copyID+"/recover", `{}`).into(t, &made)
	for deadline := time.Now().Add(patience); instances() != 1; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("el servidor a medias no se borró")
		}
	}
	var local []backup.Backup
	adm.want(200, "GET", "/api/instances/"+id+"/backups", "").into(t, &local)
	if len(local) != 1 {
		t.Errorf("%+v", local)
	}
	adm.want(404, "POST", "/api/instances/"+id+"/cloud/noexiste/fetch", "")
}

func TestDriveTokenFollowsTheAccount(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	if _, err := h.api.Auth.DriveToken(ctx, h.account("admin").ID); err == nil {
		t.Fatal("sin conectar no hay acceso")
	}
	connectDrive(t, h, f, adm)
	for range 2 {
		a, err := h.api.Auth.DriveToken(ctx, h.account("admin").ID)
		if err != nil || a.Access != "acceso-secreto" || a.Refresh != "renovar-secreto" {
			t.Fatalf("%v", err)
		}
	}
	if f.refreshed != 1 {
		t.Errorf("renovaciones: %d", f.refreshed)
	}
	// Desconectar vale al instante, también con el token en memoria.
	adm.want(200, "DELETE", "/api/cloud/drive", "")
	if _, err := h.api.Auth.DriveToken(ctx, h.account("admin").ID); err == nil {
		t.Fatal("desconectado y sigue dando acceso")
	}
	g, err := h.api.Store.GoogleByUser(ctx, h.account("admin").ID)
	if err != nil || g.SealedRefresh != "" || g.DriveState != store.DriveOff {
		t.Errorf("%v %+v", err, g)
	}
	// Google deja de aceptarlo: queda para volver a conectar.
	connectDrive(t, h, f, adm)
	f.revoked = true
	if _, err := h.api.Auth.DriveToken(ctx, h.account("admin").ID); err == nil {
		t.Fatal("permiso revocado y sigue dando acceso")
	}
	if r := adm.want(200, "GET", "/api/cloud", ""); !strings.Contains(r.body, `"drive":"broken"`) {
		t.Error(r.body)
	}
}

// Un intento de conectar Drive que estaba a medias no lo vuelve a conectar después de desconectar.
func TestDisconnectCancelsPendingDriveLinks(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	b := h.browser()
	b.jar[cookieName] = adm.cookie
	f.scope = "openid email profile https://www.googleapis.com/auth/drive.file"
	if r := b.do("POST", "/api/me/google", body(m{"password": password, "drive": true})); r.status != 200 {
		t.Fatal(r.body)
	}
	f.approve("sub-admin")
	f.wait()
	b.step(200, "/api/me/google/poll", "")
	adm.want(200, "DELETE", "/api/cloud/drive", "")
	if r := b.do("POST", "/api/me/google/confirm", ""); r.status != 409 {
		t.Fatalf("%d %s", r.status, r.body)
	}
}

func TestCloudIsForTheRightPeople(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	op := h.member(adm, "opera", store.LevelOperator)
	// Cada cuenta tiene su nube; en un servidor compartido manda lo que su dueña deja hacer.
	op.want(200, "GET", "/api/cloud", "")
	op.want(403, "POST", "/api/instances/"+id+"/cloud/abc/fetch", "")
	h.areas("opera", store.CapView, nil)
	op.want(403, "GET", "/api/instances/"+id+"/cloud", "")
	op.want(403, "POST", "/api/instances/"+id+"/backups/abc/upload", "")
}

// Si Drive se desconecta mientras se prepara la copia, no llega a subirse con el acceso viejo.
func TestUploadChecksDriveBeforePut(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	id := adm.instance()
	connectDrive(t, h, f, adm)
	adm.want(200, "POST", "/api/cloud/key", proof)
	copyID := makeBackup(adm, id)

	calls := 0
	h.cloud.onConnect = func(c context.Context, user string, _ cloud.Key) error {
		calls++
		if _, err := h.api.Auth.DriveToken(c, user); err != nil {
			return err
		}
		if calls == 1 {
			return h.api.Auth.DisconnectDrive(c, user)
		}
		return nil
	}
	var started task.Task
	adm.want(202, "POST", "/api/instances/"+id+"/backups/"+copyID+"/upload", "").into(t, &started)
	if got := adm.ended(id, started.ID); got.Status != task.Failed {
		t.Fatalf("subió después de desconectar Drive: %+v", got)
	}
	if uploaded(h) != "" {
		t.Error("se subieron archivos tras desconectar Drive")
	}
}

// Open no puede dar por buena una clave para otro Drive ni cachear una nube vacía donde luego otro subió con otra clave.
func TestCloudOpenRechecksAfterEmptyOrDriveChange(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	uid := h.account("admin").ID

	connectDriveAs(t, h, f, adm, "sub-vacio")
	adm.want(200, "POST", "/api/cloud/key", proof)
	if _, err := h.api.Cloud.Open(ctx, uid); err != nil {
		t.Fatalf("Drive vacío debía abrir: %v", err)
	}
	// Otro equipo sube a ese Drive con otra clave mientras estaba vacío.
	h.cloud.mu.Lock()
	h.cloud.files["sub-vacio/OTRACLAVEAAAAAAAAAAAAAAAAA/srv/copia.tar.zst"] = []byte("cifrado")
	h.cloud.mu.Unlock()
	if _, err := h.api.Cloud.Open(ctx, uid); err == nil || !strings.Contains(err.Error(), "no es la de las copias") {
		t.Fatalf("debía rechazar la clave tras aparecer copias con otra: %v", err)
	}

	// Incluso si antes se comprobó un Drive con archivos propios, al cambiar a otro Drive con otra clave debe fallar.
	var shown cloudKeyView
	adm.want(200, "POST", "/api/cloud/key/show", proof).into(t, &shown)
	plainKey := strings.ReplaceAll(shown.Key, "-", "")
	h.cloud.mu.Lock()
	delete(h.cloud.files, "sub-vacio/OTRACLAVEAAAAAAAAAAAAAAAAA/srv/copia.tar.zst")
	h.cloud.files["sub-vacio/"+plainKey+"/srv/mia.tar.zst"] = []byte("mia")
	h.cloud.files["sub-otro/OTRACLAVEAAAAAAAAAAAAAAAAA/srv/otra.tar.zst"] = []byte("ajena")
	h.cloud.mu.Unlock()
	if _, err := h.api.Cloud.Open(ctx, uid); err != nil {
		t.Fatalf("con archivo propio debía abrir: %v", err)
	}
	adm.want(204, "DELETE", "/api/me/google", "")
	connectDriveAs(t, h, f, adm, "sub-otro")
	if _, err := h.api.Cloud.Open(ctx, uid); err == nil || !strings.Contains(err.Error(), "no es la de las copias") {
		t.Fatalf("al cambiar a otro Drive con otra clave debía fallar: %v", err)
	}
}

// Desvincular Google anula también lo que estuviera a medias y no deja el permiso en memoria.
func TestUnlinkGoogleForgetsEverything(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	connectDrive(t, h, f, adm)
	id := h.account("admin").ID
	if _, err := h.api.Auth.DriveToken(ctx, id); err != nil {
		t.Fatal(err)
	}
	b := h.browser()
	b.jar[cookieName] = adm.cookie
	if r := b.do("POST", "/api/me/google", body(m{"password": password, "drive": true})); r.status != 200 {
		t.Fatal(r.body)
	}
	f.approve("sub-admin")
	f.wait()
	b.step(200, "/api/me/google/poll", "")
	adm.want(204, "DELETE", "/api/me/google", "")
	if r := b.do("POST", "/api/me/google/confirm", ""); r.status != 409 {
		t.Fatalf("se volvió a vincular: %d %s", r.status, r.body)
	}
	if _, err := h.api.Auth.DriveToken(ctx, id); err == nil {
		t.Error("desvinculada y sigue dando acceso")
	}
}

func TestCloudListingsAreRateLimitedPerUser(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	id := adm.instance()
	connectDrive(t, h, f, adm)
	adm.want(200, "POST", "/api/cloud/key", proof)
	guest := h.shareWith("invitada", store.Grant{Caps: store.CapView | store.CapBackups, Level: store.LevelViewer})

	for range cloudListsPerMinute {
		guest.want(200, "GET", "/api/instances/"+id+"/cloud", "")
	}
	for _, path := range []string{"/api/instances/" + id + "/cloud", "/api/cloud/backups", "/api/cloud/servers"} {
		r := guest.want(429, "GET", path, "")
		if r.header.Get("Retry-After") == "" || !strings.Contains(r.body, "api.cloud_rate_limit") {
			t.Fatalf("%s: %v %s", path, r.header, r.body)
		}
	}
	// El límite es por usuario: el spam de una invitada no bloquea a la dueña.
	adm.want(200, "GET", "/api/instances/"+id+"/cloud", "")
	adm.want(200, "GET", "/api/cloud/backups", "")
	adm.want(200, "GET", "/api/cloud/servers", "")
}
