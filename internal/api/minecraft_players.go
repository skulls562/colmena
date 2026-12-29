package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/store"
)

// paramValue es el valor de un parámetro de una acción: un texto, o un número entero que se trata
// como texto. Cualquier otra cosa (null, booleano, objeto) se rechaza.
type paramValue string

var wholeNumber = regexp.MustCompile(`^[0-9]{1,6}$`)

func (v *paramValue) UnmarshalJSON(data []byte) error {
	var text string
	if json.Unmarshal(data, &text) == nil {
		*v = paramValue(text)
		return nil
	}
	if wholeNumber.Match(data) {
		*v = paramValue(data)
		return nil
	}
	return errors.New("el dato debe ser un texto o un número entero")
}

func plain(in map[string]paramValue) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = string(v)
	}
	return out
}

// phase es la fase de la instancia para el catálogo de acciones.
func phase(inst *instance.Instance) string { return string(inst.View().State) }

// ---- jugadores ----

type onlineView struct {
	Name string `json:"name"`
	// Since es la hora de la línea de la consola que anunció la entrada; null si Colmena no la vio.
	Since *time.Time `json:"since"`
}

type countView struct {
	Online int `json:"online"`
	Max    int `json:"max"`
	// Source dice de dónde sale la cuenta: «ping» (el servidor mismo) o «console».
	Source    string `json:"source"`
	LatencyMS *int64 `json:"latency_ms,omitempty"`
}

type banView struct {
	Name   string     `json:"name"`
	Reason string     `json:"reason"`
	At     *time.Time `json:"at"`
}

type visitView struct {
	Name     string            `json:"name"`
	Sessions []players.Session `json:"sessions"`
}

type playersView struct {
	Online           []onlineView `json:"online"`
	Count            countView    `json:"count"`
	Ops              []string     `json:"ops"`
	OpLevels         []players.Op `json:"op_levels"`
	Whitelist        []string     `json:"whitelist"`
	WhitelistEnabled bool         `json:"whitelist_enabled"`
	Banned           []banView    `json:"banned"`
	Known            []string     `json:"known"`
	History          []visitView  `json:"history"`
	OfflineMode      bool         `json:"offline_mode"`
	// Problems son archivos de la instancia que existen pero no se pudieron leer.
	Problems []string `json:"problems"`
}

