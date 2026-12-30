package api

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/mc/preflight"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
)

// preflightsPerMinute es cuántas comprobaciones completas puede pedir cada usuario por minuto.
const preflightsPerMinute = 20

// sourceTimeout acota lo que se espera a una fuente de Internet para contestar.
const sourceTimeout = 25 * time.Second

type softwareView struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Loader       string `json:"loader,omitempty"`
	Experimental bool   `json:"experimental"`
	// RecommendedRAM es la memoria sugerida en este equipo.
	RecommendedRAM int `json:"recommended_ram_mb"`
}

func (s *Server) minecraftSoftware(w http.ResponseWriter, _ *http.Request) error {
	total := isolate.TotalRAMMB()
	views := []softwareView{}
	for _, x := range versions.Catalog() {
		views = append(views, softwareView{x.ID, x.Kind, x.Name, x.Description, x.Loader, x.Experimental, java.Suggest(x.Kind == versions.KindMods, total)})
	}
	s.writeJSON(w, http.StatusOK, views)
	return nil
}

type versionView struct {
	ID         string     `json:"id"`
	Stable     bool       `json:"stable"`
	JavaMajor  int        `json:"java_major"`
	ReleasedAt *time.Time `json:"released_at"`
}

func (s *Server) minecraftVersions(w http.ResponseWriter, r *http.Request) error {
	software := r.URL.Query().Get("software")
	if x, ok := versions.Find(software); !ok || x.Kind == versions.KindProxy {
		return badRequest("software", "elige un software de la lista")
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	list, err := s.Minecraft.Releases.Versions(ctx, software)
	if err != nil {
		return err
	}
	views := []versionView{}
	for _, v := range list.Versions {
		view := versionView{ID: v.ID, Stable: v.Stable, JavaMajor: v.JavaMajor}
		if !v.ReleasedAt.IsZero() {
			at := v.ReleasedAt.UTC()
			view.ReleasedAt = &at
		}
		views = append(views, view)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"versions": views, "cached_at": list.CachedAt.UTC().Truncate(time.Second), "offline": list.Offline})
	return nil
}

// minecraft busca una instancia hecha con el proveedor de Minecraft.
func (s *Server) minecraft(r *http.Request) (*instance.Instance, server.Situation, error) {
	inst, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return nil, server.Situation{}, err
	}
	return s.situation(inst)
}

// situation es cómo está un servidor de Minecraft; otra clase de instancia da error.
func (s *Server) situation(inst *instance.Instance) (*instance.Instance, server.Situation, error) {
	step, ok := inst.Template().Provider()
	if !ok || step.Name != template.MinecraftServer {
		return nil, server.Situation{}, fault.NotFound("esta instancia no es un servidor de Minecraft")
	}
	params, err := inst.ProviderParams()
	if err != nil {
		return nil, server.Situation{}, err
	}
	now := server.Describe(inst.Dir(), inst.Online(), params, inst.View().Limits)
	now.Asleep = inst.Asleep()
	elected := inst.Gate()
	now.Gated, now.RealIP = elected.On, elected.RealIP
	if active, running := inst.ActiveGate(); running && active.On {
		now.LocalPort, now.LocalRealIP = active.Port, active.RealIP
	}
	return inst, now, nil
}

type checkView struct {
	ID     string            `json:"id"`
	State  server.State      `json:"state"`
	Title  string            `json:"title"`
	Detail string            `json:"detail"`
	Fix    string            `json:"fix,omitempty"`
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	// Fixes son acciones del catálogo que lo resuelven, con su comando exacto.
	Fixes []doctor.Fix `json:"fixes"`
}

func viewChecks(checks []preflight.Check) []checkView {
	views := []checkView{}
	for _, c := range checks {
		views = append(views, checkView{c.ID, c.State, c.Title, c.Detail, c.Fix, c.Code, c.Params, c.Fixes})
	}
	return views
}

// defaultMinecraftPort es el puerto habitual de Minecraft Java.
const defaultMinecraftPort = 25565

// suggestPort propone el puerto de un servidor nuevo. No admite parámetros a propósito: así no sirve para
// averiguar qué puertos de este equipo están abiertos.
func (s *Server) suggestPort(w http.ResponseWriter, _ *http.Request) error {
	var taken []int
	for _, inst := range s.Manager.List() {
		for _, port := range inst.Ports {
			taken = append(taken, port.Port)
		}
	}
	port := preflight.FreePort(defaultMinecraftPort, taken)
	if port == 0 {
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: "no hay ningún puerto libre cerca del habitual", MessageCode: "api.no_free_port"}
	}
	s.writeJSON(w, http.StatusOK, map[string]int{"port": port})
	return nil
}

