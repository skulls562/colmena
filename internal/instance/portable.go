package instance

import (
	"context"
	"crypto/rand"
	"maps"
	"slices"

	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
)

// Portable es lo que hace falta para volver a crear un servidor en otro equipo. No lleva valores secretos, ni
// puertas, programaciones, avisos ni carpetas de este equipo.
type Portable struct {
	Template  string           `json:"template"`
	Variables map[string]any   `json:"variables"`
	Ports     map[string]int   `json:"ports"`
	Limits    template.Limits  `json:"limits"`
	Restart   template.Restart `json:"restart"`
	Tags      []string         `json:"tags"`
	Timezone  string           `json:"timezone,omitempty"`
}

// Portable devuelve esos datos y, aparte, los valores secretos, para que quien los guarde fuera pueda taparlos.
func (i *Instance) Portable() (Portable, []string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	vars := map[string]any{}
	for _, x := range i.tpl.Variables {
		if value, ok := i.cfg.Variables[x.Key]; ok && x.Type != template.TypeSecret {
			vars[x.Key] = value
		}
	}
	return Portable{
		Template: i.cfg.Template, Variables: vars, Ports: maps.Clone(i.cfg.Ports), Limits: i.cfg.Limits,
		Restart: i.cfg.Restart, Tags: slices.Clone(i.cfg.Tags), Timezone: i.cfg.Timezone,
	}, i.tpl.SecretValues(i.cfg.Variables)
}

const fromCloud = "no se terminó de traer de la nube; bórralo y vuelve a intentarlo"

// Recreate da de alta, reservado y sin instalar, un servidor con lo que dice una copia. Quien llama pone sus
// archivos, lo instala (InstallHeld) y llama a release. Los datos vienen de fuera: se validan como los de una
// creación, los secretos nunca se toman de ahí (se inventan) y queda sin arranque ni reinicio automáticos. Es de owner; si
// no es la dueña de este equipo, las opciones que solo cambia ella vuelven a su valor de fábrica.
func (m *Manager) Recreate(ctx context.Context, owner, name string, p Portable) (created *Instance, release func(), err error) {
	u, err := m.account(ctx, owner)
	if err != nil {
		return nil, nil, err
	}
	if t, ok := m.opts.Catalog.Get(p.Template); ok && u != nil && u.Role != store.RoleOwner {
		p.Variables = maps.Clone(p.Variables)
		maps.DeleteFunc(p.Variables, func(key string, _ any) bool {
			x, ok := t.Variable(key)
			return ok && x.Trusted
		})
	}
	return m.recreate(ctx, owner, name, p, nil)
}

func (m *Manager) recreate(ctx context.Context, owner, name string, p Portable, secrets map[string]string) (created *Instance, release func(), err error) {
	if m.closing.Load() {
		return nil, nil, conflict("Colmena se está cerrando")
	}
	t, ok := m.opts.Catalog.Get(p.Template)
	if !ok || !t.Supported() {
		return nil, nil, invalid("template", "esta Colmena no tiene la plantilla de esa copia o no funciona en este sistema")
	}
	vars := map[string]any{}
	for _, x := range t.Variables {
		if x.Type == template.TypeSecret {
			vars[x.Key] = rand.Text()
			if value, ok := secrets[x.Key]; ok {
				vars[x.Key] = value
			}
		} else if value, ok := p.Variables[x.Key]; ok {
			vars[x.Key] = value
		}
	}
	restart := p.Restart
	restart.Enabled = false
	base := Config{
		Template: t.ID, TemplateVersion: t.Version, Limits: t.Limits, Restart: t.Restart, Tags: []string{},
		Install: Install{Status: InstallFailed, Error: fromCloud},
	}
	in := Input{Name: &name, Variables: vars, Limits: &p.Limits, Restart: &restart, Tags: &p.Tags, Timezone: &p.Timezone}
	ports := maps.Clone(p.Ports)
	maps.DeleteFunc(ports, func(key string, _ int) bool {
		return !slices.ContainsFunc(t.Ports, func(x template.Port) bool { return x.Key == key })
	})

	m.mu.Lock()
	defer m.mu.Unlock()
	in.Ports = ports
	cfg, err := m.apply(base, t, in, "", owner)
	if err != nil { // los puertos de antes pueden estar ocupados en este equipo
		in.Ports = nil
		cfg, err = m.apply(base, t, in, "", owner)
	}
	if err != nil {
		return nil, nil, err
	}
	i, _, err := m.settle(ctx, owner, cfg, nil)
	if err != nil {
		return nil, nil, err
	}
	release, err = i.Seize("se está trayendo de la nube")
	if err != nil {
		return nil, nil, err
	}
	m.instances[i.id] = i
	return i, release, nil
}
