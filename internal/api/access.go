package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/gate"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/playit"
	"github.com/skulls562/colmena/internal/push"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/tunnel"
)

// Modos de acceso de un servidor de Minecraft.
const (
	modeOpen      = "open"      // entra cualquiera con la dirección
	modeWhitelist = "whitelist" // la lista blanca del propio Minecraft
	modeGate      = "gate"      // la portería: se aprueba cada nombre desde cada dirección

	whitelistKey    = "white-list"
	sessionsDefault = 50
	sessionsMax     = 500
	// pairTimeout es lo que se espera a que un relay conteste.
	pairTimeout = 30 * time.Second
)

// AccessPieces son la portería y el túnel, ya unidos a las instancias.
type AccessPieces struct {
	Gate   *gate.Service
	Tunnel *tunnel.Service
	// whitelists recuerda cuándo se cambió la lista blanca con el servidor en marcha: hasta que se
	// reinicie, sigue con la anterior.
	whitelists sync.Map
}

// Doors es lo que necesita el Manager para abrir el paso a los jugadores.
func Doors(g *gate.Service) func(instance.Door) (func(), error) {
	return func(d instance.Door) (func(), error) { return g.Open(gate.Door(d)) }
}

// Sleepers es lo que necesita el Manager para escuchar por los servidores apagados.
func Sleepers(g *gate.Service) func(instance.Door, instance.Waker) (func(), error) {
	return func(d instance.Door, w instance.Waker) (func(), error) {
		return g.Sleep(gate.Door(d), &listedWaker{Waker: w, dir: d.Dir})
	}
}

const listedCacheTTL = 2 * time.Second

// listedWaker añade quién está en la lista blanca o es operador del juego, y no vetado.
type listedWaker struct {
	instance.Waker
	dir string

	mu     sync.Mutex
	cached players.Lists
	until  time.Time
}

func (w *listedWaker) readLists() (players.Lists, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	if now.Before(w.until) {
		return w.cached, true
	}
	root, err := os.OpenRoot(w.dir)
	if err != nil {
		return players.Lists{}, false
	}
	defer root.Close()
	w.cached = players.ReadLists(root)
	w.until = now.Add(listedCacheTTL)
	return w.cached, true
}

func (w *listedWaker) Listed(name string) bool {
	lists, ok := w.readLists()
	if !ok || lists.OfflineMode {
		return false
	}
	if slices.Contains(lists.Problems, props.FileName) || slices.Contains(lists.Problems, "banned-players.json") {
		return false
	}
	is := func(other string) bool { return strings.EqualFold(other, name) }
	if slices.ContainsFunc(lists.Banned, func(b players.Ban) bool { return is(b.Name) }) {
		return false
	}
	return slices.ContainsFunc(lists.Whitelist, is) || slices.ContainsFunc(lists.Ops, func(o players.Op) bool { return is(o.Name) })
}

// NewAccess une la portería con las instancias y los avisos, y prepara el túnel. El Manager tiene que
// haberse creado con Doors(g).
func NewAccess(ctx context.Context, g *gate.Service, m *instance.Manager, notices *push.Service, o tunnel.Options) (*AccessPieces, error) {
	g.Notify(func(e gate.Event) {
		m.PublishAccess(e.Instance, console.Access{Request: e.Request, Name: e.Name, Invited: e.Invited, Pending: e.Pending})
		notices.Notify(push.Notice{Kind: push.Access, Instance: e.Instance, Player: e.Name, Pending: e.Pending})
	})
	o.Serve = g.Serve
	t, err := tunnel.New(ctx, o)
	return &AccessPieces{Gate: g, Tunnel: t}, err
}

// ---- acceso de una instancia ----

type inviteView struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	ExpiresAt time.Time `json:"expires_at"`
}

type publishedView struct {
	Enabled bool `json:"enabled"`
	// Name es el nombre elegido, vacío si nunca se publicó.
	Name string `json:"name"`
	// Address es lo que escriben los amigos en Minecraft; null sin relay vinculado o sin publicar.
	Address *string `json:"address"`
	// Open indica que ahora mismo se llega por ahí.
	Open  bool         `json:"open"`
	Phase tunnel.Phase `json:"phase"`
	Error string       `json:"error"`
}

