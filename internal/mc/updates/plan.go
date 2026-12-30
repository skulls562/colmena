package updates

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/modpack"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/task"
)

// Request es un cambio pedido.
type Request struct {
	Kind Kind
	// IDs son los plugins o mods que actualizar; vacío, todos.
	IDs []string
	// MCVersion y Loader son para Server. MCVersion vacía deja la que hay y solo actualiza la compilación.
	MCVersion, Loader string
	// RemoveStuck quita lo que no tenga versión para el servidor nuevo, en vez de dejarlo.
	RemoveStuck bool
	// Token es de un modpack ya visto; si no, Source, ID y Version dicen cuál. Owner es la cuenta que lo pide.
	Owner, Token, Source, ID, Version string
}

// Plan es un cambio listo para hacerse.
type Plan struct {
	Preview
	// Apply hace el cambio con la instancia reservada, apagada y ya copiada. Lo que devuelve sustituye a
	// Changes: es lo que cambió de verdad.
	Apply func(ctx context.Context, w *Work) ([]Change, error)
	// Partial indica que si Apply falla la instancia puede quedar a medias: entonces se vuelve siempre a la
	// copia. Si es false, un fallo no cambió nada.
	Partial bool
	// Close suelta lo que el plan tenga reservado. Puede ser nil.
	Close func()
}

// Finish suelta el plan.
func (p *Plan) Finish() {
	if p.Close != nil {
		p.Close()
	}
}

// Work es lo que tiene Apply para trabajar.
type Work struct {
	Inst     *instance.Instance
	Place    content.Place
	Progress *task.Progress
	engine   *Engine
}

// InstallServer cambia la versión del servidor y espera a que se instale. loader vacío deja que se elija.
func (w *Work) InstallServer(ctx context.Context, mc, loader string) error {
	vars := map[string]any{"mc_version": mc, "loader_version": nil}
	if loader != "" {
		vars["loader_version"] = loader
	}
	if _, err := w.engine.Manager.Update(ctx, w.Inst.ID(), instance.Input{Variables: vars}); err != nil {
		return err
	}
	if err := w.Inst.InstallHeld(ctx, func(step string) { w.Progress.Step(step, 0) }); err != nil {
		if _, known := fault.As(err); known || ctx.Err() != nil {
			return err
		}
		return fault.Conflict("no se pudo instalar el servidor: %s", w.Inst.Redact(err.Error()))
	}
	return nil
}

// Preview dice qué haría un cambio, sin hacer nada.
func (e *Engine) Preview(ctx context.Context, inst *instance.Instance, r Request) (Preview, error) {
	p, err := e.Plan(ctx, inst, r)
	if err != nil {
		return Preview{}, err
	}
	defer p.Finish()
	return e.Complete(inst, p).Preview, nil
}

// Plan prepara un cambio. Hay que llamar a Run o a Finish.
func (e *Engine) Plan(ctx context.Context, inst *instance.Instance, r Request) (*Plan, error) {
	if inst.View().Install.Status != instance.InstallReady {
		return nil, fault.Conflict("espera a que termine la instalación")
	}
	switch r.Kind {
	case Content:
		return e.planContent(ctx, inst, r)
	case Server:
		return e.planServer(ctx, inst, r)
	case Modpack:
		return e.planModpack(ctx, inst, r)
	}
	return nil, fault.Invalid("kind", "debe ser content, server o modpack")
}

