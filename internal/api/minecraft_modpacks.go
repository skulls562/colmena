package api

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/mc/modpack"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
)

const (
	installPoll = 250 * time.Millisecond
	minecraftID = "minecraft-java"
	// maxPackName recorta el nombre de un pack para usarlo como nombre de la instancia.
	maxPackName = 60
)

func (s *Server) searchModpacks(w http.ResponseWriter, r *http.Request) error {
	type view struct {
		ID        string `json:"id"`
		Source    string `json:"source"`
		Name      string `json:"name"`
		Summary   string `json:"summary"`
		Author    string `json:"author"`
		URL       string `json:"url"`
		Downloads int64  `json:"downloads"`
		Loader    string `json:"loader"`
		MCVersion string `json:"mc_version"`
		Version   string `json:"version"`
		// Mods es cuántos proyectos dice llevar: aproximado, y 0 si no lo dice.
		Mods int `json:"mods"`
	}
	source, q, err := searchQuery(r, content.Modpack)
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
	last := func(preferred, other []string) string {
		if len(preferred) == 0 {
			preferred = other
		}
		if len(preferred) == 0 {
			return ""
		}
		return preferred[len(preferred)-1]
	}
	hits := []view{}
	for _, h := range found.Hits {
		hits = append(hits, view{
			h.ID, source, h.Name, h.Summary, h.Author, h.URL, h.Downloads, last(h.Latest.Loaders, h.Loaders),
			last(h.Latest.MCVersions, h.MCVersions), h.Latest.Number, len(h.Latest.Dependencies) + h.Latest.Embedded,
		})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"hits": hits, "total": found.Total, "offline": found.Offline})
	return nil
}

// packModView es un mod de un pack y de qué lado es; los del grupo client no se instalan.
type packModView struct {
	Name  string        `json:"name"`
	File  string        `json:"file"`
	Group content.Group `json:"group"`
	// Why es por qué se toma por solo de cliente o por qué se queda aunque lo parezca, y By, quién lo necesita.
	Why string   `json:"why,omitempty"`
	By  []string `json:"by,omitempty"`
}

type packView struct {
	Token      string               `json:"token"`
	Format     string               `json:"format"`
	Name       string               `json:"name"`
	Version    string               `json:"version"`
	Software   string               `json:"software"`
	MCVersion  string               `json:"mc_version"`
	Loader     string               `json:"loader_version"`
	Files      int                  `json:"files"`
	Size       int64                `json:"size"`
	ClientOnly int                  `json:"client_only"`
	Scripts    []modpack.Script     `json:"scripts"`
	Ignored    []string             `json:"ignored"`
	Manual     []content.ManualFile `json:"manual"`
	Warnings   []string             `json:"warnings"`
	Mods       []packModView        `json:"mods"`
	// ServerPack indica que se instala el paquete para servidores que publica su autor.
	ServerPack bool `json:"server_pack"`
	// RecommendedRAM es la memoria sugerida en este equipo.
	RecommendedRAM int `json:"recommended_ram_mb"`
	// Confirm es el sello del pack: devolverlo al instalar comprueba que es el mismo que se vio.
	Confirm string `json:"confirm"`
	// Fit dice si el pack correrá bien, justo o no en este equipo.
	Fit packFit `json:"fit"`
}

func viewPack(p modpack.Preview) packView {
	mods := make([]packModView, len(p.Mods))
	for i, m := range p.Mods {
		mods[i] = packModView{m.Name, path.Base(m.File), m.Group, m.Why, m.By}
	}
	return packView{
		p.Token, p.Format, p.Name, p.Version, p.Software, p.MCVersion, p.Loader, p.Files, p.Size, p.ClientOnly, p.Scripts, p.Ignored, p.Manual, p.Warnings, mods, p.ServerPack,
		java.Suggest(true, isolate.TotalRAMMB()), p.Seal, packFit{},
	}
}

