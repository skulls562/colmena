package api

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

const (
	// contentTimeout acota un cambio de plugins o mods, con sus descargas.
	contentTimeout = 30 * time.Minute
)

var loaderPattern = regexp.MustCompile(`^[a-z]{2,20}$`)

// contentError da su código propio a los problemas que la interfaz trata de una forma especial.
func contentError(err error) error {
	var p *content.Problem
	if errors.As(err, &p) {
		ae := &apiError{Status: http.StatusConflict, Code: p.Code, Message: fault.Text(p)}
		if fe, ok := fault.As(p); ok {
			ae.MessageCode, ae.MessageParams = fe.Code, fe.Params
		}
		return ae
	}
	return err
}

type dependencyView struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Kind content.DepKind `json:"kind"`
}

func viewDependencies(list []content.Dependency) []dependencyView {
	out := []dependencyView{}
	for _, d := range list {
		out = append(out, dependencyView{d.ID, cmp.Or(d.Name, d.ID), d.Kind})
	}
	return out
}

type latestView struct {
	Version      string           `json:"version"`
	Dependencies []dependencyView `json:"dependencies"`
}

type projectView struct {
	ID         string       `json:"id"`
	Source     string       `json:"source"`
	Name       string       `json:"name"`
	Summary    string       `json:"summary"`
	Author     string       `json:"author"`
	URL        string       `json:"url"`
	Downloads  int64        `json:"downloads"`
	Kind       content.Kind `json:"kind"`
	Loaders    []string     `json:"loaders"`
	MCVersions []string     `json:"mc_versions"`
	Side       content.Side `json:"side"`
	// Icon es una ruta de Colmena, vacía si no tiene.
	Icon string `json:"icon"`
}

func (s *Server) viewProject(source string, p content.Project) projectView {
	return projectView{p.ID, source, p.Name, p.Summary, p.Author, p.URL, p.Downloads, p.Kind, append([]string{}, p.Loaders...), append([]string{}, p.MCVersions...), p.Side.Known(), s.storeIcon(source, p.ID)}
}

type hitView struct {
	projectView
	Latest latestView `json:"latest"`
}

type itemView struct {
	ID           string           `json:"id"`
	Source       string           `json:"source"`
	Name         string           `json:"name"`
	Kind         content.Kind     `json:"kind"`
	Version      string           `json:"version"`
	VersionID    string           `json:"version_id,omitempty"`
	File         string           `json:"file"`
	Size         int64            `json:"size"`
	Loaders      []string         `json:"loaders"`
	MCVersions   []string         `json:"mc_versions"`
	Side         content.Side     `json:"side"`
	Dependencies []dependencyView `json:"dependencies"`
	// UpdateTo y UpdateChannel dicen la versión nueva, si la hay, y lo probada que está.
	UpdateTo      string          `json:"update_to,omitempty"`
	UpdateChannel content.Channel `json:"update_channel,omitempty"`
	// Requested es false si se instaló solo porque otro lo necesita.
	Requested bool `json:"requested"`
	// Enabled es false si está desactivado: sigue en la carpeta, pero el servidor no lo carga.
	Enabled     bool      `json:"enabled"`
	Managed     bool      `json:"managed"`
	Missing     bool      `json:"missing"`
	InstalledBy string    `json:"installed_by"`
	InstalledAt time.Time `json:"installed_at"`
	// Icon es una ruta de Colmena, vacía si no tiene.
	Icon string `json:"icon"`
}

func (s *Server) viewItem(inst string, i content.Item) itemView {
	v := itemView{
		ID: i.ID, Source: i.Source, Name: i.Name, Kind: i.Kind, Version: i.Version, VersionID: i.VersionID, File: i.File, Size: i.Size,
		Loaders: append([]string{}, i.Loaders...), MCVersions: append([]string{}, i.MCVersions...), Side: i.Side.Known(),
		Dependencies: viewDependencies(i.Dependencies), Requested: i.Requested, Enabled: !i.Disabled(), Managed: i.Managed, Missing: i.Missing,
		InstalledBy: i.InstalledBy, InstalledAt: i.InstalledAt, Icon: s.itemIcon(inst, i),
	}
	if i.Update != nil {
		v.UpdateTo, v.UpdateChannel = i.Update.Number, i.Update.Channel
	}
	return v
}

func (s *Server) viewItems(inst string, list []content.Item) []itemView {
	out := []itemView{}
	for _, i := range list {
		out = append(out, s.viewItem(inst, i))
	}
	return out
}