type accessView struct {
	Mode string `json:"mode"`
	// RestartRequired indica que el servidor en marcha todavía usa el modo anterior.
	RestartRequired bool `json:"restart_required"`
	OfflineMode     bool `json:"offline_mode"`
	// RealIP indica que el juego ve la dirección real de cada jugador, y RealIPSupported, que el software
	// instalado lo admite.
	RealIP          bool          `json:"real_ip"`
	RealIPSupported bool          `json:"real_ip_supported"`
	Port            int           `json:"port"`
	Pending         int           `json:"pending"`
	Allowed         int           `json:"allowed"`
	Inside          int           `json:"inside"`
	Invites         []inviteView  `json:"invites"`
	Tunnel          publishedView `json:"tunnel"`
	// Tailscale es la dirección para quien comparta el equipo por Tailscale, y Playit, la que dio Playit.gg
	// y el administrador pegó aquí. Vacías si no hay.
	Tailscale string `json:"tailscale"`
	Playit    string `json:"playit"`
	// Wake es «encender cuando alguien intenta entrar».
	Wake instance.Wake `json:"wake"`
	// Warnings es lo que conviene saber de esta combinación, para enseñarlo tal cual.
	Warnings     []string `json:"warnings"`
	WarningCodes []string `json:"warning_codes,omitempty"`
}

func (s *Server) getAccess(w http.ResponseWriter, r *http.Request) error {
	v, err := s.viewAccess(r)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) viewAccess(r *http.Request) (accessView, error) {
	inst, now, err := s.minecraft(r)
	if err != nil {
		return accessView{}, err
	}
	ctx, id := r.Context(), inst.ID()
	v := accessView{Wake: inst.Wake(), Mode: modeOpen, Port: now.Port, Inside: s.Access.Gate.Inside(id), Invites: []inviteView{}, Warnings: []string{}}
	err = s.use(r, false, func(_ *instance.Instance, folder *files.Folder) error {
		mc, file, err := server.Properties(folder.Root(), now.Version)
		if err != nil {
			return err
		}
		if file.Value(mc, whitelistKey) == "true" {
			v.Mode = modeWhitelist
		}
		v.OfflineMode = file.Value(mc, "online-mode") == "false"
		if installed, err := server.ReadLock(folder.Root()); err == nil {
			v.RealIPSupported = installed.TakesRealIP()
		}
		return nil
	})
	if err != nil {
		return accessView{}, err
	}
	if now.Gated {
		v.Mode = modeGate
	}
	v.RealIP = now.RealIP && v.RealIPSupported
	v.RestartRequired = s.accessPending(inst, now.Gated, v.RealIP)
	requests, err := s.Access.Gate.Requests(ctx, id)
	if err != nil {
		return accessView{}, err
	}
	allowed, err := s.Access.Gate.Allowed(ctx, id)
	if err != nil {
		return accessView{}, err
	}
	invites, err := s.Access.Gate.Invites(ctx, id)
	if err != nil {
		return accessView{}, err
	}
	v.Pending, v.Allowed = len(requests), len(allowed)
	for _, x := range invites {
		v.Invites = append(v.Invites, inviteView{x.ID, x.Label, x.ExpiresAt})
	}
	if v.Tunnel, err = s.viewPublished(ctx, id); err != nil {
		return accessView{}, err
	}
	if v.Tailscale, v.Playit, err = s.outsideAddresses(ctx, id, now.Port); err != nil {
		return accessView{}, err
	}
	v.Warnings, v.WarningCodes = accessWarnings(v)
	return v, nil
}

