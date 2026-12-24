// Package recipes trae listas de plugins y mods que funcionan bien juntos para un tipo de servidor.
//
// Una receta es un archivo YAML incrustado que solo dice qué proyectos son y por qué; no lleva ningún jar ni
// ninguna versión. Al pedirla se resuelve contra la tienda para ese servidor, con las mismas reglas que una
// instalación normal, y se enseña entera. Solo se instala si quien la pide confirma justo lo que vio (Confirm).
package recipes

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/mc/updates"
	"github.com/skulls562/colmena/internal/mc/versions"
	"go.yaml.in/yaml/v3"
)

//go:embed data/*.yaml
var data embed.FS

const schema = 1

// Recipe es una receta. Su JSON es parte del contrato de la API.
type Recipe struct {
	Schema   int          `yaml:"schema" json:"-"`
	ID       string       `yaml:"id" json:"id"`
	Version  int          `yaml:"version" json:"version"`
	Name     string       `yaml:"name" json:"name"`
	Summary  string       `yaml:"summary" json:"summary"`
	Kind     content.Kind `yaml:"kind" json:"kind"`
	Software []string     `yaml:"software" json:"software"`
	Items    []Item       `yaml:"items" json:"items"`
	Notes    []string     `yaml:"notes" json:"notes"`
}

// Item es algo de una receta.
type Item struct {
	// Source es la tienda, Modrinth si no se dice.
	Source string `yaml:"source" json:"source"`
	ID     string `yaml:"id" json:"id"`
	Name   string `yaml:"name" json:"name"`
	// Why dice en una frase para qué está.
	Why string `yaml:"why" json:"why"`
	// Optional no se instala si no se elige.
	Optional bool `yaml:"optional" json:"optional"`
}

var load = sync.OnceValues(func() ([]Recipe, error) { return read(data) })

func read(from fs.FS) ([]Recipe, error) {
	names, err := fs.Glob(from, "data/*.yaml")
	if err != nil {
		return nil, err
	}
	out := []Recipe{}
	for _, name := range names {
		body, err := fs.ReadFile(from, name)
		if err != nil {
			return nil, err
		}
		var r Recipe
		dec := yaml.NewDecoder(bytes.NewReader(body))
		dec.KnownFields(true)
		if err := dec.Decode(&r); err != nil {
			return nil, fmt.Errorf("receta %s: %w", name, err)
		}
		for i := range r.Items {
			r.Items[i].Source = cmp.Or(r.Items[i].Source, modrinth.ID)
		}
		r.Notes = append([]string{}, r.Notes...)
		if err := r.check(strings.TrimSuffix(path.Base(name), ".yaml")); err != nil {
			return nil, fmt.Errorf("receta %s: %w", name, err)
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b Recipe) int { return cmp.Or(cmp.Compare(b.Kind, a.Kind), cmp.Compare(a.Name, b.Name)) })
	return out, nil
}

func (r Recipe) check(id string) error {
	if r.Schema != schema || r.ID != id || r.Version < 1 || r.Name == "" || r.Summary == "" || len(r.Items) == 0 || len(r.Software) == 0 {
		return fmt.Errorf("falta algo o el id no es el del archivo")
	}
	for _, id := range r.Software {
		sw, ok := versions.Find(id)
		if want := map[content.Kind]string{content.Plugin: versions.KindPlugins, content.Mod: versions.KindMods}[r.Kind]; !ok || sw.Kind != want {
			return fmt.Errorf("%q no usa %q", id, r.Kind)
		}
	}
	seen := map[string]bool{}
	for _, i := range r.Items {
		if !content.ValidID(i.ID) || i.Name == "" || i.Why == "" || seen[i.ID] {
			return fmt.Errorf("«%s» está incompleto o repetido", i.Name)
		}
		if i.Source != r.Items[0].Source {
			return fmt.Errorf("todo tiene que ser de la misma tienda")
		}
		seen[i.ID] = true
	}
	return nil
}

