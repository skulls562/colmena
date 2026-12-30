package instance

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/template"
)

const redacted = "***"

// Instance es un servidor de juego gestionado. mu protege todo lo que está debajo.
type Instance struct {
	id        string
	owner     string // la cuenta dueña; no cambia
	dir       string
	createdAt time.Time
	m         *Manager
	hub       *console.Hub

	mu           sync.Mutex
	cfg          Config
	updatedAt    time.Time
	tpl          *template.Template
	orphan       bool   // falta su plantilla: no se sabe qué valores son secretos
	broken       string // por qué no se puede usar (plantilla ausente o incompatible)
	brokenCode   string
	brokenParams map[string]string
	redactor     *strings.Replacer
	deleted      bool

	state           State
	startedAt       *time.Time
	exitCode        *int
	lastError       string
	lastErrorCode   string
	lastErrorParams map[string]string
	warnings        []string

	run     *run   // proceso en marcha, nil si no hay
	attempt int    // reintentos automáticos seguidos
	retry   Timer  // reintento programado, nil si no hay
	sleep   func() // suelta el puerto que atiende Colmena mientras está apagada; nil si no

	writers   int    // operaciones que están tocando sus archivos
	exclusive string // por qué nadie más puede tocarla (una restauración), vacío si nada
	seizeGen  uint64 // distingue reservas consecutivas al soltarla en StartHeld

	asking  bool  // espera el turno de encenderse (ver Keeper)
	refused error // por qué no lo consiguió la última vez
}

// setTemplate asocia la plantilla y normaliza las variables guardadas. Llamar con mu.
func (i *Instance) setTemplate(t *template.Template, ok bool) {
	i.broken, i.brokenCode, i.brokenParams, i.orphan = "", "", nil, !ok
	if !ok {
		i.tpl = &template.Template{ID: i.cfg.Template, Name: i.cfg.Template, Version: i.cfg.TemplateVersion, Cover: i.cfg.Template}
		i.broken = "falta la plantilla «" + i.cfg.Template + "»"
		i.brokenCode, i.brokenParams = "instance.err.missing_template", map[string]string{"template": i.cfg.Template}
	} else {
		i.tpl = t
		vars := maps.Clone(i.cfg.Variables)
		// Una versión nueva de la plantilla puede haber retirado variables.
		maps.DeleteFunc(vars, func(key string, _ any) bool { _, known := t.Variable(key); return !known })
		resolved, err := t.ResolveVariables(vars)
		if err != nil {
			i.broken = "revisa la configuración: " + err.Error()
			i.brokenCode, i.brokenParams = "instance.err.bad_config", map[string]string{"error": err.Error()}
			resolved = vars
		}
		i.cfg.Variables, i.cfg.TemplateVersion = resolved, t.Version
		for _, p := range t.Ports {
			if i.cfg.Ports[p.Key] == 0 {
				i.broken = "falta asignar el puerto «" + p.Label + "»"
				i.brokenCode, i.brokenParams = "instance.err.missing_port", map[string]string{"port": p.Label}
			}
		}
	}
	i.updateRedactor()
}

func (i *Instance) updateRedactor() {
	secrets := i.tpl.SecretValues(i.cfg.Variables)
	// Primero los largos: un secreto puede contener a otro.
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	pairs := make([]string, 0, 2*len(secrets))
	for _, s := range secrets {
		pairs = append(pairs, s, redacted)
	}
	i.redactor = strings.NewReplacer(pairs...)
}

// Redact tapa los valores secretos de esta instancia en un texto.
func (i *Instance) Redact(s string) string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.redactor.Replace(s)
}

// ID devuelve el identificador.
func (i *Instance) ID() string { return i.id }

// Subscribe devuelve la situación actual y los eventos siguientes de la consola.
func (i *Instance) Subscribe(backlog int) ([]console.Event, *console.Subscription) {
	return i.hub.Subscribe(backlog)
}

// View devuelve una foto de la instancia.
func (i *Instance) View() View {
	i.mu.Lock()
	defer i.mu.Unlock()
	errCode, errParams := i.lastErrorCode, maps.Clone(i.lastErrorParams)
	if i.broken != "" {
		errCode, errParams = i.brokenCode, maps.Clone(i.brokenParams)
	}
	v := View{
		ID: i.id, Name: i.cfg.Name, Cover: i.tpl.Cover, Category: i.tpl.Category, State: i.state,
		Asleep: i.sleep != nil, CanSleep: i.canSleep(),
		Template: TemplateRef{i.tpl.ID, i.tpl.Name, i.cfg.TemplateVersion},
		Install:  i.cfg.Install, Limits: i.cfg.Limits, Restart: i.cfg.Restart, Autostart: i.cfg.Autostart,
		Tags: slices.Clone(i.cfg.Tags), Timezone: i.cfg.Timezone, Zone: zoneName(i.cfg.Timezone), Ports: []PortView{}, Variables: map[string]any{}, SecretsSet: []string{},
		Dir: i.dir, StartedAt: i.startedAt, ExitCode: i.exitCode,
		LastError: cmp.Or(i.broken, i.lastError), LastErrorCode: errCode, LastErrorParams: errParams,
		Players: []string{}, Warnings: append([]string{}, i.warnings...), CreatedAt: i.createdAt, UpdatedAt: i.updatedAt,
	}
	for _, p := range i.tpl.Ports {
		v.Ports = append(v.Ports, PortView{p.Key, p.Label, p.Protocol, i.cfg.Ports[p.Key]})
	}
	for _, x := range i.tpl.Variables {
		value, set := i.cfg.Variables[x.Key]
		switch {
		case !set:
		case x.Type != template.TypeSecret:
			v.Variables[x.Key] = value
		case value != "":
			v.SecretsSet = append(v.SecretsSet, x.Key)
		}
	}
	if i.run != nil {
		v.Metrics = i.run.metrics
		v.Players = append(v.Players, i.run.players...)
	}
	return v
}

// context reúne los valores para rellenar la plantilla. Llamar con mu.
func (i *Instance) context() template.Context {
	return template.Context{
		InstanceID: i.id, InstanceName: i.cfg.Name, Variables: i.cfg.Variables,
		Ports: i.cfg.Ports, Limits: i.cfg.Limits, ColmenaExe: i.m.opts.Exe,
	}
}

// setState cambia el estado y lo anuncia. Llamar con mu.
func (i *Instance) setState(s State) {
	i.state = s
	i.hub.PublishState(string(s))
}

// system escribe un aviso de Colmena en la consola.
func (i *Instance) system(text string) {
	i.hub.PublishLine(console.Line{TS: time.Now().UnixMilli(), Level: console.LevelSystem, Text: text})
}

func (i *Instance) idle() bool { return i.run == nil && i.retry == nil }

func (i *Instance) workdir(rel string) string {
	if rel == "" {
		return i.dir
	}
	return filepath.Join(i.dir, filepath.FromSlash(rel))
}

func isolateLimits(l template.Limits) isolate.Limits {
	return isolate.Limits{RAMMB: l.RAMMB, CPUPercent: l.CPUPercent}
}