func accessWarnings(v accessView) ([]string, []string) {
	out, codes := []string{}, []string{}
	add := func(text, code string) { out, codes = append(out, text), append(codes, code) }
	switch {
	case v.OfflineMode && v.Mode == modeGate:
		add("Este servidor no comprueba las cuentas de Minecraft: el nombre se puede falsificar y lo que de verdad decide es la dirección desde la que se conecta cada uno. Aprueba solo a quien sepas que está pidiendo entrar.", "access.offline_gate")
	case v.OfflineMode:
		add("Este servidor no comprueba las cuentas de Minecraft: cualquiera puede entrar con el nombre de otro, también con el de un operador. Usa la portería o enciende «Comprobar cuentas de Minecraft».", "access.offline")
	}
	if v.Mode == modeOpen && (v.Tunnel.Enabled || v.Playit != "") {
		add("Está publicado en Internet sin filtro: entra cualquiera que sepa la dirección.", "access.open_internet")
	}
	if (v.Tunnel.Enabled || v.Mode == modeGate) && (!v.RealIP || v.RestartRequired) {
		add("Para el juego, quien pasa por Colmena viene de 127.0.0.1: no vetes por dirección desde el juego (ban-ip) o echarás a todos. Quita el acceso desde aquí.", "access.no_real_ip")
	}
	if v.Wake.On && v.OfflineMode && v.Mode != modeGate {
		add("«Encender al entrar» no funciona sin portería mientras no se comprueben las cuentas de Minecraft: cualquiera podría falsificar un nombre para encenderlo.", "access.wake_offline")
	}
	return out, codes
}

// accessPending dice si el servidor en marcha usa todavía un acceso distinto del elegido.
func (s *Server) accessPending(inst *instance.Instance, gated, realIP bool) bool {
	active, running := inst.ActiveGate()
	if !running {
		return false
	}
	if active.On != gated || active.RealIP != realIP {
		return true
	}
	changed, ok := s.Access.whitelists.Load(inst.ID())
	if !ok {
		return false
	}
	started := inst.View().StartedAt
	at, _ := changed.(time.Time)
	return started != nil && started.Before(at)
}

