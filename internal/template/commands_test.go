package template

import (
	"errors"
	"strings"
	"testing"
)

const withCommands = minimal + `
commands:
  - {key: say, command: "say {text}", params: [{key: text, type: string, required: true, max: 20}]}
  - {key: give, command: "give {who} {n}", params: [{key: who, type: string, pattern: '\w+', required: true}, {key: n, type: int, default: 1, min: 1, max: 64}]}
backup:
  exclude: [logs/]
  before: [{command: save, wait: 'guardado$'}, {command: flush}]
  after: [resume]
`

func TestCommandRender(t *testing.T) {
	tpl := mustParse(t, withCommands)
	say, ok := tpl.Command("say")
	if !ok || say.Label != "say" {
		t.Fatalf("%+v", say)
	}
	if got, err := say.Render(map[string]any{"text": "hola {n} {{x}}"}); err != nil || got != "say hola {n} {{x}}" {
		t.Errorf("%q, %v", got, err)
	}
	give, _ := tpl.Command("give")
	if got, err := give.Render(map[string]any{"who": "Ana"}); err != nil || got != "give Ana 1" {
		t.Errorf("%q, %v", got, err)
	}
	for _, args := range []map[string]any{
		{}, {"text": "a\nstop"}, {"text": "a\rstop"}, {"text": strings.Repeat("a", 21)}, {"text": "a", "otro": 1}, {"text": 5},
	} {
		_, err := say.Render(args)
		var fe *FieldError
		if !errors.As(err, &fe) || !strings.HasPrefix(fe.Field, "args.") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, err := give.Render(map[string]any{"who": "Ana 64\n", "n": 3}); err == nil {
		t.Error("el patrón debe cubrir el valor entero")
	}
	if _, ok := tpl.Command("stop"); ok {
		t.Error("un comando no declarado no existe")
	}
}

func TestBackupSection(t *testing.T) {
	b := mustParse(t, withCommands).Backup
	if b.Format != BackupTarZst || b.Before[0].TimeoutS != 30 || !b.Before[0].Confirms("mundo guardado") || b.Before[0].Confirms("nada") || !b.Before[1].Confirms("") {
		t.Errorf("%+v", b)
	}
}

func TestCommandAndBackupErrors(t *testing.T) {
	cases := []struct{ old, new, want string }{
		{"key: say", "key: Say", "commands[0].key"}, {"key: give", "key: say", "clave repetida"}, {"say {text}", "say {nada}", "{nada} no existe"},
		{"say {text}", "{text}", "no puede empezar por un hueco"}, {"say {text}", "say", "no se usa"}, {`"say {text}"`, `"say {text}\nstop"`, "una sola línea"},
		{"key: text, type: string", "key: text, type: secret", "no puede ser secret"}, {"type: int, default: 1", "type: int, default: 99", "commands.give.params.n.default"},
		{"exclude: [logs/]", "exclude: ['../x']", "backup.exclude"}, {"exclude: [logs/]", "format: rar", "backup.format"},
		{"guardado$", "(", "backup.before[0].wait"}, {"command: flush", "command: ''", "backup.before[1].command"},
		{"command: flush", "command: flush, timeout_s: 9999", "timeout_s"}, {"[resume]", "['']", "backup.after[0]"},
	}
	for _, c := range cases {
		src := strings.Replace(withCommands, c.old, c.new, 1)
		if src == withCommands {
			t.Fatalf("%q no cambió nada", c.old)
		}
		if _, err := Parse("x", []byte(src)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v; quería %q", c.new, err, c.want)
		}
	}
}
