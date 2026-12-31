package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/sets"
	"github.com/skulls562/colmena/internal/task"
)

const (
	// setTask es la clase de la tarea de poner un conjunto.
	setTask = "content.set"
	// maxSetBody deja sitio para la lista entera de un conjunto.
	maxSetBody = 256 << 10
	// setShown es cuántos elementos lleva cada conjunto en la lista, para dibujar su tarjeta.
	setShown = 6

	setAdd     = "add"
	setReplace = "replace"
)

type setItemView struct {
	Source  string `json:"source"`
	ID      string `json:"id"`
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// VersionID y Version son la versión fijada, vacías si vale la mejor para cada servidor.
	VersionID string `json:"version_id"`
	Version   string `json:"version"`
	Icon      string `json:"icon"`
}

func (s *Server) viewSetItems(list []content.SetItem) []setItemView {
	out := []setItemView{}
	for _, i := range list {
		out = append(out, setItemView{i.Source, i.ID, i.Slug, i.Name, i.Enabled, i.VersionID, i.Version, s.storeIcon(i.Source, i.ID)})
	}
	return out
}

type setView struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Software  string       `json:"software"`
	MCVersion string       `json:"mc_version"`
	Kind      content.Kind `json:"kind"`
	Rev       int64        `json:"rev"`
	// Count son todos; Items, en la lista de conjuntos, solo los primeros.
	Count     int           `json:"count"`
	Items     []setItemView `json:"items"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

func (s *Server) viewSet(x sets.Set, shown int) setView {
	t, _ := content.TargetFor(x.Software, x.MCVersion)
	return setView{x.ID, x.Name, x.Software, x.MCVersion, t.Kind, x.Rev, len(x.Items), s.viewSetItems(x.Items[:min(shown, len(x.Items))]), x.CreatedAt, x.UpdatedAt}
}

// setItemInput es un elemento tal como lo manda el cliente. El nombre lo pone la tienda.
type setItemInput struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	VersionID string `json:"version_id"`
	Enabled   *bool  `json:"enabled"`
}

func (i setItemInput) item() content.SetItem {
	return content.SetItem{Source: i.Source, ID: i.ID, VersionID: i.VersionID, Enabled: i.Enabled == nil || *i.Enabled}
}

func setItems(list []setItemInput) []content.SetItem {
	out := []content.SetItem{}
	for _, i := range list {
		out = append(out, i.item())
	}
	return out
}

func (s *Server) listSets(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Sets.List(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	out := []setView{}
	var shown []content.SetItem
	for _, x := range list {
		shown = append(shown, x.Items[:min(setShown, len(x.Items))]...)
	}
	s.warmIcons(r.Context(), shown)
	for _, x := range list {
		out = append(out, s.viewSet(x, setShown))
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sets": out, "max_sets": sets.MaxSets, "max_items": sets.MaxItems})
	return nil
}

func (s *Server) getSet(w http.ResponseWriter, r *http.Request) error {
	x, err := s.Sets.Get(r.Context(), currentUser(r).ID, r.PathValue("set"))
	s.warmIcons(r.Context(), x.Items)
	return s.writeSet(w, http.StatusOK, x, err)
}

func (s *Server) writeSet(w http.ResponseWriter, status int, x sets.Set, err error) error {
	if err != nil {
		return contentError(err)
	}
	s.writeJSON(w, status, s.viewSet(x, len(x.Items)))
	return nil
}

func (s *Server) createSet(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name      string         `json:"name"`
		Software  string         `json:"software"`
		MCVersion string         `json:"mc_version"`
		Items     []setItemInput `json:"items"`
	}
	if err := readJSONLimit(w, r, &in, maxSetBody); err != nil {
		return err
	}
	if len(in.Items) > 0 {
		if err := s.limitSources(w, r); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	x, err := s.Sets.Create(ctx, currentUser(r).ID, sets.Set{Name: in.Name, Software: in.Software, MCVersion: in.MCVersion, Items: setItems(in.Items)})
	return s.writeSet(w, http.StatusCreated, x, err)
}

func (s *Server) editSet(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Rev       int64           `json:"rev"`
		Name      *string         `json:"name"`
		Software  *string         `json:"software"`
		MCVersion *string         `json:"mc_version"`
		Items     *[]setItemInput `json:"items"`
	}
	if err := readJSONLimit(w, r, &in, maxSetBody); err != nil {
		return err
	}
	p := sets.Patch{Name: in.Name, Software: in.Software, MCVersion: in.MCVersion}
	if in.Items != nil {
		if err := s.limitSources(w, r); err != nil {
			return err
		}
		p.Items = setItems(*in.Items)
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	x, err := s.Sets.Edit(ctx, currentUser(r).ID, r.PathValue("set"), in.Rev, p)
	return s.writeSet(w, http.StatusOK, x, err)
}

func (s *Server) addToSet(w http.ResponseWriter, r *http.Request) error {
	var in setItemInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.limitSources(w, r); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	x, err := s.Sets.Add(ctx, currentUser(r).ID, r.PathValue("set"), in.item())
	return s.writeSet(w, http.StatusOK, x, err)
}

func (s *Server) deleteSet(w http.ResponseWriter, r *http.Request) error {
	if err := s.Sets.Delete(r.Context(), currentUser(r).ID, r.PathValue("set")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// presentView es algo que ya está en el servidor.
type presentView struct {
	Source  string `json:"source"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	File    string `json:"file"`
	Icon    string `json:"icon"`
}

