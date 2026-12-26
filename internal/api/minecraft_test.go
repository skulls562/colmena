package api

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/store"
)

// maybeRunFakeJava convierte el ejecutable de pruebas en un «java» que finge ser un servidor de
// Minecraft con el formato de Paper.
func maybeRunFakeJava() {
	if !slices.Contains(os.Args, "-jar") {
		return
	}
	fmt.Println(`[10:00:00 INFO]: Done (1.234s)! For help, type "help"`)
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		switch in.Text() {
		case "stop":
			os.Exit(0)
		case "save-all flush":
			fmt.Println("[10:00:01 INFO]: System chat: Saved the game")
		default:
			fakeCommand(in.Text()) // las órdenes de los jugadores y los castigos (minecraft_players_test.go)
		}
	}
	os.Exit(1)
}

// plantJava pone un «java» que es este mismo ejecutable.
func (h *harness) plantJava(major int) {
	h.t.Helper()
	home, name, arch := h.t.TempDir(), "java", "x86_64"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if runtime.GOARCH == "arm64" {
		arch = "aarch64"
	}
	own, err := os.Executable()
	if err != nil {
		h.t.Fatal(err)
	}
	in, err := os.Open(own)
	if err != nil {
		h.t.Fatal(err)
	}
	defer in.Close()
	if err := os.Mkdir(filepath.Join(home, "bin"), 0o755); err != nil {
		h.t.Fatal(err)
	}
	out, err := os.OpenFile(filepath.Join(home, "bin", name), os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		h.t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		h.t.Fatal(err)
	}
	release := fmt.Sprintf("JAVA_VERSION=\"%d.0.1\"\nOS_ARCH=%q\n", major, arch)
	if err := os.WriteFile(filepath.Join(home, "release"), []byte(release), 0o600); err != nil {
		h.t.Fatal(err)
	}
	h.javas = append(h.javas, home)
}

// publishPaper cambia la compilación de Paper 26.3 por una que se puede descargar aquí.
func (h *harness) publishPaper() {
	const url = "https://fill-data.papermc.io/v1/objects/x/paper.jar"
	jar := []byte("un jar")
	sum := sha256.Sum256(jar)
	h.mc.Set(url, jar)
	h.mc.Set("https://fill.papermc.io/v3/projects/paper/versions/26.3/builds", []byte(fmt.Sprintf(
		`[{"id":278,"channel":"STABLE","downloads":{"server:default":{"url":%q,"checksums":{"sha256":%q}}}}]`, url, hex.EncodeToString(sum[:]))))
}

// paper es el cuerpo para crear un servidor Paper en un puerto libre, que queda en h.port.
// El habitual, 25565, puede ser el de un Minecraft de verdad en el equipo donde se prueba.
func (h *harness) paper() string {
	h.t.Helper()
	h.port = freePort(h.t)
	return fmt.Sprintf(`{"name":"Supervivencia","template":"minecraft-java","ports":{"game":%d},"variables":{"eula_accepted":true,"mc_version":"26.3","motd":"Hola ñandú"}}`, h.port)
}

func (c *client) minecraft() string {
	c.h.t.Helper()
	c.h.plantJava(25)
	c.h.publishPaper()
	var v instance.View
	c.want(201, "POST", "/api/instances", c.h.paper()).into(c.h.t, &v)
	v = c.until(v.ID, func(v instance.View) bool {
		return v.Install.Status == instance.InstallReady || v.Install.Status == instance.InstallFailed
	})
	if v.Install.Error != "" {
		c.h.t.Fatal(v.Install.Error)
	}
	return v.ID
}

func TestMinecraftCatalog(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	var list []softwareView
	c.want(200, "GET", "/api/minecraft/software", "").into(t, &list)
	if len(list) != 8 || list[0].ID != "vanilla" || list[0].Kind != "vanilla" || list[0].RecommendedRAM < 1024 {
		t.Errorf("%+v", list)
	}
	tpl, _ := h.api.Catalog.Get("minecraft-java")
	software, _ := tpl.Variable("software")
	for _, s := range list {
		if !slices.Contains(software.Options, s.ID) {
			t.Errorf("la plantilla no ofrece %s", s.ID)
		}
	}
	if len(software.Options) != len(versions.Catalog()) {
		t.Errorf("la plantilla ofrece software que no existe: %v", software.Options)
	}
	var got struct {
		Versions []versionView
		CachedAt string `json:"cached_at"`
		Offline  bool
	}
	c.want(200, "GET", "/api/minecraft/versions?software=paper", "").into(t, &got)
	i := slices.IndexFunc(got.Versions, func(v versionView) bool { return v.ID == "26.3" })
	if i < 0 || !got.Versions[i].Stable || got.Versions[i].JavaMajor != 25 || got.Versions[i].ReleasedAt == nil || got.CachedAt == "" || got.Offline {
		t.Errorf("%+v", got)
	}
	for _, bad := range []string{"", "?software=spigot", "?software=velocity"} {
		if r := c.want(400, "GET", "/api/minecraft/versions"+bad, ""); !strings.Contains(r.body, `"field":"software"`) {
			t.Error(r.body)
		}
	}
	h.mc.Fail(http.StatusForbidden)
	if r := c.want(503, "GET", "/api/minecraft/versions?software=purpur", ""); r.code() != "unavailable" {
		t.Error(r.body)
	}
}

