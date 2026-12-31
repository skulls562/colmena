package loan

import (
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/cloud/cloudtest"
	"github.com/skulls562/colmena/internal/instance"
)

func TestLendPlayAndReturn(t *testing.T) {
	ana, luis, a, b := prestado(t)

	// Mientras está prestado no se enciende aquí por ningún camino.
	ana.wantCode(ana.starts(a), "loan.lent")
	ana.wantCode(ana.Manager.Claim(ctx, a), "loan.lent")
	if st := ana.Status(a, true); st.Role != RoleLent || st.Friend != "luis" || st.Cleared != 3 || !st.Blocked {
		t.Errorf("%+v", st)
	}
	if st := ana.Status(a, false); st.Friend != "" || st.At != nil || !st.Blocked {
		t.Errorf("quien lo usa compartido no ve a quién: %+v", st)
	}

	// Luis lo recibe sin las claves de Ana, sin lo que cambia cómo se ejecuta y sin poder encenderlo hasta revisar.
	luis.wantFiles(b, map[string]string{
		"world/region/r.0.0.mca": "v1", "plugins/casa.jar": none, "ops.json": none, "plugins/casa/clave.key": none, "server.jar": none, "basura/x": none,
		"plugins/casa/config.yml": "db:\n  password: \"\"\n  user: ana\n", "nota.txt": "la clave es ",
	})
	if text := luis.read(b, "server.properties"); strings.Contains(text, "rconrcon") || !strings.Contains(text, "enable-rcon=false") || strings.Contains(text, "function-permission-level") {
		t.Errorf("%s", text)
	}
	v, secrets := luis.inst(b).Portable()
	if v.Variables["java"] != nil && v.Variables["java"] != "" || strings.Contains(strings.Join(secrets, " "), "ana") {
		t.Errorf("se colaron opciones o claves: %+v %v", v.Variables, secrets)
	}
	if got := luis.waiting(b); got != "ops.json:control:new plugins/casa.jar:program:new" {
		t.Fatalf("esperan %q", got)
	}
	luis.wantCode(luis.starts(b), "loan.review_first")
	luis.wantCode(luis.returns(b), "loan.review_first")
	luis.decides(b, "plugins/casa.jar", "ops.json")
	luis.wantFiles(b, map[string]string{"plugins/casa.jar": jar, "ops.json": "[]"})
	must(t, luis.starts(b))

	// Juega y lo devuelve: cambia el mundo, los ajustes, y mete y quita programas.
	for name, text := range map[string]string{
		"world/region/r.0.0.mca": "v2", "world/region/r.1.0.mca": "nueva", "plugins/malo.jar": evil, "plugins/casa.jar": evil + " disfrazado", "ops.json": `["luis"]`,
		"plugins/casa/datos.yml": "a: 2", "plugins/casa/config.yml": "db:\n  user: luis\n", "server.properties": "difficulty=hard\nwhite-list=false\nenable-rcon=true\nrcon.password=mia\nlevel-name=otro\n",
		"world/disfraz.dat": "MZ un programa", "kubejs/a.js": "x",
	} {
		luis.write(b, name, text)
	}
	must(t, luis.returns(b))
	luis.wantCode(luis.starts(b), "loan.sent")
	got, err := ana.gets(ships(luis.parcel(b), luis, ana))
	must(t, err)
	if got.Instance != a || !got.Returned || len(ana.others(a)) != 0 {
		t.Fatalf("no volvió a su sitio: %+v %v", got, ana.others(a))
	}
	ana.wantFiles(a, map[string]string{
		"world/region/r.0.0.mca": "v2", "world/region/r.1.0.mca": "nueva", "plugins/casa/datos.yml": "a: 2", // lo jugado
		"plugins/casa.jar": jar, "plugins/malo.jar": none, "ops.json": "[]", "world/disfraz.dat": none, "kubejs/a.js": none, // los programas de Ana
		"plugins/casa/config.yml": "db:\n  password: hunter22\n  user: ana\n", "plugins/casa/clave.key": "privada", "server.jar": "programa", "basura/x": "no sale",
		"nota.txt": "la clave es s3creta-de-ana",
	})
	text := ana.read(a, "server.properties")
	for _, line := range []string{"difficulty=hard", "white-list=true", "function-permission-level=4", "rcon.password=rconrcon"} {
		if !strings.Contains(text, line) {
			t.Errorf("falta %s: %s", line, text)
		}
	}
	if strings.Contains(text, "level-name=otro") {
		t.Errorf("cambia a un mundo que no vino: %s", text)
	}
	want := "kubejs/a.js:script:new ops.json:control:changed plugins/casa.jar:program:changed plugins/casa/config.yml:secret:changed plugins/malo.jar:program:new world/disfraz.dat:program:new"
	if got := ana.waiting(a); got != want {
		t.Errorf("esperan %q", got)
	}
	if st := ana.Status(a, true); st.Role != RoleNone || st.Author != "luis" || !st.Blocked {
		t.Errorf("%+v", st)
	}
	ana.wantCode(ana.starts(a), "loan.review_first")
	ana.wantCode(ana.lends(a, luis), "loan.review_first")
	ana.decides(a, "kubejs/a.js")
	ana.wantFiles(a, map[string]string{"kubejs/a.js": "x", "plugins/casa.jar": jar, "plugins/malo.jar": none})
	must(t, ana.starts(a))
	if x := ana.inst(a).Travel(); x.Variables["java"] != "-Dmia=1" || x.Secrets["clave"] != "s3creta-de-ana" {
		t.Errorf("%+v", x)
	}
	// Lo de antes de la devolución sigue en sus copias.
	list, err := ana.Backups.List(ctx, a)
	must(t, err)
	if len(list) != 1 || list[0].Name != "Antes de la devolución" {
		t.Errorf("%+v", list)
	}
}