func (s *Server) viewPresent(inst string, list []content.Item) []presentView {
	out := []presentView{}
	for _, i := range list {
		out = append(out, presentView{i.Source, i.ID, i.Name, i.Version, i.File, s.itemIcon(inst, i)})
	}
	return out
}

// saveSet guarda lo instalado en un servidor como un conjunto de quien lo pide.
func (s *Server) saveSet(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	t, err := content.TargetOf(inst.Dir())
	if err != nil {
		return err
	}
	items, _, _, err := s.Library.Content.List(r.Context(), inst.Dir(), false)
	if err != nil {
		return contentError(err)
	}
	x, left, err := s.Sets.Snapshot(r.Context(), currentUser(r).ID, in.Name, t, items)
	if err != nil {
		return contentError(err)
	}
	s.writeJSON(w, http.StatusCreated, map[string]any{"set": s.viewSet(x, len(x.Items)), "left_out": s.viewPresent(inst.ID(), left)})
	return nil
}

type setPickView struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Size      int64  `json:"size"`
	Requested bool   `json:"requested"`
	Enabled   bool   `json:"enabled"`
	Icon      string `json:"icon"`
}

type skippedView struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// setPlanView es lo que haría, o lo que hizo, poner un conjunto.
type setPlanView struct {
	DryRun  bool          `json:"dry_run"`
	Mode    string        `json:"mode"`
	Install []setPickView `json:"install"`
	Change  []updateView  `json:"change"`
	Enable  []presentView `json:"enable"`
	Disable []presentView `json:"disable"`
	Remove  []presentView `json:"remove"`
	// Kept no está en el conjunto, pero algo lo necesita. Manual son los jar subidos a mano que se quedan.
	Kept     []presentView `json:"kept"`
	Manual   []presentView `json:"manual"`
	Same     int           `json:"same"`
	Skipped  []skippedView `json:"skipped"`
	Warnings []string      `json:"warnings"`
	// NeedsStop indica que hay que apagar el servidor para aplicarlo.
	NeedsStop       bool   `json:"needs_stop"`
	RestartRequired bool   `json:"restart_required"`
	Confirm         string `json:"confirm,omitempty"`
}

