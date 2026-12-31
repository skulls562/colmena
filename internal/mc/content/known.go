package content

import (
	"context"
	_ "embed" // la lista de problemas conocidos va dentro del ejecutable
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/mc/versions"
	"go.yaml.in/yaml/v3"
)

//go:embed known.yaml
var knownData []byte

// issue es un problema conocido (ver known.yaml).
type issue struct {
	ID       string   `yaml:"id"`
	Kind     Kind     `yaml:"kind"`
	Names    []string `yaml:"names"`
	With     []string `yaml:"with"`
	Software []string `yaml:"software"`
	Since    string   `yaml:"since"`
	Until    string   `yaml:"until"`
	Severity string   `yaml:"severity"`
	Remove   bool     `yaml:"remove"`
	Client   bool     `yaml:"client"`
	Title    string   `yaml:"title"`
	Detail   string   `yaml:"detail"`
	Fix      string   `yaml:"fix"`
}

var knownIssues = sync.OnceValues(func() ([]issue, error) {
	var file struct {
		Schema int     `yaml:"schema"`
		Issues []issue `yaml:"issues"`
	}
	dec := yaml.NewDecoder(strings.NewReader(string(knownData)))
	dec.KnownFields(true)
	err := dec.Decode(&file)
	return file.Issues, err
})

// applies indica si el problema es de este servidor.
func (x issue) applies(t Target) bool {
	return x.Kind == t.Kind && (len(x.Software) == 0 || slices.Contains(x.Software, t.Software)) &&
		(x.Since == "" || versions.Compare(t.MCVersion, x.Since) >= 0) && (x.Until == "" || versions.Compare(t.MCVersion, x.Until) <= 0)
}

// knownClient indica si se sabe que un mod es solo para el cliente.
func knownClient(t Target, e Entry) (bool, error) {
	list, err := knownIssues()
	return slices.ContainsFunc(list, func(x issue) bool { return x.Client && x.applies(t) && e.covers("", "", x.Names...) }), err
}

// named busca entre lo instalado uno con alguno de esos nombres.
func (a *auditor) named(names []string) (Item, bool) {
	i := slices.IndexFunc(a.items, func(i Item) bool { return !i.Missing && !i.Disabled() && i.covers("", "", names...) })
	if i < 0 {
		return Item{}, false
	}
	return a.items[i], true
}

// known avisa de lo que se sabe que da problemas.
func (a *auditor) known() error {
	list, err := knownIssues()
	if err != nil {
		return err
	}
	for _, x := range list {
		if !x.applies(a.t) {
			continue
		}
		i, ok := a.named(x.Names)
		if !ok {
			continue
		}
		items := []Item{i}
		if len(x.With) > 0 {
			other, ok := a.named(x.With)
			if !ok || other.File == i.File {
				continue
			}
			items = append(items, other)
		}
		fill := strings.NewReplacer("{name}", i.Name).Replace
		f := Finding{ID: "known:" + x.ID, Severity: x.Severity, Code: "known_issue", Title: fill(x.Title), Detail: fill(x.Detail), Fix: fill(x.Fix),
			Params: map[string]string{"issue": x.ID, "name": i.Name}}
		if x.Remove {
			f.Action = removing(i)
		}
		a.add(f, items...)
	}
	return nil
}

// Outdated revisa qué tiene una versión más nueva. A diferencia de Audit pregunta a las tiendas; si no
// contestan, offline es true y sale lo que se sepa.
func (s *Service) Outdated(ctx context.Context, dir string) (list []Finding, offline bool, err error) {
	items, _, offline, err := s.List(ctx, dir, true)
	if err != nil {
		return nil, false, err
	}
	a := &auditor{list: []Finding{}}
	for _, i := range items {
		if i.Update == nil || i.Missing || i.Disabled() {
			continue
		}
		latest := tidy(i.Update.Number)
		params := map[string]string{"name": i.Name, "current": i.Version, "latest": latest}
		f := Finding{ID: "outdated:" + i.ID, Severity: Warn, Code: "outdated", Title: "«" + i.Name + "» tiene una versión nueva",
			Detail: "Tienes la " + i.Version + " y ya está la " + latest + ".", Fix: "Actualízalo: Colmena hace antes una copia.", Params: params, Action: &Fix{ActionUpdate, i.Source, i.ID}}
		if old := i.Update.Published.Sub(i.Published); !i.Published.IsZero() && old > staleAfter {
			f.Detail += " La tuya se quedó más de medio año atrás."
			params["stale"] = "true"
		}
		a.add(f, i)
	}
	return a.list, offline, nil
}

// staleAfter es a partir de cuánto retraso se destaca una versión.
const staleAfter = 180 * 24 * time.Hour
