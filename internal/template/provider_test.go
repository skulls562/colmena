package template

import (
	"strings"
	"testing"
)

const withProvider = `
schema: 1
id: mc
version: 1.0.0
name: Minecraft
variables:
  - {key: eula, type: bool, accept: true}
  - {key: other, type: bool}
  - {key: motd, type: string, default: Hola}
ports:
  - {key: game, protocol: tcp, default: 25565}
install:
  - provider:
      name: minecraft-server
      software: paper
      mc_version: "26.3"
      eula: "{{vars.eula}}"
      port: "{{ports.game}}"
      ram_mb: 2048
      motd: "{{vars.motd}}"
start:
  default: {provider: minecraft-server, args: [x]}
stop: {command: stop}
`

func TestProvider(t *testing.T) {
	tpl := mustParse(t, withProvider)
	p, ok := tpl.Provider()
	if !ok || p.Name != MinecraftServer || p.Params["software"] != "paper" || p.Params["ram_mb"] != "2048" {
		t.Fatalf("%+v", p)
	}
	got, err := tpl.ExpandParams(p, Context{Ports: map[string]int{"game": 25570}, Variables: map[string]any{"eula": true, "motd": "Mi mundo"}})
	if err != nil || got["port"] != "25570" || got["eula"] != "true" || got["motd"] != "Mi mundo" {
		t.Errorf("%v, %v", got, err)
	}
	if _, err := tpl.ExpandParams(p, Context{}); err == nil {
		t.Error("sin puerto debe fallar")
	}
	if _, ok := mustParse(t, minimal).Provider(); ok {
		t.Error("no tiene proveedor")
	}
}

func TestProviderIsClosed(t *testing.T) {
	for _, c := range []struct{ name, old, new, want string }{
		{"desconocido", "name: minecraft-server", "name: bash", "no existe ese proveedor"},
		{"dato desconocido", "software: paper", "software: paper\n      command: rm", "provider.command"},
		{"hueco inexistente", "software: paper", "software: '{{vars.nada}}'", "no existe"},
		{"falta un dato", `mc_version: "26.3"`, "mc_version: ''", "provider.mc_version: es obligatorio"},
		{"condiciones aceptadas a mano", `eula: "{{vars.eula}}"`, "eula: 'true'", "accept: true"},
		{"condiciones de otra variable", `eula: "{{vars.eula}}"`, "eula: '{{vars.other}}'", "accept: true"},
		{"condiciones y algo más", `eula: "{{vars.eula}}"`, "eula: 'true{{vars.eula}}'", "accept: true"},
		{"puerto fijo", `port: "{{ports.game}}"`, "port: '25565'", "puerto de la plantilla"},
		{"dos pasos", "start:", "  - provider: {name: minecraft-server}\nstart:", "solo puede haber un paso provider"},
		{"dos formas de arrancar", "{provider: minecraft-server,", "{provider: minecraft-server, command: x,", "solo uno"},
		{"arranque sin paso", "{provider: minecraft-server,", "{provider: otro,", "falta el paso"},
		{"accept en un texto", "{key: motd, type: string, default: Hola}", "{key: motd, type: string, accept: true}", "motd.accept"},
		{"condiciones ya aceptadas", "accept: true}", "accept: true, default: true}", "no pueden venir aceptadas"},
	} {
		src := strings.Replace(withProvider, c.old, c.new, 1)
		if src == withProvider {
			t.Fatalf("%s: la prueba no cambió nada", c.name)
		}
		if _, err := Parse("mala.yaml", []byte(src)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v\nquería %q", c.name, err, c.want)
		}
	}
}

func TestHookFailNeedsWait(t *testing.T) {
	for hook, want := range map[string]string{"{command: a, fail: x}": "no sirve sin wait", "{command: a, wait: x, fail: '('}": "before[0].fail"} {
		if _, err := Parse("mala.yaml", []byte(minimal+"backup: {before: ["+hook+"]}\n")); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", hook, err)
		}
	}
}

func TestAcceptIsMandatory(t *testing.T) {
	tpl := mustParse(t, withProvider)
	for _, values := range []map[string]any{nil, {"eula": false}, {"eula": nil}} {
		if _, err := tpl.ResolveVariables(values); err == nil || !strings.Contains(err.Error(), "variables.eula: tienes que aceptarlo") {
			t.Errorf("%v: %v", values, err)
		}
	}
	if _, err := tpl.ResolveVariables(map[string]any{"eula": "true"}); err == nil {
		t.Error("solo vale un booleano")
	}
	if got, err := tpl.ResolveVariables(map[string]any{"eula": true}); err != nil || got["eula"] != true {
		t.Errorf("%v, %v", got, err)
	}
}