// checks hace la comprobación previa de una instancia.
func (s *Server) checks(ctx context.Context, inst *instance.Instance, now server.Situation, full bool) ([]preflight.Check, error) {
	in := preflight.Input{Situation: now, Phase: phase(inst)}
	if s.Access != nil {
		p, err := s.viewPublished(ctx, inst.ID())
		if err != nil {
			return nil, err
		}
		in.Tunnel = preflight.Tunnel{Published: p.Enabled, Open: p.Open, Error: p.Error}
		if p.Address != nil {
			in.Tunnel.Address = *p.Address
		}
	}
	for _, other := range s.Manager.List() {
		for _, port := range other.Ports {
			if other.ID != inst.ID() {
				in.Taken = append(in.Taken, port.Port)
			}
		}
	}
	return s.preflight.Run(ctx, in, full)
}

type worldView struct {
	Name       string `json:"name"`
	Size       int64  `json:"size_bytes"`
	Seed       string `json:"seed,omitempty"`
	Difficulty string `json:"difficulty"`
	Gamemode   string `json:"gamemode"`
}

type healthView struct {
	RAMMB    int `json:"ram_mb"`
	RAMMaxMB int `json:"ram_max_mb"`
	// TPS y MSPT faltan mientras no se sepan: apagado, recién encendido o si ese servidor no lo dice.
	TPS  *float64 `json:"tps,omitempty"`
	MSPT *float64 `json:"mspt,omitempty"`
}

type installedView struct {
	ID        string `json:"id"`
	MCVersion string `json:"mc_version"`
	Build     string `json:"build"`
}

type overviewView struct {
	World        worldView         `json:"world"`
	Address      map[string]string `json:"address"`
	Health       healthView        `json:"health"`
	LastBackupAt *time.Time        `json:"last_backup_at"`
	Preflight    []checkView       `json:"preflight"`
	Software     installedView     `json:"software"`
}

func (s *Server) minecraftOverview(w http.ResponseWriter, r *http.Request) error {
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	sum, err := s.Minecraft.Inspector.Summary(r.Context(), now)
	if err != nil {
		return err
	}
	checks, err := s.checks(r.Context(), inst, now, false)
	if err != nil {
		return err
	}
	user, id := currentUser(r), inst.ID()
	var last *time.Time
	if s.sees(user, id, store.CapBackups) {
		if last, err = s.lastBackup(r.Context(), id); err != nil {
			return err
		}
	}
	if !s.sees(user, id, store.CapFiles) {
		sum.Seed = ""
	}
	view := overviewView{
		World:        worldView{sum.World, sum.WorldSize, sum.Seed, sum.Difficulty, sum.Gamemode},
		Health:       healthView{RAMMaxMB: java.Footprint(now.RAMMB)},
		LastBackupAt: last, Preflight: s.checksFor(user, id, viewChecks(checks)),
		Software: installedView{sum.Installed.Software, sum.Installed.MCVersion, sum.Installed.Build},
	}
	if sum.Installed.Software == "" {
		view.Software = installedView{ID: now.Software, MCVersion: now.Version}
	}
	if now.LimitMB > 0 {
		view.Health.RAMMaxMB = now.LimitMB
	}
	if m := inst.View().Metrics; m != nil {
		view.Health.RAMMB = m.RAMMB
	}
	pace := s.ticks.Read(inst, sum.Installed.Software, sum.Installed.MCVersion)
	view.Health.TPS, view.Health.MSPT = pace.TPS, pace.MSPT
	if view.Address, err = s.joinAddresses(r.Context(), user, id, now.Port, sum.Address); err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, view)
	return nil
}

// joinAddresses son las direcciones para entrar que esa cuenta puede ver. java es la de casa.
func (s *Server) joinAddresses(ctx context.Context, user store.User, id string, port int, java string) (map[string]string, error) {
	out := map[string]string{"java": java}
	tailscale, playit, err := s.outsideAddresses(ctx, id, port)
	if err != nil {
		return nil, err
	}
	if s.Access != nil {
		published, err := s.viewPublished(ctx, id)
		if err != nil {
			return nil, err
		}
		if published.Enabled && published.Address != nil {
			out["tunnel"] = *published.Address
		}
	}
	if tailscale != "" {
		out["tailscale"] = tailscale
	}
	if playit != "" {
		out["playit"] = playit
	}
	if !s.sees(user, id, store.CapPlayers) { // las direcciones de fuera son para quien lleva la entrada
		delete(out, "tunnel")
		delete(out, "tailscale")
		delete(out, "playit")
		if externalAddress(out["java"]) {
			delete(out, "java")
		}
	}
	return out, nil
}

func (s *Server) lastBackup(ctx context.Context, id string) (*time.Time, error) {
	list, err := s.Backups.List(ctx, id)
	if err != nil {
		return nil, err
	}
	var last *time.Time
	for _, b := range list {
		if b.Status == backup.StatusReady && (last == nil || b.CreatedAt.After(*last)) {
			last = &b.CreatedAt
		}
	}
	return last, nil
}