func (s *Server) viewSetPlan(inst, mode string, p content.SetPlan) setPlanView {
	present := func(list []content.Item) []presentView { return s.viewPresent(inst, list) }
	v := setPlanView{
		Mode: mode, Install: []setPickView{}, Change: []updateView{}, Enable: present(p.Enable), Disable: present(p.Disable), Remove: present(p.Remove),
		Kept: present(p.Kept), Manual: present(p.Manual), Same: p.Same, Skipped: []skippedView{}, Warnings: append([]string{}, p.Warnings...),
		NeedsStop: p.Disturbs(),
	}
	for _, x := range p.Install {
		v.Install = append(v.Install, setPickView{x.Source, x.Project.ID, x.Project.Name, x.Version.Number, x.Version.File.Size, x.Requested, x.Enabled, s.storeIcon(x.Source, x.Project.ID)})
	}
	for _, u := range p.Change {
		v.Change = append(v.Change, updateView{u.Item.ID, u.Item.Source, u.Item.Name, u.Item.Version, u.To.Number, u.To.Channel})
	}
	for _, x := range p.Skipped {
		v.Skipped = append(v.Skipped, skippedView(x))
	}
	return v
}

// applySet enseña (dry_run) o pone un conjunto de quien lo pide en un servidor que puede tocar. Como puede quitar cosas,
// aplicarlo exige el sello de la vista previa.
func (s *Server) applySet(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Set          string `json:"set"`
		Mode         string `json:"mode"`
		RemoveManual bool   `json:"remove_manual"`
		DryRun       bool   `json:"dry_run"`
		Confirm      string `json:"confirm"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	switch {
	case in.Mode != setAdd && in.Mode != setReplace:
		return badRequest("mode", "mode debe ser add (añadir) o replace (sustituir)")
	case in.RemoveManual && in.Mode != setReplace:
		return badRequest("remove_manual", "solo vale al sustituir")
	case !in.DryRun && in.Confirm == "":
		return badRequest("confirm", "pide antes la vista previa y manda su sello")
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	set, err := s.Sets.Get(r.Context(), currentUser(r).ID, in.Set)
	if err != nil {
		return err
	}
	if err := s.limitSources(w, r); err != nil {
		return err
	}
	order := set.Order(in.Mode == setReplace, in.RemoveManual)
	if in.DryRun { // solo mira: no hace falta reservar la instancia
		patient(w, contentTimeout)
		p, err := s.Library.Content.PlanSet(r.Context(), inst.Dir(), order)
		if err != nil {
			return contentError(err)
		}
		view := s.viewSetPlan(inst.ID(), in.Mode, p)
		view.DryRun, view.Confirm = true, sealSet(in.Mode, p)
		s.writeJSON(w, http.StatusOK, view)
		return nil
	}
	var plan content.SetPlan
	var out content.Result
	// El nombre del conjunto es cosa de su dueño: en la auditoría va lo que cambió en el servidor.
	detail := in.Mode
	err = s.changeContent(w, r, setTask, &detail, func(ctx context.Context, place content.Place, p *task.Progress) (err error) {
		approve := func(now content.SetPlan) error { return checkSeal(in.Confirm, sealSet(in.Mode, now)) }
		plan, out, err = s.Library.Content.ApplySet(ctx, place, order, approve, p)
		if err == nil {
			detail = setDetail(in.Mode, plan, out)
		}
		return err
	})
	if err != nil {
		return err
	}
	view := s.viewSetPlan(inst.ID(), in.Mode, plan)
	for _, x := range out.Warnings {
		if !slices.Contains(view.Warnings, x) {
			view.Warnings = append(view.Warnings, x)
		}
	}
	view.RestartRequired = out.RestartRequired
	s.writeJSON(w, http.StatusOK, struct {
		setPlanView
		Installed []itemView `json:"installed"`
	}{view, s.viewItems(inst.ID(), out.Installed)})
	return nil
}

func setDetail(mode string, p content.SetPlan, out content.Result) string {
	parts := []string{mode}
	for _, x := range []struct {
		what string
		list []content.Item
	}{{"+", out.Installed}, {"-", p.Remove}} {
		if len(x.list) > 0 {
			parts = append(parts, x.what+" "+names(x.list))
		}
	}
	return strings.Join(parts, " ")
}
