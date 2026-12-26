package players

import (
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/templates"
)

// Los comandos que la plantilla deja a las tareas programadas y el catálogo de acciones dicen lo
// mismo: no puede haber dos maneras de escribir «op» ni de dar objetos.
func TestTemplateCommandsAgreeWithTheCatalog(t *testing.T) {
	catalog, err := template.LoadCatalog(templates.FS)
	if err != nil {
		t.Fatal(err)
	}
	tpl, ok := catalog.Get("minecraft-java")
	if !ok {
		t.Fatal("falta la plantilla")
	}
	// Cómo se llaman en el catálogo las acciones y parámetros que en la plantilla tienen otro nombre.
	action := map[string]string{"save_all": "save", "whitelist_on": "whitelist_toggle", "whitelist_off": "whitelist_toggle"}
	extra := map[string]map[string]string{"whitelist_on": {"state": "on"}, "whitelist_off": {"state": "off"}}
	param := map[string]map[string]string{
		"say": {"text": "message"}, "time": {"value": "when"}, "weather": {"value": "kind"},
		"difficulty": {"value": "level"}, "gamemode": {"value": "mode"},
	}
	checked := 0
	for _, c := range tpl.Commands {
		id := c.Key
		if renamed, ok := action[id]; ok {
			id = renamed
		}
		if _, ok := Find(id); !ok {
			if c.Key != "list" {
				t.Errorf("el comando %q de la plantilla no tiene acción en el catálogo", c.Key)
			}
			continue
		}
		want := c.Command
		values := map[string]string{}
		for _, p := range c.Params {
			var sample string
			switch {
			case p.Type == template.TypeEnum:
				sample = p.Options[0]
			case p.Type == template.TypeInt:
				sample = "5"
			case p.Key == "item":
				sample = "minecraft:bread"
			case p.Key == "reason":
				sample = "Trampas"
			case p.Key == "text":
				sample = "Hola"
			case p.Key == "target":
				sample = "Otro"
			default:
				sample = "Amigo"
			}
			key := p.Key
			if renamed, ok := param[c.Key][p.Key]; ok {
				key = renamed
			}
			values[key] = sample
			want = strings.ReplaceAll(want, "{"+p.Key+"}", sample)
		}
		for k, v := range extra[c.Key] {
			values[k] = v
		}
		got, err := Prepare(id, values, Env{})
		if err != nil {
			t.Errorf("%s %v: %v", c.Key, values, err)
			continue
		}
		if got.Command != strings.Join(strings.Fields(want), " ") {
			t.Errorf("%s: la plantilla dice %q y el catálogo %q", c.Key, want, got.Command)
		}
		checked++
	}
	if checked < 15 {
		t.Errorf("solo se comprobaron %d comandos", checked)
	}
	// Y al revés: toda orden de consola del catálogo está en la plantilla.
	have := map[string]bool{}
	for _, c := range tpl.Commands {
		if renamed, ok := action[c.Key]; ok {
			have[renamed] = true
		}
		have[c.Key] = true
	}
	for _, a := range Catalog() {
		if a.Kind == KindCommand && !have[a.ID] {
			t.Errorf("la acción %s no está entre los comandos de la plantilla", a.ID)
		}
	}
}
