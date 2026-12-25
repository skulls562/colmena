package assistant

import (
	"bufio"
	"context"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/server"
)

const (
	// backlog son las líneas de la consola que se miran, y maxLines, las que se mandan.
	backlog     = 600
	maxLines    = 40
	maxLine     = 300
	maxItems    = 80
	maxProblems = 8

	// Topes de letras de cada bloque de datos.
	maxBlock  = 6000
	maxItemsT = 4000
)

// Snapshot es lo que se sabe de una instancia al preguntar. Lines, Items y Incidents llevan texto escrito
// por gente de fuera.
type Snapshot struct {
	Instance            string
	Phase               string
	Software, MCVersion string
	RAMMB, HostRAMMB    int
	OfflineMode         bool
	Props               props.File
	// HasProps indica que se pudieron leer los ajustes.
	HasProps bool
	// HasWorld indica que el servidor ya tiene un mundo creado.
	HasWorld  bool
	Items     []content.Item
	Incidents []doctor.Incident
	Lines     []string
	red       redactor
}

// snapshot reúne lo que hace falta de una instancia. Lo que no se pueda leer se queda fuera: para
// preguntar basta con lo demás.
func (s *Service) snapshot(ctx context.Context, id string) (Snapshot, error) {
	inst, err := s.o.Get(id)
	if err != nil {
		return Snapshot{}, err
	}
	x := Snapshot{Instance: id, Phase: string(inst.View().State), HostRAMMB: s.o.HostRAMMB()}
	if params, err := inst.ProviderParams(); err == nil {
		x.Software, x.MCVersion = params["software"], params["mc_version"]
		x.RAMMB, _ = strconv.Atoi(params["ram_mb"])
	}
	values := []string{}
	if root, err := os.OpenRoot(inst.Dir()); err == nil {
		defer root.Close()
		if now, err := server.ReadLock(root); err == nil {
			x.Software, x.MCVersion = now.Software, now.MCVersion
		}
		x.OfflineMode = players.ReadLists(root).OfflineMode
		if mc, file, err := server.Properties(root, x.MCVersion); err == nil {
			x.MCVersion, x.Props, x.HasProps = mc, file, true
			for _, set := range props.Settings(mc, file) {
				if v, ok := file.Get(set.Key); ok && set.Secret && v != "" {
					values = append(values, v)
				}
			}
		}
	}
	x.HasWorld = server.HasWorld(inst.Dir())
	dirs := []string{inst.Dir()}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, home)
	}
	x.red = newRedactor(values, dirs)
	if items, _, _, err := s.o.Content.List(ctx, inst.Dir(), false); err == nil {
		x.Items = items
	}
	if s.o.Incidents != nil {
		x.Incidents = s.o.Incidents(id)
	}
	x.Lines = relevant(inst)
	return x, nil
}

// command es una orden que escribió un jugador: puede llevar su contraseña (/login, /register).
var command = regexp.MustCompile(`(?i)issued server command|/(?:\w+:)?(?:login|l|register|reg|changepassword|cp|authme|2fa)\b|\blost connection\b|\blogged in with entity id\b|\bUUID of player\b`)

// relevant son las últimas líneas que ayudan a entender un problema: avisos, errores y las trazas que los
// siguen. El chat y las órdenes no salen nunca de este equipo.
func relevant(inst doctor.Instance) []string {
	events, sub := inst.Subscribe(backlog)
	sub.Cancel()
	var out []string
	for _, e := range events {
		if e.Type != console.EventLine || e.Line == nil {
			continue
		}
		framed := strings.HasPrefix(e.Text, "[")
		switch e.Level {
		case console.LevelWarn, console.LevelError:
		case console.LevelInfo:
			if framed { // lo normal del servidor no dice nada; las trazas de Java no llevan cabecera
				continue
			}
		default:
			continue
		}
		if !command.MatchString(e.Text) {
			out = append(out, e.Text)
		}
	}
	return out[max(0, len(out)-maxLines):]
}

// data es un bloque de datos no confiables.
type data struct{ title, text string }

// block recorta, tapa y prepara unas líneas.
func (x Snapshot) block(title string, lines []string, limit int) data {
	var b strings.Builder
	for _, l := range lines {
		l = players.Sanitize(x.red.hide(l), maxLine)
		if l == "" {
			continue
		}
		if b.Len()+len(l) > limit {
			b.WriteString("(recortado)\n")
			break
		}
		b.WriteString(l + "\n")
	}
	return data{title, b.String()}
}

// blocks son los datos de la instancia que se dan al modelo: lo mínimo para contestar.
func (x Snapshot) blocks(ev *doctor.Evidence) []data {
	facts := []string{
		"software: " + x.Software, "version de Minecraft: " + x.MCVersion, "estado: " + x.Phase,
		"memoria del juego: " + megabytes(x.RAMMB), "memoria del equipo: " + megabytes(x.HostRAMMB),
	}
	if x.HasProps {
		for _, key := range settable {
			if v := x.Props.Value(x.MCVersion, key); v != "" && key != "motd" {
				facts = append(facts, key+"="+v)
			}
		}
		facts = append(facts, "online-mode="+x.Props.Value(x.MCVersion, "online-mode"))
	}
	out := []data{x.block("situacion del servidor", facts, maxBlock)}
	if len(x.Items) > 0 {
		var list []string
		for _, i := range x.Items[:min(len(x.Items), maxItems)] {
			line := i.Name + " " + i.Version
			if i.Missing {
				line += " (falta su archivo)"
			}
			list = append(list, line)
		}
		if n := len(x.Items) - maxItems; n > 0 {
			list = append(list, "y "+strconv.Itoa(n)+" más")
		}
		out = append(out, x.block("plugins o mods instalados", list, maxItemsT))
	}
	if ev != nil {
		lines := []string{ev.Incident.Title, ev.Incident.Detail}
		lines = append(lines, ev.Lines...)
		out = append(out, x.block("el problema por el que se pregunta", lines, maxBlock))
		if ev.Report != "" {
			out = append(out, x.block("informe de fallo", split(ev.Report), maxBlock))
		}
	}
	if len(x.Incidents) > 0 {
		var list []string
		for _, i := range x.Incidents[:min(len(x.Incidents), maxProblems)] {
			list = append(list, i.Title+" (veces: "+strconv.Itoa(i.Count)+"). "+i.Detail)
		}
		out = append(out, x.block("problemas que ha visto Colmena", list, maxBlock))
	}
	if len(x.Lines) > 0 {
		out = append(out, x.block("ultimos avisos y errores de la consola", x.Lines, maxBlock))
	}
	return slices.DeleteFunc(out, func(d data) bool { return d.text == "" })
}

func split(text string) []string {
	var out []string
	for sc := bufio.NewScanner(strings.NewReader(text)); sc.Scan(); {
		out = append(out, sc.Text())
	}
	return out
}

// Instance es lo que el asistente necesita de una instancia. *instance.Instance lo cumple.
type Instance = doctor.Instance

var _ Instance = (*instance.Instance)(nil)
