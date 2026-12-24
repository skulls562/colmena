package template

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/skulls562/colmena/templates"
)

const minimal = `
schema: 1
id: demo
version: 1.0.0
name: Demo
variables:
  - {key: motd, type: string, default: hola, max: 10}
  - {key: slots, type: int, default: 4, min: 1, max: 9}
  - {key: mode, type: enum, options: [a, b], default: a}
  - {key: pass, type: secret, min: 4}
ports:
  - {key: game, protocol: udp, default: 2000}
start:
  linux: {command: ./srv, args: ["{{vars.motd}}", "-p", "{{ports.game}}"]}
  default: {command: "{{sys.colmena}}", args: ["--slots={{vars.slots}}", "{{limits.ram_mb}}"]}
stop: {command: stop}
`

func mustParse(t *testing.T, src string) *Template {
	t.Helper()
	tpl, err := Parse("prueba.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return tpl
}

func TestParseFillsDefaults(t *testing.T) {
	tpl := mustParse(t, minimal)
	if tpl.Cover != "demo" || tpl.Stop.TimeoutS != 30 || tpl.Restart.MaxAttempts != 3 || tpl.Restart.DelayS != 5 {
		t.Errorf("valores por defecto incorrectos: %+v", tpl)
	}
	if tpl.Variables[0].Label != "motd" || tpl.Ports[0].Label != "game" {
		t.Error("la etiqueta por defecto debe ser la clave")
	}
}

func TestOfficialTemplatesAreValid(t *testing.T) {
	c, err := LoadCatalog(templates.FS)
	if err != nil {
		t.Fatal(err)
	}
	tpl, ok := c.Get("testgame")
	if !ok || !tpl.Supported() {
		t.Fatal("falta la plantilla testgame o no arranca aquí")
	}
	if len(c.All()) == 0 {
		t.Fatal("catálogo vacío")
	}
	p := tpl.Patterns()
	if m := p.Join.FindStringSubmatch("[10:00:00] [INFO] Ana entró al mundo"); m == nil || m[p.Join.SubexpIndex("player")] != "Ana" {
		t.Errorf("el patrón join no reconoce al jugador: %v", m)
	}
}

func TestParseReportsClearErrors(t *testing.T) {
	cases := []struct{ name, old, new, want string }{
		{"esquema futuro", "schema: 1", "schema: 9", "schema: se esperaba 1 y vino 9"},
		{"id", "id: demo", "id: ../demo", "id:"},
		{"versión", "version: 1.0.0", "version: '1'", "version:"},
		{"nombre", "name: Demo", "name: ' '", "name: es obligatorio"},
		{"campo desconocido", "name: Demo", "name: Demo\nnombre: x", "nombre"},
		{"tipo", "type: string", "type: texto", "variables.motd.type"},
		{"clave repetida", "key: slots", "key: motd", "clave repetida"},
		{"valor por defecto fuera de rango", "default: 4", "default: 40", "variables.slots.default: el máximo es 9"},
		{"min mayor que max", "min: 1, max: 9", "min: 10, max: 9", "es mayor que max"},
		{"enum sin opciones", "options: [a, b], ", "", "variables.mode.options"},
		{"opciones de más", "default: hola,", "default: hola, options: [x],", "solo se usa con type: enum"},
		{"secreto con valor", "type: secret,", "type: secret, default: abcd,", "variables.pass.default"},
		{"regex de variable", "default: hola,", "pattern: '(', default: hola,", "variables.motd.pattern"},
		{"protocolo", "protocol: udp", "protocol: sctp", "ports.game.protocol"},
		{"puerto reservado", "default: 2000", "default: 80", "ports.game.default"},
		{"hueco inexistente", "{{vars.motd}}", "{{vars.nada}}", "{{vars.nada}} no existe"},
		{"hueco mal escrito", "{{vars.motd}}", "{{ vars-motd }}", "mal escrito"},
		{"comando del usuario", "./srv", "'{{vars.motd}}'", "solo admite {{sys.*}}"},
		{"script de shell", "./srv", "run.bat", "scripts de shell"},
		{"sin parada", "stop: {command: stop}", "", "stop: define command o signal"},
		{"doble parada", "stop: {command: stop}", "stop: {command: stop, signal: interrupt}", "solo uno"},
		{"señal", "stop: {command: stop}", "stop: {signal: kill}", "stop.signal"},
		{"tiempo", "stop: {command: stop}", "stop: {command: stop, timeout_s: 9999}", "stop.timeout_s"},
		{"sistema", "  linux:", "  beos:", "start.beos"},
		{"ram", "stop:", "limits: {ram_mb: 3}\nstop:", "limits: ram_mb"},
		{"cpu", "stop:", "limits: {cpu_percent: 300}\nstop:", "limits: cpu_percent"},
		{"reintentos", "stop:", "restart: {max_attempts: 99}\nstop:", "restart: max_attempts"},
		{"regex", "stop:", "console: {ready: '('}\nstop:", "console.ready"},
		{"grupo", "stop:", "console: {join: 'x'}\nstop:", "(?P<player>...)"},
		{"métrica", "stop:", "console: {metrics: ['x']}\nstop:", "console.metrics[0]"},
		{"nivel", "stop:", "console: {level: '(?P<level>x)', levels: {X: raro}}\nstop:", "console.levels.X"},
		{"workdir", "command: ./srv", "workdir: ../x, command: ./srv", "start.linux.workdir"},
		{"env", "command: ./srv", "env: {'A B': x}, command: ./srv", "start.linux.env"},
		{"http", "stop:", "install: [{download: {url: 'http://x/y', sha256: aa, dest: a}}]\nstop:", "https"},
		{"hash", "stop:", "install: [{download: {url: 'https://x/y', dest: a}}]\nstop:", "sha256: es obligatorio"},
		{"destino", "stop:", "install: [{write: {dest: ../a, content: x}}]\nstop:", "install[0].write.dest"},
		{"destino raíz", "stop:", "install: [{write: {dest: ., content: x}}]\nstop:", "install[0].write.dest"},
		{"paso doble", "stop:", "install: [{write: {dest: a}, extract: {src: b}}]\nstop:", "exactamente uno"},
		{"dos documentos", "stop: {command: stop}", "stop: {command: stop}\n---\nid: x", "un solo documento"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := strings.Replace(minimal, c.old, c.new, 1)
			if src == minimal {
				t.Fatal("la prueba no cambió nada")
			}
			_, err := Parse("mala.yaml", []byte(src))
			if err == nil {
				t.Fatal("quería un error")
			}
			if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "mala.yaml") {
				t.Errorf("error poco claro: %v\nquería que mencione %q", err, c.want)
			}
		})
	}
	if _, err := Parse("vacia.yaml", nil); err == nil || !strings.Contains(err.Error(), "vacía") {
		t.Errorf("plantilla vacía: %v", err)
	}
	if _, err := Parse("grande.yaml", make([]byte, maxTemplateBytes+1)); err == nil {
		t.Error("debe rechazar plantillas enormes")
	}
}