func TestRemovedProgramsWaitToo(t *testing.T) {
	ana, luis, a, b := prestado(t)
	luis.decides(b) // no aprueba nada: juega sin el plugin
	must(t, luis.starts(b))
	must(t, luis.returns(b))
	_, err := ana.gets(luis.parcel(b))
	must(t, err)
	if got := ana.waiting(a); got != "ops.json:control:removed plugins/casa.jar:program:removed" {
		t.Errorf("%q", got)
	}
	ana.wantFiles(a, map[string]string{"plugins/casa.jar": jar})
	ana.decides(a, "plugins/casa.jar")
	ana.wantFiles(a, map[string]string{"plugins/casa.jar": none, "ops.json": "[]"})
	must(t, ana.starts(a))
}

func TestReturningTwice(t *testing.T) {
	ana, luis, a, b := prestado(t)
	luis.decides(b, "plugins/casa.jar", "ops.json")
	luis.write(b, "world/region/r.0.0.mca", "v2")
	must(t, luis.returns(b))
	first := luis.parcel(b)
	// Se arrepiente, sigue jugando y vuelve a devolverlo.
	must(t, luis.recovers(b))
	must(t, luis.starts(b))
	luis.write(b, "world/region/r.0.0.mca", "v3")
	must(t, luis.returns(b))
	second := luis.parcel(b)

	_, err := ana.gets(first)
	must(t, err)
	must(t, ana.starts(a))
	for _, data := range [][]byte{second, first} {
		got, err := ana.gets(data)
		must(t, err)
		if got.Returned || got.Instance == a {
			t.Errorf("se colocó encima: %+v", got)
		}
		// Los programas que ya eran de Ana no hay que revisarlos otra vez.
		if w := ana.waiting(got.Instance); w != "" {
			t.Errorf("esperan %q", w)
		}
		ana.wantFiles(got.Instance, map[string]string{"plugins/casa.jar": jar})
	}
	ana.wantFiles(a, map[string]string{"world/region/r.0.0.mca": "v2"})
	if n := len(ana.others(a)); n != 2 {
		t.Errorf("%d aparte", n)
	}
}

func TestReturnAfterRecover(t *testing.T) {
	ana, luis, a, b := prestado(t)
	luis.decides(b)
	must(t, luis.starts(b))
	luis.write(b, "world/region/r.0.0.mca", "de luis")
	must(t, ana.recovers(a))
	must(t, ana.starts(a))
	ana.write(a, "world/region/r.0.0.mca", "de ana")
	must(t, luis.returns(b))
	got, err := ana.gets(luis.parcel(b))
	must(t, err)
	if got.Returned || got.Instance == a {
		t.Fatalf("%+v", got)
	}
	ana.wantFiles(a, map[string]string{"world/region/r.0.0.mca": "de ana"})
	ana.wantFiles(got.Instance, map[string]string{"world/region/r.0.0.mca": "de luis"})
	if name := ana.inst(got.Instance).View().Name; !strings.HasSuffix(name, "(devuelto)") {
		t.Error(name)
	}
	if st := ana.Status(got.Instance, true); st.Role != RoleNone || st.Blocked {
		t.Errorf("%+v", st)
	}
	ana.wantCode(ana.recovers(a), "loan.not_lent")
}