func (s *Server) minecraftPreflight(w http.ResponseWriter, r *http.Request) error {
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if ok, wait := s.preflights.allow(currentUser(r).ID); !ok {
		secs := strconv.Itoa(int(wait/time.Second) + 1)
		w.Header().Set("Retry-After", secs)
		return &apiError{Status: http.StatusTooManyRequests, Code: "too_many_requests", Message: "has pedido demasiadas comprobaciones; espera " + secs + " s",
			MessageCode: "api.preflight_rate_limit", MessageParams: map[string]string{"seconds": secs}}
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	checks, err := s.checks(ctx, inst, now, true)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, s.checksFor(currentUser(r), inst.ID(), viewChecks(checks)))
	return nil
}

type settingView struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Group       string   `json:"group"`
	Type        string   `json:"type"`
	Default     string   `json:"default"`
	Min         *int     `json:"min,omitempty"`
	Max         *int     `json:"max,omitempty"`
	Options     []string `json:"options,omitempty"`
	Multiline   bool     `json:"multiline,omitempty"`
	// Secret es una clave: su valor no sale en properties y Set dice si tiene alguno.
	Secret bool   `json:"secret,omitempty"`
	Set    bool   `json:"set,omitempty"`
	Locked string `json:"locked,omitempty"`
}

type propertiesView struct {
	Properties map[string]string `json:"properties"`
	Settings   []settingView     `json:"settings"`
	// RestartRequired son las claves recién cambiadas que esperan a que se reinicie.
	RestartRequired []string `json:"restart_required"`
}

func viewProperties(mc string, f props.File, pending []string, mine bool) propertiesView {
	v := propertiesView{Properties: props.Public(mc, f), Settings: []settingView{}, RestartRequired: append([]string{}, pending...)}
	for _, x := range props.Settings(mc, f) {
		locked := x.Locked
		if locked == "" && !mine && props.AdminOnly(x.Key) {
			locked = "solo el dueño del servidor puede cambiar este ajuste"
		}
		view := settingView{
			Key: x.Key, Label: x.Label, Description: x.Description, Group: "advanced", Type: x.Type, Default: x.DefaultFor(mc),
			Options: x.Options, Multiline: x.Lines, Secret: x.Secret, Locked: locked,
		}
		if x.Simple {
			view.Group = "simple"
		}
		if x.Type == props.TypeInt {
			view.Min, view.Max = &x.Min, &x.Max
		}
		if x.Secret {
			value, _ := f.Get(x.Key)
			view.Set = value != ""
		}
		v.Settings = append(v.Settings, view)
	}
	return v
}

func (s *Server) getProperties(w http.ResponseWriter, r *http.Request) error {
	_, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	mine := reach(r, store.ReachOwner) == nil
	return s.use(r, false, func(_ *instance.Instance, folder *files.Folder) error {
		mc, file, err := server.Properties(folder.Root(), now.Version)
		if err != nil {
			return err
		}
		s.writeJSON(w, http.StatusOK, viewProperties(mc, file, nil, mine))
		return nil
	})
}

func (s *Server) putProperties(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Properties map[string]string `json:"properties"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if len(in.Properties) == 0 {
		return badRequest("properties", "no hay ningún cambio")
	}
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if inst.View().Install.Status != instance.InstallReady {
		return fault.Conflict("espera a que termine la instalación")
	}
	mine := reach(r, store.ReachOwner) == nil
	var view propertiesView
	var changed []string
	err = s.use(r, true, func(_ *instance.Instance, folder *files.Folder) error {
		mc, file, err := server.Properties(folder.Root(), now.Version)
		if err != nil {
			return err
		}
		if !mine {
			for _, key := range slices.Sorted(maps.Keys(in.Properties)) {
				if !props.AdminOnly(key) {
					continue
				}
				// Los secretos se rechazan siempre para no servir de oráculo sobre su valor actual.
				if props.IsSecret(key) || in.Properties[key] != file.Value(mc, key) {
					changed = []string{key}
					return fault.Forbidden("solo el dueño del servidor puede cambiar %s", key)
				}
			}
		}
		next, keys, err := props.Change(mc, file, in.Properties)
		if err != nil {
			return err
		}
		if changed = keys; len(keys) > 0 {
			if _, err := folder.WriteText(r.Context(), props.FileName, string(next.Bytes()), ""); err != nil {
				return err
			}
		}
		var pending []string
		if now.Online {
			pending = keys
		}
		view = viewProperties(mc, next, pending, mine)
		return nil
	})
	if err != nil || len(changed) > 0 {
		// Solo los nombres: un valor puede ser una contraseña.
		s.record(r, currentUser(r).Username, "minecraft.properties", inst.ID(), shorten(strings.Join(changed, ", ")), err)
	}
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, view)
	return nil
}