// Complete añade los riesgos que tienen todos los cambios y calcula si se puede hacer.
func (e *Engine) Complete(inst *instance.Instance, p *Plan) *Plan {
	out := *p
	out.Changes, out.Notes = append([]Change{}, p.Changes...), append([]string{}, p.Notes...)
	out.NoteCodes = slices.Clone(p.NoteCodes)
	out.Risks = append([]Risk{}, p.Risks...)
	v := inst.View()
	players := len(v.Players)
	if v.Metrics != nil {
		players = max(players, v.Metrics.Players)
	}
	switch {
	case players > 0:
		out.Risks = append(out.Risks, Risk{ID: "players_online", Level: Confirm, Title: "Hay gente jugando",
			Detail: fmt.Sprintf("Hay %d dentro y el servidor se apaga mientras dura el cambio. Avísales antes.", players), Items: slices.Clone(v.Players),
			Params: map[string]string{"n": strconv.Itoa(players)}})
	case inst.Online():
		out.Risks = append(out.Risks, Risk{ID: "restart", Level: Info, Title: "El servidor se apagará unos minutos", Detail: "Al terminar se queda encendido, como estaba."})
	}
	for i := range out.Risks {
		out.Risks[i].Items = append([]string{}, out.Risks[i].Items[:min(len(out.Risks[i].Items), maxItems)]...)
		out.Blocked = out.Blocked || out.Risks[i].Level == Blocked
	}
	return &out
}

// ---- plugins y mods ----

func (e *Engine) planContent(ctx context.Context, inst *instance.Instance, r Request) (*Plan, error) {
	out, err := e.Content.Update(ctx, content.Place{Dir: inst.Dir()}, r.IDs, true, nil)
	if err != nil {
		return nil, err
	}
	notes, noteCodes := skipped(out)
	p := &Plan{Preview: Preview{
		Kind: Content, Title: "Actualizar " + count(len(out.Updates), "plugin o mod", "plugins o mods"),
		TitleCode: "content.many", TitleParams: map[string]string{"n": strconv.Itoa(len(out.Updates))},
		Changes: contentChanges(out), Notes: notes, NoteCodes: noteCodes,
	}}
	if len(out.Updates) == 1 {
		p.Title = "Actualizar " + out.Updates[0].Item.Name + " a " + out.Updates[0].To.Number
		p.TitleCode = "content.one"
		p.TitleParams = map[string]string{"name": out.Updates[0].Item.Name, "to": out.Updates[0].To.Number}
	}
	p.Apply = func(ctx context.Context, w *Work) ([]Change, error) {
		done, err := e.Content.Update(ctx, w.Place, r.IDs, false, w.Progress)
		return contentChanges(done), err
	}
	return p, nil
}

func contentChanges(r content.UpdateResult) []Change {
	out := []Change{}
	for _, u := range r.Updates {
		out = append(out, Change{Action: ActionUpdate, Name: u.Item.Name, From: u.Item.Version, To: u.To.Number})
	}
	for _, name := range r.Adds {
		out = append(out, Change{Action: ActionAdd, Name: name, Detail: "lo necesita otro"})
	}
	return out
}