func (s *Server) putAccess(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Mode string `json:"mode"`
		// RealIP, si falta, se queda como estaba.
		RealIP *bool `json:"real_ip"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Mode != modeOpen && in.Mode != modeWhitelist && in.Mode != modeGate {
		return badRequest("mode", "elige open, whitelist o gate")
	}
	realIP := in.RealIP != nil && *in.RealIP
	if realIP && in.Mode != modeGate {
		return badRequest("real_ip", "la IP real solo se puede pasar con la portería: sin ella, cualquiera de la red podría inventarla")
	}
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if inst.View().Install.Status != instance.InstallReady {
		return fault.Conflict("espera a que termine la instalación")
	}
	if realIP {
		installed, err := server.Installation(inst.Dir())
		if err != nil {
			return err
		}
		if !installed.TakesRealIP() {
			return fault.Conflict("el servidor instalado no sabe recibir la IP real: solo Paper, Purpur y Folia desde Minecraft 1.19")
		}
	}
	detail := in.Mode
	if err = s.setAccess(r, inst, now, in.Mode); err == nil && in.RealIP != nil && in.Mode == modeGate {
		detail += map[bool]string{true: " con IP real", false: " sin IP real"}[realIP]
		err = s.Manager.SetRealIP(r.Context(), inst.ID(), realIP)
	}
	s.audited(r, "access.mode", inst.ID(), detail, err)
	if err != nil {
		return err
	}
	return s.getAccess(w, r)
}

// putWake elige si el servidor se enciende cuando alguien intenta entrar. Sin idle_minutes, al
// encender la opción se usan los de siempre.
func (s *Server) putWake(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		On          *bool `json:"on"`
		IdleMinutes *int  `json:"idle_minutes"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.On == nil {
		return badRequest("on", "falta decir si se enciende o no")
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	next := instance.Wake{On: *in.On, IdleMinutes: instance.DefaultIdleMinutes}
	if old := inst.Wake(); old.On {
		next.IdleMinutes = old.IdleMinutes
	}
	if in.IdleMinutes != nil {
		next.IdleMinutes = *in.IdleMinutes
	}
	err = s.Manager.SetWake(r.Context(), inst.ID(), next)
	detail := "apagado"
	if next.On {
		detail = fmt.Sprintf("encendido, apaga tras %d min", next.IdleMinutes)
	}
	s.audited(r, "access.wake", inst.ID(), detail, err)
	if err != nil {
		return err
	}
	return s.getAccess(w, r)
}

// setAccess cambia el modo. El orden importa: el filtro nuevo se pone antes de quitar el viejo, así
// que un fallo a medias deja el servidor más cerrado, no más abierto.
func (s *Server) setAccess(r *http.Request, inst *instance.Instance, now server.Situation, mode string) error {
	ctx, id := r.Context(), inst.ID()
	if mode == modeGate {
		if err := s.Manager.SetGate(ctx, id, true); err != nil {
			return err
		}
		// Con las dos puestas, los aprobados tropezarían con una lista blanca que nadie llena.
		return s.setWhitelist(r, now, false)
	}
	if err := s.setWhitelist(r, now, mode == modeWhitelist); err != nil {
		return err
	}
	return s.Manager.SetGate(ctx, id, false)
}

func (s *Server) setWhitelist(r *http.Request, now server.Situation, on bool) error {
	return s.use(r, true, func(inst *instance.Instance, folder *files.Folder) error {
		mc, file, err := server.Properties(folder.Root(), now.Version)
		if err != nil {
			return err
		}
		next, keys, err := props.Change(mc, file, map[string]string{whitelistKey: strconv.FormatBool(on)})
		if err != nil || len(keys) == 0 {
			return err
		}
		if _, err := folder.WriteText(r.Context(), props.FileName, string(next.Bytes()), ""); err != nil {
			return err
		}
		if now.Online {
			s.Access.whitelists.Store(inst.ID(), time.Now())
		}
		return nil
	})
}

// ---- direcciones de fuera de casa ----

const playitSetting = playit.AddressSetting

// hostPort es un nombre o una IPv4 con puerto opcional: lo que se escribe en Minecraft.
var hostPort = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+(:[0-9]{1,5})?$`)

// validAddress es hostPort con un puerto, si lo trae, entre 1 y 65535.
func validAddress(address string) bool {
	if len(address) > 100 || !hostPort.MatchString(address) {
		return false
	}
	_, text, found := strings.Cut(address, ":")
	port, err := strconv.Atoi(text)
	return !found || (err == nil && port >= 1 && port <= 65535)
}

func (s *Server) outsideAddresses(ctx context.Context, id string, port int) (tailscale, playit string, err error) {
	if ip := server.TailscaleAddress(); ip != "" {
		tailscale = net.JoinHostPort(ip, strconv.Itoa(port))
	}
	playit, err = s.Store.Setting(ctx, playitSetting+id)
	return tailscale, playit, err
}

// putPlayit guarda la dirección que dio Playit.gg para enseñarla junto a las demás; vacía, la borra.
func (s *Server) putPlayit(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Address string `json:"address"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	address := strings.TrimSpace(in.Address)
	if address != "" && !validAddress(address) {
		return badRequest("address", "pega solo la dirección que te dio Playit, como nombre.playit.gg:12345")
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	err = s.Store.SetSetting(r.Context(), playitSetting+inst.ID(), address)
	s.audited(r, "access.playit", inst.ID(), address, err)
	if err != nil {
		return err
	}
	return s.getAccess(w, r)
}

// ---- solicitudes ----

type requestView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// IP es la dirección, o la red en IPv6. A un viewer le llega recortada.
	IP       string    `json:"ip"`
	Via      string    `json:"via"`
	At       time.Time `json:"at"`
	LastAt   time.Time `json:"last_at"`
	Attempts int       `json:"attempts"`
	// NameKnown avisa de que ese nombre ya está aprobado desde otra dirección.
	NameKnown bool `json:"name_known"`
	Invited   bool `json:"invited"`
	// Invite es para quién era el código con el que vino.
	Invite string `json:"invite"`
}

// shownIP recorta la dirección para quien solo puede mirar: es un dato personal de cada jugador y
// no le hace falta para nada.
func shownIP(r *http.Request, ip string) string {
	if isOperator(r) {
		return ip
	}
	if a, err := netip.ParseAddr(ip); err == nil && a.Is4() {
		return ip[:strings.LastIndexByte(ip, '.')] + ".x"
	}
	return "oculta"
}

func (s *Server) accessRequests(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	list, err := s.Access.Gate.Requests(r.Context(), inst.ID())
	if err != nil {
		return err
	}
	views := []requestView{}
	for _, q := range list {
		views = append(views, requestView{q.ID, q.Name, shownIP(r, q.IP), q.Via, q.FirstAt, q.LastAt, q.Attempts, q.NameKnown, q.Invited, q.Invite})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"requests": views})
	return nil
}

func (s *Server) approveAccess(w http.ResponseWriter, r *http.Request) error {
	return s.answerRequest(w, r, "access.approve", func(ctx context.Context, id, request string) (store.AccessEntry, error) {
		return s.Access.Gate.Approve(ctx, id, request, currentUser(r).Username)
	})
}

