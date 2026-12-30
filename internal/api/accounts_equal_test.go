package api

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/store"
)

// machineRoutes es todo lo que solo puede la cuenta dueña del equipo. Una ruta nueva entra aquí solo si es de la
// máquina entera o quita cuentas.
var machineRoutes = []string{
	"GET /api/host/firewall", "POST /api/host/firewall",
	"GET /api/settings/minecraft/curseforge", "PUT /api/settings/minecraft/curseforge",
	"GET /api/tunnel", "POST /api/tunnel", "PUT /api/tunnel", "DELETE /api/tunnel",
	"GET /api/settings/security", "PUT /api/settings/security",
	"GET /api/settings/folders", "PUT /api/settings/folders", "GET /api/folders",
	"GET /api/settings/updates", "PUT /api/settings/updates", "POST /api/settings/updates/apply",
	"PUT /api/settings/textures",
	"GET /api/settings/google", "PUT /api/settings/google", "DELETE /api/settings/google",
	"GET /api/settings/smtp", "PUT /api/settings/smtp", "DELETE /api/settings/smtp",
	"GET /api/users", "DELETE /api/users/{id}", "GET /api/users/{id}/avatar",
	"GET /api/audit",
}

// Toda la tabla: cada ruta está clasificada, las de la máquina son exactamente esas y solo las abre su dueña. Todo lo
// demás que no es de un servidor lo abre cualquier cuenta.
func TestEveryRouteIsClassified(t *testing.T) {
	h := setup(t, "")
	h.admin()
	if err := checkRoutes(routes); err != nil {
		t.Fatal(err)
	}
	owner, anyone := h.account("admin"), store.User{Role: store.RoleMember}
	var got []string
	for _, rt := range routes {
		name := rt.method + " " + rt.path
		if rt.access == machine {
			got = append(got, name)
		}
		if isInstanceRoute(rt.path) || rt.access == public {
			continue
		}
		if err := permit(ctx, h.api.Auth, owner, rt, ""); err != nil {
			t.Errorf("la dueña del equipo en %s: %v", name, err)
		}
		if err := permit(ctx, h.api.Auth, anyone, rt, ""); (err == nil) != (rt.access != machine) {
			t.Errorf("una cuenta cualquiera en %s: %v", name, err)
		}
	}
	want := slices.Clone(machineRoutes)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("rutas de la máquina:\n%s\nse esperaban:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Nadie administra cuentas ajenas: esas rutas ya no existen.
func TestThereIsNoAccountAdministration(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	ana := h.owner("ana")
	id := h.account("ana").ID
	for _, c := range [][2]string{{"PATCH", "/api/users/" + id}, {"DELETE", "/api/users/" + id + "/totp"}, {"POST", "/api/users"},
		{"GET", "/api/invites"}, {"POST", "/api/invites"}, {"POST", "/api/invites/check"}, {"POST", "/api/invites/accept"}} {
		if r := adm.do(c[0], c[1], "{}"); r.status != 404 && r.status != 405 {
			t.Errorf("%v = %d %s", c, r.status, r.body)
		}
	}
	for _, c := range []*client{adm, ana} {
		r := c.want(200, "GET", "/api/me", "")
		for _, gone := range []string{"can_create", "max_servers", "max_ram_mb", "suspended", "unreviewed", `"creates"`} {
			if strings.Contains(r.body, gone) {
				t.Errorf("%s sigue en %s", gone, r.body)
			}
		}
	}
}

// Cualquier cuenta crea los servidores que quiera y con la memoria que quiera, igual que la dueña del equipo, menos lo
// que alcanza los archivos de las demás: la carpeta y las opciones de Java.
func TestEveryAccountHasTheSamePowersOverItsServers(t *testing.T) {
	h := setup(t, "")
	h.api.ShowTestTemplate = true
	h.admin()
	ana := &client{h: h}
	ana.want(201, "POST", "/api/register", creds("ana", password))
	for i := range 4 {
		ana.named("Mundo " + strconv.Itoa(i))
	}
	ana.want(201, "POST", "/api/instances", body(m{"name": "Grande", "template": "testgame", "limits": m{"ram_mb": 1 << 18}}))
	ana.want(403, "POST", "/api/instances", body(m{"name": "Aparte", "template": "testgame", "dir": t.TempDir()}))
	for _, c := range [][2]string{{"GET", "/api/webhooks"}, {"GET", "/api/templates"}, {"GET", "/api/me/push"}, {"GET", "/api/cloud"}} {
		ana.want(200, c[0], c[1], "")
	}
}

// Sin nadie que revise cuentas, el alta masiva se frena con un tope al día, que se abre solo.
func TestMassSignupIsStopped(t *testing.T) {
	h := setup(t, "")
	h.admin()
	h.api.TrustProxy = true
	try := func(i int) reply {
		t.Helper()
		n := strconv.Itoa(i)
		return (&client{h: h}).request("POST", "/api/register", creds("persona"+n, password), from("10.9."+n+".1"))
	}
	for i := range 20 {
		if r := try(i); r.status != 201 {
			t.Fatal(i, r.status, r.body)
		}
	}
	if r := try(20); r.status != 409 || !strings.Contains(r.body, "store.too_many_users") {
		t.Errorf("%d %s", r.status, r.body)
	}
}

// La nube es de quien la conecta primero, sea cual sea la cuenta.
func TestAnyAccountClaimsTheCloud(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	google := newFakeGoogle(t, h, adm)
	ana := h.owner("ana")
	connectDrive(t, h, google, ana)
	ana.want(200, "POST", "/api/cloud/key", proof)
	for _, c := range [][2]string{{"GET", "/api/cloud"}, {"POST", "/api/cloud/key/show"}} {
		if r := adm.want(409, c[0], c[1], proof); !strings.Contains(r.body, "cloud.taken") {
			t.Errorf("%v: %s", c, r.body)
		}
	}
}