func TestParseCollectsAllProblems(t *testing.T) {
	src := strings.NewReplacer("id: demo", "id: X", "name: Demo", "name: ''").Replace(minimal)
	_, err := Parse("x", []byte(src))
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Problems) != 2 {
		t.Fatalf("quería 2 problemas, vino %v", err)
	}
}

func TestResolveVariables(t *testing.T) {
	tpl := mustParse(t, minimal)
	got, err := tpl.ResolveVariables(map[string]any{"slots": float64(7), "pass": "clave"})
	if err != nil {
		t.Fatal(err)
	}
	if got["slots"] != 7 || got["motd"] != "hola" || got["mode"] != "a" || got["pass"] != "clave" {
		t.Errorf("valores: %v", got)
	}
	if s := tpl.SecretValues(got); len(s) != 1 || s[0] != "clave" {
		t.Errorf("secretos: %v", s)
	}
	bad := []map[string]any{
		{"otra": 1}, {"slots": 0}, {"slots": 1.5}, {"slots": "4"}, {"slots": 1e18}, {"motd": 5}, {"motd": "a\nop=true"},
		{"motd": "a\x00"}, {"motd": strings.Repeat("a", 11)}, {"mode": "c"}, {"pass": "abc"}, {"motd": "\xff"},
	}
	for _, values := range bad {
		_, err := tpl.ResolveVariables(values)
		var fe *FieldError
		if !errors.As(err, &fe) || !strings.HasPrefix(fe.Field, "variables.") {
			t.Errorf("%v: quería FieldError, vino %v", values, err)
		}
	}
}

