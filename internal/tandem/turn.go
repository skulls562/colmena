// Package tandem mantiene un servidor igual en varios equipos de la misma persona, a través de su nube cifrada.
//
// Dos ideas lo sostienen. El turno dice en qué equipo se puede encender; Drive no tiene candados, así que algún día
// fallará. Por eso lo segundo es lo que de verdad protege los mundos: nada se sobrescribe jamás. Los puntos guardados
// son archivos nuevos, lo local se guarda antes de cambiarlo y, si dos equipos jugaron a la vez, quedan los dos mundos.
package tandem

import (
	"cmp"
	"encoding/base32"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/cloud"
)

const (
	stateDir = "sync/state"
	dataDir  = "sync/data"

	// goneAfter es cuánto sin latidos hace falta para poder tomar el turno de otro equipo.
	goneAfter = 5 * time.Minute
	// beatEvery deja perder dos latidos seguidos antes de goneAfter.
	beatEvery = 90 * time.Second
	// settleTime es lo que se espera a que los dos equipos vean las tomas del otro.
	settleTime = 10 * time.Second

	maxLabel = 60 // bytes de un nombre dentro de un nombre de archivo
)

// ref identifica un punto guardado: la época y la toma que lo hicieron y su orden en ella. Vacío, ninguno.
type ref struct {
	Epoch int    `json:"epoch"`
	N     int    `json:"n"`
	Nonce string `json:"nonce"`
	ID    string `json:"id"`
}

func (r ref) none() bool { return r == ref{} }

func (r ref) String() string {
	if r.none() {
		return "0"
	}
	return strconv.Itoa(r.Epoch) + "-" + strconv.Itoa(r.N) + "-" + r.Nonce + "-" + r.ID
}

var refForm = regexp.MustCompile(`^(\d{1,9})-(\d{1,9})-([a-z0-9]{1,32})-([a-z0-9]{1,32})$`)

func parseRef(s string) (ref, bool) {
	if s == "0" {
		return ref{}, true
	}
	m := refForm.FindStringSubmatch(s)
	if m == nil {
		return ref{}, false
	}
	epoch, _ := strconv.Atoi(m[1])
	n, _ := strconv.Atoi(m[2])
	return ref{epoch, n, m[3], m[4]}, true
}

// claim es una toma del turno de un servidor. Base es el punto del que parte.
type claim struct {
	Server string    `json:"server"`
	Epoch  int       `json:"epoch"`
	Device string    `json:"device"`
	Nonce  string    `json:"nonce"`
	Base   ref       `json:"base"`
	At     time.Time `json:"-"`
}

func (c claim) name() string {
	return strings.Join([]string{"claim", c.Server, strconv.Itoa(c.Epoch), c.Device, c.Nonce, c.Base.String()}, ".")
}

// freed es el final de una toma: el equipo apagó el servidor y ya subió Last, su último punto.
type freed struct {
	Server string
	Epoch  int
	Device string
	Nonce  string
	Last   ref
}

func (f freed) name() string {
	return strings.Join([]string{"free", f.Server, strconv.Itoa(f.Epoch), f.Device, f.Nonce, f.Last.String()}, ".")
}

// stopName es la nota de que la toma apagó el servidor y está subiendo su último punto. Solo sirve para enseñarlo.
func (c claim) stopName() string {
	return strings.Join([]string{"stop", c.Server, strconv.Itoa(c.Epoch), c.Device, c.Nonce, "0"}, ".")
}

// beat es un latido: el equipo Device sigue abierto. Boot cambia cada vez que Colmena se abre.
type beat struct {
	Device string
	Boot   string
	N      int
	At     time.Time
}

func (b beat) name() string {
	return strings.Join([]string{"beat", b.Device, b.Boot, strconv.Itoa(b.N)}, ".")
}

// label pone nombre a un equipo («device») o a un servidor («server»). Vale el más nuevo.
type label struct {
	Kind, ID, Stamp, Text string
	At                    time.Time
}

var plain = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

func (l label) name() string {
	text := l.Text
	for len(text) > maxLabel {
		_, size := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-size]
	}
	return strings.Join([]string{l.Kind, l.ID, l.Stamp, plain.EncodeToString([]byte(text))}, ".")
}

// state es lo que dice la carpeta sync/state.
type state struct {
	claims []claim
	frees  []freed
	beats  []beat
	labels []label
	stops  []string // tomas (por su azar) que están subiendo lo último
}

var idForm = regexp.MustCompile(`^[a-z0-9]{1,32}$`)