func (s *Server) previewModpack(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Source    string `json:"source"`
		ID        string `json:"id"`
		VersionID string `json:"version_id"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.limitSources(w, r); err != nil {
		return err
	}
	patient(w, contentTimeout)
	p, err := s.Library.Modpacks.Fetch(r.Context(), currentUser(r).ID, cmp.Or(in.Source, modrinth.ID), in.ID, in.VersionID)
	if err != nil {
		return contentError(err)
	}
	s.writeJSON(w, http.StatusOK, s.packView(currentUser(r), p))
	return nil
}

func (s *Server) uploadModpack(w http.ResponseWriter, r *http.Request) error {
	var out modpack.Preview
	count := 0
	err := s.eachPart(w, r, min(s.MaxUpload, modpack.MaxPack+maxBody), func(_ string, part io.Reader) (err error) {
		if count++; count > 1 {
			return badRequest("file", "envía un solo modpack")
		}
		out, err = s.Library.Modpacks.Receive(r.Context(), currentUser(r).ID, part)
		return err
	})
	s.record(r, currentUser(r).Username, "modpack.upload", "", shorten(out.Name+" "+out.Version), err)
	if err != nil {
		return contentError(err)
	}
	s.writeJSON(w, http.StatusCreated, s.packView(currentUser(r), out))
	return nil
}

type modpackInput struct {
	// Token es de un pack ya visto; sin él, Source, ID y VersionID dicen cuál descargar.
	Token     string `json:"token"`
	Source    string `json:"source"`
	ID        string `json:"id"`
	VersionID string `json:"version_id"`

	Software      string   `json:"software"`
	MCVersion     string   `json:"mc_version"`
	LoaderVersion string   `json:"loader_version"`
	KeepScripts   []string `json:"keep_scripts"`
	// Confirm es el sello que dio la vista previa; si llega, se instala solo si el pack sigue siendo ese.
	Confirm string `json:"confirm"`

	// Lo demás es como en POST /api/instances.
	Name      *string           `json:"name"`
	Variables map[string]any    `json:"variables"`
	Ports     map[string]int    `json:"ports"`
	Limits    *template.Limits  `json:"limits"`
	Restart   *template.Restart `json:"restart"`
	Autostart *bool             `json:"autostart"`
	Tags      *[]string         `json:"tags"`
	Timezone  *string           `json:"timezone"`
	Dir       *string           `json:"dir"`
}

// installModpack crea una instancia con el servidor que pide un pack y, cuando está lista, pone el
// pack. Responde en cuanto la instancia existe; lo demás es una tarea suya.
func (s *Server) installModpack(w http.ResponseWriter, r *http.Request) error {
	var in modpackInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if accepted, _ := in.Variables["eula_accepted"].(bool); !accepted { // antes de descargar nada
		return badRequest("variables.eula_accepted", "para usar un servidor de Minecraft tienes que aceptar el EULA de Mojang: https://aka.ms/MinecraftEULA")
	}
	owner := currentUser(r).ID
	patient(w, contentTimeout)
	if in.Token == "" {
		if len(in.KeepScripts) > 0 {
			return badRequest("keep_scripts", "mira antes el modpack con preview: los guiones se confirman después de verlos")
		}
		if err := s.limitSources(w, r); err != nil {
			return err
		}
		p, err := s.Library.Modpacks.Fetch(r.Context(), owner, cmp.Or(in.Source, modrinth.ID), in.ID, in.VersionID)
		if err != nil {
			return contentError(err)
		}
		in.Token = p.Token
		if err := s.sealModpack(r, in, p.Seal); err != nil {
			s.Library.Modpacks.Discard(owner, p.Token)
			return err
		}
	} else if in.Confirm != "" {
		if err := s.Library.Modpacks.Verify(owner, in.Token, in.Confirm); err != nil {
			s.audited(r, "modpack.install", "", shorten("sello del modpack"), asPlanChanged(err))
			return asPlanChanged(err)
		}
	}
	plan, err := s.Library.Modpacks.Prepare(owner, in.Token, modpack.Choice{Software: in.Software, MCVersion: in.MCVersion, Loader: in.LoaderVersion, KeepScripts: in.KeepScripts})
	if err != nil {
		return err
	}
	view, t, err := s.startModpack(r, in, plan)
	if err != nil {
		plan.Close()
		return err
	}
	w.Header().Set("Location", "/api/instances/"+view.ID)
	s.writeJSON(w, http.StatusAccepted, map[string]any{"instance": created(r, view), "task": t})
	return nil
}

// sealModpack compara el sello recibido con el del pack recién descargado.
func (s *Server) sealModpack(r *http.Request, in modpackInput, now string) error {
	err := checkSeal(in.Confirm, now)
	if err != nil {
		s.audited(r, "modpack.install", "", shorten(in.ID+" sello del modpack"), err)
	}
	return err
}

// asPlanChanged convierte el pack distinto en el 409 plan_changed; lo demás pasa igual.
func asPlanChanged(err error) error {
	if errors.Is(err, modpack.ErrChanged) {
		return errPlanChanged
	}
	return err
}

// startModpack crea la instancia y su tarea. Si da error, plan sigue siendo de quien llama.
func (s *Server) startModpack(r *http.Request, in modpackInput, plan *modpack.Plan) (instance.View, task.Task, error) {
	none := func(err error) (instance.View, task.Task, error) { return instance.View{}, task.Task{}, err }
	// Si ese servidor no existe, mejor saberlo antes de crear nada.
	if _, err := s.Minecraft.Releases.ResolveBuild(r.Context(), plan.Software, plan.MCVersion, plan.Loader); err != nil {
		return none(err)
	}
	vars := map[string]any{"ram_mb": affordable(currentUser(r), java.Suggest(true, isolate.TotalRAMMB()))}
	for key, value := range in.Variables {
		vars[key] = value
	}
	vars["software"], vars["mc_version"], vars["loader_version"] = plan.Software, plan.MCVersion, plan.Loader
	if plan.Loader == "" {
		delete(vars, "loader_version")
	}
	id, name := minecraftID, plan.Name
	if letters := []rune(name); len(letters) > maxPackName {
		name = strings.TrimSpace(string(letters[:maxPackName]))
	}
	view, err := s.Manager.Create(r.Context(), instance.Input{
		Owner: currentUser(r).ID, Name: cmp.Or(in.Name, &name), Template: &id, Variables: vars, Ports: in.Ports, Limits: in.Limits, Restart: in.Restart,
		Autostart: in.Autostart, Tags: in.Tags, Timezone: in.Timezone, Dir: in.Dir,
	})
	if err != nil {
		return none(err)
	}
	user := currentUser(r).Username
	detail := shorten(plan.Name)
	s.record(r, user, "instance.create", view.ID, view.Name+" ("+minecraftID+")", nil)
	s.record(r, user, "instance.accept", view.ID, "EULA de Minecraft", nil)
	t, err := s.Tasks.Start(task.Spec{Instance: view.ID, Kind: "modpack.install", User: user, Network: true,
		Run: func(ctx context.Context, p *task.Progress) error { return s.runModpack(ctx, view.ID, user, plan, p) },
		After: func(err error) {
			plan.Close()
			text := detail
			if err != nil {
				text += ": " + fault.Text(err)
			}
			s.recordAsync(user, "modpack.install", view.ID, shorten(text), err)
		}})
	return view, t, err
}

func (s *Server) runModpack(ctx context.Context, id, user string, plan *modpack.Plan, p *task.Progress) error {
	ctx, cancel := context.WithTimeout(ctx, 2*contentTimeout)
	defer cancel()
	inst, err := s.Manager.Get(id)
	if err != nil {
		return err
	}
	p.Step("Instalando el servidor", 0)
	if err := awaitInstall(ctx, inst); err != nil {
		return err
	}
	release, err := inst.Seize("se está instalando su modpack")
	if err != nil {
		return err
	}
	defer release()
	out, err := plan.Install(ctx, content.Place{Dir: inst.Dir(), Online: inst.Online(), User: user}, p)
	if err != nil {
		return err
	}
	p.Message(out.Summary())
	return nil
}

func awaitInstall(ctx context.Context, inst *instance.Instance) error {
	tick := time.NewTicker(installPoll)
	defer tick.Stop()
	for {
		switch i := inst.View().Install; i.Status {
		case instance.InstallReady:
			return nil
		case instance.InstallFailed:
			return fault.Conflict("no se pudo instalar el servidor: %s", i.Error)
		case instance.InstallPending, instance.InstallInstalling:
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
