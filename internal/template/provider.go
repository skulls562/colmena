package template

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// MinecraftServer instala y arranca un servidor de Minecraft (Java).
const MinecraftServer = "minecraft-server"

// Provider pide un trabajo que no cabe en pasos fijos, como averiguar la última versión y su
// huella. Los proveedores son un conjunto cerrado escrito en Go: la plantilla solo los elige y
// les da datos; no puede traer código ni comandos propios.
type Provider struct {
	Name string `yaml:"name"`
	// Params son los datos, con huecos {{...}}. Cada proveedor declara los suyos.
	Params map[string]string `yaml:",inline"`
}

// paramRule dice qué se admite en un dato de un proveedor.
type paramRule int

const (
	optional paramRule = iota
	required
	// acceptance exige una variable con accept: true. Así una plantilla no puede dar por
	// aceptadas unas condiciones en nombre del usuario.
	acceptance
	// portNumber exige un puerto de la plantilla, de los que Colmena reserva.
	portNumber
)

var providers = map[string]map[string]paramRule{
	MinecraftServer: {
		"software": required, "mc_version": required, "eula": acceptance, "port": portNumber, "ram_mb": required,
		"loader_version": optional, "jvm_profile": optional, "jvm_args": optional,
		"motd": optional, "max_players": optional, "difficulty": optional, "gamemode": optional, "online_mode": optional, "whitelist": optional, "view_distance": optional, "simulation_distance": optional,
	},
}

// Provider devuelve el paso provider de la plantilla, si tiene. Nunca hay más de uno.
func (t *Template) Provider() (Provider, bool) {
	for _, s := range t.Install {
		if s.Provider != nil {
			return *s.Provider, true
		}
	}
	return Provider{}, false
}

// GatePort es el puerto de los jugadores que la portería puede atender en lugar del juego. Solo lo
// tienen las plantillas cuyo proveedor sabe mover el juego a otro puerto de este equipo.
func (t *Template) GatePort() (Port, bool) {
	p, ok := t.Provider()
	if !ok || p.Name != MinecraftServer {
		return Port{}, false
	}
	refs := placeholders(p.Params["port"])
	if len(refs) != 1 {
		return Port{}, false
	}
	return t.Port(refs[0].key)
}

// ExpandParams rellena los datos de un proveedor.
func (t *Template) ExpandParams(p Provider, c Context) (map[string]string, error) {
	out := make(map[string]string, len(p.Params))
	for key, text := range p.Params {
		value, err := t.Expand(text, c)
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, nil
}

func (v *validator) provider(t *Template, path string, p *Provider) {
	rules, ok := providers[p.Name]
	if !ok {
		v.add(path+".name", "no existe ese proveedor; hay: %s", strings.Join(slices.Sorted(maps.Keys(providers)), ", "))
		return
	}
	for _, key := range slices.Sorted(maps.Keys(p.Params)) {
		if _, ok := rules[key]; !ok {
			v.add(path+"."+key, "%s no tiene ese dato", p.Name)
			continue
		}
		v.text(t, path+"."+key, p.Params[key])
	}
	for _, key := range slices.Sorted(maps.Keys(rules)) {
		text, rule := p.Params[key], rules[key]
		if rule != optional && strings.TrimSpace(text) == "" {
			v.add(path+"."+key, "es obligatorio")
			continue
		}
		if message := rule.check(t, text); message != "" {
			v.add(path+"."+key, "%s", message)
		}
	}
}

func (r paramRule) check(t *Template, text string) string {
	if r != acceptance && r != portNumber {
		return ""
	}
	refs := placeholders(text)
	alone := len(refs) == 1 && placeholderPattern.FindString(text) == text
	if r == portNumber {
		if !alone || refs[0].scope != scopePorts {
			return "debe ser un puerto de la plantilla, como {{ports.game}}"
		}
		return ""
	}
	if alone && refs[0].scope == scopeVars {
		if x, ok := t.Variable(refs[0].key); ok && x.Accept {
			return ""
		}
	}
	return "debe ser una variable con accept: true, para que lo acepte el usuario"
}

// startProvider comprueba un arranque que delega en el proveedor.
func (v *validator) startProvider(t *Template, path string, s Start) {
	if s.Command != "" {
		v.add(path, "define command o provider (solo uno)")
	}
	if p, ok := t.Provider(); !ok || p.Name != s.Provider {
		v.add(path+".provider", "%s", fmt.Sprintf("falta el paso de instalación provider con name: %s", s.Provider))
	}
}
