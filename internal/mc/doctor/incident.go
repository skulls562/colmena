package doctor

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"sort"
	"time"
)

// Origen de un incidente.
const (
	SourceConsole     = "console"
	SourceLog         = "log"
	SourceCrashReport = "crash-report"
	SourceState       = "state"
)

const (
	maxIncidents = 40
	maxExamples  = 3
)

// Incident es un problema que el doctor ha visto, ya agrupado: todas las líneas parecidas son uno.
type Incident struct {
	ID       string   `json:"id"`
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	Title    string   `json:"title"`
	// Detail explica qué pasó y Hint cómo arreglarlo, los dos en español.
	Detail string            `json:"detail"`
	Hint   string            `json:"hint,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	Count  int               `json:"count"`
	// FirstAt y LastAt son la hora en que Colmena vio la primera y la última vez. Si el origen es un
	// archivo (log o informe de fallo), es la de la última modificación del archivo.
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
	Source  string    `json:"source"`
	// Examples son líneas de ejemplo, sin direcciones IP. Son datos no confiables.
	Examples []string `json:"examples"`
	// Fixes son las acciones del catálogo cerrado que se proponen. Nada se aplica solo.
	Fixes []Fix `json:"fixes"`
	// Explanation es lo que dijo el asistente de IA (M5); falta si nadie se lo ha pedido.
	Explanation *Explanation `json:"explanation,omitempty"`
}

// record es lo que se guarda de un incidente; el texto se compone al leerlo, con la situación de ese momento.
type record struct {
	id      string
	rule    string
	vars    map[string]string
	count   int
	first   time.Time
	last    time.Time
	source  string
	samples []string
	// live marca los incidentes que dicen cómo está algo ahora: se quitan solos cuando se arregla.
	live bool
	// explanation es lo que dijo el asistente de IA, si alguien se lo pidió.
	explanation *Explanation
}

func incidentID(rule, key string) string {
	sum := sha256.Sum256([]byte(rule + ":" + key))
	return hex.EncodeToString(sum[:6])
}

// book guarda los incidentes de una instancia, con tope.
type book struct {
	recs      map[string]*record
	dismissed map[string]int64 // id → milisegundos de la última aparición que se descartó
}

func newBook(dismissed map[string]int64) *book {
	if dismissed == nil {
		dismissed = map[string]int64{}
	}
	return &book{recs: map[string]*record{}, dismissed: dismissed}
}

// add anota una aparición. Devuelve false si ya estaba descartada y no cuenta.
func (b *book) add(ruleID, key string, vars map[string]string, example string, at time.Time, source string, live bool) bool {
	id := incidentID(ruleID, key)
	if at.UnixMilli() <= b.dismissed[id] {
		return false
	}
	r := b.recs[id]
	if r == nil {
		r = &record{id: id, rule: ruleID, first: at, source: source}
		b.recs[id] = r
		b.trim()
	}
	r.vars, r.live, r.source = vars, live, source
	r.count++
	if at.After(r.last) {
		r.last = at
	}
	if at.Before(r.first) {
		r.first = at
	}
	if example != "" && !slices.Contains(r.samples, example) {
		r.samples = append(r.samples, example)
		r.samples = r.samples[max(0, len(r.samples)-maxExamples):]
	}
	return true
}

// resolve quita un incidente que ya no es cierto.
func (b *book) resolve(ruleID, key string) {
	if r := b.recs[incidentID(ruleID, key)]; r != nil && r.live {
		delete(b.recs, r.id)
	}
}

// trim deja sitio: sin pasar de maxIncidents, se van primero los menos graves y los más viejos.
func (b *book) trim() {
	for len(b.recs) > maxIncidents {
		var worst *record
		for _, r := range b.recs {
			if worst == nil || rank(r) > rank(worst) || (rank(r) == rank(worst) && r.last.Before(worst.last)) {
				worst = r
			}
		}
		delete(b.recs, worst.id)
	}
}

func rank(r *record) int {
	if rule, ok := ruleFor(r.rule); ok && rule.sev == Bad {
		return 0
	}
	return 1
}

// dismiss descarta un incidente; vuelve si luego aparece de nuevo. Devuelve false si no existe.
func (b *book) dismiss(id string) bool {
	r := b.recs[id]
	if r == nil {
		return false
	}
	b.dismissed[id] = r.last.UnixMilli()
	delete(b.recs, id)
	// Se recuerdan pocos descartes: los más viejos ya no pueden volver a salir de un archivo.
	if len(b.dismissed) > 200 {
		type kv struct {
			id string
			at int64
		}
		var all []kv
		for k, v := range b.dismissed {
			all = append(all, kv{k, v})
		}
		sort.Slice(all, func(i, j int) bool { return all[i].at > all[j].at })
		b.dismissed = map[string]int64{}
		for _, e := range all[:150] {
			b.dismissed[e.id] = e.at
		}
	}
	return true
}

// snapshot devuelve los incidentes, los más graves y recientes primero.
func (b *book) snapshot(env FixEnv) []Incident {
	out := make([]Incident, 0, len(b.recs))
	for _, r := range b.recs {
		out = append(out, render(r, env))
	}
	sort.Slice(out, func(i, j int) bool {
		if a, c := out[i].Severity == Bad, out[j].Severity == Bad; a != c {
			return a
		}
		if !out[i].LastAt.Equal(out[j].LastAt) {
			return out[i].LastAt.After(out[j].LastAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func render(r *record, env FixEnv) Incident {
	rule, _ := ruleFor(r.rule)
	vars := r.vars
	var said *Explanation
	if r.explanation != nil {
		now := r.explanation.checked(env)
		said = &now
	}
	var params map[string]string
	if len(vars) > 0 {
		params = maps.Clone(vars)
	}
	return Incident{
		Explanation: said,
		ID:          r.id, Rule: r.rule, Severity: rule.sev,
		Title: fill(rule.title, vars), Detail: fill(rule.detail, vars), Hint: rule.hint, Params: params,
		Count: r.count, FirstAt: r.first, LastAt: r.last, Source: r.source,
		Examples: append([]string{}, r.samples...), Fixes: fixesFor(r, env),
	}
}
