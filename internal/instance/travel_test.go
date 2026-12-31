package instance

import (
	"maps"
	"testing"

	"github.com/skulls562/colmena/internal/template"
)

// Lo que escribió otra persona no decide cómo se ejecuta el servidor, tampoco cuando lo trae la dueña del equipo.
func TestStrangersDecideOnlyTheGame(t *testing.T) {
	tpl := &template.Template{Variables: []template.Variable{
		{Key: "mc", Type: template.TypeString}, {Key: "clave", Type: template.TypeSecret}, {Key: "jvm", Type: template.TypeString, Trusted: true},
		{Key: "ram", Type: template.TypeInt, Memory: true}, {Key: "eula", Type: template.TypeBool, Accept: true},
	}}
	got := fromStranger(tpl, map[string]any{"mc": "1.21", "clave": "x", "jvm": "-javaagent:malo.jar", "ram": 1 << 20, "eula": true, "otra": 1})
	if !maps.Equal(got, map[string]any{"mc": "1.21"}) {
		t.Errorf("%v", got)
	}
}
