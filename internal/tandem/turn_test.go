package tandem

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/cloud"
)

var t0 = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

func TestNamesRoundTrip(t *testing.T) {
	base := ref{3, 7, "nonce1", "id1"}
	long := strings.Repeat("ñ", 50)
	list := []cloud.Entry{
		{Path: claim{"srv", 4, "dev", "azar", base, time.Time{}}.name(), At: t0},
		{Path: claim{"srv", 4, "dev", "azar", base, time.Time{}}.name(), At: t0.Add(-time.Minute)}, // repetido: vale el más antiguo
		{Path: freed{"srv", 4, "dev", "azar", ref{}}.name(), At: t0},
		{Path: beat{"dev", "boot", 12, time.Time{}}.name(), At: t0},
		{Path: label{Kind: "device", ID: "dev", Stamp: "1", Text: "PC viejo"}.name(), At: t0},
		{Path: label{Kind: "device", ID: "dev", Stamp: "0", Text: "PC de la sala"}.name(), At: t0.Add(time.Hour)},
		{Path: label{Kind: "server", ID: "srv", Stamp: "1", Text: long}.name(), At: t0},
	}
	for _, bad := range []string{"", "claim", "claim.srv.x.dev.azar.0", "claim.srv.4.dev.azar", "claim.srv.4.dev.azar.raro", "claim.srv.-1.d.a.0", "beat.dev.b.-3", "beat.DEV.b.3", "otra.cosa.a.b", "device.dev.1.***"} {
		list = append(list, cloud.Entry{Path: bad, At: t0})
	}
	s := parseState(list)
	if len(s.claims) != 1 || len(s.frees) != 1 || len(s.beats) != 1 || len(s.labels) != 3 {
		t.Fatalf("%+v", s)
	}
	if c := s.claims[0]; c.Base != base || !c.At.Equal(t0.Add(-time.Minute)) || c.Epoch != 4 {
		t.Errorf("%+v", c)
	}
	if s.label("device", "dev") != "PC de la sala" || s.label("server", "srv") != strings.Repeat("ñ", 30) || s.label("server", "otro") != "" {
		t.Errorf("%q %q", s.label("device", "dev"), s.label("server", "srv"))
	}
	if f, ok := s.freed(s.claims[0]); !ok || !f.Last.none() {
		t.Errorf("%+v %v", f, ok)
	}
}

