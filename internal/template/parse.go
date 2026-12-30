package template

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/skulls562/colmena/internal/glob"
	"github.com/skulls562/colmena/internal/safepath"
)

const (
	maxTemplateBytes   = 256 << 10
	defaultStopSeconds = 30
	maxStopSeconds     = 600
	defaultMaxMB       = 2048
	maxDownloadMB      = 64 << 10
	defaultAttempts    = 3
	defaultDelaySecond = 5

	// MinPort evita los puertos reservados del sistema.
	MinPort = 1024
	// MaxPort es el último puerto válido.
	MaxPort = 65535
	// MinRAMMB es el límite de memoria más bajo con sentido.
	MinRAMMB = 64
)

// Formatos de copia.
const (
	BackupTarZst = "tar.zst"
	BackupZip    = "zip"
)

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	keyPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	versionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	sha256Pattern  = regexp.MustCompile(`^[a-f0-9]{64}$`)
	paramPattern   = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)
	envPattern     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

	logLevels     = []string{"debug", "info", "warn", "error"}
	startTargets  = []string{"windows", "linux", "default"}
	metricsGroups = []string{"players", "players_max"}
)

// Problem es un fallo concreto de una plantilla.
type Problem struct {
	Path    string
	Message string
}

// ValidationError reúne todos los fallos de una plantilla para corregirlos de una vez.
type ValidationError struct {
	Source   string
	Problems []Problem
}

func (e *ValidationError) Error() string {
	lines := make([]string, 0, len(e.Problems)+1)
	lines = append(lines, fmt.Sprintf("plantilla %s no válida:", e.Source))
	for _, p := range e.Problems {
		lines = append(lines, fmt.Sprintf("  - %s: %s", p.Path, p.Message))
	}
	return strings.Join(lines, "\n")
}

// Parse lee y valida una plantilla. source solo se usa en los mensajes de error.
func Parse(source string, data []byte) (*Template, error) {
	if len(data) > maxTemplateBytes {
		return nil, fmt.Errorf("plantilla %s: supera %d KiB", source, maxTemplateBytes>>10)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var t Template
	if err := dec.Decode(&t); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("plantilla %s: está vacía", source)
		}
		return nil, fmt.Errorf("plantilla %s: %w", source, err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("plantilla %s: debe contener un solo documento YAML", source)
	}
	v := &validator{}
	v.run(&t)
	if len(v.problems) > 0 {
		return nil, &ValidationError{Source: source, Problems: v.problems}
	}
	return &t, nil
}

type validator struct{ problems []Problem }

func (v *validator) add(path, format string, args ...any) {
	v.problems = append(v.problems, Problem{Path: path, Message: fmt.Sprintf(format, args...)})
}

func (v *validator) run(t *Template) {
	v.metadata(t)
	v.variables(t)
	v.ports(t)
	v.resources(t)
	v.start(t)
	v.console(t)
	v.stop(t)
	v.install(t)
	v.commands(t)
	v.backup(t)
}

func (v *validator) metadata(t *Template) {
	if t.Schema != SchemaVersion {
		v.add("schema", "se esperaba %d y vino %d", SchemaVersion, t.Schema)
	}
	if !idPattern.MatchString(t.ID) {
		v.add("id", "usa minúsculas, números y guiones (máximo 40)")
	}
	if !versionPattern.MatchString(t.Version) {
		v.add("version", "debe tener la forma 1.2.3")
	}
	if strings.TrimSpace(t.Name) == "" {
		v.add("name", "es obligatorio")
	}
	if t.Cover == "" {
		t.Cover = t.ID
	} else if !idPattern.MatchString(t.Cover) {
		v.add("cover", "es una clave (minúsculas, números y guiones), no una imagen")
	}
}

func (v *validator) variables(t *Template) {
	v.fields("variables", t.Variables)
}

// fields valida una lista de variables o de parámetros de un comando.
func (v *validator) fields(where string, list []Variable) {
	seen := map[string]bool{}
	for i := range list {
		x := &list[i]
		path := fmt.Sprintf("%s[%d]", where, i)
		if !keyPattern.MatchString(x.Key) {
			v.add(path+".key", "usa minúsculas, números y _ (empieza por letra)")
		} else {
			path = where + "." + x.Key
		}
		if seen[x.Key] {
			v.add(path, "clave repetida")
		}
		seen[x.Key] = true
		if x.Label == "" {
			x.Label = x.Key
		}
		v.variableRules(path, x)
	}
}