func (s *Server) minecraftPlayers(w http.ResponseWriter, r *http.Request) error {
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	var lists players.Lists
	if err := s.use(r, false, func(_ *instance.Instance, folder *files.Folder) error {
		lists = players.ReadLists(folder.Root())
		return nil
	}); err != nil {
		return err
	}
	view := inst.View()
	v := playersView{
		Online: []onlineView{}, Ops: []string{}, OpLevels: lists.Ops, Whitelist: lists.Whitelist, WhitelistEnabled: lists.WhitelistEnabled,
		Banned: []banView{}, Known: lists.Known, History: []visitView{}, OfflineMode: lists.OfflineMode, Problems: lists.Problems,
	}
	for _, op := range lists.Ops {
		v.Ops = append(v.Ops, op.Name)
	}
	for _, b := range lists.Banned {
		v.Banned = append(v.Banned, banView{b.Name, b.Reason, b.At})
	}
	for _, h := range s.Tracker.History(inst.ID()) {
		v.History = append(v.History, visitView{h.Name, h.Sessions})
	}
	v.Online, v.Count = s.onlineNow(r.Context(), inst, view, now)
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

// onlineNow junta quién está conectado según la consola y según el propio servidor.
func (s *Server) onlineNow(ctx context.Context, inst *instance.Instance, view instance.View, now server.Situation) ([]onlineView, countView) {
	online := []onlineView{}
	count := countView{Source: "console"}
	if view.State != instance.StateRunning {
		return online, count
	}
	since := map[string]time.Time{}
	for _, o := range s.Tracker.Online(inst.ID()) {
		since[o.Name] = o.Since
	}
	add := func(name string) {
		for _, o := range online {
			if o.Name == name {
				return
			}
		}
		ov := onlineView{Name: name}
		if at, ok := since[name]; ok {
			ov.Since = &at
		}
		online = append(online, ov)
	}
	for _, name := range view.Players {
		if players.ValidName(name) {
			add(name)
		}
	}
	count.Online = len(online)
	if view.Metrics != nil {
		count.Max = view.Metrics.PlayersMax
	}
	if st, err := s.Tracker.Status(ctx, inst.ID(), now.LocalPort, now.LocalRealIP); err == nil {
		for _, name := range st.Sample {
			add(name)
		}
		latency := st.Latency.Milliseconds()
		count = countView{Online: max(st.Online, len(online)), Max: st.Max, Source: "ping", LatencyMS: &latency}
	}
	return online, count
}

// ---- acciones ----

type actionsView struct {
	Actions []players.View `json:"actions"`
	Prefs   players.Prefs  `json:"prefs"`
}

func (s *Server) minecraftActions(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	prefs, err := players.LoadPrefs(r.Context(), s.Store, inst.ID())
	if err != nil {
		return err
	}
	v := actionsView{Actions: []players.View{}, Prefs: prefs}
	ph := phase(inst)
	for _, id := range prefs.Order {
		if a, ok := players.Find(id); ok && s.sees(currentUser(r), inst.ID(), actionArea(a)) {
			v.Actions = append(v.Actions, players.Describe(a, ph))
		}
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) putActionPrefs(w http.ResponseWriter, r *http.Request) error {
	var in players.Prefs
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	saved, err := players.SavePrefs(r.Context(), s.Store, inst.ID(), in)
	s.audited(r, "minecraft.preferences", inst.ID(), "", err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, saved)
	return nil
}

type actionRequest struct {
	Action string                `json:"action"`
	Params map[string]paramValue `json:"params"`
	// Command es lo que la persona confirmó: el comando exacto que se le enseñó.
	Command string `json:"command"`
}

type previewView struct {
	Action    string `json:"action"`
	Command   string `json:"command"`
	Danger    bool   `json:"danger"`
	Warning   string `json:"warning,omitempty"`
	Available bool   `json:"available"`
	WhyNot    string `json:"why_not,omitempty"`
	// AdminOnly avisa de que la acción cambia la configuración de la instancia.
	AdminOnly bool `json:"admin_only"`
}

// env describe la situación de la instancia para preparar una acción.
func (s *Server) actionEnv(r *http.Request, inst *instance.Instance) (players.Env, error) {
	env := players.Env{Phase: phase(inst)}
	if _, now, err := s.minecraft(r); err == nil {
		env.Version = now.Version
	}
	err := s.use(r, false, func(_ *instance.Instance, folder *files.Folder) error {
		env.OfflineMode = players.ReadLists(folder.Root()).OfflineMode
		return nil
	})
	return env, err
}

func (s *Server) minecraftPreview(w http.ResponseWriter, r *http.Request) error {
	var in actionRequest
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	env, err := s.actionEnv(r, inst)
	if err != nil {
		return err
	}
	p, err := players.Prepare(in.Action, plain(in.Params), env)
	if err != nil {
		return err
	}
	if err := s.require(r, inst.ID(), actionArea(p.Action)); err != nil {
		return err
	}
	ok, why := players.Availability(p.Action, env.Phase)
	s.writeJSON(w, http.StatusOK, previewView{p.Action.ID, p.Command, p.Danger, p.Warning, ok, why, p.Action.Admin})
	return nil
}

// errMismatch es el 409 que dice que el comando confirmado no es el que se ejecutaría.
func errMismatch(err error) error {
	return &apiError{Status: http.StatusConflict, Code: "command_mismatch", Message: err.Error(), Field: "command", MessageCode: "players.command_mismatch"}
}

type runView struct {
	Command string `json:"command"`
	// Output son las líneas que el juego escribió justo después, si escribió alguna.
	Output []string `json:"output"`
}

func (s *Server) minecraftRun(w http.ResponseWriter, r *http.Request) error {
	var in actionRequest
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	env, err := s.actionEnv(r, inst)
	if err != nil {
		return err
	}
	p, err := players.Prepare(in.Action, plain(in.Params), env)
	if err != nil {
		return err
	}
	// Desde aquí todo queda en la auditoría, también lo que se rechaza.
	user := currentUser(r)
	output, err := s.checkAndExecute(r, inst, p, env, in.Command)
	s.record(r, user.Username, "minecraft.action", inst.ID(), shorten(inst.Redact(p.Command)), err)
	if err != nil {
		return err
	}
	shown := []string{} // lo que contestó el juego es consola
	if s.sees(user, inst.ID(), store.CapConsole) {
		for _, line := range output {
			shown = append(shown, doctor.HideAddresses(inst.Redact(line)))
		}
	}
	s.writeJSON(w, http.StatusOK, runView{p.Command, shown})
	return nil
}

// checkAndExecute comprueba el rol, la fase y la confirmación, y entonces ejecuta.
func (s *Server) checkAndExecute(r *http.Request, inst *instance.Instance, p players.Prepared, env players.Env, confirmed string) ([]string, error) {
	if p.Action.Admin && !currentUser(r).Role.AtLeast(store.RoleAdmin) {
		return nil, errForbidden
	}
	if err := s.require(r, inst.ID(), actionArea(p.Action)); err != nil {
		return nil, err
	}
	if ok, why := players.Availability(p.Action, env.Phase); !ok {
		return nil, fault.Conflict("%s", why)
	}
	if err := p.Confirm(confirmed); err != nil {
		return nil, errMismatch(err)
	}
	return s.execute(r, inst, p)
}

// execute hace lo que dice una acción ya validada y confirmada.
func (s *Server) execute(r *http.Request, inst *instance.Instance, p players.Prepared) ([]string, error) {
	id := inst.ID()
	switch p.Action.Kind {
	case players.KindCommand:
		return s.sendCommand(inst, p.Command)
	case players.KindLifecycle:
		var err error
		switch p.Action.ID {
		case "start":
			_, err = s.Manager.Start(id)
		case "stop":
			_, err = s.Manager.Stop(id)
		case "restart":
			_, err = s.Manager.Restart(id)
		}
		return nil, err
	}
	return nil, s.applySetting(r, inst, p)
}

const (
	outputWindow = 600 * time.Millisecond
	outputQuiet  = 150 * time.Millisecond
	maxOutput    = 5
)

// sendCommand escribe el comando en la consola y recoge lo que el juego responde a continuación.
func (s *Server) sendCommand(inst *instance.Instance, command string) ([]string, error) {
	_, sub := inst.Subscribe(0)
	defer sub.Cancel()
	if err := s.Manager.Command(inst.ID(), command); err != nil {
		return nil, err
	}
	output := []string{}
	deadline := time.NewTimer(outputWindow)
	defer deadline.Stop()
	quiet := time.NewTimer(outputWindow)
	defer quiet.Stop()
	for len(output) < maxOutput {
		select {
		case e, ok := <-sub.C:
			if !ok {
				return output, nil
			}
			if e.Type != console.EventLine || e.Line == nil {
				continue
			}
			switch e.Level {
			case console.LevelChat, console.LevelCommand, console.LevelSystem, console.LevelDebug:
				continue
			}
			output = append(output, players.Sanitize(e.Text, 200))
			quiet.Reset(outputQuiet)
		case <-quiet.C:
			return output, nil
		case <-deadline.C:
			return output, nil
		}
	}
	return output, nil
}

// applySetting aplica las acciones que cambian la configuración de la instancia, con las mismas
// funciones que usan las rutas de siempre.
func (s *Server) applySetting(r *http.Request, inst *instance.Instance, p players.Prepared) error {
	ctx, id := r.Context(), inst.ID()
	number := func(key string) int { n, _ := strconv.Atoi(p.Values[key]); return n }
	switch p.Action.ID {
	case "set_ram":
		_, err := s.Manager.Update(ctx, id, instance.Input{Variables: map[string]any{"ram_mb": float64(number("mb"))}})
		return err
	case "set_port":
		_, err := s.Manager.Update(ctx, id, instance.Input{Ports: map[string]int{"game": number("port")}})
		return err
	case "accept_eula":
		if _, err := s.Manager.Update(ctx, id, instance.Input{Variables: map[string]any{"eula_accepted": true}}); err != nil {
			return err
		}
		// Igual que al crear la instancia: queda constancia de quién aceptó el EULA.
		s.record(r, currentUser(r).Username, "instance.accept", id, "Acepto el EULA de Minecraft", nil)
		return nil
	case "reinstall":
		_, err := s.Manager.Reinstall(id)
		return err
	case "view_distance":
		return s.setProperty(r, "view-distance", p.Values["n"])
	case players.RepairAccounts:
		return s.setProperty(r, "online-mode", "true")
	case players.RepairWhitelist:
		return s.setProperty(r, whitelistKey, "false")
	case players.RepairProxies:
		return s.setProperty(r, "prevent-proxy-connections", "false")
	case players.RepairUnread:
		return s.dropUnread(r)
	}
	return fmt.Errorf("acción sin implementar: %s", p.Action.ID)
}

// setProperty cambia un ajuste de server.properties con las mismas comprobaciones que la ruta de ajustes.
func (s *Server) setProperty(r *http.Request, key, value string) error {
	_, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	return s.use(r, true, func(_ *instance.Instance, folder *files.Folder) error {
		mc, file, err := server.Properties(folder.Root(), now.Version)
		if err != nil {
			return err
		}
		next, keys, err := props.Change(mc, file, map[string]string{key: value})
		if err != nil || len(keys) == 0 {
			return err
		}
		_, err = folder.WriteText(r.Context(), props.FileName, string(next.Bytes()), "")
		return err
	})
}

// ---- incidentes ----

type incidentsView struct {
	Incidents   []doctor.Incident        `json:"incidents"`
	AutoRestart doctor.AutoRestartStatus `json:"autorestart"`
}

func (s *Server) minecraftIncidents(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	auto, err := s.Doctor.AutoRestart(r.Context(), inst.ID())
	if err != nil {
		return err
	}
	incidents := s.Doctor.Incidents(inst.ID())
	if !s.sees(currentUser(r), inst.ID(), store.CapConsole) {
		incidents = incidentsWithoutConsole(incidents)
	}
	s.writeJSON(w, http.StatusOK, incidentsView{Incidents: incidents, AutoRestart: auto})
	return nil
}

func (s *Server) dismissIncident(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	incident := r.PathValue("incident")
	err = s.Doctor.Dismiss(r.Context(), inst.ID(), incident)
	if errors.Is(err, doctor.ErrNoIncident) {
		err = fault.NotFound("ese aviso ya no existe")
	}
	s.audited(r, "minecraft.incident.dismiss", inst.ID(), shorten(incident), err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) putAutoRestart(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Enabled == nil {
		return badRequest("enabled", "falta decir si se enciende o se apaga")
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	status, err := s.Doctor.SetAutoRestart(r.Context(), inst.ID(), *in.Enabled)
	detail := "apagado"
	if *in.Enabled {
		detail = "encendido"
	}
	s.audited(r, "minecraft.autorestart", inst.ID(), detail, err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, status)
	return nil
}

// minecraftDefaults completa el historial de jugadores y el doctor si quien monta el servidor no los
// dio. Un doctor creado aquí no vigila nada hasta que alguien llame a Start.
func minecraftDefaults(o Options) (*players.Tracker, *doctor.Doctor) {
	tracker, d := o.Tracker, o.Doctor
	if tracker == nil {
		tracker = players.NewTracker(o.Store, o.Log)
	}
	if d == nil {
		d = doctor.New(doctor.Options{
			Host: doctor.FromManager(o.Manager), Settings: o.Store, Sinks: []doctor.Sink{tracker}, Log: o.Log,
			Audit: func(user, action, target, detail string, err error) {
				Audit(o.Store, o.Log, "", user, action, target, detail, err)
			},
		})
	}
	return tracker, d
}
