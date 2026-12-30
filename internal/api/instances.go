package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
)

type variableView struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Default     any      `json:"default"`
	Required    bool     `json:"required"`
	Min         *int     `json:"min,omitempty"`
	Max         *int     `json:"max,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	Options     []string `json:"options,omitempty"`
	// Accept marca unas condiciones que hay que aceptar.
	Accept bool `json:"accept,omitempty"`
	// Trusted solo lo cambia la cuenta dueña del equipo.
	Trusted bool `json:"trusted,omitempty"`
}

type templatePortView struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Protocol string `json:"protocol"`
	Default  int    `json:"default"`
}

type commandView struct {
	Key         string         `json:"key"`
	Label       string         `json:"label"`
	Description string         `json:"description"`
	Params      []variableView `json:"params"`
}

type templateView struct {
	ID          string             `json:"id"`
	Version     string             `json:"version"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Cover       string             `json:"cover"`
	Category    string             `json:"category"`
	Supported   bool               `json:"supported"`
	Variables   []variableView     `json:"variables"`
	Ports       []templatePortView `json:"ports"`
	Limits      template.Limits    `json:"limits"`
	Restart     template.Restart   `json:"restart"`
	// Commands y Events son lo que pueden usar las tareas programadas.
	Commands []commandView        `json:"commands"`
	Events   []instance.EventKind `json:"events"`
	// SavesBeforeBackup indica si sabe pedir al juego que guarde antes de una copia en caliente.
	SavesBeforeBackup bool `json:"saves_before_backup"`
}

func viewVariable(x template.Variable) variableView {
	return variableView{x.Key, x.Label, x.Description, x.Type, x.Default, x.Required, x.Min, x.Max, x.Pattern, x.Options, x.Accept, x.Trusted}
}

func viewTemplate(t *template.Template) templateView {
	v := templateView{
		ID: t.ID, Version: t.Version, Name: t.Name, Description: t.Description, Cover: t.Cover, Category: t.Category,
		Supported: t.Supported(), Variables: []variableView{}, Ports: []templatePortView{}, Limits: t.Limits, Restart: t.Restart,
		Commands: []commandView{}, Events: schedule.Events(t), SavesBeforeBackup: len(t.Backup.Before) > 0,
	}
	for _, c := range t.Commands {
		cv := commandView{c.Key, c.Label, c.Description, []variableView{}}
		for _, p := range c.Params {
			cv.Params = append(cv.Params, viewVariable(p))
		}
		v.Commands = append(v.Commands, cv)
	}
	for _, x := range t.Variables {
		v.Variables = append(v.Variables, viewVariable(x))
	}
	for _, p := range t.Ports {
		v.Ports = append(v.Ports, templatePortView(p))
	}
	return v
}

// releaseVersion reconoce una versión publicada: X.Y.Z, con o sin «v» y etiqueta. Lo compilado sin versión es «-dev».
var releaseVersion = regexp.MustCompile(`^v?\d+\.\d+\.\d+`)

func isRelease(version string) bool {
	return releaseVersion.MatchString(version) && !strings.HasSuffix(version, "-dev")
}

func (s *Server) templates(w http.ResponseWriter, _ *http.Request) error {
	views := []templateView{}
	for _, t := range s.Catalog.All() {
		// El servidor de prueba es para desarrollar Colmena. Sigue cargado: quien ya tenga uno no lo pierde.
		if !s.ShowTestTemplate && t.ID == "testgame" {
			continue
		}
		views = append(views, viewTemplate(t))
	}
	s.writeJSON(w, http.StatusOK, views)
	return nil
}

// visible quita lo que la cuenta no puede ver y le dice hasta dónde llega.
func (s *Server) visible(r *http.Request, v instance.View) instance.View {
	user := currentUser(r)
	if !user.Owns(v.ID) {
		var err error
		if v.SharedBy, err = s.Store.OwnerName(r.Context(), v.ID); err != nil {
			s.Log.Warn("leer de quién es un servidor compartido", "instance", v.ID, "error", err)
		}
	}
	return visibleTo(user, v)
}

// created es visible para quien acaba de crear la instancia: su cuenta se leyó antes de que fuera suya.
func created(r *http.Request, v instance.View) instance.View {
	return visibleTo(currentUser(r).Owning(v.ID), v)
}

func visibleTo(user store.User, v instance.View) instance.View {
	if user.Role != store.RoleOwner || !user.Owns(v.ID) {
		v.Dir = ""
	}
	caps := user.CapsOn(v.ID)
	if caps&store.CapPlayers == 0 {
		v.Players = []string{}
	}
	if caps&store.CapConsole == 0 {
		v.LastError, v.LastErrorCode, v.LastErrorParams = "", "", nil
	}
	if caps&(store.CapFiles|store.CapConsole) == 0 {
		v.Install.Error, v.Install.ErrorCode, v.Install.ErrorParams = "", "", nil
	}
	v.Caps, v.Access = caps.Names(), user.ReachOn(v.ID).String()
	return v
}

func (s *Server) listInstances(w http.ResponseWriter, r *http.Request) error {
	views := []instance.View{}
	for _, v := range s.Manager.List() {
		if s.sees(currentUser(r), v.ID, store.CapView) {
			views = append(views, s.visible(r, v))
		}
	}
	s.writeJSON(w, http.StatusOK, views)
	return nil
}

func (s *Server) getInstance(w http.ResponseWriter, r *http.Request) error {
	i, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, s.visible(r, i.View()))
	return nil
}