func TestMinecraftNeedsTheEULA(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	for _, vars := range []string{`{}`, `{"eula_accepted":false}`, `{"eula_accepted":null}`, `{"eula_accepted":"true"}`} {
		r := c.want(400, "POST", "/api/instances", `{"name":"x","template":"minecraft-java","variables":`+vars+`}`)
		if !strings.Contains(r.body, `"field":"variables.eula_accepted"`) {
			t.Errorf("%s: %s", vars, r.body)
		}
	}
	if r := c.want(200, "GET", "/api/templates", ""); !strings.Contains(r.body, `"accept":true`) {
		t.Error("la interfaz debe saber qué hay que aceptar")
	}
	id := c.minecraft()
	c.want(400, "PATCH", "/api/instances/"+id, `{"variables":{"eula_accepted":false}}`)
	if r := c.want(200, "GET", "/api/audit", ""); !strings.Contains(r.body, `"instance.accept"`) {
		t.Error("debe constar quién aceptó el EULA")
	}
}

func TestMinecraftFlow(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	id := c.minecraft()
	base := "/api/instances/" + id
	var o overviewView
	c.want(200, "GET", base+"/minecraft/overview", "").into(t, &o)
	if o.Software != (installedView{"paper", "26.3", "278"}) || o.World.Difficulty != "normal" || o.LastBackupAt != nil ||
		!strings.HasSuffix(o.Address["java"], ":"+strconv.Itoa(h.port)) || o.Health.RAMMaxMB != 2560 || len(o.Preflight) < 6 {
		t.Errorf("%+v", o)
	}
	var checks []checkView
	c.want(200, "POST", base+"/minecraft/preflight", "").into(t, &checks)
	if i := slices.IndexFunc(checks, func(c checkView) bool { return c.ID == "java" }); i < 0 || checks[i].State != server.OK {
		t.Errorf("%+v", checks)
	}

	var p propertiesView
	c.want(200, "GET", base+"/minecraft/properties", "").into(t, &p)
	if p.Properties["motd"] != "Hola ñandú" || p.Properties["server-port"] != strconv.Itoa(h.port) || len(p.RestartRequired) != 0 || len(p.Settings) < 50 {
		t.Errorf("%+v", p.Properties)
	}
	if i := slices.IndexFunc(p.Settings, func(s settingView) bool { return s.Key == "max-players" }); i < 0 || p.Settings[i].Group != "simple" || *p.Settings[i].Min != 1 {
		t.Errorf("%+v", p.Settings)
	}
	// Guardar todo lo recibido con un cambio solo cambia ese.
	c.want(200, "PUT", base+"/minecraft/properties", `{"properties":{"motd":"Hola ñandú","server-port":"`+strconv.Itoa(h.port)+`","rcon.password":"supersecreta","max-players":"30"}}`).into(t, &p)
	if p.Properties["max-players"] != "30" || len(p.RestartRequired) != 0 {
		t.Errorf("%+v", p)
	}
	for body, field := range map[string]string{
		`{"properties":{"server-port":"1"}}`: "properties.server-port", `{"properties":{"max-players":"muchos"}}`: "properties.max-players",
		`{"properties":{"motd":"a\u0000"}}`: "properties.motd", `{"properties":{"inventado":"1"}}`: "properties.inventado", `{"properties":{}}`: "properties", `{"otra":1}`: "otra",
	} {
		if r := c.want(400, "PUT", base+"/minecraft/properties", body); !strings.Contains(r.body, `"field":"`+field+`"`) {
			t.Errorf("%s: %s", body, r.body)
		}
	}
	if r := c.want(200, "GET", "/api/audit", ""); !strings.Contains(r.body, "max-players, rcon.password") || strings.Contains(r.body, "supersecreta") {
		t.Error("la auditoría lleva los nombres, sin valores")
	}

	c.want(202, "POST", base+"/start", "")
	c.state(id, instance.StateRunning)
	c.want(200, "PUT", base+"/minecraft/properties", `{"properties":{"difficulty":"hard"}}`).into(t, &p)
	if !slices.Equal(p.RestartRequired, []string{"difficulty"}) {
		t.Errorf("encendida, hay que reiniciar: %v", p.RestartRequired)
	}
	c.want(202, "POST", base+"/backups", "{}")
	c.until(id, func(instance.View) bool {
		c.want(200, "GET", base+"/minecraft/overview", "").into(t, &o)
		return o.LastBackupAt != nil
	})
	if r := c.want(200, "GET", base+"/backups", ""); !strings.Contains(r.body, `"warnings":[]`) || !strings.Contains(r.body, `"hot":true`) {
		t.Errorf("la copia debe esperar a que el juego guarde: %s", r.body)
	}
	c.want(202, "POST", base+"/stop", "")
	if v := c.state(id, instance.StateStopped); *v.ExitCode != 0 {
		t.Errorf("salió con %d", *v.ExitCode)
	}
	c.want(200, "PATCH", base, `{"limits":{"ram_mb":4096}}`)
	c.want(200, "GET", base+"/minecraft/overview", "").into(t, &o)
	if o.Health.RAMMaxMB != 4096 {
		t.Errorf("%+v", o.Health)
	}
}