type changeView struct {
	Installed       []itemView       `json:"installed"`
	Warnings        []string         `json:"warnings"`
	Optional        []dependencyView `json:"optional"`
	RestartRequired bool             `json:"restart_required"`
}

func (s *Server) viewChange(inst string, r content.Result) changeView {
	return changeView{s.viewItems(inst, r.Installed), append([]string{}, r.Warnings...), viewDependencies(r.Optional), r.RestartRequired}
}

func (s *Server) contentSources(w http.ResponseWriter, _ *http.Request) error {
	type view struct {
		ID        string         `json:"id"`
		Name      string         `json:"name"`
		Available bool           `json:"available"`
		NeedsKey  bool           `json:"needs_key"`
		KeySet    bool           `json:"key_set"`
		Kinds     []content.Kind `json:"kinds"`
	}
	views := []view{}
	for _, i := range s.Library.Content.Sources() {
		views = append(views, view{i.ID, i.Name, !i.NeedsKey || i.KeySet, i.NeedsKey, i.KeySet, i.Kinds})
	}
	s.writeJSON(w, http.StatusOK, views)
	return nil
}

// searchQuery lee los filtros comunes de las búsquedas.
func searchQuery(r *http.Request, kind content.Kind) (source string, q content.Query, err error) {
	get := r.URL.Query().Get
	q = content.Query{Kind: kind, Text: get("q"), MCVersion: get("mc_version")}
	if q.MCVersion != "" && !versions.IsRelease(q.MCVersion) {
		return "", q, badRequest("mc_version", "esa versión de Minecraft no es válida")
	}
	if loader := get("loader"); loader != "" {
		if !loaderPattern.MatchString(loader) {
			return "", q, badRequest("loader", "ese cargador no es válido")
		}
		q.Loaders = content.LoadersFor(loader)
	}
	if page := get("page"); page != "" {
		if q.Page, err = strconv.Atoi(page); err != nil {
			return "", q, badRequest("page", "la página debe ser un número")
		}
	}
	return cmp.Or(get("source"), modrinth.ID), q, nil
}

func (s *Server) searchContent(w http.ResponseWriter, r *http.Request) error {
	kind := content.Kind(cmp.Or(r.URL.Query().Get("kind"), string(content.Plugin)))
	if kind != content.Plugin && kind != content.Mod {
		return badRequest("kind", "kind debe ser plugin o mod")
	}
	source, q, err := searchQuery(r, kind)
	if err != nil {
		return err
	}
	if err := s.limitSources(w, r); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	found, err := s.Library.Content.Search(ctx, source, q)
	if err != nil {
		return contentError(err)
	}
	hits := []hitView{}
	for _, h := range found.Hits {
		hits = append(hits, hitView{s.viewProject(source, h.Project), latestView{h.Latest.Number, viewDependencies(h.Latest.Dependencies)}})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"hits": hits, "total": found.Total, "offline": found.Offline})
	return nil
}