func (s *Server) rejectAccess(w http.ResponseWriter, r *http.Request) error {
	return s.answerRequest(w, r, "access.reject", s.Access.Gate.Reject)
}

func (s *Server) answerRequest(w http.ResponseWriter, r *http.Request, action string, do func(ctx context.Context, id, request string) (store.AccessEntry, error)) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	request := r.PathValue("request")
	e, err := do(r.Context(), inst.ID(), request)
	detail := shorten(request)
	if e.Name != "" {
		detail = e.Name + " desde " + e.IP
	}
	s.audited(r, action, inst.ID(), detail, err)
	if err != nil {
		return err
	}
	return s.accessRequests(w, r)
}

// ---- aprobados, rechazados y visitas ----

type allowedView struct {
	Name       string    `json:"name"`
	Addresses  []string  `json:"addresses"`
	ApprovedBy string    `json:"approved_by"`
	Since      time.Time `json:"since"`
	Online     bool      `json:"online"`
}

type deniedView struct {
	Name string    `json:"name"`
	IP   string    `json:"ip"`
	At   time.Time `json:"at"`
}

func (s *Server) accessAllowed(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	allowed, err := s.Access.Gate.Allowed(r.Context(), inst.ID())
	if err != nil {
		return err
	}
	denied, err := s.Access.Gate.Denied(r.Context(), inst.ID())
	if err != nil {
		return err
	}
	yes, no := []allowedView{}, []deniedView{}
	for _, a := range allowed {
		addresses := []string{}
		for _, ip := range a.Addresses {
			addresses = append(addresses, shownIP(r, ip))
		}
		yes = append(yes, allowedView{a.Name, addresses, a.By, a.Since, a.Online})
	}
	for _, d := range denied {
		no = append(no, deniedView{d.Name, shownIP(r, d.IP), d.CreatedAt})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"allowed": yes, "denied": no})
	return nil
}

func (s *Server) revokeAccess(w http.ResponseWriter, r *http.Request) error {
	return s.dropAccess(w, r, "access.revoke", s.Access.Gate.Revoke)
}

func (s *Server) forgiveAccess(w http.ResponseWriter, r *http.Request) error {
	return s.dropAccess(w, r, "access.forgive", s.Access.Gate.Forgive)
}