// List devuelve las recetas; con software, solo las que le sirven.
func List(software string) ([]Recipe, error) {
	all, err := load()
	if err != nil {
		return nil, err
	}
	out := []Recipe{}
	for _, r := range all {
		if software == "" || slices.Contains(r.Software, software) {
			out = append(out, r)
		}
	}
	return out, nil
}

// Find busca una receta.
func Find(id string) (Recipe, error) {
	all, err := load()
	if err != nil {
		return Recipe{}, err
	}
	i := slices.IndexFunc(all, func(r Recipe) bool { return r.ID == id })
	if i < 0 {
		return Recipe{}, fault.NotFound("esa receta no existe")
	}
	return all[i], nil
}

// Qué pasa con cada cosa de una receta en un servidor.
const (
	StatusInstall    = "install"
	StatusDependency = "dependency" // no está en la receta, pero otro la necesita
	StatusInstalled  = "installed"  // ya estaba
	StatusLeftOut    = "left_out"   // no se eligió
	StatusSkipped    = "skipped"    // no hay versión que sirva
)

// Line es una cosa de una receta ya resuelta para un servidor.
type Line struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Version   string `json:"version"`
	VersionID string `json:"version_id"`
	Why       string `json:"why"`
	// Reason explica un skipped.
	Reason   string `json:"reason"`
	Optional bool   `json:"optional"`
	URL      string `json:"url"`
	Size     int64  `json:"size"`
}

// Preview es una receta resuelta para un servidor. Su JSON es parte del contrato de la API.
type Preview struct {
	Recipe   Recipe         `json:"recipe"`
	Lines    []Line         `json:"items"`
	Warnings []string       `json:"warnings"`
	Risks    []updates.Risk `json:"risks"`
	// Confirm hay que devolverlo para instalar: cambia si cambia algo de lo que se instalaría.
	Confirm string `json:"confirm"`
}

// Service resuelve e instala recetas.
type Service struct {
	Content *content.Service
	Updates *updates.Engine
}

// Preview dice qué haría una receta en un servidor, sin cambiar nada. chosen son los ids que se quieren; nil
// es todo lo que no sea opcional.
func (s *Service) Preview(ctx context.Context, inst *instance.Instance, id string, chosen []string) (Preview, *updates.Plan, error) {
	none := func(err error) (Preview, *updates.Plan, error) { return Preview{}, nil, err }
	r, err := Find(id)
	if err != nil {
		return none(err)
	}
	if inst.View().Install.Status != instance.InstallReady {
		return none(fault.Conflict("espera a que termine la instalación"))
	}
	for _, id := range chosen {
		if !slices.ContainsFunc(r.Items, func(i Item) bool { return i.ID == id }) {
			return none(fault.Invalid("items", "la receta no tiene eso"))
		}
	}
	t, err := content.TargetOf(inst.Dir())
	if err != nil {
		return none(err)
	}
	if !slices.Contains(r.Software, t.Software) {
		return none(fault.Conflict("la receta «%s» no es para %s", r.Name, t.Name()))
	}
	have, _, _, err := s.Content.List(ctx, inst.Dir(), false)
	if err != nil {
		return none(err)
	}
	out := Preview{Recipe: r, Lines: []Line{}, Warnings: []string{}, Risks: []updates.Risk{}}
	var ids []string
	for _, i := range r.Items {
		line := Line{Source: i.Source, ID: i.ID, Name: i.Name, Why: i.Why, Optional: i.Optional}
		if old, ok := content.Installed(have, i.Source, i.ID, i.Name); ok {
			line.Status, line.Version, line.VersionID = StatusInstalled, old.Version, old.VersionID
		} else if chosen == nil && i.Optional || chosen != nil && !slices.Contains(chosen, i.ID) {
			line.Status = StatusLeftOut
		} else {
			ids = append(ids, i.ID)
		}
		out.Lines = append(out.Lines, line)
	}
	seen, err := s.Content.Forecast(ctx, r.Items[0].Source, t, have, ids)
	if err != nil {
		return none(err)
	}
	out.fill(seen)
	out.Warnings = append(out.Warnings, seen.Warnings...)
	plan := s.plan(r, out, seen)
	whole := s.Updates.Complete(inst, plan)
	out.Risks = append(out.Risks, whole.Risks...)
	return out, plan, nil
}

