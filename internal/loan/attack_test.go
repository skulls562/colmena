package loan

import (
	"runtime"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/cloud/cloudtest"
	"github.com/skulls562/colmena/internal/friend"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// sender es quien manda a «to» sobres hechos a mano, firmados de verdad.
type sender struct {
	t      *testing.T
	from   *pc
	signer friend.Identity
	to     friend.Public
	base   letter
}

func (p *pc) forges(to *pc, kind, loan, template string) sender {
	p.t.Helper()
	signer, err := p.identity(ctx, p.user.ID)
	must(p.t, err)
	other, err := to.identity(ctx, to.user.ID)
	must(p.t, err)
	return sender{p.t, p, signer, other.Public(), letter{Schema: letterSchema, Kind: kind, Loan: loan, From: signer.Public().Code(), To: other.Public().Code(),
		Name: "x", Server: instance.Portable{Template: template}}}
}

func (s sender) parcel(bodies map[string]string) []byte {
	l, f := plain(s.base, bodies)
	return forged(s.t, s.signer, s.to, l, f, bodies)
}

func stranger(t *testing.T) (luis, mala *pc) {
	t.Helper()
	d := cloudtest.New()
	luis, mala = newPC(t, d, "luis"), newPC(t, d, "mala")
	luis.knows(mala)
	return luis, mala
}

// Al arrancar, Minecraft convierte las listas de antes de la 1.7.6: con ops.txt se entraría de operador sin que nadie lo
// apruebe.
func TestOldListsWaitToo(t *testing.T) {
	luis, mala := stranger(t)
	got, err := luis.gets(mala.forges(luis, kindLoan, task.NewID()+task.NewID(), "mundo").parcel(map[string]string{"ops.txt": "mala", "white-list.txt": "mala", "world/level.dat": "nivel"}))
	must(t, err)
	luis.wantFiles(got.Instance, map[string]string{"ops.txt": none, "white-list.txt": none, "world/level.dat": "nivel"})
	if w := luis.waiting(got.Instance); w != "ops.txt:control:new white-list.txt:control:new" {
		t.Errorf("esperan %q", w)
	}
}

// usercache.json dice qué cuenta es cada nombre: con uno ajeno, «op Luis» haría operadora a otra cuenta. El juego lo rehace.
func TestAccountsBehindNamesAreNotTaken(t *testing.T) {
	const theirs = `[{"name":"Luis","uuid":"de mala"}]`
	luis, mala := stranger(t)
	got, err := luis.gets(mala.forges(luis, kindLoan, task.NewID()+task.NewID(), "mundo").parcel(map[string]string{"usercache.json": theirs, "world/level.dat": "nivel"}))
	must(t, err)
	luis.wantFiles(got.Instance, map[string]string{"usercache.json": none})
	if w := luis.waiting(got.Instance); w != "" {
		t.Errorf("esperan %q", w)
	}

	a := luis.create()
	luis.write(a, "world/level.dat", "nivel")
	luis.write(a, "usercache.json", "de luis")
	must(t, luis.lends(a, mala))
	got, err = luis.gets(mala.forges(luis, kindReturn, luis.record(a).Loan, "mundo").parcel(map[string]string{"usercache.json": theirs, "world/level.dat": "v2"}))
	must(t, err)
	if !got.Returned {
		t.Errorf("%+v", got)
	}
	luis.wantFiles(a, map[string]string{"usercache.json": "de luis", "world/level.dat": "v2"})
}

// Con un nivel más alto, un paquete de datos podría nombrar operadores. Tampoco si aquí no había server.properties.
func TestFunctionPermissionsNeverComeBack(t *testing.T) {
	luis, mala := stranger(t)
	a := luis.create()
	luis.write(a, "world/level.dat", "nivel")
	must(t, luis.lends(a, mala))
	_, err := luis.gets(mala.forges(luis, kindReturn, luis.record(a).Loan, "mundo").parcel(map[string]string{"server.properties": "function-permission-level=4\ndifficulty=hard\n", "world/level.dat": "nivel"}))
	must(t, err)
	if text := luis.read(a, "server.properties"); strings.Contains(text, "function-permission-level") || !strings.Contains(text, "difficulty=hard") {
		t.Errorf("%s", text)
	}
}

// Los puertos los elige quien recibe: uno pedido desde fuera podría ser justo el que tiene abierto en el router.
func TestPortsAreNotTaken(t *testing.T) {
	luis, mala := stranger(t)
	s := mala.forges(luis, kindLoan, task.NewID()+task.NewID(), "testgame")
	s.base.Server.Ports, s.base.Server.Tags, s.base.Server.Timezone = map[string]int{"game": 31337}, []string{"suya"}, "Asia/Tokyo"
	got, err := luis.gets(s.parcel(map[string]string{"world/level.dat": "nivel"}))
	must(t, err)
	if v, _ := luis.inst(got.Instance).Portable(); v.Ports["game"] == 31337 || len(v.Tags) != 0 || v.Timezone == "Asia/Tokyo" {
		t.Errorf("%+v", v)
	}
}

// Cambiar Paper por Vanilla apaga todos los plugins de aquí, también el que protege la entrada, sin pasar por la revisión.
func TestAnotherProgramGoesAside(t *testing.T) {
	luis, mala := stranger(t)
	a := luis.create()
	luis.write(a, "world/level.dat", "nivel")
	next := luis.Pinned
	luis.Pinned = func(i *instance.Instance) map[string]any {
		v := next(i)
		v["software"] = "paper"
		return v
	}
	must(t, luis.lends(a, mala))
	s := mala.forges(luis, kindReturn, luis.record(a).Loan, "mundo")
	s.base.Server.Variables = map[string]any{"software": "vanilla", "mc_version": "1.22"}
	_, err := luis.gets(s.parcel(map[string]string{"world/level.dat": "v2"}))
	must(t, err)
	luis.wantFiles(a, map[string]string{"world/level.dat": "nivel"})
	if v, _ := luis.inst(a).Portable(); v.Variables["mc_version"] != "1.21" || len(luis.others(a)) != 1 {
		t.Errorf("%+v %v", v.Variables, luis.others(a))
	}
}

// Los discos de Mac leen ﬁ como fi y ß como ss: «conﬁg/paper-global.yml» es config/paper-global.yml.
func TestLigaturesDoNotHideControls(t *testing.T) {
	for _, name := range []string{"con\ufb01g/paper-global.yml", "permi\u00dfions.yml", "permi\u1e9eions.yml", "whiteli\ufb06.json", "whiteli\ufb05.json"} {
		if got := kindOf(name, nil); got != KindControl {
			t.Errorf("%s: %q", name, got)
		}
	}
	if distinct([]string{"plugins/stra\u00dfe.yml", "plugins/strasse.yml"}, nil) {
		t.Error("en un Mac se pisarían")
	}
}

// Los nombres cortos de Windows no llegan a un archivo de aquí: lo que vuelve se monta en una carpeta nueva.
func TestShortNamesDoNotReachWhatIsHere(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("solo Windows inventa nombres cortos")
	}
	luis, mala := stranger(t)
	a := luis.create()
	mine := map[string]string{"world/level.dat": "nivel", "config/paper-global.yml": "mio", "plugins/casa/datos-largos.mv.db": "mio"}
	for name, text := range mine {
		luis.write(a, name, text)
	}
	must(t, luis.lends(a, mala))
	_, err := luis.gets(mala.forges(luis, kindReturn, luis.record(a).Loan, "mundo").parcel(map[string]string{"world/level.dat": "nivel", "config/PAPER-~1.YML": "suyo", "plugins/casa/DATOS-~1.DB": "suyo"}))
	t.Log(err)
	luis.wantFiles(a, mine)
}