func (v *validator) variableRules(path string, x *Variable) {
	before := len(v.problems)
	switch x.Type {
	case TypeString, TypeSecret, TypeInt, TypeBool:
		if len(x.Options) > 0 {
			v.add(path+".options", "solo se usa con type: enum")
		}
	case TypeEnum:
		if len(x.Options) == 0 {
			v.add(path+".options", "es obligatorio con type: enum")
		}
	default:
		v.add(path+".type", "debe ser string, int, bool, enum o secret (vino %q)", x.Type)
	}
	if x.Min != nil && x.Max != nil && *x.Min > *x.Max {
		v.add(path+".min", "es mayor que max")
	}
	if x.Pattern != "" {
		// Se ancla para que el patrón describa el valor entero, no un trozo.
		re, err := regexp.Compile(`^(?:` + x.Pattern + `)$`)
		if err != nil {
			v.add(path+".pattern", "expresión regular no válida: %v", err)
		}
		x.regex = re
	}
	if x.Accept {
		if x.Type != TypeBool {
			v.add(path+".accept", "solo se usa con type: bool")
		}
		if x.Default != nil {
			v.add(path+".default", "unas condiciones no pueden venir aceptadas")
		}
		x.Required = true
	}
	if x.Memory && x.Type != TypeInt {
		v.add(path+".memory", "solo se usa con type: int")
	}
	if x.Type == TypeSecret && x.Default != nil {
		v.add(path+".default", "una variable secreta no puede tener valor por defecto")
	}
	if len(v.problems) > before || x.Default == nil {
		return
	}
	value, err := x.Coerce(x.Default)
	if err != nil {
		v.add(path+".default", "%v", err)
		return
	}
	x.Default = value
}

func (v *validator) ports(t *Template) {
	seen := map[string]bool{}
	for i := range t.Ports {
		p := &t.Ports[i]
		path := fmt.Sprintf("ports[%d]", i)
		if !keyPattern.MatchString(p.Key) {
			v.add(path+".key", "usa minúsculas, números y _ (empieza por letra)")
		} else {
			path = "ports." + p.Key
		}
		if seen[p.Key] {
			v.add(path, "clave repetida")
		}
		seen[p.Key] = true
		if p.Label == "" {
			p.Label = p.Key
		}
		if !slices.Contains([]string{ProtocolTCP, ProtocolUDP, ProtocolBoth}, p.Protocol) {
			v.add(path+".protocol", "debe ser tcp, udp o both (vino %q)", p.Protocol)
		}
		if p.Default < MinPort || p.Default > MaxPort {
			v.add(path+".default", "debe estar entre %d y %d", MinPort, MaxPort)
		}
	}
}

func (v *validator) resources(t *Template) {
	if err := t.Limits.Validate(); err != nil {
		v.add("limits", "%v", err)
	}
	if t.Restart.MaxAttempts == 0 {
		t.Restart.MaxAttempts = defaultAttempts
	}
	if t.Restart.DelayS == 0 {
		t.Restart.DelayS = defaultDelaySecond
	}
	if err := t.Restart.Validate(); err != nil {
		v.add("restart", "%v", err)
	}
}

// Validate comprueba que los límites tengan sentido.
func (l Limits) Validate() error {
	if l.RAMMB != 0 && (l.RAMMB < MinRAMMB || l.RAMMB > 4<<20) {
		return fmt.Errorf("ram_mb debe ser 0 (sin límite) o al menos %d", MinRAMMB)
	}
	if l.CPUPercent < 0 || l.CPUPercent > 100 {
		return errors.New("cpu_percent debe estar entre 0 y 100")
	}
	return nil
}

// Validate comprueba la política de reintento.
func (r Restart) Validate() error {
	if r.MaxAttempts < 1 || r.MaxAttempts > 20 {
		return errors.New("max_attempts debe estar entre 1 y 20")
	}
	if r.DelayS < 1 || r.DelayS > 3600 {
		return errors.New("delay_s debe estar entre 1 y 3600")
	}
	return nil
}

func (v *validator) start(t *Template) {
	if len(t.Start) == 0 {
		v.add("start", "define al menos windows, linux o default")
	}
	for target, s := range t.Start {
		path := "start." + target
		if !slices.Contains(startTargets, target) {
			v.add(path, "sistema desconocido; usa windows, linux o default")
		}
		if s.Provider != "" {
			v.startProvider(t, path, s)
		} else {
			v.command(t, path, s)
		}
		if s.Workdir != "" {
			if _, err := safepath.Clean(s.Workdir); err != nil {
				v.add(path+".workdir", "%v", err)
			}
		}
		for i, arg := range s.Args {
			v.text(t, fmt.Sprintf("%s.args[%d]", path, i), arg)
		}
		for key, value := range s.Env {
			if !envPattern.MatchString(key) {
				v.add(path+".env", "nombre de variable no válido: %q", key)
			}
			v.text(t, path+".env."+key, value)
		}
	}
}