func TestMinecraftRoutesAreOnlyForMinecraft(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	id := c.instance()
	for _, r := range [][2]string{{"GET", "overview"}, {"GET", "properties"}, {"POST", "preflight"}} {
		c.want(404, r[0], "/api/instances/"+id+"/minecraft/"+r[1], "")
	}
	c.want(404, "PUT", "/api/instances/"+id+"/minecraft/properties", `{"properties":{"motd":"x"}}`)
}

// server.properties guarda claves que crea el propio juego: un visor no las ve por ningún camino.
func TestViewersDoNotSeeMinecraftSecrets(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id
	adm.want(200, "PUT", base+"/minecraft/properties", `{"properties":{"rcon.password":"supersecreta"}}`)
	viewer := h.member(adm, "mira", store.RoleViewer)
	names := []string{"server.properties"}
	if runtime.GOOS == "windows" {
		names = append(names, "Server.Properties")
	}
	for _, name := range names {
		if r := viewer.want(403, "GET", base+"/files/content?path="+name, ""); strings.Contains(r.body, "supersecreta") {
			t.Errorf("%s: %s", name, r.body)
		}
	}
	viewer.want(403, "GET", base+"/files/download?path=server.properties", "")
	for _, path := range []string{"/minecraft/properties", "/minecraft/overview"} {
		if r := viewer.want(200, "GET", base+path, ""); strings.Contains(r.body, "supersecreta") {
			t.Errorf("%s enseña la clave", path)
		}
	}
	viewer.want(403, "PUT", base+"/minecraft/properties", `{"properties":{"motd":"x"}}`)
	h.member(adm, "opera", store.RoleOperator).want(200, "PUT", base+"/minecraft/properties", `{"properties":{"motd":"x"}}`)
}

func TestOperatorCannotChangeSecurityOrNetworkProperties(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id
	adm.want(200, "PUT", base+"/minecraft/properties", `{"properties":{"server-ip":"127.0.0.1","rcon.password":"secreta","white-list":"true"}}`)

	op := h.member(adm, "opera", store.RoleOperator)
	var p propertiesView
	op.want(200, "GET", base+"/minecraft/properties", "").into(t, &p)
	for _, key := range []string{"online-mode", "white-list", "server-ip", "enable-rcon", "rcon.password", "management-server-enabled"} {
		i := slices.IndexFunc(p.Settings, func(s settingView) bool { return s.Key == key })
		if i < 0 || p.Settings[i].Locked == "" {
			t.Errorf("%s debía salir bloqueado para un operador: %+v", key, p.Settings[max(0, i)])
		}
	}
	for _, payload := range []string{
		`{"properties":{"online-mode":"false"}}`,
		`{"properties":{"white-list":"false"}}`,
		`{"properties":{"enable-rcon":"true"}}`,
		`{"properties":{"rcon.password":"secreta"}}`,
		`{"properties":{"rcon.password":"otra"}}`,
		`{"properties":{"management-server-enabled":"true"}}`,
		`{"properties":{"server-ip":""}}`,
	} {
		op.want(403, "PUT", base+"/minecraft/properties", payload)
	}
	// Los arreglos rápidos que tocan seguridad/acceso tampoco los puede ejecutar un operador.
	for action, cmd := range map[string]string{
		players.RepairWhitelist: "white-list=false",
		players.RepairAccounts:  "online-mode=true",
		players.RepairProxies:   "prevent-proxy-connections=false",
	} {
		op.want(403, "POST", base+"/minecraft/actions/run", fmt.Sprintf(`{"action":%q,"params":{},"command":%q}`, action, cmd))
	}
	// Cambiar ajustes normales sigue funcionando, incluso enviando claves admin sin cambios.
	op.want(200, "PUT", base+"/minecraft/properties", `{"properties":{"motd":"Bienvenidos","online-mode":"true","server-ip":"127.0.0.1"}}`)

	inst, err := h.api.Manager.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(inst.Dir(), "server.properties"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "server-ip=127.0.0.1") || strings.Contains(text, "white-list=false") ||
		strings.Contains(text, "online-mode=false") || strings.Contains(text, "enable-rcon=true") {
		t.Errorf("server.properties cambió sin permiso:\n%s", text)
	}
}