func (s *Server) dropAccess(w http.ResponseWriter, r *http.Request, action string, do func(ctx context.Context, id, name string) error) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	name := r.PathValue("name")
	err = do(r.Context(), inst.ID(), name)
	s.audited(r, action, inst.ID(), shorten(name), err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type sessionView struct {
	Name      string    `json:"name"`
	IP        string    `json:"ip"`
	Via       string    `json:"via"`
	StartedAt time.Time `json:"started_at"`
	// EndedAt es null mientras sigue dentro (online) o si Colmena se cerró de golpe.
	EndedAt *time.Time `json:"ended_at"`
	Online  bool       `json:"online"`
}

func (s *Server) accessSessions(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	limit := sessionsDefault
	if text := r.URL.Query().Get("limit"); text != "" {
		if limit, err = strconv.Atoi(text); err != nil || limit < 1 || limit > sessionsMax {
			return badRequest("limit", fmt.Sprintf("debe ser un número entre 1 y %d", sessionsMax))
		}
	}
	list, err := s.Access.Gate.Sessions(r.Context(), inst.ID(), limit)
	if err != nil {
		return err
	}
	views := []sessionView{}
	for _, v := range list {
		views = append(views, sessionView{v.Name, shownIP(r, v.IP), v.Via, v.StartedAt, v.EndedAt, v.Online})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sessions": views})
	return nil
}

func (s *Server) createInvite(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Label string `json:"label"`
		Hours *int   `json:"hours"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	lasts := gate.DefaultInvite
	if in.Hours != nil {
		lasts = time.Duration(min(*in.Hours, 1<<16)) * time.Hour
	}
	code, v, err := s.Access.Gate.Invite(r.Context(), inst.ID(), in.Label, currentUser(r).Username, lasts)
	s.audited(r, "access.invite", inst.ID(), shorten(in.Label), err)
	if err != nil {
		return err
	}
	p, err := s.viewPublished(r.Context(), inst.ID())
	if err != nil {
		return err
	}
	out := struct {
		inviteView
		Code string `json:"code"`
		// Address es la dirección con el código delante, lista para mandar. Sin túnel es null: el
		// código viaja en el nombre, y una IP no lo tiene.
		Address *string `json:"address"`
	}{inviteView{v.ID, v.Label, v.ExpiresAt}, code, nil}
	if p.Address != nil && p.Enabled {
		address := code + "." + *p.Address
		out.Address = &address
	}
	s.writeJSON(w, http.StatusCreated, out)
	return nil
}

// ---- túnel ----

func (s *Server) viewPublished(ctx context.Context, id string) (publishedView, error) {
	p, _, err := s.Access.Tunnel.Published(ctx, id)
	v := publishedView{Enabled: p.Enabled, Name: p.Name, Open: p.Open, Phase: s.Access.Tunnel.Status().Phase, Error: p.Error}
	if p.Address != "" {
		v.Address = &p.Address
	}
	return v, err
}

func (s *Server) publishInstance(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Enabled *bool  `json:"enabled"`
		Name    string `json:"name"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Enabled == nil {
		return badRequest("enabled", "falta decir si se publica o no")
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	name := strings.ToLower(strings.TrimSpace(in.Name))
	if name == "" { // sin nombre, el que ya tenía
		p, _, err := s.Access.Tunnel.Published(r.Context(), inst.ID())
		if err != nil {
			return err
		}
		name = p.Name
	}
	err = s.Access.Tunnel.Publish(r.Context(), inst.ID(), name, *in.Enabled)
	detail := "retirado"
	if *in.Enabled {
		detail = "publicado como " + name
	}
	s.audited(r, "tunnel.publish", inst.ID(), shorten(detail), err)
	if err != nil {
		return err
	}
	v, err := s.viewPublished(r.Context(), inst.ID())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

type tunnelView struct {
	Phase      tunnel.Phase `json:"phase"`
	Relay      string       `json:"relay"`
	Domain     string       `json:"domain"`
	Account    string       `json:"account"`
	MaxTunnels int          `json:"max_tunnels"`
	Since      *time.Time   `json:"since"`
	LatencyMS  *int64       `json:"latency_ms"`
	Players    int          `json:"players"`
	BytesIn    int64        `json:"bytes_in"`
	BytesOut   int64        `json:"bytes_out"`
	Error      string       `json:"error"`
}

func (s *Server) getTunnel(w http.ResponseWriter, _ *http.Request) error {
	st := s.Access.Tunnel.Status()
	v := tunnelView{Phase: st.Phase, Relay: st.Relay, Domain: st.Domain, Account: st.Account, MaxTunnels: st.MaxTunnels,
		Since: st.Since, Players: st.Players, BytesIn: st.In, BytesOut: st.Out, Error: st.Error}
	if st.Latency > 0 {
		ms := max(1, st.Latency.Milliseconds())
		v.LatencyMS = &ms
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) pairTunnel(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Code string `json:"code"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), pairTimeout)
	defer cancel()
	err := s.Access.Tunnel.Pair(ctx, in.Code)
	// El código no se anota: mientras no se use, es una credencial.
	s.audited(r, "tunnel.pair", s.tunnelHost(), "", err)
	if err != nil {
		return err
	}
	return s.getTunnel(w, r)
}

// tunnelHost es el relay vinculado, para la auditoría.
func (s *Server) tunnelHost() string {
	host, _, _ := net.SplitHostPort(s.Access.Tunnel.Status().Relay)
	return host
}

func (s *Server) pauseTunnel(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Paused *bool `json:"paused"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Paused == nil {
		return badRequest("paused", "falta decir si se pausa o se reanuda")
	}
	err := s.Access.Tunnel.Pause(r.Context(), *in.Paused)
	detail := "reanudado"
	if *in.Paused {
		detail = "en pausa"
	}
	s.audited(r, "tunnel.pause", s.tunnelHost(), detail, err)
	if err != nil {
		return err
	}
	return s.getTunnel(w, r)
}

func (s *Server) unpairTunnel(w http.ResponseWriter, r *http.Request) error {
	host := s.tunnelHost()
	err := s.Access.Tunnel.Unpair(r.Context())
	s.audited(r, "tunnel.unpair", host, "", err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
