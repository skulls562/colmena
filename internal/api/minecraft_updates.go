package api

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/perf"
	"github.com/skulls562/colmena/internal/mc/recipes"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/staging"
	"github.com/skulls562/colmena/internal/mc/updates"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/store"
)

// upkeep son las piezas que cambian un servidor de Minecraft con marcha atrás.
type upkeep struct {
	updates *updates.Engine
	staging *staging.Service
	recipes *recipes.Service
	perf    *perf.Service
}

// upkeepDefaults las monta con las demás. Llamar después de worldDefaults, que crea ticks.
func (s *Server) upkeepDefaults() {
	if s.Library == nil || s.Minecraft == nil {
		return
	}
	shop := s.Library.Content
	engine := updates.New(updates.Options{
		Store: s.Store, Manager: s.Manager, Backups: s.Backups, Tasks: s.Tasks, Content: shop, Releases: s.Minecraft.Releases, Modpacks: s.Library.Modpacks,
		Incidents: s.Doctor.Incidents, Audit: s.recordAsync, Log: s.Log,
	})
	s.upkeep = upkeep{
		updates: engine,
		staging: staging.New(staging.Options{Store: s.Store, Manager: s.Manager, Backups: s.Backups, Tasks: s.Tasks, Content: shop, Updates: engine, Audit: s.recordAsync, Log: s.Log}),
		recipes: &recipes.Service{Content: shop, Updates: engine},
		perf:    perf.New(perf.Options{Settings: s.Store, Tasks: s.Tasks, Content: shop, Updates: engine, Ticks: s.ticks, Incidents: s.Doctor.Incidents, Audit: s.recordAsync, Log: s.Log}),
	}
}

var errUpkeepUnavailable = &apiError{
	Status:      http.StatusNotImplemented,
	Code:        "not_implemented",
	Message:     "las herramientas de mantenimiento de Minecraft no están disponibles en esta configuración",
	MessageCode: "api.upkeep_unavailable",
}

func (s *Server) needUpkeep() error {
	if s.upkeep.updates == nil {
		return errUpkeepUnavailable
	}
	return nil
}

// Recover ordena lo que un corte dejó a medias en los servidores de Minecraft. Se llama antes de encender nada
// y resume, que puede ser nil, después.
func (s *Server) Recover(ctx context.Context) (resume func()) {
	if s.upkeep.updates == nil {
		return nil
	}
	s.upkeep.staging.Recover(ctx)
	return s.upkeep.updates.Recover(ctx)
}

type risksError struct {
	apiError
	Risks []updates.Risk `json:"risks"`
}

func (e *risksError) Unwrap() error { return &e.apiError }

// upkeepError da su código a lo que la interfaz trata de una forma especial.
func upkeepError(err error) error {
	var missing *updates.NotAccepted
	switch {
	case errors.As(err, &missing):
		return &risksError{
			apiError: apiError{Status: http.StatusConflict, Code: "risks_not_accepted", Message: missing.Error(), Field: "accept", MessageCode: "updates.risks_not_accepted"},
			Risks:    missing.Risks,
		}
	case errors.Is(err, recipes.ErrChanged):
		return &apiError{Status: http.StatusConflict, Code: "plan_changed", Message: fault.Text(err), Field: "confirm", MessageCode: "recipes.plan_changed"}
	case errors.Is(err, perf.ErrNotice):
		return &apiError{Status: http.StatusConflict, Code: "upload_notice", Message: fault.Text(err), Field: "accept_upload", MessageCode: "perf.upload_notice"}
	}
	return contentError(err)
}

// howInput es cómo se hace un cambio, igual en todos.
type howInput struct {
	DryRun     bool     `json:"dry_run"`
	AutoRevert bool     `json:"auto_revert"`
	Accept     []string `json:"accept"`
}

const maxAccept = 20

func (h howInput) options(r *http.Request) (updates.RunOptions, error) {
	if len(h.Accept) > maxAccept {
		return updates.RunOptions{}, badRequest("accept", "son demasiados")
	}
	for _, id := range h.Accept {
		if len(id) > 40 {
			return updates.RunOptions{}, badRequest("accept", "ese riesgo no existe")
		}
	}
	return updates.RunOptions{User: currentUser(r).Username, AutoRevert: h.AutoRevert, Accept: h.Accept}, nil
}

// carryPlan enseña un plan o lo pone en marcha.
func (s *Server) carryPlan(w http.ResponseWriter, r *http.Request, inst *instance.Instance, plan *updates.Plan, how howInput) error {
	if how.DryRun {
		defer plan.Finish()
		preview := s.upkeep.updates.Complete(inst, plan).Preview
		s.writeJSON(w, http.StatusOK, struct {
			updates.Preview
			// Confirm es el sello del plan, para aplicarlo después.
			Confirm string `json:"confirm"`
		}{preview, sealPreview(plan.Preview)})
		return nil
	}
	// Cambiar de verdad apaga el servidor: además de sus archivos, hace falta poder apagarlo.
	if err := s.require(r, inst.ID(), store.CapPower); err != nil {
		plan.Finish()
		return err
	}
	o, err := how.options(r)
	if err != nil {
		plan.Finish()
		return err
	}
	title := plan.Title
	u, t, err := s.upkeep.updates.Run(r.Context(), inst, plan, o)
	s.audited(r, "minecraft.update.start", inst.ID(), shorten(title), err)
	if err != nil {
		return upkeepError(err)
	}
	u.Task = t.ID
	s.writeJSON(w, http.StatusAccepted, map[string]any{"update": u, "task": t})
	return nil
}