// fill anota en cada línea lo que decidió la tienda y añade las dependencias.
func (p *Preview) fill(seen content.Forecast) {
	for _, f := range seen.Picks {
		i := slices.IndexFunc(p.Lines, func(l Line) bool { return l.ID == f.Project.ID })
		if i < 0 {
			i = len(p.Lines)
			p.Lines = append(p.Lines, Line{Source: p.Lines[0].Source, ID: f.Project.ID, Name: f.Project.Name, Status: StatusDependency, Why: "Lo necesita otro de la receta."})
		} else {
			p.Lines[i].Status = StatusInstall
		}
		l := &p.Lines[i]
		l.Version, l.VersionID, l.URL, l.Size = f.Version.Number, f.Version.ID, f.Project.URL, f.Version.File.Size
	}
	for i := range p.Lines {
		if p.Lines[i].Status != "" {
			continue
		}
		p.Lines[i].Status, p.Lines[i].Reason = StatusSkipped, "no tiene ninguna versión que sirva"
		for _, x := range seen.Skipped {
			if content.Same(x.Name, p.Lines[i].Name) || content.Resembles(x.Name, p.Lines[i].Name) || x.Name == p.Lines[i].ID {
				p.Lines[i].Reason = x.Reason
			}
		}
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s/%d", p.Recipe.ID, p.Recipe.Version)
	for _, l := range p.Lines {
		if l.Status == StatusInstall || l.Status == StatusDependency {
			fmt.Fprintf(h, "\n%s/%s/%s", l.Source, l.ID, l.VersionID)
		}
	}
	p.Confirm = hex.EncodeToString(h.Sum(nil)[:12])
}

func (s *Service) plan(r Recipe, p Preview, seen content.Forecast) *updates.Plan {
	out := &updates.Plan{Preview: updates.Preview{Kind: updates.Recipe, Title: "Receta: " + r.Name}}
	var list []content.Install
	for _, f := range seen.Picks {
		detail := ""
		if !f.Requested {
			detail = "lo necesita otro"
		} else {
			list = append(list, content.Install{Source: r.Items[0].Source, ID: f.Project.ID, VersionID: f.Version.ID})
		}
		out.Changes = append(out.Changes, updates.Change{Action: updates.ActionAdd, Name: f.Project.Name, To: f.Version.Number, Detail: detail})
	}
	for _, l := range p.Lines {
		if l.Status == StatusSkipped {
			out.Notes = append(out.Notes, "«"+l.Name+"» no se instala: "+l.Reason)
		}
	}
	out.Apply = func(ctx context.Context, w *updates.Work) ([]updates.Change, error) {
		done, err := s.Content.InstallAll(ctx, w.Place, r.Items[0].Source, list, w.Progress)
		changes := []updates.Change{}
		for _, i := range done.Installed {
			changes = append(changes, updates.Change{Action: updates.ActionAdd, Name: i.Name, To: i.Version})
		}
		return changes, err
	}
	return out
}

// ErrChanged es el error de confirmar algo distinto de lo que se instalaría ahora.
var ErrChanged = fault.Conflict("lo que se instalaría cambió desde que lo viste, o no se confirmó: vuelve a mirarlo")

// Plan vuelve a resolver una receta y comprueba que es lo que se confirmó.
func (s *Service) Plan(ctx context.Context, inst *instance.Instance, id string, chosen []string, confirm string) (*updates.Plan, error) {
	p, plan, err := s.Preview(ctx, inst, id, chosen)
	if err != nil {
		return nil, err
	}
	if len(plan.Changes) > 0 && confirm != p.Confirm {
		return nil, ErrChanged
	}
	return plan, nil
}