func (v *validator) command(t *Template, path string, s Start) {
	path += ".command"
	if strings.TrimSpace(s.Command) == "" {
		v.add(path, "es obligatorio")
		return
	}
	// Quién es el ejecutable lo decide la plantilla, nunca un valor del usuario.
	for _, ref := range placeholders(s.Command) {
		if ref.scope != scopeSys {
			v.add(path, "solo admite {{sys.*}}, no %s", ref)
		}
	}
	v.text(t, path, s.Command)
	switch strings.ToLower(filepath.Ext(s.Command)) {
	case ".bat", ".cmd", ".ps1", ".sh":
		v.add(path, "no se permiten scripts de shell; lanza el programa directamente")
	}
}

// text comprueba que los huecos de un texto existan.
func (v *validator) text(t *Template, path, s string) {
	if strings.ContainsRune(s, 0) {
		v.add(path, "contiene un carácter nulo")
	}
	for _, ref := range placeholders(s) {
		if !t.hasRef(ref) {
			v.add(path, "%s no existe", ref)
		}
	}
	if rest := placeholderPattern.ReplaceAllString(s, ""); strings.Contains(rest, "{{") {
		v.add(path, "hay un hueco {{ mal escrito")
	}
}

func (v *validator) console(t *Template) {
	c := t.Console
	p := Patterns{
		Ready: v.regex("console.ready", c.Ready),
		Join:  v.regex("console.join", c.Join, "player"),
		Leave: v.regex("console.leave", c.Leave, "player"),
		Chat:  v.regex("console.chat", c.Chat, "player", "message"),
		Level: v.regex("console.level", c.Level, "level"),
	}
	for i, expr := range c.Metrics {
		path := fmt.Sprintf("console.metrics[%d]", i)
		re := v.regex(path, expr)
		if re == nil {
			continue
		}
		if !slices.ContainsFunc(metricsGroups, func(g string) bool { return re.SubexpIndex(g) > 0 }) {
			v.add(path, "necesita al menos un grupo (?P<players>...) o (?P<players_max>...)")
		}
		p.Metrics = append(p.Metrics, re)
	}
	p.Levels = make(map[string]string, len(c.Levels))
	for word, level := range c.Levels {
		if !slices.Contains(logLevels, level) {
			v.add("console.levels."+word, "debe ser debug, info, warn o error (vino %q)", level)
		}
		p.Levels[strings.ToLower(word)] = level
	}
	if c.Level == "" && len(c.Levels) > 0 {
		v.add("console.levels", "no sirve sin console.level")
	}
	v.text(t, "console.max_players", c.MaxPlayers)
	t.patterns = p
}

func (v *validator) regex(path, expr string, groups ...string) *regexp.Regexp {
	if expr == "" {
		return nil
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		v.add(path, "expresión regular no válida: %v", err)
		return nil
	}
	for _, g := range groups {
		if re.SubexpIndex(g) < 0 {
			v.add(path, "le falta el grupo (?P<%s>...)", g)
		}
	}
	return re
}

func (v *validator) stop(t *Template) {
	s := &t.Stop
	if (s.Command == "") == (s.Signal == "") {
		v.add("stop", "define command o signal (solo uno)")
	}
	if s.Signal != "" && s.Signal != SignalInterrupt {
		v.add("stop.signal", "solo se admite %q", SignalInterrupt)
	}
	if strings.ContainsAny(s.Command, "\r\n") {
		v.add("stop.command", "debe ser una sola línea")
	}
	if s.TimeoutS == 0 {
		s.TimeoutS = defaultStopSeconds
	}
	if s.TimeoutS < 1 || s.TimeoutS > maxStopSeconds {
		v.add("stop.timeout_s", "debe estar entre 1 y %d", maxStopSeconds)
	}
}