func (s *Server) contentDetail(w http.ResponseWriter, r *http.Request) error {
	if err := s.limitSources(w, r); err != nil {
		return err
	}
	var t content.Target
	if id := r.URL.Query().Get("instance"); id != "" {
		inst, err := s.Manager.Get(id)
		if err != nil {
			return err
		}
		// Lo que se recomienda sale de sus archivos.
		if err := s.require(r, id, store.CapFiles); err != nil {
			return err
		}
		if t, err = content.TargetOf(inst.Dir()); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	source := r.PathValue("source")
	d, err := s.Library.Content.Detail(ctx, source, r.PathValue("content"), t)
	if err != nil {
		return contentError(err)
	}
	type version struct {
		ID           string           `json:"id"`
		Version      string           `json:"version"`
		Channel      content.Channel  `json:"channel"`
		PublishedAt  time.Time        `json:"published_at"`
		Loaders      []string         `json:"loaders"`
		MCVersions   []string         `json:"mc_versions"`
		Size         int64            `json:"size"`
		Dependencies []dependencyView `json:"dependencies"`
		// ManualURL es la página donde descargarla si su autor no deja que lo haga un programa.
		ManualURL string `json:"manual_url,omitempty"`
	}
	list := []version{}
	for _, v := range d.Versions {
		list = append(list, version{v.ID, v.Number, v.Channel, v.Published.UTC(), append([]string{}, v.Loaders...), append([]string{}, v.MCVersions...), v.File.Size, viewDependencies(v.Dependencies), v.Manual})
	}
	s.writeJSON(w, http.StatusOK, struct {
		projectView
		Versions []version `json:"versions"`
		// Recommended es la que se instalaría en la instancia, vacía si ninguna sirve.
		Recommended string `json:"recommended"`
	}{s.viewProject(source, d.Project), list, d.Pick})
	return nil
}

func (s *Server) listContent(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	items, undo, offline, err := s.Library.Content.List(r.Context(), inst.Dir(), r.URL.Query().Get("updates") != "false")
	if err != nil {
		return contentError(err)
	}
	left := []content.LeftOut{}
	if pack := content.PackOf(inst.Dir()); pack != nil {
		left = append(left, pack.LeftOut...)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": s.viewItems(inst.ID(), items), "undo": undo, "offline": offline, "left_out": left})
	return nil
}

func (s *Server) auditContent(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	list, err := s.Library.Content.Audit(r.Context(), inst.Dir())
	if err != nil {
		return contentError(err)
	}
	list, offline, err := s.withOutdated(r, inst.Dir(), list)
	if err != nil {
		return contentError(err)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"findings": list, "offline": offline})
	return nil
}

// patient quita los plazos de la conexión, pensados para respuestas cortas: aquí se espera a que
// termine un trabajo, que tiene los suyos.
func patient(w http.ResponseWriter, limit time.Duration) {
	rc, until := http.NewResponseController(w), time.Now().Add(limit)
	// Fallan solo si la conexión no admite plazos; entonces tampoco los tiene.
	_ = rc.SetReadDeadline(until)
	_ = rc.SetWriteDeadline(until)
}

// changeContent cambia los plugins o mods como una tarea de la instancia, para que se vea su
// avance y no coincida con una copia, y espera a que termine. Mientras tanto la instancia no se
// puede encender ni tocar. Si quien lo pidió se va, sigue hasta el final. detail puede cambiar en do.
func (s *Server) changeContent(w http.ResponseWriter, r *http.Request, action string, detail *string, do func(context.Context, content.Place, *task.Progress) error) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if inst.View().Install.Status != instance.InstallReady {
		return fault.Conflict("espera a que termine la instalación")
	}
	release, err := inst.Seize("se están cambiando sus plugins o mods")
	if err != nil {
		return err
	}
	user := currentUser(r).Username
	place := content.Place{Dir: inst.Dir(), Online: inst.Online(), User: user}
	patient(w, contentTimeout+time.Minute)
	t, err := s.Tasks.Start(task.Spec{Instance: inst.ID(), Kind: action, User: user, Network: true,
		Run: func(ctx context.Context, p *task.Progress) error {
			ctx, cancel := context.WithTimeout(ctx, contentTimeout)
			defer cancel()
			return do(ctx, place, p)
		},
		After: func(error) { release() }})
	if err != nil {
		release()
		return err
	}
	err = s.Tasks.Wait(context.WithoutCancel(r.Context()), inst.ID(), t.ID)
	if errors.Is(err, context.Canceled) {
		err = fault.Conflict("se canceló; no se cambió nada")
	}
	s.record(r, user, action, inst.ID(), shorten(*detail), err)
	return contentError(err)
}

func names(list []content.Item) string {
	var out []string
	for _, i := range list {
		out = append(out, strings.TrimSpace(i.Name+" "+i.Version))
	}
	return strings.Join(out, ", ")
}

