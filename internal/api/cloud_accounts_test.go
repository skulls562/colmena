package api

import (
	"errors"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/store"
)

const otherKey = "AAAAA-AAAAA-AAAAA-AAAAA-AAAAA-A"

// cloudServer conecta el Drive de subject, crea la clave y sube una copia de un servidor nuevo de c.
func cloudServer(t *testing.T, h *harness, f *fakeGoogle, c *client, subject string) (id, copyID, key string) {
	t.Helper()
	connectDriveAs(t, h, f, c, subject)
	var made cloudKeyView
	c.want(200, "POST", "/api/cloud/key", proof).into(t, &made)
	id = c.instance()
	copyID = makeBackup(c, id)
	c.done(id, c.want(202, "POST", "/api/instances/"+id+"/backups/"+copyID+"/upload", ""))
	return id, copyID, made.Key
}

func cloudCopies(t *testing.T, c *client) []cloud.Copy {
	t.Helper()
	var list []cloud.Copy
	c.want(200, "GET", "/api/cloud/backups", "").into(t, &list)
	return list
}

func fails(t *testing.T, c *client, status int, code, method, path, in string) {
	t.Helper()
	if r := c.want(status, method, path, in); !strings.Contains(r.body, code) {
		t.Errorf("%s %s: quería %s y dio %s", method, path, code, r.body)
	}
}

func TestEachAccountHasItsOwnCloud(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	ana, beto := h.owner("ana"), h.owner("beto")
	anaID, anaCopy, anaKey := cloudServer(t, h, f, ana, "sub-ana")

	// Sin conectar nada, ni la dueña del equipo ni otra cuenta ven la clave o las copias ajenas.
	for _, who := range []*client{adm, beto} {
		if r := who.want(200, "GET", "/api/cloud", ""); !strings.Contains(r.body, `"drive":"off"`) || !strings.Contains(r.body, `"key":"none"`) || strings.Contains(r.body, "@") {
			t.Error(r.body)
		}
		fails(t, who, 409, "cloud.no_key", "POST", "/api/cloud/key/show", proof)
		fails(t, who, 409, "cloud.no_key", "GET", "/api/cloud/backups", "")
		fails(t, who, 409, "cloud.no_key", "POST", "/api/cloud/backups/"+anaID+"/"+anaCopy+"/recover", `{}`)
		who.want(404, "GET", "/api/instances/"+anaID+"/cloud", "")
		who.want(404, "POST", "/api/instances/"+anaID+"/cloud/"+anaCopy+"/fetch", "")
	}

	// Con su propia nube tampoco, y su clave es otra.
	betoID, betoCopy, betoKey := cloudServer(t, h, f, beto, "sub-beto")
	if betoKey == anaKey {
		t.Fatal("las dos cuentas comparten clave")
	}
	if list := cloudCopies(t, beto); len(list) != 1 || list[0].Server != betoID || list[0].ID != betoCopy {
		t.Errorf("beto ve %+v", list)
	}
	if list := cloudCopies(t, ana); len(list) != 1 || list[0].Server != anaID {
		t.Errorf("ana ve %+v", list)
	}
	fails(t, beto, 404, "cloud.not_found", "POST", "/api/cloud/backups/"+anaID+"/"+anaCopy+"/recover", `{}`)

	// Desconectar lo suyo no toca lo de la otra.
	beto.want(200, "DELETE", "/api/cloud/drive", "")
	if r := ana.want(200, "GET", "/api/cloud", ""); !strings.Contains(r.body, `"drive":"ok"`) || !strings.Contains(r.body, `"key":"ready"`) {
		t.Error(r.body)
	}
}

// La misma cuenta de Google pasa a otra cuenta de Colmena: sin la clave no se abre ni se mezcla nada.
func TestTheSameGoogleAccountDoesNotOpenTheFilesOfAnother(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	ana, beto := h.owner("ana"), h.owner("beto")
	anaID, anaCopy, anaKey := cloudServer(t, h, f, ana, "sub-casa")
	before := uploaded(h)
	ana.want(204, "DELETE", "/api/me/google", "")

	connectDriveAs(t, h, f, beto, "sub-casa")
	fails(t, beto, 409, "cloud.no_key", "GET", "/api/cloud/backups", "")
	fails(t, beto, 409, "cloud.no_key", "POST", "/api/cloud/key/show", proof)
	fails(t, beto, 409, "cloud.key_elsewhere", "POST", "/api/cloud/key", proof)
	fails(t, beto, 409, "cloud.wrong_key", "PUT", "/api/cloud/key", body(m{"key": otherKey, "admin_password": password}))
	fails(t, beto, 409, "cloud.no_key", "POST", "/api/cloud/backups/"+anaID+"/"+anaCopy+"/recover", `{}`)
	if uploaded(h) != before {
		t.Error("cambió lo guardado en la nube")
	}

	// La clave sigue siendo de ana.
	var shown cloudKeyView
	ana.want(200, "POST", "/api/cloud/key/show", proof).into(t, &shown)
	if shown.Key != anaKey {
		t.Errorf("la clave de ana cambió: %q", shown.Key)
	}
}