func (v *validator) install(t *Template) {
	provided := 0
	for i, step := range t.Install {
		path := fmt.Sprintf("install[%d]", i)
		count := 0
		if step.Provider != nil {
			count++
			if provided++; provided > 1 {
				v.add(path+".provider", "solo puede haber un paso provider")
			}
			v.provider(t, path+".provider", step.Provider)
		}
		if step.Download != nil {
			count++
			v.download(path+".download", step.Download)
		}
		if step.Extract != nil {
			count++
			v.path(path+".extract.src", step.Extract.Src)
			if step.Extract.Dest != "" {
				v.path(path+".extract.dest", step.Extract.Dest)
			}
		}
		if step.Write != nil {
			count++
			v.path(path+".write.dest", step.Write.Dest)
			v.text(t, path+".write.content", step.Write.Content)
		}
		if count != 1 {
			v.add(path, "cada paso lleva exactamente uno de download, extract, write o provider")
		}
	}
}

func (v *validator) commands(t *Template) {
	seen := map[string]bool{}
	for i := range t.Commands {
		c := &t.Commands[i]
		path := fmt.Sprintf("commands[%d]", i)
		if !keyPattern.MatchString(c.Key) {
			v.add(path+".key", "usa minúsculas, números y _ (empieza por letra)")
		} else {
			path = "commands." + c.Key
		}
		if seen[c.Key] {
			v.add(path, "clave repetida")
		}
		seen[c.Key] = true
		c.Label = cmp.Or(c.Label, c.Key)
		v.line(path+".command", c.Command)
		v.fields(path+".params", c.Params)
		used := map[string]bool{}
		for _, m := range paramPattern.FindAllStringSubmatch(c.Command, -1) {
			used[m[1]] = true
			if !slices.ContainsFunc(c.Params, func(p Variable) bool { return p.Key == m[1] }) {
				v.add(path+".command", "{%s} no existe en params", m[1])
			}
		}
		if strings.HasPrefix(c.Command, "{") {
			v.add(path+".command", "no puede empezar por un hueco: el comando lo decide la plantilla")
		}
		for _, p := range c.Params {
			if !used[p.Key] {
				v.add(path+".params."+p.Key, "no se usa en command")
			}
			if p.Type == TypeSecret {
				v.add(path+".params."+p.Key, "no puede ser secret: quedaría a la vista en la consola")
			}
		}
	}
}

// line comprueba un comando de consola fijo.
func (v *validator) line(path, text string) {
	if strings.TrimSpace(text) == "" || strings.ContainsFunc(text, unicode.IsControl) {
		v.add(path, "debe ser una sola línea no vacía")
	}
}

func (v *validator) backup(t *Template) {
	b := &t.Backup
	b.Format = cmp.Or(b.Format, BackupTarZst)
	if b.Format != BackupTarZst && b.Format != BackupZip {
		v.add("backup.format", "debe ser %s o %s (vino %q)", BackupTarZst, BackupZip, b.Format)
	}
	if _, err := glob.Parse(b.Exclude); err != nil {
		v.add("backup.exclude", "%v", err)
	}
	for i := range b.Before {
		h, path := &b.Before[i], fmt.Sprintf("backup.before[%d]", i)
		v.line(path+".command", h.Command)
		h.wait = v.regex(path+".wait", h.Wait)
		h.fail = v.regex(path+".fail", h.Fail)
		if h.Fail != "" && h.Wait == "" {
			v.add(path+".fail", "no sirve sin wait: no se espera ninguna respuesta")
		}
		h.TimeoutS = cmp.Or(h.TimeoutS, defaultStopSeconds)
		if h.TimeoutS < 1 || h.TimeoutS > maxStopSeconds {
			v.add(path+".timeout_s", "debe estar entre 1 y %d", maxStopSeconds)
		}
	}
	for i, command := range b.After {
		v.line(fmt.Sprintf("backup.after[%d]", i), command)
	}
}

func (v *validator) download(path string, d *Download) {
	u, err := url.Parse(d.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		v.add(path+".url", "debe ser una dirección https completa y sin credenciales")
	}
	d.SHA256 = strings.ToLower(d.SHA256)
	if !sha256Pattern.MatchString(d.SHA256) {
		v.add(path+".sha256", "es obligatorio: 64 caracteres hexadecimales")
	}
	v.path(path+".dest", d.Dest)
	if d.MaxMB == 0 {
		d.MaxMB = defaultMaxMB
	}
	if d.MaxMB < 1 || d.MaxMB > maxDownloadMB {
		v.add(path+".max_mb", "debe estar entre 1 y %d", maxDownloadMB)
	}
}

func (v *validator) path(path, value string) {
	if clean, err := safepath.Clean(value); err != nil {
		v.add(path, "%v", err)
	} else if clean == "." {
		v.add(path, "debe ser un archivo o carpeta dentro de la instancia")
	}
}