func (s *Server) installContent(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Source    string `json:"source"`
		ContentID string `json:"content_id"`
		VersionID string `json:"version_id"`
		Force     bool   `json:"force"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	var out content.Result
	detail := in.Source + " " + in.ContentID
	err := s.changeContent(w, r, "content.install", &detail, func(ctx context.Context, place content.Place, p *task.Progress) (err error) {
		out, err = s.Library.Content.Install(ctx, place, content.Install{Source: in.Source, ID: in.ContentID, VersionID: in.VersionID, Force: in.Force}, p)
		if err == nil {
			detail = names(out.Installed)
		}
		return err
	})
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusCreated, s.viewChange(r.PathValue("id"), out))
	return nil
}

func (s *Server) uploadContent(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query()
	options := content.UploadOptions{Force: query.Get("force") == "true", Replace: query.Get("replace") == "true"}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	// Se recibe antes de reservar la instancia: un envío lento no la bloquea.
	up, err := s.Library.Content.Upload(inst.Dir())
	if err != nil {
		return contentError(err)
	}
	defer up.Close()
	if err := s.eachPart(w, r, s.MaxUpload, func(name string, part io.Reader) error { return up.Add(r.Context(), name, part) }); err != nil {
		return err
	}
	var out content.Result
	detail := ""
	err = s.changeContent(w, r, "content.upload", &detail, func(ctx context.Context, place content.Place, _ *task.Progress) (err error) {
		out, err = up.Commit(ctx, place, options)
		detail = names(out.Installed)
		return err
	})
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusCreated, s.viewChange(r.PathValue("id"), out))
	return nil
}

// eachPart recorre los archivos de un formulario, en el campo «file».
func (s *Server) eachPart(w http.ResponseWriter, r *http.Request, limit int64, do func(name string, part io.Reader) error) error {
	r.Body = &steadyReader{ReadCloser: http.MaxBytesReader(w, r.Body, limit), rc: http.NewResponseController(w)}
	form, err := r.MultipartReader()
	if err != nil {
		discardRemaining(w, r.Body)
		return &apiError{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "envía los archivos como multipart/form-data", MessageCode: "api.multipart_required"}
	}
	for n := 0; ; n++ {
		part, err := form.NextPart()
		if errors.Is(err, io.EOF) && n > 0 {
			patient(w, contentTimeout) // lo que queda ya no depende del cliente
			return nil
		}
		if err != nil {
			return s.uploadError(err)
		}
		if part.FormName() != "file" || part.FileName() == "" {
			discardRemaining(w, r.Body)
			return badRequest("file", "cada parte debe ser un archivo en el campo «file»")
		}
		if err := do(part.FileName(), part); err != nil {
			var tooLarge *http.MaxBytesError
			if !errors.As(err, &tooLarge) && r.Context().Err() == nil {
				discardRemaining(w, r.Body)
			}
			return s.uploadError(err)
		}
	}
}

// discardRemaining drena lo que quede de un cuerpo ya acotado por MaxBytesReader.
func discardRemaining(w http.ResponseWriter, body io.Reader) {
	if _, err := io.Copy(io.Discard, body); err != nil {
		w.Header().Set("Connection", "close")
	}
}

func (s *Server) removeContent(w http.ResponseWriter, r *http.Request) error {
	id, query := r.PathValue("content"), r.URL.Query()
	detail := id
	err := s.changeContent(w, r, "content.remove", &detail, func(ctx context.Context, place content.Place, _ *task.Progress) error {
		gone, err := s.Library.Content.Remove(ctx, place, query.Get("source"), id, query.Get("force") == "true")
		if err == nil {
			detail = names([]content.Item{gone})
		}
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// toggleContent activa o desactiva plugins o mods sin borrarlos.
func (s *Server) toggleContent(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Items   []content.Ref `json:"items"`
		Enabled *bool         `json:"enabled"`
		Force   bool          `json:"force"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Enabled == nil {
		return badRequest("enabled", "es obligatorio: true para activar, false para desactivar")
	}
	var ids []string
	for _, i := range in.Items {
		ids = append(ids, i.ID)
	}
	action, detail := "content.disable", strings.Join(ids, ", ")
	if *in.Enabled {
		action = "content.enable"
	}
	var out content.Toggled
	err := s.changeContent(w, r, action, &detail, func(ctx context.Context, place content.Place, _ *task.Progress) (err error) {
		out, err = s.Library.Content.Toggle(ctx, place, in.Items, *in.Enabled, in.Force)
		if err == nil && len(out.Changed) > 0 {
			detail = names(out.Changed)
		}
		return err
	})
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"changed": s.viewItems(r.PathValue("id"), out.Changed), "warnings": append([]string{}, out.Warnings...)})
	return nil
}

func (s *Server) updateContent(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		IDs     []string `json:"ids"`
		DryRun  bool     `json:"dry_run"`
		Confirm string   `json:"confirm"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.updateItems(w, r, in.IDs, in.DryRun, in.Confirm)
}

func (s *Server) updateAllContent(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		DryRun  bool   `json:"dry_run"`
		Confirm string `json:"confirm"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.updateItems(w, r, nil, in.DryRun, in.Confirm)
}

type updateView struct {
	ID      string          `json:"id"`
	Source  string          `json:"source"`
	Name    string          `json:"name"`
	From    string          `json:"from"`
	To      string          `json:"to"`
	Channel content.Channel `json:"channel"`
}

