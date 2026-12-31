package instance

import (
	"context"
	"maps"
	"slices"

	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
)

// Travel es lo que va con un servidor de un equipo a otro de la misma persona. A diferencia de Portable lleva los
// valores secretos, así que solo puede guardarse cifrado con la clave de su dueño. No lleva nada que dependa del
// equipo: memoria, puertos, límites, carpeta, arranque automático, portería ni reintentos.
type Travel struct {
	Name      string            `json:"name"`
	Template  string            `json:"template"`
	Variables map[string]any    `json:"variables"`
	Secrets   map[string]string `json:"secrets"`
	Tags      []string          `json:"tags"`
}

// Travel devuelve lo que viaja de esta instancia.
func (i *Instance) Travel() Travel {
	i.mu.Lock()
	defer i.mu.Unlock()
	t := Travel{Name: i.cfg.Name, Template: i.cfg.Template, Variables: map[string]any{}, Secrets: map[string]string{}, Tags: slices.Clone(i.cfg.Tags)}
	for _, x := range i.tpl.Variables {
		value, ok := i.cfg.Variables[x.Key]
		if !ok || x.Memory {
			continue
		}
		if text, secret := value.(string); secret && x.Type == template.TypeSecret {
			t.Secrets[x.Key] = text
			continue
		}
		t.Variables[x.Key] = value
	}
	return t
}

// allowed quita de lo que llega de otro equipo lo que aquí no puede cambiar su dueño y lo que no conoce la plantilla.
func (m *Manager) allowed(ctx context.Context, owner string, t *template.Template, in Travel) (Travel, error) {
	u, err := m.account(ctx, owner)
	if err != nil {
		return Travel{}, err
	}
	trusted := u == nil || u.Role == store.RoleOwner
	usable := func(key string, secret bool) bool {
		x, ok := t.Variable(key)
		return ok && !x.Memory && (x.Type == template.TypeSecret) == secret && (trusted || !x.Trusted)
	}
	out := in
	out.Variables, out.Secrets = maps.Clone(in.Variables), maps.Clone(in.Secrets)
	maps.DeleteFunc(out.Variables, func(key string, _ any) bool { return !usable(key, false) })
	maps.DeleteFunc(out.Secrets, func(key, _ string) bool { return !usable(key, true) })
	return out, nil
}

// Settle crea, reservado y vacío, el servidor que llega de otro equipo de la misma persona. Ver Recreate.
func (m *Manager) Settle(ctx context.Context, owner string, in Travel) (created *Instance, release func(), err error) {
	t, ok := m.opts.Catalog.Get(in.Template)
	if !ok || !t.Supported() {
		return nil, nil, invalid("template", "esta Colmena no tiene la plantilla de ese servidor o no funciona en este sistema")
	}
	if in, err = m.allowed(ctx, owner, t, in); err != nil {
		return nil, nil, err
	}
	return m.recreate(ctx, owner, in.Name, Portable{Template: t.ID, Variables: in.Variables, Limits: t.Limits, Restart: t.Restart, Tags: in.Tags}, in.Secrets, fromCloud)
}

// Adopt pone en una instancia apagada los ajustes que tenía el servidor en el otro equipo.
func (m *Manager) Adopt(ctx context.Context, id string, in Travel) error {
	i, err := m.Get(id)
	if err != nil {
		return err
	}
	t := i.Template()
	if in.Template != t.ID {
		return conflict("el servidor de la nube es de otra plantilla")
	}
	if in, err = m.allowed(ctx, i.owner, t, in); err != nil {
		return err
	}
	vars := maps.Clone(in.Variables)
	if vars == nil {
		vars = map[string]any{}
	}
	for key, value := range in.Secrets {
		vars[key] = value
	}
	_, err = m.Update(ctx, id, Input{Name: &in.Name, Tags: &in.Tags, Variables: vars})
	return err
}

// fromStranger deja, de las variables que manda otra persona, las que puede decidir ella. No cuenta de quién es el equipo
// que las recibe sino quién las escribió: las que cambian cómo se ejecuta el programa, las claves, la memoria y las
// condiciones aceptadas nunca se toman de fuera, ni siquiera si las trae la dueña del equipo.
func fromStranger(t *template.Template, vars map[string]any) map[string]any {
	out := map[string]any{}
	for _, x := range t.Variables {
		if value, ok := vars[x.Key]; ok && !x.Trusted && !x.Memory && !x.Accept && x.Type != template.TypeSecret {
			out[x.Key] = value
		}
	}
	return out
}

// ForStranger es Portable para dársela a otra persona: solo lo que ella va a poder usar. Los secretos se devuelven aparte
// para poder taparlos en los archivos.
func (i *Instance) ForStranger() (Portable, []string) {
	p, secrets := i.Portable()
	return Portable{Template: p.Template, Variables: fromStranger(i.Template(), p.Variables)}, secrets
}

// AdoptFrom cambia en una instancia apagada las variables keys por las que manda otra persona. Las demás se quedan como
// están.
func (m *Manager) AdoptFrom(ctx context.Context, id string, vars map[string]any, keys []string) error {
	i, err := m.Get(id)
	if err != nil {
		return err
	}
	next := fromStranger(i.Template(), vars)
	maps.DeleteFunc(next, func(key string, _ any) bool { return !slices.Contains(keys, key) })
	_, err = m.Update(ctx, id, Input{Variables: next})
	return err
}