func needAdmin(r *http.Request) error {
	if !currentUser(r).Role.AtLeast(store.RoleAdmin) {
		return errForbidden
	}
	return nil
}

// ---- actualizaciones ----

func (s *Server) listUpdates(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	list, err := s.upkeep.updates.List(r.Context(), inst.ID())
	if err != nil {
		return err
	}
	user := currentUser(r)
	for i := range list {
		list[i] = s.updateFor(user, inst.ID(), list[i])
	}
	var current *installedView
	if now, err := server.Installation(inst.Dir()); err == nil {
		current = &installedView{now.Software, now.MCVersion, now.Build}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"current": current, "updates": list})
	return nil
}

func (s *Server) getUpdate(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	u, err := s.upkeep.updates.Get(r.Context(), inst.ID(), r.PathValue("update"))
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, s.updateFor(currentUser(r), inst.ID(), u))
	return nil
}

func (s *Server) startUpdate(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	var in struct {
		howInput
		// Confirm es el sello de la vista previa de content o modpack; si llega, se aplica solo si el plan sigue igual.
		Confirm string       `json:"confirm"`
		Kind    updates.Kind `json:"kind"`
		// IDs son para content; MCVersion, Loader y RemoveStuck, para server; lo demás, para modpack.
		IDs         []string `json:"ids"`
		MCVersion   string   `json:"mc_version"`
		Loader      string   `json:"loader_version"`
		RemoveStuck bool     `json:"remove_incompatible"`
		Token       string   `json:"token"`
		Source      string   `json:"source"`
		ID          string   `json:"id"`
		VersionID   string   `json:"version_id"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Kind != updates.Content { // como cambiar la versión o instalar un modpack por separado
		if err := needAdmin(r); err != nil {
			return err
		}
	}
	if in.MCVersion != "" && in.MCVersion != versions.Latest && !versions.IsRelease(in.MCVersion) {
		return badRequest("mc_version", "esa versión de Minecraft no es válida")
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if !in.DryRun {
		if err := s.require(r, inst.ID(), store.CapPower); err != nil {
			return err
		}
	}
	if in.Kind == updates.Content || in.Kind == updates.Modpack {
		if err := s.limitSources(w, r); err != nil {
			return err
		}
	}
	patient(w, contentTimeout)
	plan, err := s.upkeep.updates.Plan(r.Context(), inst, updates.Request{
		Kind: in.Kind, IDs: in.IDs, MCVersion: in.MCVersion, Loader: in.Loader, RemoveStuck: in.RemoveStuck, Token: in.Token, Source: in.Source, ID: in.ID, Version: in.VersionID,
	})
	if err != nil {
		return upkeepError(err)
	}
	if !in.DryRun && (in.Kind == updates.Content || in.Kind == updates.Modpack) {
		if err := checkSeal(in.Confirm, sealPreview(plan.Preview)); err != nil {
			plan.Finish()
			s.audited(r, "minecraft.update.start", inst.ID(), shorten(plan.Title), err)
			return err
		}
	}
	return s.carryPlan(w, r, inst, plan, in.howInput)
}

func (s *Server) revertUpdate(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if err := s.require(r, inst.ID(), store.CapPower); err != nil {
		return err
	}
	id := r.PathValue("update")
	t, err := s.upkeep.updates.Revert(r.Context(), inst, id, currentUser(r).Username)
	return s.accepted(w, r, "minecraft.update.revert_start", id, t, err)
}

// ---- instancias de prueba ----

func (s *Server) listStaging(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	list, err := s.upkeep.staging.List(r.Context(), inst.ID())
	if err != nil {
		return err
	}
	from, err := s.upkeep.staging.SourceOf(r.Context(), inst.ID())
	if err != nil {
		return err
	}
	user := currentUser(r)
	list = slices.DeleteFunc(list, func(c staging.Copy) bool { return !s.sees(user, c.ID, store.CapView) })
	var of *string // la original, si esta es una copia
	if from != "" && s.sees(user, from, store.CapView) {
		of = &from
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"copies": list, "copy_of": of, "max": staging.MaxCopies})
	return nil
}

func (s *Server) createStaging(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	var in struct {
		Name    string `json:"name"`
		Port    int    `json:"port"`
		Network bool   `json:"network"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	c, t, err := s.upkeep.staging.Create(r.Context(), inst, staging.Input{Name: in.Name, Port: in.Port, Network: in.Network, User: currentUser(r).Username})
	s.audited(r, "minecraft.staging.start", inst.ID(), shorten(c.Name), err)
	if err != nil {
		return err
	}
	w.Header().Set("Location", "/api/instances/"+c.ID)
	s.writeJSON(w, http.StatusAccepted, map[string]any{"copy": c, "task": t})
	return nil
}

func (s *Server) promoteStaging(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	var in struct {
		howInput
		World bool `json:"world"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if !in.DryRun {
		if err := s.require(r, inst.ID(), store.CapPower); err != nil {
			return err
		}
	}
	patient(w, contentTimeout)
	plan, err := s.upkeep.staging.Plan(r.Context(), inst, r.PathValue("copy"), staging.Promotion{World: in.World})
	if err != nil {
		return upkeepError(err)
	}
	return s.carryPlan(w, r, inst, plan, in.howInput)
}

func (s *Server) discardStaging(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	patient(w, contentTimeout)
	id := r.PathValue("copy")
	// Que quien lo pidió se vaya no puede dejarla a medio borrar.
	name, err := s.upkeep.staging.Discard(context.WithoutCancel(r.Context()), inst.ID(), id)
	if !fault.Is(err, fault.KindNotFound) {
		s.audited(r, "minecraft.staging.discard", inst.ID(), shorten(id+" "+name), err)
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- recetas ----

func (s *Server) listRecipes(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	software := r.URL.Query().Get("software")
	if software != "" {
		if _, ok := versions.Find(software); !ok {
			return badRequest("software", "elige un software de la lista")
		}
	}
	list, err := recipes.List(software)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *Server) previewRecipe(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	var in struct {
		Items []string `json:"items"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if err := s.limitSources(w, r); err != nil {
		return err
	}
	patient(w, contentTimeout)
	p, plan, err := s.upkeep.recipes.Preview(r.Context(), inst, r.PathValue("recipe"), in.Items)
	if err != nil {
		return upkeepError(err)
	}
	plan.Finish()
	s.writeJSON(w, http.StatusOK, p)
	return nil
}

func (s *Server) applyRecipe(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	var in struct {
		Items      []string `json:"items"`
		Confirm    string   `json:"confirm"`
		AutoRevert bool     `json:"auto_revert"`
		Accept     []string `json:"accept"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if err := s.require(r, inst.ID(), store.CapPower); err != nil {
		return err
	}
	if err := s.limitSources(w, r); err != nil {
		return err
	}
	patient(w, contentTimeout)
	plan, err := s.upkeep.recipes.Plan(r.Context(), inst, r.PathValue("recipe"), in.Items, in.Confirm)
	if err != nil {
		return upkeepError(err)
	}
	return s.carryPlan(w, r, inst, plan, howInput{AutoRevert: in.AutoRevert, Accept: in.Accept})
}

// ---- rendimiento ----

func (s *Server) getPerformance(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	v, err := s.upkeep.perf.Status(r.Context(), inst)
	if err != nil {
		return err
	}
	user, console := currentUser(r), s.sees(currentUser(r), inst.ID(), store.CapConsole)
	reports := slices.Clone(v.Reports)
	for i := range reports {
		if !s.sees(user, inst.ID(), store.CapConsole|store.CapFiles) {
			reports[i].File, reports[i].Link = "", ""
		}
		if !console { // los avisos del doctor salen de la consola
			reports[i].Incidents, reports[i].IncidentRules = []string{}, nil
		}
	}
	v.Reports = reports
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) installSpark(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	var in howInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if !in.DryRun {
		if err := s.require(r, inst.ID(), store.CapPower); err != nil {
			return err
		}
	}
	patient(w, contentTimeout)
	plan, err := s.upkeep.perf.Plan(r.Context(), inst)
	if err != nil {
		return upkeepError(err)
	}
	return s.carryPlan(w, r, inst, plan, in)
}

func (s *Server) startProfile(w http.ResponseWriter, r *http.Request) error {
	if err := s.needUpkeep(); err != nil {
		return err
	}
	var in struct {
		Seconds      int  `json:"seconds"`
		Share        bool `json:"share"`
		AcceptUpload bool `json:"accept_upload"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	t, err := s.upkeep.perf.Profile(r.Context(), inst, perf.Request{Seconds: in.Seconds, Share: in.Share, AcceptUpload: in.AcceptUpload, User: currentUser(r).Username})
	if err != nil {
		return upkeepError(err)
	}
	s.writeJSON(w, http.StatusAccepted, t)
	return nil
}

// ---- lo que usan otras partes ----

// withOutdated añade a una revisión lo que tiene versión nueva, si se pide.
func (s *Server) withOutdated(r *http.Request, dir string, list []content.Finding) (_ []content.Finding, offline bool, err error) {
	if r.URL.Query().Get("updates") != "true" || s.Library == nil {
		return list, false, nil
	}
	old, offline, err := s.Library.Content.Outdated(r.Context(), dir)
	return append(list, old...), offline, err
}