// updateItems enseña (dry) o aplica una actualización de plugins o mods. confirm es el sello de la
// vista previa: si llega, se aplica solo si el plan de ahora es el mismo; vacío no se comprueba.
func (s *Server) updateItems(w http.ResponseWriter, r *http.Request, ids []string, dry bool, confirm string) error {
	var out content.UpdateResult
	var err error
	if err := s.limitSources(w, r); err != nil {
		return err
	}
	if !dry && confirm != "" {
		if err := s.confirmUpdate(w, r, ids, confirm); err != nil {
			return err
		}
	}
	if dry { // solo mira: no hace falta reservar la instancia
		inst, _, merr := s.minecraft(r)
		if merr != nil {
			return merr
		}
		patient(w, contentTimeout)
		out, err = s.Library.Content.Update(r.Context(), content.Place{Dir: inst.Dir()}, ids, true, nil)
	} else {
		detail := strings.Join(ids, ", ")
		err = s.changeContent(w, r, "content.update", &detail, func(ctx context.Context, place content.Place, p *task.Progress) (err error) {
			out, err = s.Library.Content.Update(ctx, place, ids, false, p)
			if err == nil {
				detail = names(out.Installed)
			}
			return err
		})
	}
	if err != nil {
		return contentError(err)
	}
	type skipped struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
	}
	view := struct {
		changeView
		DryRun  bool         `json:"dry_run"`
		Updates []updateView `json:"updates"`
		Skipped []skipped    `json:"skipped"`
		// Adds son dependencias nuevas que traen las actualizaciones.
		Adds []string `json:"adds"`
		// Confirm es el sello del plan, para aplicarlo después; solo en la vista previa.
		Confirm string `json:"confirm,omitempty"`
	}{s.viewChange(r.PathValue("id"), out.Result), dry, []updateView{}, []skipped{}, append([]string{}, out.Adds...), ""}
	if dry {
		view.Confirm = sealUpdates(out)
	}
	for _, u := range out.Updates {
		view.Updates = append(view.Updates, updateView{u.Item.ID, u.Item.Source, u.Item.Name, u.Item.Version, u.To.Number, u.To.Channel})
	}
	for _, x := range out.Skipped {
		view.Skipped = append(view.Skipped, skipped(x))
	}
	s.writeJSON(w, http.StatusOK, view)
	return nil
}

// confirmUpdate recalcula el plan y lo compara con el sello que vio el cliente. Un sello que ya no
// vale se anota en la auditoría, porque es un cambio que no se aplicó.
func (s *Server) confirmUpdate(w http.ResponseWriter, r *http.Request, ids []string, confirm string) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	patient(w, contentTimeout)
	now, err := s.Library.Content.Update(r.Context(), content.Place{Dir: inst.Dir()}, ids, true, nil)
	if err != nil {
		return contentError(err)
	}
	if err := checkSeal(confirm, sealUpdates(now)); err != nil {
		s.audited(r, "content.update", inst.ID(), shorten(strings.Join(ids, ", ")), err)
		return err
	}
	return nil
}

func (s *Server) rollbackContent(w http.ResponseWriter, r *http.Request) error {
	var undone content.Undo
	detail := ""
	err := s.changeContent(w, r, "content.rollback", &detail, func(ctx context.Context, place content.Place, _ *task.Progress) (err error) {
		undone, err = s.Library.Content.Rollback(ctx, place)
		if err == nil {
			detail = undone.Action + ": " + strings.Join(undone.Names, ", ")
		}
		return err
	})
	if err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	items, undo, _, err := s.Library.Content.List(r.Context(), inst.Dir(), false)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"undone": undone, "items": s.viewItems(inst.ID(), items), "undo": undo})
	return nil
}

func (s *Server) getCurseForge(w http.ResponseWriter, _ *http.Request) error {
	s.writeJSON(w, http.StatusOK, map[string]bool{"key_set": s.Library.CurseForgeKeySet()})
	return nil
}

func (s *Server) putCurseForge(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Key *string `json:"key"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Key == nil {
		return badRequest("key", "es obligatoria; vacía borra la guardada")
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	key := strings.TrimSpace(*in.Key)
	verified, err := s.Library.SetCurseForgeKey(ctx, key)
	what := "clave guardada"
	if key == "" {
		what = "clave borrada"
	}
	s.audited(r, "settings.curseforge", "", what, err) // la clave no se anota en ninguna parte
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"key_set": key != "", "verified": verified})
	return nil
}