// parseState lee los nombres; lo que no entiende lo ignora. De un nombre repetido vale la fecha más antigua.
func parseState(list []cloud.Entry) state {
	first := map[string]time.Time{}
	var names []string
	for _, e := range list {
		at, seen := first[e.Path]
		if !seen {
			names = append(names, e.Path)
		}
		if !seen || (!e.At.IsZero() && (at.IsZero() || e.At.Before(at))) {
			first[e.Path] = e.At
		}
	}
	slices.Sort(names)
	var s state
	for _, name := range names {
		s.add(strings.Split(name, "."), first[name])
	}
	return s
}

func (s *state) add(f []string, at time.Time) {
	if len(f) < 4 || !idForm.MatchString(f[1]) || !idForm.MatchString(f[2]) {
		return
	}
	switch {
	case (f[0] == "claim" || f[0] == "free" || f[0] == "stop") && len(f) == 6 && idForm.MatchString(f[3]) && idForm.MatchString(f[4]):
		epoch, err := strconv.Atoi(f[2])
		at2, ok := parseRef(f[5])
		if err != nil || epoch < 1 || epoch > 1e9 || !ok {
			return
		}
		switch f[0] {
		case "claim":
			s.claims = append(s.claims, claim{f[1], epoch, f[3], f[4], at2, at})
		case "stop":
			s.stops = append(s.stops, f[4])
		case "free":
			s.frees = append(s.frees, freed{f[1], epoch, f[3], f[4], at2})
		}
	case f[0] == "beat" && len(f) == 4:
		if n, err := strconv.Atoi(f[3]); err == nil && n >= 0 {
			s.beats = append(s.beats, beat{f[1], f[2], n, at})
		}
	case (f[0] == "device" || f[0] == "server") && len(f) == 4:
		if text, err := plain.DecodeString(f[3]); err == nil && utf8.Valid(text) {
			s.labels = append(s.labels, label{f[0], f[1], f[2], string(text), at})
		}
	}
}

// holder es la última toma de un servidor: la de época mayor. Si dos equipos tomaron la misma gana la que la nube
// guardó antes; si no se sabe o empatan, la de azar menor. Con la misma lista, todos eligen la misma.
func (s state) holder(server string) (claim, bool) {
	var top []claim
	dated := true
	for _, c := range s.claims {
		if c.Server != server || (len(top) > 0 && c.Epoch < top[0].Epoch) {
			continue
		}
		if len(top) > 0 && c.Epoch > top[0].Epoch {
			top, dated = nil, true
		}
		top = append(top, c)
		dated = dated && !c.At.IsZero()
	}
	if len(top) == 0 {
		return claim{}, false
	}
	return slices.MinFunc(top, func(a, b claim) int {
		if dated {
			return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.Nonce, b.Nonce))
		}
		return cmp.Compare(a.Nonce, b.Nonce)
	}), true
}

// freed dice si esa toma ya se soltó, y con qué último punto. Si hubiera varias notas, manda la del punto más nuevo.
func (s state) freed(c claim) (freed, bool) {
	var best freed
	found := false
	for _, f := range s.frees {
		if f.Server != c.Server || f.Epoch != c.Epoch || f.Nonce != c.Nonce {
			continue
		}
		if !found || compareRef(f.Last, best.Last) > 0 {
			best, found = f, true
		}
	}
	return best, found
}

func compareRef(a, b ref) int {
	if a.none() != b.none() {
		if a.none() {
			return -1
		}
		return 1
	}
	return cmp.Or(cmp.Compare(a.Epoch, b.Epoch), cmp.Compare(a.N, b.N), cmp.Compare(a.String(), b.String()))
}

// last es el último latido de un equipo.
func (s state) last(device string) (beat, bool) {
	var out beat
	found := false
	for _, b := range s.beats {
		if b.Device != device {
			continue
		}
		if !found || cmp.Or(b.At.Compare(out.At), cmp.Compare(b.N, out.N)) > 0 {
			out, found = b, true
		}
	}
	return out, found
}

func (s state) label(kind, id string) string {
	var best label
	for _, l := range s.labels {
		if l.Kind == kind && l.ID == id && (best.Stamp == "" || cmp.Or(l.At.Compare(best.At), cmp.Compare(l.Stamp, best.Stamp)) > 0) {
			best = l
		}
	}
	return best.Text
}

// life es lo que se sabe de otro equipo.
type life int

const (
	lifeUnknown life = iota // sin datos suficientes: se le trata como si siguiera
	lifeOn
	lifeGone
)

// watch mira los latidos sin comparar los relojes de los equipos. Con las fechas de la nube, la antigüedad de un latido
// es lo que va de él a uno propio recién hecho. Sin ellas, hay que verlo quieto goneAfter seguidos.
type watch struct {
	seen map[string]sighting
}

type sighting struct {
	sig   string    // huella de todos los latidos vistos de este equipo (por arranque)
	since time.Time // del reloj de este equipo, que solo se compara consigo mismo
	last  time.Time // la última vez que se miró
}