func (s *Server) createInstance(w http.ResponseWriter, r *http.Request) error {
	var in instance.Input
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	in.Owner = currentUser(r).ID
	v, err := s.Manager.Create(r.Context(), in)
	if err != nil {
		return err
	}
	s.record(r, currentUser(r).Username, "instance.create", v.ID, v.Name+" ("+v.Template.ID+")", nil)
	if t, ok := s.Catalog.Get(v.Template.ID); ok {
		for _, x := range t.Variables {
			if x.Accept { // sin aceptarlo no se habría creado: queda constancia de quién lo hizo
				s.record(r, currentUser(r).Username, "instance.accept", v.ID, x.Label, nil)
			}
		}
	}
	w.Header().Set("Location", "/api/instances/"+v.ID)
	s.writeJSON(w, http.StatusCreated, created(r, v))
	return nil
}

func (s *Server) updateInstance(w http.ResponseWriter, r *http.Request) error {
	var in instance.Input
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	v, err := s.Manager.Update(r.Context(), r.PathValue("id"), in)
	if err != nil {
		return err
	}
	s.record(r, currentUser(r).Username, "instance.update", v.ID, changedFields(in), nil)
	s.writeJSON(w, http.StatusOK, s.visible(r, v))
	return nil
}

// changedFields nombra lo que cambió, sin valores: podrían ser secretos.
func changedFields(in instance.Input) string {
	var fields []string
	for name, changed := range map[string]bool{
		"name": in.Name != nil, "limits": in.Limits != nil, "restart": in.Restart != nil,
		"autostart": in.Autostart != nil, "tags": in.Tags != nil, "timezone": in.Timezone != nil,
	} {
		if changed {
			fields = append(fields, name)
		}
	}
	for key := range in.Variables {
		fields = append(fields, "variables."+key)
	}
	for key := range in.Ports {
		fields = append(fields, "ports."+key)
	}
	slices.Sort(fields)
	return strings.Join(fields, ", ")
}

func (s *Server) deleteInstance(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	i, err := s.Manager.Get(id)
	if err != nil {
		return err
	}
	name := i.View().Name
	if err := s.Manager.Delete(r.Context(), id); err != nil {
		return err
	}
	s.forgetInstance(r.Context(), id)
	s.record(r, currentUser(r).Username, "instance.delete", id, name, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// forgetSyncTimeout es lo que se espera a la nube al borrar un servidor; si no contesta, otro equipo podrá tomar el turno.
const forgetSyncTimeout = 15 * time.Second

// forgetInstance quita lo que quedaba de una instancia borrada fuera de su carpeta.
func (s *Server) forgetInstance(ctx context.Context, id string) {
	// Suelta el turno en la nube mientras la cuenta aún tiene su permiso, y borra lo suyo de este disco.
	limited, cancel := context.WithTimeout(context.WithoutCancel(ctx), forgetSyncTimeout)
	defer cancel()
	if err := s.Sync.Disable(limited, id); err != nil {
		s.Log.Warn("dejar de sincronizar al borrar", "instance", id, "error", err)
	}
	s.Tasks.Forget(id)
	s.Restarts.Forget(id)
	if s.DataDir != "" { // su portada propia se va con ella; puede no tener
		_ = os.Remove(filepath.Join(s.DataDir, coversDir, id+".png"))
	}
	if s.Playit != nil {
		if err := s.Playit.Disconnect(ctx, id); err != nil {
			s.Log.Warn("playit: desconectar al borrar", "instance", id, "error", err)
		}
	}
}

func (s *Server) sleepInstance(w http.ResponseWriter, r *http.Request) error {
	return action("sleep", func(m *instance.Manager, id string) (instance.View, error) {
		return m.Sleep(id, reach(r, store.ReachOwner) == nil)
	})(s, w, r)
}

// action crea la función de una orden de ciclo de vida y la deja en la auditoría.
func action(name string, do func(*instance.Manager, string) (instance.View, error)) func(*Server, http.ResponseWriter, *http.Request) error {
	return func(s *Server, w http.ResponseWriter, r *http.Request) error {
		id := r.PathValue("id")
		if _, err := s.Manager.Get(id); err != nil {
			return err
		}
		v, err := do(s.Manager, id)
		detail := ""
		if err != nil {
			detail = toAPIError(err).Message
		}
		s.record(r, currentUser(r).Username, "instance."+name, id, detail, err)
		if err != nil {
			return err
		}
		s.writeJSON(w, http.StatusAccepted, s.visible(r, v))
		return nil
	}
}

// metricRanges son los historiales disponibles. MetricsRetention cubre el mayor.
var metricRanges = map[string]struct{ span, step time.Duration }{
	"1h":  {time.Hour, time.Minute},
	"24h": {24 * time.Hour, time.Minute},
	"7d":  {MetricsRetention, 10 * time.Minute},
}

// MetricsRetention es cuánto se guardan las métricas.
const MetricsRetention = 7 * 24 * time.Hour

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) error {
	name := r.URL.Query().Get("range")
	if name == "" {
		name = "24h"
	}
	rng, ok := metricRanges[name]
	if !ok {
		return badRequest("range", "range debe ser 1h, 24h o 7d")
	}
	i, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	points, err := s.Store.Metrics(r.Context(), i.ID(), time.Now().Add(-rng.span), rng.step)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"range": name, "step_s": int(rng.step.Seconds()), "points": points})
	return nil
}