// Una clave escrita antes de conectar Drive que no es la de lo que hay allí se dice al listar y no se sube con ella.
func TestAWrongKeyIsSaidAndNothingIsUploadedWithIt(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	ana, beto := h.owner("ana"), h.owner("beto")
	cloudServer(t, h, f, ana, "sub-casa")
	ana.want(204, "DELETE", "/api/me/google", "")
	before := uploaded(h)

	beto.want(200, "PUT", "/api/cloud/key", body(m{"key": otherKey, "admin_password": password}))
	connectDriveAs(t, h, f, beto, "sub-casa")
	fails(t, beto, 409, "cloud.wrong_key", "GET", "/api/cloud/backups", "")
	id := beto.instance()
	copyID := makeBackup(beto, id)
	var started struct{ ID string }
	beto.want(202, "POST", "/api/instances/"+id+"/backups/"+copyID+"/upload", "").into(t, &started)
	if got := beto.ended(id, started.ID); got.Status != "failed" || uploaded(h) != before {
		t.Errorf("se subió con otra clave: %+v", got)
	}
}

// Quitar una cuenta borra su token y su clave; sus archivos siguen en su Drive y nadie más los abre.
func TestRemovingAnAccountRemovesItsTokenAndKey(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	ana := h.owner("ana")
	cloudServer(t, h, f, ana, "sub-casa")
	before, user := uploaded(h), h.account("ana")

	adm.want(204, "DELETE", "/api/users/"+user.ID, body(m{"servers": 1, "admin_password": password}))
	if sealed, err := h.api.Store.Setting(ctx, store.CloudKeySetting(user.ID)); err != nil || sealed != "" {
		t.Fatalf("quedó la clave: %q %v", sealed, err)
	}
	if _, err := h.api.Store.GoogleByUser(ctx, user.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("quedó el vínculo: %v", err)
	}
	if _, err := h.api.Auth.DriveToken(ctx, user.ID); err == nil {
		t.Fatal("sigue dando acceso a su Drive")
	}
	if uploaded(h) != before {
		t.Error("cambió lo guardado en la nube")
	}
	connectDriveAs(t, h, f, adm, "sub-casa")
	fails(t, adm, 409, "cloud.no_key", "GET", "/api/cloud/backups", "")
	fails(t, adm, 409, "cloud.key_elsewhere", "POST", "/api/cloud/key", proof)
}

// La nube de un servidor compartido es la de su dueña, la use quien la use.
func TestASharedServerUsesItsOwnersCloud(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	op := h.member(adm, "opera", store.LevelOperator)
	connectDriveAs(t, h, f, op, "sub-opera")
	op.want(200, "POST", "/api/cloud/key", proof)
	id, _, _ := cloudServer(t, h, f, adm, "sub-admin")
	copyID := makeBackup(op, id)
	op.done(id, op.want(202, "POST", "/api/instances/"+id+"/backups/"+copyID+"/upload", ""))
	if list := cloudCopies(t, op); len(list) != 0 {
		t.Errorf("fue a parar a la nube de quien no es: %+v", list)
	}
	if list := cloudCopies(t, adm); len(list) != 2 {
		t.Errorf("no está en la nube de su dueña: %+v", list)
	}
	op.want(403, "POST", "/api/instances/"+id+"/cloud/"+copyID+"/fetch", "")
}

// legacyCloud deja la base como antes: una sola clave para el equipo y la cuenta que la tenía.
func legacyCloud(t *testing.T, h *harness, user, key, holder string) {
	t.Helper()
	sealed := h.api.Auth.SealSecret("cloud.key", strings.ReplaceAll(key, "-", ""))
	for name, value := range map[string]string{"cloud.key": sealed, "cloud.owner": holder, store.CloudKeySetting(user): ""} {
		if err := h.api.Store.SetSetting(ctx, name, value); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTheSingleCloudKeyMovesToWhoeverHadIt(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	ana := h.owner("ana")
	id, _, key := cloudServer(t, h, f, ana, "sub-ana")
	legacyCloud(t, h, h.account("ana").ID, key, h.account("ana").ID)

	for range 2 { // abrir otra vez no cambia nada
		if _, err := cloud.New(h.api.Cloud.Options); err != nil {
			t.Fatal(err)
		}
	}
	if list := cloudCopies(t, ana); len(list) != 1 || list[0].Server != id {
		t.Fatalf("perdió sus copias: %+v", list)
	}
	for _, old := range []string{"cloud.key", "cloud.owner"} {
		if v, err := h.api.Store.Setting(ctx, old); err != nil || v != "" {
			t.Errorf("%s: %q %v", old, v, err)
		}
	}
	fails(t, adm, 409, "cloud.no_key", "POST", "/api/cloud/key/show", proof)
}

// Una clave suelta, sin cuenta anotada, es de la dueña del equipo; la de una cuenta que ya no está, de nadie.
func TestALooseSingleCloudKey(t *testing.T) {
	h := setup(t, "")
	h.admin()
	ana := h.owner("ana")
	admID := h.account("admin").ID

	legacyCloud(t, h, admID, otherKey, "cuenta-borrada")
	if _, err := cloud.New(h.api.Cloud.Options); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{admID, h.account("ana").ID} {
		if v, _ := h.api.Store.Setting(ctx, store.CloudKeySetting(user)); v != "" {
			t.Error("la clave de una cuenta borrada pasó a otra")
		}
	}
	legacyCloud(t, h, admID, otherKey, "")
	if _, err := cloud.New(h.api.Cloud.Options); err != nil {
		t.Fatal(err)
	}
	if v, _ := h.api.Store.Setting(ctx, store.CloudKeySetting(admID)); v == "" {
		t.Error("la clave suelta se perdió")
	}
	fails(t, ana, 409, "cloud.no_key", "POST", "/api/cloud/key/show", proof)
}