func skipped(r content.UpdateResult) ([]string, []NoteCode) {
	var out []string
	var codes []NoteCode
	for _, s := range r.Skipped {
		out = append(out, "«"+s.Name+"» se queda como está: "+s.Reason)
		codes = append(codes, NoteCode{Code: "note.skipped", Params: map[string]string{"name": s.Name, "reason": s.Reason}})
	}
	return out, codes
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func itemNames(list []content.Item) []string {
	var out []string
	for _, i := range list {
		out = append(out, strings.TrimSpace(i.Name+" "+i.Version))
	}
	return out
}

// ---- servidor ----

func (e *Engine) planServer(ctx context.Context, inst *instance.Instance, r Request) (*Plan, error) {
	have, err := server.Installation(inst.Dir())
	if err != nil {
		return nil, fault.Conflict("%v", err)
	}
	if chosen := inst.View().Variables["software"]; chosen != have.Software {
		return nil, fault.Conflict("en los ajustes está elegido otro software que el instalado; vuelve a instalar el servidor antes")
	}
	rel, err := e.Releases.ResolveBuild(ctx, have.Software, cmp.Or(r.MCVersion, have.MCVersion), r.Loader)
	if err != nil {
		return nil, err
	}
	sw, _ := versions.Find(have.Software)
	p := &Plan{Partial: true, Preview: Preview{
		Kind: Server, Title: "Pasar a " + sw.Name + " " + rel.MCVersion,
		TitleCode: "server.version", TitleParams: map[string]string{"software": sw.Name, "mc": rel.MCVersion},
		Risks: ServerRisks(inst.Dir(), have, rel),
	}}
	if rel.MCVersion == have.MCVersion && rel.Build == have.Build {
		p.AddNote("El servidor ya está en "+sw.Name+" "+Label(have.MCVersion, have.Build)+".", "note.already_on", map[string]string{"software": sw.Name, "version": Label(have.MCVersion, have.Build)})
		return p, nil
	}
	p.Changes = append(p.Changes, Change{Action: ActionUpdate, Name: sw.Name, From: Label(have.MCVersion, have.Build), To: Label(rel.MCVersion, rel.Build)})
	if rel.JavaMajor != have.JavaMajor {
		p.AddNote(fmt.Sprintf("Pasa de Java %d a Java %d; Colmena lo descarga si falta.", have.JavaMajor, rel.JavaMajor), "note.java_change", map[string]string{"from": strconv.Itoa(have.JavaMajor), "to": strconv.Itoa(rel.JavaMajor)})
	}
	stuck, err := e.contentFor(ctx, inst.Dir(), have, rel, r.RemoveStuck, p)
	if err != nil {
		return nil, err
	}
	moves := rel.MCVersion != have.MCVersion && sw.Kind != versions.KindVanilla
	p.Apply = func(ctx context.Context, w *Work) ([]Change, error) {
		done := []Change{p.Changes[0]}
		loader := ""
		if sw.Loader != "" { // la que se enseñó, aunque mientras tanto salga otra
			loader = rel.Build
		}
		if err := w.InstallServer(ctx, rel.MCVersion, loader); err != nil {
			return done, err
		}
		if !moves {
			return done, nil
		}
		gone, err := e.Content.RemoveMany(ctx, w.Place, func(i content.Item) bool { return slices.Contains(stuck, i.File) })
		if err != nil {
			return done, err
		}
		for _, i := range gone {
			done = append(done, Change{Action: ActionRemove, Name: i.Name, From: i.Version})
		}
		out, err := e.Content.Update(ctx, w.Place, nil, false, w.Progress)
		return append(done, contentChanges(out)...), err
	}
	return p, nil
}

// Label escribe una versión del servidor con su compilación.
func Label(mc, build string) string { return mc + " (" + build + ")" }

// ServerRisks son los de cambiar la versión del servidor.
func ServerRisks(dir string, have server.Installed, rel versions.Release) []Risk {
	world := server.HasWorld(dir)
	switch order := versions.Compare(rel.MCVersion, have.MCVersion); {
	case order < 0 && world:
		return []Risk{{ID: "world_downgrade", Level: Blocked, Title: "El mundo es de una versión más nueva",
			Detail: fmt.Sprintf("Ya se usó con Minecraft %s y abrirlo con %s lo estropearía. Restaura una copia de antes o crea otro servidor con un mundo nuevo.", have.MCVersion, rel.MCVersion),
			Params: map[string]string{"have": have.MCVersion, "to": rel.MCVersion}}}
	case order > 0 && world:
		return []Risk{{ID: "world_upgrade", Level: Confirm, Title: "El mundo se convierte a la versión nueva",
			Detail: fmt.Sprintf("Al abrirlo con Minecraft %s ya no se puede volver a %s, salvo con la copia que se hace antes. Tus jugadores tendrán que usar la %s.", rel.MCVersion, have.MCVersion, rel.MCVersion),
			Params: map[string]string{"have": have.MCVersion, "to": rel.MCVersion}}}
	case order == 0 && versions.Compare(rel.Build, have.Build) < 0:
		return []Risk{{ID: "older_build", Level: Confirm, Title: "Es una versión anterior a la que tienes",
			Detail: fmt.Sprintf("Pasas de %s a %s: algún plugin o mod puede pedir la que tienes ahora.", have.Build, rel.Build),
			Params: map[string]string{"have": have.Build, "to": rel.Build}}}
	}
	return nil
}

// contentFor añade al plan lo que pasa con los plugins o mods al cambiar de versión de Minecraft. Devuelve los
// archivos que se quitan.
func (e *Engine) contentFor(ctx context.Context, dir string, have server.Installed, rel versions.Release, remove bool, p *Plan) ([]string, error) {
	sw, _ := versions.Find(have.Software)
	if rel.MCVersion == have.MCVersion || sw.Kind == versions.KindVanilla || p.blocked() {
		return nil, nil
	}
	t, err := content.TargetFor(have.Software, rel.MCVersion)
	if err != nil {
		return nil, err
	}
	out, err := e.Content.Prospect(ctx, dir, t)
	if err != nil {
		return nil, err
	}
	p.Changes = append(p.Changes, contentChanges(out.UpdateResult)...)
	if pack := content.PackOf(dir); pack != nil {
		p.Risks = append(p.Risks, Risk{ID: "modpack_drift", Level: Confirm, Title: "Este servidor sale de un modpack",
			Detail: "Cambiar la versión a mano lo separa de «" + pack.Name + "»: sus mods y su configuración son para la de antes. Lo normal es instalar la versión nueva del modpack.",
			Params: map[string]string{"pack": pack.Name}})
	}
	if len(out.Unknown) > 0 {
		p.Risks = append(p.Risks, Risk{ID: "content_unknown", Level: Info, Title: "No se sabe si todo sirve", Items: itemNames(out.Unknown),
			Detail: "Se copiaron a mano o venían dentro de un modpack, así que Colmena no puede buscarles versión nueva."})
	}
	if len(out.Stuck) == 0 {
		return nil, nil
	}
	if !remove {
		detail := "No dicen que funcionen con Minecraft " + rel.MCVersion + ". Se quedan como están: puede que carguen, o que den errores."
		if t.Kind == content.Mod {
			detail = "No tienen versión para Minecraft " + rel.MCVersion + " y se quedan como están. Con mods, lo normal es que el servidor no arranque: puedes esperar o quitarlos."
		}
		p.Risks = append(p.Risks, Risk{ID: "content_without_version", Level: Confirm, Title: count(len(out.Stuck), "plugin o mod no tiene", "plugins o mods no tienen") + " versión nueva", Detail: detail, Items: itemNames(out.Stuck),
			Params: map[string]string{"n": strconv.Itoa(len(out.Stuck)), "mc": rel.MCVersion, "kind": string(t.Kind)}})
		return nil, nil
	}
	var files []string
	for _, i := range out.Stuck {
		files = append(files, i.File)
		p.Changes = append(p.Changes, Change{Action: ActionRemove, Name: i.Name, From: i.Version, Detail: "sin versión para " + rel.MCVersion})
	}
	p.Risks = append(p.Risks, Risk{ID: "content_removed", Level: Confirm, Title: "Se quita lo que no tiene versión nueva", Items: itemNames(out.Stuck),
		Detail: "Su configuración se queda. Lo que hayan puesto en el mundo, como bloques u objetos de mods, puede desaparecer."})
	return files, nil
}

func (p *Plan) blocked() bool {
	return slices.ContainsFunc(p.Risks, func(r Risk) bool { return r.Level == Blocked })
}

// ---- modpack encima ----

func (e *Engine) planModpack(ctx context.Context, inst *instance.Instance, r Request) (*Plan, error) {
	have, err := server.Installation(inst.Dir())
	if err != nil {
		return nil, fault.Conflict("%v", err)
	}
	look, err := e.pack(ctx, r)
	if err != nil {
		return nil, err
	}
	pack, err := e.Modpacks.Prepare(r.Owner, look.Token, modpack.Choice{Software: have.Software, MCVersion: cmp.Or(r.MCVersion, have.MCVersion), Loader: r.Loader})
	if err != nil {
		return nil, err
	}
	p, err := e.packPlan(ctx, inst, have, look, pack)
	if err != nil {
		pack.Close()
	}
	return p, err
}

func (e *Engine) pack(ctx context.Context, r Request) (modpack.Preview, error) {
	if r.Token != "" {
		return e.Modpacks.Look(r.Owner, r.Token)
	}
	return e.Modpacks.Fetch(ctx, r.Owner, cmp.Or(r.Source, modrinth.ID), r.ID, r.Version)
}

func (e *Engine) packPlan(ctx context.Context, inst *instance.Instance, have server.Installed, look modpack.Preview, pack *modpack.Plan) (*Plan, error) {
	if pack.Software != have.Software {
		mine, _ := versions.Find(have.Software)
		theirs, _ := versions.Find(pack.Software)
		return nil, fault.Conflict("«%s» es para %s y este servidor es %s: crea un servidor nuevo con el modpack", look.Name, theirs.Name, mine.Name)
	}
	rel, err := e.Releases.ResolveBuild(ctx, pack.Software, pack.MCVersion, pack.Loader)
	if err != nil {
		return nil, err
	}
	items, _, _, err := e.Content.List(ctx, inst.Dir(), false)
	if err != nil {
		return nil, err
	}
	sw, _ := versions.Find(have.Software)
	p := &Plan{Partial: true, Close: pack.Close, Preview: Preview{
		Kind: Modpack, Title: strings.TrimSpace("Instalar " + look.Name + " " + look.Version),
		TitleCode: "modpack.install", TitleParams: map[string]string{"name": look.Name, "version": look.Version},
		Token: look.Token, Risks: ServerRisks(inst.Dir(), have, rel),
	}}
	serverMoves := rel.MCVersion != have.MCVersion || rel.Build != have.Build
	if serverMoves {
		p.Changes = append(p.Changes, Change{Action: ActionUpdate, Name: sw.Name, From: Label(have.MCVersion, have.Build), To: Label(rel.MCVersion, rel.Build)})
	}
	before := ""
	if old := content.PackOf(inst.Dir()); old != nil {
		before = strings.TrimSpace(old.Name + " " + old.Version)
	}
	added := Change{Action: ActionAdd, Name: look.Name, From: before, To: look.Version, Detail: count(look.Files, "archivo", "archivos")}
	p.Changes = append(p.Changes, added)
	if len(items) > 0 {
		p.Risks = append(p.Risks, Risk{ID: "mods_replaced", Level: Confirm, Title: "Los mods de ahora se cambian por los del modpack", Items: itemNames(items),
			Detail: "Se quitan todos los que hay, también los que añadiste tú; el modpack pone los suyos. Si alguno te hace falta, vuelve a instalarlo después. Lo que hubieran puesto en el mundo puede desaparecer."})
	}
	p.Risks = append(p.Risks, Risk{ID: "config_replaced", Level: Info, Title: "La configuración del modpack manda", Detail: "Los archivos de configuración que traiga reemplazan a los tuyos del mismo nombre."})
	if look.ClientOnly > 0 {
		names := []string{}
		for _, m := range look.Mods {
			if m.Group == content.ClientSide {
				names = append(names, m.Name)
			}
		}
		p.Risks = append(p.Risks, Risk{ID: "client_left_out", Level: Info, Title: "Los mods que son solo de cliente no se instalan", Items: names,
			Detail: "En un servidor no hacen nada o lo hacen caer. Al descargar los demás puede aparecer alguno más; la lista final queda en Plugins y mods → Revisión."})
	}
	for _, w := range look.Warnings {
		p.AddNote(w, "", nil)
	}
	if len(look.Scripts) > 0 {
		p.AddNote("Trae programas o guiones: no se instalan.", "note.scripts_skipped", nil)
	}
	for _, m := range look.Manual {
		p.AddNote("«"+m.Name+"» hay que descargarlo a mano: su autor no deja que lo haga un programa.", "note.manual_download", map[string]string{"name": m.Name})
	}
	p.Apply = func(ctx context.Context, w *Work) ([]Change, error) {
		done := []Change{}
		if serverMoves {
			if err := w.InstallServer(ctx, rel.MCVersion, rel.Build); err != nil {
				return done, err
			}
			done = append(done, p.Changes[0])
		}
		gone, err := e.Content.RemoveMany(ctx, w.Place, func(content.Item) bool { return true })
		if err != nil {
			return done, err
		}
		for _, i := range gone {
			done = append(done, Change{Action: ActionRemove, Name: i.Name, From: i.Version})
		}
		if _, err := pack.Install(ctx, w.Place, w.Progress); err != nil {
			return done, err
		}
		return append(done, added), nil
	}
	return p, nil
}