func TestHolder(t *testing.T) {
	c := func(epoch int, nonce string, at time.Time) claim {
		return claim{"s", epoch, "d" + nonce, nonce, ref{}, at}
	}
	for name, x := range map[string]struct {
		claims []claim
		want   string
	}{
		"época mayor":            {[]claim{c(2, "z", t0.Add(time.Hour)), c(1, "a", t0)}, "z"},
		"misma época, más vieja": {[]claim{c(2, "a", t0.Add(time.Second)), c(2, "z", t0)}, "z"},
		"empate":                 {[]claim{c(2, "z", t0), c(2, "a", t0)}, "a"},
		"sin una fecha":          {[]claim{c(2, "z", t0), c(2, "a", time.Time{})}, "a"},
	} {
		if got, ok := (state{claims: x.claims}).holder("s"); !ok || got.Nonce != x.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if _, ok := (state{claims: []claim{c(1, "a", t0)}}).holder("otro"); ok {
		t.Error("ese servidor no tiene tomas")
	}
}

func TestLatestIgnoresLosers(t *testing.T) {
	c := claim{Server: "s", Epoch: 5, Nonce: "mio", Base: ref{4, 9, "antes", "x"}}
	data := []stored{{point: ref{4, 12, "antes", "tarde"}}, {point: ref{5, 3, "otro", "y"}}, {pack: "p"}}
	if got := latest(c, data); got != c.Base {
		t.Errorf("sin puntos propios manda la base: %v", got)
	}
	data = append(data, stored{point: ref{5, 1, "mio", "a"}}, stored{point: ref{5, 2, "mio", "b"}})
	if got := latest(c, data); got.ID != "b" {
		t.Errorf("%v", got)
	}
}

func TestLifeNeverComparesClocks(t *testing.T) {
	at := func(d time.Duration) state { return state{beats: []beat{{"otro", "b", 1, t0.Add(-d)}}} }
	mine := beat{Device: "yo", At: t0}
	// Este equipo tiene la hora mal por años: da igual.
	wrong := t0.AddDate(-30, 0, 0)
	var w watch
	for d, want := range map[time.Duration]life{time.Minute: lifeOn, goneAfter: lifeOn, goneAfter + time.Second: lifeGone, -time.Minute: lifeOn} {
		if got, _ := w.look(at(d), "otro", mine, wrong); got != want {
			t.Errorf("%v: %v", d, got)
		}
	}
	// Sin fechas: solo cuenta lo visto quieto por este equipo.
	quiet := state{beats: []beat{{"otro", "b", 1, time.Time{}}}}
	w = watch{}
	for d, want := range map[time.Duration]life{0: lifeUnknown} {
		if got, _ := w.look(quiet, "otro", mine, wrong.Add(d)); got != want {
			t.Errorf("%v: %v", d, got)
		}
	}
	if got, _ := w.look(quiet, "otro", mine, wrong.Add(goneAfter)); got != lifeUnknown {
		t.Error("todavía no")
	}
	if got, _ := w.look(quiet, "otro", mine, wrong.Add(goneAfter+time.Second)); got != lifeGone {
		t.Error("ya se le puede dar por parado")
	}
	// Sin ningún latido a la vista hay que mirar seguido: entre dos miradas separadas pudo latir.
	w = watch{}
	w.look(state{}, "otro", mine, wrong)
	if got, _ := w.look(state{}, "otro", mine, wrong.Add(time.Hour)); got != lifeUnknown {
		t.Error("una hora sin mirar no dice nada")
	}
	for d := time.Duration(0); d <= goneAfter; d += time.Minute {
		w.look(state{}, "otro", mine, wrong.Add(time.Hour+d))
	}
	if got, _ := w.look(state{}, "otro", mine, wrong.Add(time.Hour+goneAfter+time.Minute)); got != lifeGone {
		t.Error("mirando todo el rato, sí")
	}
	w = watch{}
	w.look(quiet, "otro", mine, wrong)
	moved := state{beats: []beat{{"otro", "b", 2, time.Time{}}}}
	if got, _ := w.look(moved, "otro", mine, wrong.Add(2*goneAfter)); got != lifeUnknown {
		t.Error("se movió: vuelve a contar")
	}
	// Sin fechas y tras reiniciar el otro equipo: un arranque nuevo con N bajo no queda tapado por un latido viejo con N alto.
	w = watch{}
	restarted := state{beats: []beat{{"otro", "boot1", 50, time.Time{}}}}
	w.look(restarted, "otro", mine, wrong)
	for n := 1; n <= 4; n++ {
		restarted.beats = append(restarted.beats, beat{"otro", "boot2", n, time.Time{}})
		if got, _ := w.look(restarted, "otro", mine, wrong.Add(time.Duration(n)*2*time.Minute)); got != lifeUnknown {
			t.Fatalf("reiniciado con N=%d: %v", n, got)
		}
	}
}

func TestFreedPrefersNewestPoint(t *testing.T) {
	c := claim{Server: "s", Epoch: 2, Device: "d", Nonce: "n"}
	p := ref{Epoch: 2, N: 3, Nonce: "n", ID: "ok"}
	st := parseState([]cloud.Entry{
		{Path: freed{c.Server, c.Epoch, c.Device, c.Nonce, ref{}}.name(), At: t0},
		{Path: freed{c.Server, c.Epoch, c.Device, c.Nonce, p}.name(), At: t0},
	})
	if f, ok := st.freed(c); !ok || f.Last != p {
		t.Fatalf("debía elegir %v, dio %+v (%v)", p, f, ok)
	}
}

// modelPC es un equipo del modelo: sigue los pasos del diseño, de uno en uno, sobre una lista que ve con retraso.
type modelPC struct {
	name  string
	step  int
	mine  claim
	holds bool
	n     int
}

type world struct {
	r     *rand.Rand
	now   time.Time
	files []cloud.Entry
	by    []string
	lag   time.Duration
}

func (w *world) put(who, name string) {
	w.now = w.now.Add(time.Duration(w.r.IntN(3)) * time.Millisecond) // a veces, el mismo instante
	w.files, w.by = append(w.files, cloud.Entry{Path: name, At: w.now}), append(w.by, who)
}

func (w *world) drop(name string) {
	for i := len(w.files) - 1; i >= 0; i-- {
		if w.files[i].Path == name {
			w.files, w.by = append(w.files[:i:i], w.files[i+1:]...), append(w.by[:i:i], w.by[i+1:]...)
		}
	}
}

func (w *world) see(who string) state {
	var out []cloud.Entry
	for i, f := range w.files {
		if w.by[i] == who || w.now.Sub(f.At) >= w.lag {
			out = append(out, f)
		}
	}
	return parseState(out)
}

// Miles de órdenes al azar con 2 y 3 equipos que toman, sueltan y quitan el turno viendo la nube con retraso. Cuando todos
// ven lo mismo y repasan, nunca hay dos con el turno, y la época nunca baja.
func TestNeverTwoHolders(t *testing.T) {
	for seed := range uint64(2000) {
		r := rand.New(rand.NewPCG(seed, 1))
		w := &world{r: r, now: t0, lag: time.Duration(r.IntN(30)) * time.Second}
		pcs := []*modelPC{{name: "a"}, {name: "b"}, {name: "c"}}[:2+r.IntN(2)]
		top := 0
		for range 60 {
			p := pcs[r.IntN(len(pcs))]
			w.now = w.now.Add(time.Duration(r.IntN(8)) * time.Second)
			p.act(w, r)
			if h, ok := parseState(w.files).holder("s"); ok {
				if h.Epoch < top {
					t.Fatalf("semilla %d: la época bajó de %d a %d", seed, top, h.Epoch)
				}
				top = h.Epoch
			}
		}
		w.lag = 0
		holding := []string{}
		for range 2 { // un repaso con todo a la vista
			holding = nil
			for _, p := range pcs {
				p.review(w)
				if p.holds {
					holding = append(holding, p.name)
				}
			}
		}
		if len(holding) > 1 {
			t.Fatalf("semilla %d: con el turno a la vez %v\n%+v", seed, holding, w.files)
		}
	}
}

func (p *modelPC) review(w *world) {
	if h, ok := w.see(p.name).holder("s"); p.holds && ok && h.Nonce != p.mine.Nonce {
		p.holds = false
	}
}

func (p *modelPC) act(w *world, r *rand.Rand) {
	s := w.see(p.name)
	h, taken := s.holder("s")
	_, loose := s.freed(h)
	switch {
	case p.holds && r.IntN(3) == 0: // apaga y suelta
		p.review(w)
		if p.holds {
			w.put(p.name, freed{"s", p.mine.Epoch, p.name, p.mine.Nonce, ref{}}.name())
			p.holds = false
		}
	case p.holds:
		p.review(w)
	case p.step == 0 && (!taken || loose || r.IntN(6) == 0): // libre, o se le da por parado y toma el control
		p.n++
		p.mine = claim{Server: "s", Epoch: h.Epoch + 1, Device: p.name, Nonce: fmt.Sprintf("%s%d%d", p.name, r.IntN(1000), p.n)}
		w.put(p.name, p.mine.name())
		p.step = 1
	case p.step == 1: // tras esperar, relee
		p.step = 0
		if p.holds = h.Nonce == p.mine.Nonce; !p.holds {
			w.drop(p.mine.name())
		}
	}
}

func TestCappedReset(t *testing.T) {
	var total int64
	var buf bytes.Buffer
	c := &capped{w: &buf, left: 8, add: func(n int64) { total += n }}
	if _, err := c.Write([]byte("parcial-")); err != nil {
		t.Fatal(err)
	}
	if err := c.Reset(); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 || total != 0 || c.left != 8 {
		t.Fatalf("buffer tras Reset: len=%d total=%d left=%d", buf.Len(), total, c.left)
	}
	if _, err := c.Write([]byte("completo")); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "completo" || total != 8 || c.left != 0 {
		t.Fatalf("buffer tras reescritura: %q total=%d left=%d", buf.String(), total, c.left)
	}

	f, err := os.CreateTemp(t.TempDir(), "cap-*")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	total = 0
	cf := &capped{w: f, left: 8, add: func(n int64) { total += n }}
	if _, err := cf.Write([]byte("parcial-")); err != nil {
		t.Fatal(err)
	}
	if err := cf.Reset(); err != nil {
		t.Fatal(err)
	}
	if _, err := cf.Write([]byte("completo")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "completo" || total != 8 || cf.left != 0 {
		t.Fatalf("archivo tras Reset: %q total=%d left=%d", string(got), total, cf.left)
	}
}

func TestIdentityForgottenBeat(t *testing.T) {
	var id identity
	id.ID = "dev1"
	for k := range maxBoots - 1 {
		id = id.next(true)
		id.noteAt(beat{Device: id.ID, Boot: id.Boot, N: id.N, At: t0.Add(time.Duration(k+1) * time.Minute)})
	}
	// Antes de llenar maxBoots ningún arranque salió de Boots: un latido anterior sigue contando como clon.
	if id.forgotten(beat{Device: id.ID, Boot: "otro", N: 1, At: t0}) {
		t.Error("sin llenar maxBoots no debe ignorar latidos desconocidos")
	}
	// Al llenar maxBoots, un latido de un arranque ausente anterior al más antiguo retenido sí se ignora.
	id = id.next(true)
	id.noteAt(beat{Device: id.ID, Boot: id.Boot, N: id.N, At: t0.Add(time.Duration(maxBoots) * time.Minute)})
	oldest := id.Boots[0]
	if !id.forgotten(beat{Device: id.ID, Boot: "viejo", N: 5, At: oldest.At.Add(-time.Second)}) {
		t.Error("debía reconocer como viejo un latido anterior al arranque más antiguo retenido")
	}
	// Igual o posterior al más antiguo retenido: debe seguir disparando rename.
	if id.forgotten(beat{Device: id.ID, Boot: "clon", N: 1, At: oldest.At}) {
		t.Error("en la misma fecha que el arranque más antiguo retenido no debe ignorarse")
	}
	if id.forgotten(beat{Device: id.ID, Boot: "clon", N: 1, At: oldest.At.Add(time.Second)}) {
		t.Error("posterior al arranque más antiguo retenido no debe ignorarse")
	}
	// Mismo Boot ya conocido pero N mayor: clon, aunque la fecha fuese anterior.
	if id.forgotten(beat{Device: id.ID, Boot: oldest.Boot, N: oldest.N + 1, At: oldest.At.Add(-time.Second)}) {
		t.Error("un N mayor de un arranque retenido no debe ignorarse")
	}
	// Sin fecha de la nube: nunca se ignora.
	if id.forgotten(beat{Device: id.ID, Boot: "sinfecha", N: 1}) {
		t.Error("sin fecha de la nube no debe ignorarse")
	}
}
