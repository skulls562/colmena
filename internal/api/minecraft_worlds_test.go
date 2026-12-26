package api

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/restart"
	"github.com/skulls562/colmena/internal/store"
)

// levelDat es un level.dat mínimo de esa versión de Minecraft.
func levelDat(version string) string {
	text := func(s string) string { return string(binary.BigEndian.AppendUint16(nil, uint16(len(s)))) + s }
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	fmt.Fprintf(w, "\x0a%s\x0a%s\x0a%s\x08%s%s\x00\x00\x00", text(""), text("Data"), text("Version"), text("Name"), text(version))
	_ = w.Close()
	return b.String()
}

func zipText(t *testing.T, tree map[string]string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, content := range tree {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// plant escribe archivos en la carpeta de una instancia.
func (h *harness) plant(id string, tree map[string]string) string {
	h.t.Helper()
	inst, err := h.api.Manager.Get(id)
	if err != nil {
		h.t.Fatal(err)
	}
	for name, content := range tree {
		full := filepath.Join(inst.Dir(), filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			h.t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			h.t.Fatal(err)
		}
	}
	return inst.Dir()
}

func exists(parts ...string) bool { _, err := os.Stat(filepath.Join(parts...)); return err == nil }

func TestWorldReset(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id + "/minecraft/worlds"
	dir := h.plant(id, map[string]string{"world/level.dat": levelDat("26.3"), "world/region/a": "hola", "world/dimensions/minecraft/the_nether/region/a": "x", "world/datapacks/p.zip": "roto"})
	var v changedWorldView
	adm.want(200, "GET", base, "").into(t, &v)
	if len(v.Worlds) != 1 || !v.Worlds[0].Active || !v.Worlds[0].Exists || v.Worlds[0].MCVersion != "26.3" || !slices.Equal(v.Worlds[0].Datapacks, []string{"p.zip"}) || v.Worlds[0].Packs[0].Problem == "" {
		t.Fatalf("%+v", v)
	}
	opera, mira := h.editor(adm, "opera"), h.member(adm, "mira", store.RoleViewer)
	mira.want(200, "GET", base, "")
	opera.want(403, "POST", base+"/reset", `{"name":"world"}`)
	mira.want(403, "GET", base+"/world/download", "")

	for body, status := range map[string]int{`{}`: 400, `{"name":"World"}`: 404, `{"name":"world","dimension":"../x"}`: 404, `{"name":"world","seed":"a\nb"}`: 400, `{"name":"../world"}`: 404} {
		if r := adm.do("POST", base+"/reset", body); r.status != status {
			t.Errorf("%s: %d %s", body, r.status, r.body)
		}
	}
	if list := adm.backups(id); len(list) != 0 {
		t.Errorf("lo que no se puede hacer no gasta una copia: %+v", list)
	}
	adm.want(200, "POST", base+"/reset", `{"name":"world","dimension":"nether"}`).into(t, &v)
	if exists(dir, "world/dimensions/minecraft/the_nether") || !exists(dir, "world/region/a") || v.Backup == "" {
		t.Errorf("%+v", v)
	}
	adm.want(200, "POST", base+"/reset", `{"name":"world","seed":"42"}`).into(t, &v)
	if exists(dir, "world/region") || !exists(dir, "world/datapacks/p.zip") || v.NextSeed != "42" || v.Worlds[0].Exists {
		t.Errorf("%+v", v)
	}
	list := adm.backups(id)
	if len(list) != 2 || list[0].Reason != reasonWorld || list[0].Status != backup.StatusReady || list[0].ID != v.Backup || list[0].User != "admin" {
		t.Fatalf("%+v", list)
	}
	// Y con esa copia se vuelve atrás de verdad.
	if done := adm.finish(id, adm.do("POST", "/api/instances/"+id+"/backups/"+v.Backup+"/restore", "{}")); done.Error != "" {
		t.Fatal(done.Error)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "world", "region", "a")); string(data) != "hola" {
		t.Errorf("no volvió: %q", data)
	}
	if r := adm.want(200, "GET", "/api/audit", ""); !strings.Contains(r.body, `"action":"world.reset"`) || !strings.Contains(r.body, "world (nether)") {
		t.Error(r.body)
	}

	// Encendido no se toca nada, ni aunque el encendido llegue a la vez.
	adm.want(202, "POST", "/api/instances/"+id+"/start", "")
	adm.state(id, instance.StateRunning)
	for _, r := range []reply{adm.do("POST", base+"/reset", `{"name":"world"}`), adm.upload(base+"/upload?replace=true", map[string]string{"m.zip": "x"})} {
		if r.status != 409 || !strings.Contains(r.body, "apaga el servidor") {
			t.Errorf("%d %s", r.status, r.body)
		}
	}
	// Bajar el mundo sí se puede: el juego deja de guardar mientras se lee.
	if r := adm.do("GET", base+"/world/download", ""); r.status != 200 || !strings.HasPrefix(r.body, "PK") {
		t.Errorf("descarga en marcha: %d", r.status)
	}
	if !exists(dir, "world/region/a") {
		t.Error("se borró con el servidor encendido")
	}
}

func (c *client) backups(id string) []backup.Backup {
	c.h.t.Helper()
	var list []backup.Backup
	c.want(200, "GET", "/api/instances/"+id+"/backups", "").into(c.h.t, &list)
	return list
}

func TestWorldUploadAndDownload(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id + "/minecraft/worlds"
	dir := h.plant(id, map[string]string{"world/level.dat": levelDat("26.3"), "world/region/viejo": "1"})
	good := zipText(t, map[string]string{"Isla/level.dat": levelDat("1.21.11"), "Isla/region/nuevo": "2"})
	h.member(adm, "opera", store.RoleOperator).want(403, "POST", base+"/upload", "")
	if r := adm.upload(base+"/upload", map[string]string{"isla.zip": good}); r.status != 409 || !strings.Contains(r.body, `"field":"replace"`) {
		t.Errorf("%d %s", r.status, r.body)
	}
	for name, data := range map[string]string{"nada.zip": zipText(t, map[string]string{"a": "b"}), "texto.zip": "hola", "fuera.zip": zipText(t, map[string]string{"level.dat": levelDat("26.3"), "../../x": "y"}),
		"nuevo.zip": zipText(t, map[string]string{"level.dat": levelDat("99.1")})} {
		if r := adm.upload(base+"/upload?replace=true", map[string]string{name: data}); r.status != 400 && r.status != 409 {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	if r := adm.upload(base+"/upload?name=../x", map[string]string{"a.zip": good}); r.status != 400 {
		t.Errorf("%d %s", r.status, r.body)
	}
	if !exists(dir, "world/region/viejo") || len(adm.backups(id)) != 0 {
		t.Error("un archivo malo no toca nada ni gasta una copia")
	}
	var v changedWorldView
	r := adm.upload(base+"/upload?replace=true", map[string]string{"isla.zip": good})
	if r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	r.into(t, &v)
	if exists(dir, "world/region/viejo") || !exists(dir, "world/region/nuevo") || v.Backup == "" || len(v.Notes) != 1 {
		t.Errorf("%+v", v)
	}
	if r := adm.upload(base+"/upload?name=isla&activate=false", map[string]string{"isla.zip": good}); r.status != 201 || !exists(dir, "isla/level.dat") {
		t.Errorf("%d %s", r.status, r.body)
	}
	got := adm.want(200, "GET", base+"/isla/download", "")
	z, err := zip.NewReader(strings.NewReader(got.body), int64(len(got.body)))
	if err != nil || len(z.File) < 2 || !strings.Contains(got.header.Get("Content-Disposition"), "isla.zip") {
		t.Fatalf("%v %v", err, got.header)
	}
	adm.want(404, "GET", base+"/plugins/download", "")
	if r := adm.request("HEAD", base+"/isla/download", "", nil); r.status != 200 || r.body != "" {
		t.Errorf("%d %q", r.status, r.body)
	}
	// Con la instancia ocupada no se empieza.
	inst, _ := h.api.Manager.Get(id)
	release, err := inst.Seize("ocupada")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if r := adm.want(409, "POST", base+"/reset", `{"name":"world"}`); !strings.Contains(r.body, "ocupada") {
		t.Error(r.body)
	}
}

func TestSeedAndDatapacks(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id + "/minecraft/worlds"
	opera := h.editor(adm, "opera")
	opera.want(200, "PUT", base+"/seed", `{"seed":"-5"}`)
	opera.want(400, "PUT", base+"/seed", `{}`)
	if r := opera.want(400, "PUT", base+"/seed", `{"seed":"a\u0000"}`); !strings.Contains(r.body, `"field":"seed"`) {
		t.Error(r.body)
	}
	if r := adm.want(200, "GET", base, ""); !strings.Contains(r.body, `"next_seed":"-5"`) {
		t.Error(r.body)
	}
	pack := zipText(t, map[string]string{"pack.mcmeta": `{"pack":{"pack_format":94,"description":"Hola"}}`, "data/a.json": "{}"})
	r := opera.upload(base+"/world/datapacks", map[string]string{"Mi pack.zip": pack})
	if r.status != 201 || !strings.Contains(r.body, `"file":"Mi_pack.zip"`) || !strings.Contains(r.body, `"restart_required":false`) {
		t.Fatalf("%d %s", r.status, r.body)
	}
	for path, status := range map[string]int{base + "/world/datapacks": 409, base + "/otro/datapacks": 404, base + "/world/datapacks?replace=true": 201} {
		if r := opera.upload(path, map[string]string{"Mi pack.zip": pack}); r.status != status {
			t.Errorf("%s: %d %s", path, r.status, r.body)
		}
	}
	if r := opera.upload(base+"/world/datapacks", map[string]string{"a.jar": pack}); r.status != 400 {
		t.Errorf("%d %s", r.status, r.body)
	}
	opera.want(204, "DELETE", base+"/world/datapacks/Mi_pack.zip", "")
	opera.want(404, "DELETE", base+"/world/datapacks/Mi_pack.zip", "")
	opera.want(404, "DELETE", base+"/world/datapacks/..%2F..%2Fserver.jar", "")
	if r := opera.want(200, "GET", "/api/instances/"+id+"/trash", ""); !strings.Contains(r.body, "world/datapacks/Mi_pack.zip") {
		t.Error(r.body)
	}
}

func TestSmartRestart(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	path := "/api/instances/" + id + "/minecraft/restart"
	if r := adm.want(200, "GET", path, ""); strings.TrimSpace(r.body) != `{"operation":null}` {
		t.Error(r.body)
	}
	adm.want(409, "POST", path, `{}`)
	adm.want(404, "DELETE", path, "")
	adm.want(202, "POST", "/api/instances/"+id+"/start", "")
	first := adm.state(id, instance.StateRunning)
	for body, field := range map[string]string{`{"seconds":1}`: "seconds", `{"mode":"ya"}`: "mode", `{"text":"hola"}`: "text", `{"action":"update"}`: "action"} {
		if r := adm.want(400, "POST", path, body); !strings.Contains(r.body, `"field":"`+field+`"`) {
			t.Errorf("%s: %s", body, r.body)
		}
	}
	opera, mira := h.editor(adm, "opera"), h.member(adm, "mira", store.RoleViewer)
	mira.want(403, "POST", path, `{}`)
	opera.want(403, "POST", path, `{"action":"update"}`)

	var v restartView
	opera.want(202, "POST", path, `{"seconds":600,"always_count":true}`).into(t, &v)
	if v.Operation == nil || v.Operation.Phase != restart.PhaseCountdown || v.Operation.User != "opera" {
		t.Fatalf("%+v", v.Operation)
	}
	adm.want(409, "POST", path, `{}`)
	mira.want(200, "GET", path, "").into(t, &v)
	mira.want(403, "DELETE", path, "")
	inst, _ := h.api.Manager.Get(id)
	soon(t, "aviso en el chat", func() bool {
		events, sub := inst.Subscribe(500)
		sub.Cancel()
		for _, e := range events {
			if e.Line != nil && strings.HasSuffix(e.Text, "[Server] El servidor se reinicia en 10 minutos") {
				return true
			}
		}
		return false
	})
	opera.want(200, "DELETE", path, "").into(t, &v)
	if v.Operation.Phase != restart.PhaseCanceled || inst.View().State != instance.StateRunning {
		t.Errorf("%+v", v.Operation)
	}
	// Sin nadie dentro no hace falta contar.
	adm.want(202, "POST", path, `{}`)
	soon(t, "reinicio", func() bool {
		adm.want(200, "GET", path, "").into(t, &v)
		return v.Operation.Phase == restart.PhaseDone
	})
	if again := inst.View(); again.State != instance.StateRunning || !again.StartedAt.After(*first.StartedAt) {
		t.Errorf("%+v", again.StartedAt)
	}
	if r := adm.want(200, "GET", "/api/audit", ""); !strings.Contains(r.body, "minecraft.restart_cancel") || !strings.Contains(r.body, "restart: done") {
		t.Error(r.body)
	}
}

func TestPreflightOffersFixes(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id + "/minecraft"
	adm.want(200, "PUT", base+"/properties", `{"properties":{"white-list":"true","online-mode":"false"}}`)
	h.plantLine(id, "pvp=true\n")
	find := func(id string) checkView {
		var list []checkView
		adm.want(200, "POST", base+"/preflight", "").into(t, &list)
		i := slices.IndexFunc(list, func(c checkView) bool { return c.ID == id })
		if i < 0 {
			return checkView{}
		}
		return list[i]
	}
	if r := find("reach"); r.State != "ok" {
		t.Errorf("%+v", r)
	}
	for _, id := range []string{"whitelist", "online_mode", "settings"} {
		c := find(id)
		if len(c.Fixes) != 1 || c.Fixes[0].Command == "" {
			t.Fatalf("%s: %+v", id, c)
		}
		run := body(m{"action": c.Fixes[0].Action, "params": m{}, "command": c.Fixes[0].Command})
		if r := adm.want(409, "POST", base+"/actions/run", `{"action":"`+c.Fixes[0].Action+`"}`); r.code() != "command_mismatch" {
			t.Errorf("sin confirmar: %s", r.body)
		}
		adm.want(200, "POST", base+"/actions/run", run)
		if again := find(id); again.ID != "" {
			t.Errorf("%s sigue: %+v", id, again)
		}
	}
	if r := adm.want(200, "GET", base+"/actions", ""); strings.Contains(r.body, "whitelist_property_off") {
		t.Error("los arreglos no salen en la lista de acciones")
	}
}

// plantLine añade una línea a server.properties, como haría alguien a mano.
func (h *harness) plantLine(id, line string) {
	h.t.Helper()
	inst, _ := h.api.Manager.Get(id)
	name := filepath.Join(inst.Dir(), "server.properties")
	data, err := os.ReadFile(name)
	if err == nil {
		err = os.WriteFile(name, append(data, line...), 0o600)
	}
	if err != nil {
		h.t.Fatal(err)
	}
}

func TestInviteCard(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	path := "/api/instances/" + id + "/minecraft/invite"
	var card inviteCard
	adm.want(200, "PUT", "/api/instances/"+id+"/access", `{"mode":"whitelist"}`)
	h.member(adm, "mira", store.RoleViewer).want(200, "GET", path, "").into(t, &card)
	if card.Scope != scopeLocal || card.Edition != "java" || card.MCVersion != "26.3" || card.Mode != modeWhitelist || card.Invite != nil || card.Mods != "" ||
		!strings.Contains(card.Text, card.Address) || !strings.Contains(card.Text, "nombre exacto") || !strings.Contains(card.Text, "Supervivencia") || len(card.Warnings) == 0 {
		t.Errorf("%+v", card)
	}
	if r := adm.want(409, "POST", path, `{}`); !strings.Contains(r.body, "portería") {
		t.Error(r.body)
	}
	adm.want(200, "PUT", "/api/instances/"+id+"/access", `{"mode":"gate"}`)
	if r := adm.want(409, "POST", path, `{}`); !strings.Contains(r.body, "túnel") {
		t.Error(r.body)
	}
}

func TestInviteTexts(t *testing.T) {
	c := inviteCard{Name: "Casa", MCVersion: "1.21.1", Address: "abc.amigos.ejemplo.com", Scope: scopeInternet, Mode: modeGate, OfflineMode: true, Mods: "Fabric",
		Invite: &codeView{inviteView{ExpiresAt: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)}, "abc"}}.written()
	want := "Te invito a mi servidor de Minecraft «Casa».\n\n1. Instala Fabric y los mismos mods que el servidor: pídemelos.\n2. Abre Minecraft Java Edition 1.21.1 y entra en Multijugador.\n" +
		"3. Pulsa «Añadir servidor» y pon esta dirección: abc.amigos.ejemplo.com\n4. La primera vez saldrá «Servidor privado»: es normal. Avísame, te doy paso y vuelve a entrar.\n\n" +
		"La dirección es solo para ti y vale hasta el 31/12/2026 12:00 (UTC)."
	if c.Text != want || len(c.Steps) != 4 {
		t.Errorf("%s", c.Text)
	}
	loop, _ := localWarning("127.0.0.1:1")
	lan, _ := localWarning("192.168.1.2:1")
	if !strings.Contains(loop, "este equipo") || !strings.Contains(lan, "misma red") {
		t.Error("avisos")
	}
}

func TestWorldRoutesAreOnlyForMinecraft(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	base := "/api/instances/" + c.instance() + "/minecraft/"
	for _, r := range [][3]string{{"GET", "worlds", ""}, {"POST", "worlds/reset", `{"name":"x"}`}, {"POST", "worlds/upload", ""}, {"PUT", "worlds/seed", `{"seed":"1"}`}, {"GET", "worlds/x/download", ""},
		{"POST", "worlds/x/datapacks", ""}, {"DELETE", "worlds/x/datapacks/y", ""}, {"GET", "restart", ""}, {"POST", "restart", "{}"}, {"DELETE", "restart", ""}, {"GET", "invite", ""}, {"POST", "invite", "{}"}} {
		if got := c.do(r[0], base+r[1], r[2]); got.status != http.StatusNotFound {
			t.Errorf("%s %s: %d %s", r[0], r[1], got.status, got.body)
		}
	}
}

func TestWorldBadJunctionDoesNotBreakAPI(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id + "/minecraft/worlds"
	dir := h.plant(id, map[string]string{
		"world/level.dat": levelDat("26.3"),
		"otro/level.dat":  levelDat("26.3"),
		"otro/region/a":   "hola",
	})
	outside := t.TempDir()
	target := filepath.Join(dir, "world", "datapacks")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", target, outside).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	} else if err := os.Symlink(outside, target); err != nil {
		t.Fatal(err)
	}

	var list worldsView
	adm.want(200, "GET", base, "").into(t, &list)
	if len(list.Worlds) != 2 || list.Worlds[0].Problem == "" || list.Worlds[1].Problem != "" {
		t.Fatalf("esperaba 2 mundos (world dañado y otro sano), obtuve %+v", list.Worlds)
	}
	adm.want(200, "POST", base+"/reset", `{"name":"otro"}`)
	if exists(dir, "otro/region/a") {
		t.Error("no se reinició el otro mundo sano")
	}
}

// TestWorldUploadConflictLargeBodyReturns409JSON comprueba que al rechazar una subida grande
// (varios MB) con 409 porque el mundo ya existe, el servidor no corta la conexión dejando el
// cuerpo sin leer y el cliente recibe el 409 completo con su JSON.
func TestWorldUploadConflictLargeBodyReturns409JSON(t *testing.T) {
	h := setup(t, "")
	h.api.MaxUpload = 16 << 20
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id + "/minecraft/worlds"
	h.plant(id, map[string]string{"world/level.dat": levelDat("26.3"), "world/region/viejo": "1"})

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "mundo-grande.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(bytes.Repeat([]byte("A"), 8<<20)); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	payload := body.Bytes()
	ctype := mw.FormDataContentType()

	// 1) Cliente HTTP/1.1 que envía el cuerpo en bloques (como un navegador con XHR/fetch):
	// tras recibir las cabeceras, el servidor detecta el conflicto enseguida; si no descarta
	// el cuerpo, cierra el socket con RST mientras el cliente sigue subiendo.
	u, err := url.Parse(h.server.URL + base + "/upload")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", u.Host, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	rawReq := fmt.Sprintf(
		"POST %s HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nCookie: %s=%s\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n",
		u.RequestURI(), u.Host, h.server.URL, cookieName, adm.cookie, ctype, len(payload),
	)
	if _, err := io.WriteString(conn, rawReq); err != nil {
		t.Fatalf("escribir cabeceras: %v", err)
	}
	const chunk = 64 << 10
	for off := 0; off < len(payload); off += chunk {
		if off == chunk {
			time.Sleep(20 * time.Millisecond) // da tiempo al servidor a rechazar tras leer cabeceras
		}
		end := min(off+chunk, len(payload))
		if _, err := conn.Write(payload[off:end]); err != nil {
			t.Fatalf("el servidor cortó la conexión tras %d/%d bytes: %v", off, len(payload), err)
		}
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodPost})
	if err != nil {
		t.Fatalf("no llegó la respuesta 409 completa: %v", err)
	}
	rawBody, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("leer cuerpo de respuesta: %v", err)
	}
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("estado=%d cuerpo=%s; quería 409", resp.StatusCode, rawBody)
	}
	var got struct{ Error apiError }
	if err := json.Unmarshal(rawBody, &got); err != nil {
		t.Fatalf("JSON inválido (%v): %s", err, rawBody)
	}
	if got.Error.Code != "conflict" || got.Error.Field != "replace" || got.Error.Message == "" {
		t.Fatalf("error inesperado: %+v", got.Error)
	}

	// 2) También con http.Client estándar enviando varios MB.
	req, err := http.NewRequest(http.MethodPost, h.server.URL+base+"/upload", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", h.server.URL)
	req.Header.Set("Cookie", cookieName+"="+adm.cookie)
	req.Header.Set("Content-Type", ctype)
	hc := &http.Client{Timeout: 15 * time.Second}
	hresp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("http.Client falló con cuerpo grande: %v", err)
	}
	hbody, err := io.ReadAll(hresp.Body)
	_ = hresp.Body.Close()
	if err != nil {
		t.Fatalf("leer respuesta de http.Client: %v", err)
	}
	if hresp.StatusCode != http.StatusConflict || !strings.Contains(string(hbody), `"field":"replace"`) {
		t.Fatalf("http.Client estado=%d cuerpo=%s; quería 409 con field=replace", hresp.StatusCode, hbody)
	}
}