func TestCoercePatternMatchesWholeValue(t *testing.T) {
	tpl := mustParse(t, strings.Replace(minimal, "default: hola,", "pattern: '[a-z]+', required: true, default: hola,", 1))
	for _, bad := range []string{"abc 1", "1abc", ""} {
		if _, err := tpl.ResolveVariables(map[string]any{"motd": bad}); err == nil {
			t.Errorf("%q debía rechazarse", bad)
		}
	}
}

func TestExpand(t *testing.T) {
	tpl := mustParse(t, minimal)
	ctx := Context{
		InstanceID: "i1", InstanceName: "Mi mundo", ColmenaExe: "/bin/colmena", Ports: map[string]int{"game": 2001},
		Limits: Limits{RAMMB: 512, CPUPercent: 50}, Variables: map[string]any{"motd": "{{sys.colmena}} $(rm) `x`", "slots": 4},
	}
	got, err := tpl.Expand("{{instance.id}}|{{instance.name}}|{{ports.game}}|{{limits.ram_mb}}|{{limits.cpu_percent}}|{{vars.slots}}|{{vars.pass}}|{{vars.motd}}", ctx)
	if err != nil {
		t.Fatal(err)
	}
	// El valor del usuario no se vuelve a interpretar.
	if want := "i1|Mi mundo|2001|512|50|4||{{sys.colmena}} $(rm) `x`"; got != want {
		t.Errorf("Expand = %q; quería %q", got, want)
	}
	if _, err := tpl.Expand("{{ports.game}}", Context{}); err == nil {
		t.Error("un puerto sin valor debe fallar")
	}
}

func TestExpandArgBlocksInjectedOptions(t *testing.T) {
	tpl := mustParse(t, minimal)
	ctx := Context{InstanceName: "-x", Variables: map[string]any{"motd": "--admin", "slots": 3}}
	for _, arg := range []string{"{{vars.motd}}", "{{instance.name}}"} {
		if _, err := tpl.ExpandArg(arg, ctx); err == nil {
			t.Errorf("%s: un valor no puede convertirse en opción", arg)
		}
	}
	if got, err := tpl.ExpandArg("--motd={{vars.motd}}", ctx); err != nil || got != "--motd=--admin" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := tpl.ExpandArg("{{vars.nada}}", ctx); err == nil {
		t.Error("un hueco inexistente debe fallar")
	}
}

func TestCatalogKeepsGoodTemplates(t *testing.T) {
	first := fstest.MapFS{"demo.yaml": {Data: []byte(minimal)}, "leeme.txt": {Data: []byte("x")}}
	second := fstest.MapFS{
		"copia.yml": {Data: []byte(minimal)}, "rota.yaml": {Data: []byte("schema: 1")},
		"otra.yaml":  {Data: []byte(strings.Replace(minimal, "id: demo", "id: otra", 1))},
		"larga.yaml": {Data: make([]byte, maxTemplateBytes+1)},
	}
	c, err := LoadCatalog(first, second)
	if err == nil || !strings.Contains(err.Error(), "ya existe") || !strings.Contains(err.Error(), "rota.yaml") || !strings.Contains(err.Error(), "larga.yaml") {
		t.Errorf("error incompleto: %v", err)
	}
	if len(c.All()) != 2 || c.All()[0].ID != "demo" || c.All()[1].ID != "otra" {
		t.Errorf("catálogo: %v", c.ids)
	}
	if _, ok := c.Get("nada"); ok {
		t.Error("no debía existir")
	}
}