// lookGap es lo máximo entre dos miradas seguidas cuando de un equipo no se ve ningún latido: sin uno con el que
// comparar, lo que pasara entre dos miradas separadas no se sabe.
const lookGap = 2 * time.Minute

// beatSig resume el mayor latido de cada arranque de un equipo. Así, sin fechas de la nube, un arranque nuevo con N
// más bajo que un latido viejo sigue contando como actividad.
func (s state) beatSig(device string) string {
	top := map[string]int{}
	for _, b := range s.beats {
		if b.Device != device {
			continue
		}
		if prev, ok := top[b.Boot]; !ok || b.N > prev {
			top[b.Boot] = b.N
		}
	}
	if len(top) == 0 {
		return ""
	}
	boots := make([]string, 0, len(top))
	for boot := range top {
		boots = append(boots, boot)
	}
	slices.Sort(boots)
	var b strings.Builder
	for i, boot := range boots {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(boot)
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(top[boot]))
	}
	return b.String()
}

// sight apunta lo que se ve de un equipo y devuelve desde cuándo está quieto.
func (w *watch) sight(device, sig string, now time.Time) time.Duration {
	if w.seen == nil {
		w.seen = map[string]sighting{}
	}
	old, ok := w.seen[device]
	if !ok || old.sig != sig || (sig == "" && now.Sub(old.last) > lookGap) {
		old = sighting{sig: sig, since: now}
	}
	old.last = now
	w.seen[device] = old
	return now.Sub(old.since)
}

// note apunta los latidos de una lista. now es la hora de este equipo.
func (w *watch) note(s state, now time.Time) {
	seen := map[string]bool{}
	for _, b := range s.beats {
		if seen[b.Device] {
			continue
		}
		seen[b.Device] = true
		w.sight(b.Device, s.beatSig(b.Device), now)
	}
}

// look dice si un equipo sigue. mine es el latido propio recién hecho, tal como lo fechó la nube.
func (w *watch) look(s state, device string, mine beat, now time.Time) (life, time.Duration) {
	last, ok := s.last(device)
	if ok && !mine.At.IsZero() && !last.At.IsZero() {
		age := max(0, mine.At.Sub(last.At))
		if age > goneAfter {
			return lifeGone, age
		}
		return lifeOn, age
	}
	quiet := w.sight(device, s.beatSig(device), now)
	if quiet > goneAfter {
		return lifeGone, quiet
	}
	return lifeUnknown, quiet
}

// pointName es la ruta de un punto guardado y packName la de un paquete.
func pointName(server string, r ref) string {
	return path.Join(dataDir, server, "point."+r.String()+".json.gz")
}

func packName(server, id string) string { return path.Join(dataDir, server, "pack."+id+".tar.zst") }

// stored es un archivo de sync/data/<servidor>.
type stored struct {
	point ref    // si es un punto
	pack  string // si es un paquete
	size  int64
	at    time.Time
}

// parseData lee lo guardado de un servidor. De un nombre repetido vale la fecha más nueva: se usa para no borrar pronto.
func parseData(list []cloud.Entry) []stored {
	byName := map[string]stored{}
	for _, e := range list {
		var s stored
		if text, ok := strings.CutPrefix(e.Path, "point."); ok {
			if text, ok = strings.CutSuffix(text, ".json.gz"); !ok {
				continue
			}
			r, ok := parseRef(text)
			if !ok || r.none() {
				continue
			}
			s.point = r
		} else if text, ok := strings.CutPrefix(e.Path, "pack."); ok {
			if text, ok = strings.CutSuffix(text, ".tar.zst"); !ok || !idForm.MatchString(text) {
				continue
			}
			s.pack = text
		} else {
			continue
		}
		s.size, s.at = e.Size, e.At
		if old, ok := byName[e.Path]; ok && old.at.After(s.at) {
			s.at = old.at
		}
		byName[e.Path] = s
	}
	out := make([]stored, 0, len(byName))
	for _, s := range byName {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b stored) int {
		return cmp.Or(cmp.Compare(a.point.Epoch, b.point.Epoch), cmp.Compare(a.point.N, b.point.N), cmp.Compare(a.point.String(), b.point.String()), cmp.Compare(a.pack, b.pack))
	})
	return out
}

// latest es el último punto de una toma: el suyo de número mayor o, si no llegó a guardar ninguno, el punto del que
// partió. Los de cualquier otra toma no cuentan, aunque lleguen tarde: así lo que suba un equipo que ya perdió el turno
// no pasa nunca a ser lo último.
func latest(c claim, data []stored) ref {
	out := c.Base
	for _, s := range data {
		if s.point.Nonce == c.Nonce && !s.point.none() && s.point.Epoch == c.Epoch && (out.Nonce != c.Nonce || s.point.N > out.N) {
			out = s.point
		}
	}
	return out
}