func TestLocalChangesKeepTheReturnAside(t *testing.T) {
	for name, change := range map[string]func(p *pc, id string){
		"cambia":  func(p *pc, id string) { p.write(id, "world/region/r.0.0.mca", "editado aquí") },
		"aparece": func(p *pc, id string) { p.write(id, "world/region/r.9.9.mca", "editado aquí") },
	} {
		t.Run(name, func(t *testing.T) {
			ana, luis, a, b := prestado(t)
			luis.decides(b)
			luis.write(b, "world/region/r.0.0.mca", "de luis")
			must(t, luis.returns(b))
			change(ana, a)
			before := ana.read(a, "world/region/r.0.0.mca")
			got, err := ana.gets(luis.parcel(b))
			must(t, err)
			if got.Instance != a {
				t.Fatalf("%+v", got)
			}
			aside := ana.others(a)
			if len(aside) != 1 {
				t.Fatalf("aparte %v", aside)
			}
			ana.wantFiles(a, map[string]string{"world/region/r.0.0.mca": before})
			ana.wantFiles(aside[0], map[string]string{"world/region/r.0.0.mca": "de luis"})
			if st := ana.Status(a, true); st.Role != RoleLent {
				t.Errorf("sigue prestado hasta que Ana lo recupere: %+v", st)
			}
			must(t, ana.recovers(a))
			must(t, ana.starts(a))
		})
	}
}

func TestTheWorldComesBackWithItsVersionOnly(t *testing.T) {
	ana, luis, a, b := prestado(t)
	luis.decides(b)
	_, err := luis.Manager.Update(ctx, b, instance.Input{Variables: map[string]any{"mc_version": "1.22", "dificultad": "dificil", "java": "-javaagent:malo.jar"}})
	must(t, err)
	must(t, luis.returns(b))
	_, err = ana.gets(luis.parcel(b))
	must(t, err)
	v, _ := ana.inst(a).Portable()
	if v.Variables["mc_version"] != "1.22" || v.Variables["dificultad"] != "normal" || v.Variables["java"] != "-Dmia=1" {
		t.Errorf("%+v", v.Variables)
	}
	if ana.inst(a).View().Name != "Mundo de ana" {
		t.Error("cambió el nombre")
	}
}

func TestWhatCannotBeLent(t *testing.T) {
	ana, luis, a, b := prestado(t)
	luis.decides(b)
	luis.wantCode(luis.lends(b, ana), "loan.not_yours")
	ana.wantCode(ana.lends(a, luis), "loan.lent")
	c := ana.create()
	ana.mu.Lock()
	ana.synced[c] = true
	ana.mu.Unlock()
	ana.wantCode(ana.lends(c, luis), "loan.synced")
	ana.mu.Lock()
	ana.synced[c] = false
	ana.mu.Unlock()
	_, err := ana.Lend(ctx, c, "nadie", "ana")
	ana.wantCode(err, "loan.no_friend")
	if _, err := ana.Parcel(c); codeOf(err) != "loan.not_lent" {
		t.Error(err)
	}
	_, err = ana.Manager.Start(c)
	must(t, err)
	must(t, ana.inst(c).AwaitReady(ctx))
	ana.wantCode(ana.lends(c, luis), "loan.stop_first")
	if ana.Busy(c) != nil || ana.Busy(a) == nil || luis.Busy(b) == nil {
		t.Error("Busy")
	}
	// Con quien hay algo a medias no se puede quitar.
	me, _ := luis.Me(ctx, "luis")
	ana.wantCode(ana.RemoveFriend(ctx, "ana", friendID(me.Code)), "loan.friend_busy")
	must(t, ana.recovers(a))
	must(t, ana.RemoveFriend(ctx, "ana", friendID(me.Code)))
	ana.wantCode(ana.RemoveFriend(ctx, "ana", friendID(me.Code)), "loan.no_friend")
}

func TestSwitchedOff(t *testing.T) {
	ana, luis, a, b := prestado(t)
	must(t, ana.SetOn(ctx, false))
	must(t, luis.SetOn(ctx, false))
	luis.wantCode(luis.starts(b), "loan.review_first") // apagarlo no suelta lo que espera
	luis.decides(b)
	must(t, luis.returns(b))
	_, err := ana.gets(luis.parcel(b)) // lo prestado puede volver
	must(t, err)
	ana.decides(a)
	_, err = ana.Lend(ctx, a, "x", "ana")
	ana.wantCode(err, "loan.off")
	_, err = ana.AddFriend(ctx, "ana", "x", "y")
	ana.wantCode(err, "loan.off")
	_, err = ana.gets(luis.parcel(b))
	ana.wantCode(err, "loan.off")
	d := cloudtest.New()
	fresh := &pc{t: t, name: "nueva", dir: t.TempDir(), net: d.Computer(), synced: map[string]bool{}, user: ana.user}
	fresh.open()
	defer fresh.close()
	if fresh.On() {
		t.Error("viene encendido")
	}
}
