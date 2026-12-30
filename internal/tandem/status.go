package tandem

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/task"
)

// Where es dónde está el turno de un servidor.
type Where string

// Sitios.
const (
	WhereNone      Where = "none"      // nadie lo tiene encendido
	WhereHere      Where = "here"      // este equipo
	WhereElsewhere Where = "elsewhere" // otro equipo
	WhereStale     Where = "stale"     // otro equipo que no da señales: su dueña puede tomar el control
	WhereUnknown   Where = "unknown"   // no se sabe todavía
)

// Problem es algo que impide sincronizar.
type Problem struct {
	Message string            `json:"message"`
	Code    string            `json:"code,omitempty"`
	Params  map[string]string `json:"params,omitempty"`
}

// Status es cómo va la sincronización de un servidor. Su JSON es parte del contrato de la API.
type Status struct {
	On    bool  `json:"on"`
	Where Where `json:"where"`
	// Device es el equipo que lo tiene. Solo se enseña a su dueña.
	Device string `json:"device,omitempty"`
	// Finishing indica que el otro equipo ya lo apagó y está subiendo lo último.
	Finishing bool  `json:"finishing,omitempty"`
	Phase     Phase `json:"phase,omitempty"`
	Done      int64 `json:"done"`
	Total     int64 `json:"total"`
	// SavedAt es cuándo estaba en la nube todo lo de este equipo.
	SavedAt *time.Time `json:"saved_at"`
	// CloudAt es cuándo se guardó lo último que hay en la nube. Solo se busca si el otro equipo no da señales.
	CloudAt *time.Time `json:"cloud_at,omitempty"`
	// Pending indica que aquí puede haber cambios sin subir.
	Pending      bool       `json:"pending"`
	OfflineSince *time.Time `json:"offline_since,omitempty"`
	CheckedAt    *time.Time `json:"checked_at"`
	// Loose indica que se encendió sin Internet y sin comprobar si estaba en otro equipo.
	Loose bool `json:"loose,omitempty"`
	// Saving indica que falta poner a salvo lo de aquí antes de poder encenderlo.
	Saving bool `json:"saving_copy,omitempty"`
	// OnlyStopped indica que el juego no sabe pausar el guardado: se sube al apagarlo.
	OnlyStopped bool           `json:"only_stopped,omitempty"`
	Problem     *Problem       `json:"problem,omitempty"`
	Copies      []SeparateCopy `json:"copies,omitempty"`
}

const lookEvery = 30 * time.Second

// Status dice cómo va un servidor con lo que ya se sabe. Con refresh, si hace rato que no se mira, manda mirar la nube: eso
// escribe un latido en el Drive de su dueña, así que solo se pide para ella.
func (s *Service) Status(id string, refresh bool) Status {
	sv := s.get(id)
	if sv == nil {
		return Status{Where: WhereNone}
	}
	a := s.account(sv.owner)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	staleAt := now.Sub(a.at) >= lookEvery || now.Before(a.at)
	staleTry := now.Sub(a.tried) >= lookEvery || now.Before(a.tried)
	if refresh && staleAt && staleTry && !a.looking && !s.closed {
		a.looking = true
		s.wg.Go(func() { s.glance(a) })
	}
	out := Status{On: true, Phase: sv.phase, Done: sv.done, Total: sv.total, SavedAt: sv.SavedAt, Loose: sv.Loose, Saving: sv.Evicted,
		OnlyStopped: sv.coldOnly, Copies: slices.Clone(sv.Copies), Problem: explain(sv.problem)}
	if !a.offline.IsZero() {
		since := a.offline
		out.OfflineSince = &since
		if out.Problem == nil && a.err != nil {
			out.Problem = explain(a.err)
		}
	}
	if !a.at.IsZero() {
		at := a.at
		out.CheckedAt = &at
	}
	out.Pending = sv.Held != nil && !sv.Behind || sv.Loose || sv.Evicted
	s.locate(sv, a, &out, now)
	return out
}

// locate dice dónde está el turno. Llamar con mu.
func (s *Service) locate(sv *server, a *account, out *Status, now time.Time) {
	h, taken := a.state.holder(sv.Server)
	switch {
	case sv.Held != nil && !a.state.lost(*sv.Held), sv.Loose:
		out.Where = WhereHere
		return
	case a.at.IsZero():
		out.Where = WhereUnknown
		return
	case !taken:
		out.Where = WhereNone
		return
	}
	if _, free := a.state.freed(h); free || h.Device == a.me.ID {
		// Una toma propia que no está en Held se soltó y la lista todavía no lo enseña, o no se llegó a confirmar.
		out.Where = WhereNone
		return
	}
	out.Device = a.state.label("device", h.Device)
	out.Finishing = slices.Contains(a.state.stops, h.Nonce)
	switch l, _ := a.watch.look(a.state, h.Device, a.mine, now); {
	case l == lifeGone:
		out.Where = WhereStale
		if at, ok := a.points[h.Server]; ok {
			out.CloudAt = &at
		}
	case l == lifeOn:
		out.Where = WhereElsewhere
	default:
		out.Where = WhereUnknown
	}
}

func explain(err error) *Problem {
	if err == nil {
		return nil
	}
	p := &Problem{Message: fault.Text(err)}
	if e, ok := fault.As(err); ok {
		p.Code, p.Params = e.Code, e.Params
	}
	return p
}

// glance mira la nube porque alguien abrió la pantalla.
func (s *Service) glance(a *account) {
	defer func() {
		s.mu.Lock()
		a.looking = false
		s.mu.Unlock()
	}()
	if err := s.pass(s.ctx, a); err != nil {
		return
	}
	// De los que no dan señales se busca de cuándo es lo último: es lo que hay que saber para tomar el control.
	stale := false
	for _, sv := range s.all() {
		if sv.owner != a.user {
			continue
		}
		var st Status
		s.mu.Lock()
		s.locate(sv, a, &st, s.Now())
		s.mu.Unlock()
		stale = stale || st.Where == WhereStale
	}
	if !stale {
		return
	}
	if _, err := s.stock(s.ctx, a); err != nil {
		s.Log.Debug("mirar lo guardado", "error", err)
	}
}

// shelf es lo que hay guardado de un servidor.
type shelf struct {
	data []stored
	size int64
}

// stock lee lo guardado de todos los servidores de una cuenta.
func (s *Service) stock(ctx context.Context, a *account) (map[string]shelf, error) {
	remote, err := s.Cloud.Open(ctx, a.user)
	if err != nil {
		return nil, err
	}
	entries, err := remote.Folder(ctx, dataDir)
	if err != nil {
		return nil, s.Cloud.Explain(ctx, err)
	}
	lists, out := map[string][]cloud.Entry{}, map[string]shelf{}
	for _, e := range entries {
		if server, name, ok := strings.Cut(e.Path, "/"); ok && idForm.MatchString(server) {
			lists[server] = append(lists[server], cloud.Entry{Path: name, Size: e.Size, At: e.At})
		}
	}
	points := map[string]time.Time{}
	s.mu.Lock()
	defer s.mu.Unlock()
	for server, list := range lists {
		x := shelf{data: parseData(list)}
		for _, f := range x.data {
			x.size += f.size
		}
		out[server] = x
		h, ok := a.state.holder(server)
		if !ok {
			continue
		}
		last := latest(h, x.data)
		for _, f := range x.data {
			if !last.none() && f.point == last && !f.at.IsZero() && !a.mine.At.IsZero() {
				points[server] = s.here(a, f.at)
			}
		}
	}
	a.points = points
	return out, nil
}

// here pasa una fecha de la nube al reloj de este equipo, que puede ir mal. Llamar con mu.
func (s *Service) here(a *account, at time.Time) time.Time {
	return a.at.Add(-max(0, a.mine.At.Sub(at))).UTC().Truncate(time.Second)
}

// Found es un servidor guardado en la nube de una cuenta.
type Found struct {
	Server string `json:"server"`
	Name   string `json:"name"`
	// Instance es el de este equipo que lo sincroniza, si lo hay.
	Instance string     `json:"instance,omitempty"`
	Where    Where      `json:"where"`
	Device   string     `json:"device,omitempty"`
	SavedAt  *time.Time `json:"saved_at"`
	Size     int64      `json:"size"`
}

// Servers da los servidores que hay en la nube de una cuenta.
func (s *Service) Servers(ctx context.Context, user string) ([]Found, error) {
	a := s.account(user)
	s.mu.Lock()
	old := s.Now().Sub(a.at) >= lookEvery || s.Now().Before(a.at)
	s.mu.Unlock()
	if old {
		if err := s.pass(ctx, a); err != nil {
			return nil, err
		}
	}
	shelves, err := s.stock(ctx, a)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	linked := map[string]*server{}
	for _, sv := range s.servers {
		if sv.owner == user {
			linked[sv.Server] = sv
		}
	}
	out := []Found{}
	for id, x := range shelves {
		h, ok := a.state.holder(id)
		if !ok || !slices.ContainsFunc(x.data, func(f stored) bool { return !f.point.none() }) {
			continue
		}
		f := Found{Server: id, Name: a.state.label("server", id), Size: x.size}
		if at, ok := a.points[id]; ok {
			f.SavedAt = &at
		}
		var st Status
		sv := linked[id]
		if sv == nil {
			sv = &server{link: link{Server: id}}
		}
		f.Instance = sv.id
		s.locate(sv, a, &st, s.Now())
		f.Where, f.Device = st.Where, a.state.label("device", h.Device)
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b Found) int { return strings.Compare(a.Name+a.Server, b.Name+b.Server) })
	return out, nil
}

var errNoServer = fault.WithCode(fault.NotFound("ese servidor no está en tu nube"), "sync.not_found", nil)

// Bringing es el servidor que se está creando en este equipo.
type Bringing struct {
	Instance string    `json:"instance"`
	Task     task.Task `json:"task"`
}

// Use trae a este equipo un servidor de la nube. No necesita el turno: solo lee un punto, que nunca cambia.
func (s *Service) Use(ctx context.Context, owner, server, user string) (Bringing, error) {
	a := s.account(owner)
	if !idForm.MatchString(server) {
		return Bringing{}, errNoServer
	}
	if err := s.pass(ctx, a); err != nil {
		return Bringing{}, err
	}
	shelves, err := s.stock(ctx, a)
	if err != nil {
		return Bringing{}, err
	}
	for _, sv := range s.all() {
		if sv.owner == owner && s.read(sv).Server == server {
			return Bringing{}, conflict("sync.already_here", "ese servidor ya está en este equipo", nil)
		}
	}
	st := s.state(a)
	h, ok := st.holder(server)
	if !ok {
		return Bringing{}, errNoServer
	}
	data := shelves[server].data
	target := latest(h, data)
	if f, ok := st.freed(h); ok {
		target = f.Last
	}
	if target.none() {
		return Bringing{}, conflict("sync.empty", "el otro equipo todavía no terminó de subirlo", nil)
	}
	if !slices.ContainsFunc(data, func(x stored) bool { return x.point == target }) {
		return Bringing{}, errNotYet
	}
	remote, err := s.Cloud.Open(ctx, owner)
	if err != nil {
		return Bringing{}, err
	}
	p, err := s.readPoint(ctx, remote, server, target)
	if err != nil {
		return Bringing{}, err
	}
	return s.adopt(ctx, owner, user, remote, p, link{Server: server, Seen: h.Epoch})
}

func (s *Service) adopt(ctx context.Context, owner, user string, remote cloud.Remote, p point, l link) (Bringing, error) {
	inst, release, err := s.Manager.Settle(ctx, owner, p.Server)
	if err != nil {
		return Bringing{}, err
	}
	discard := func() {
		release()
		if sv := s.get(inst.ID()); sv != nil {
			s.forget(sv)
		}
		ctx := context.Background()
		if err := errors.Join(s.Backups.Forget(ctx, inst.ID()), s.Manager.Purge(ctx, inst.ID())); err != nil {
			s.Log.Error("borrar un servidor que no se pudo traer", "instance", inst.ID(), "error", err)
		}
	}
	if err := s.attach(ctx, inst, l); err != nil {
		discard()
		return Bringing{}, err
	}
	sv := s.get(inst.ID())
	placed := false
	t, err := s.Tasks.Start(task.Spec{Instance: inst.ID(), Kind: UseKind, User: user, Network: true,
		Run: func(ctx context.Context, progress *task.Progress) error {
			if err := sv.lock(ctx); err != nil {
				return err
			}
			defer sv.unlock()
			defer s.step(sv, PhaseNone, 0)
			j := &job{s: s, sv: sv, inst: inst, p: progress}
			if err := j.bring(ctx, remote, p.Ref); err != nil {
				return err
			}
			placed = true
			return j.ready(ctx)
		},
		After: func(err error) {
			switch {
			case err == nil:
				inst.SetInstalled("")
				release()
			case placed:
				inst.SetInstalled("no se pudo terminar de instalar; usa «Reinstalar»")
				release()
			default:
				discard()
			}
			s.Audit(user, "sync.use_end", inst.ID(), l.Server, err)
		}})
	if err != nil {
		discard()
		return Bringing{}, err
	}
	return Bringing{inst.ID(), t}, nil
}

// Remove borra de la nube todo lo de un servidor. Va a la papelera de Drive.
func (s *Service) Remove(ctx context.Context, owner, server string) error {
	if !idForm.MatchString(server) {
		return errNoServer
	}
	for _, sv := range s.all() {
		if sv.owner == owner && s.read(sv).Server == server {
			return conflict("sync.still_on", "deja de sincronizarlo en este equipo antes de borrarlo de la nube", nil)
		}
	}
	a := s.account(owner)
	if err := s.pass(ctx, a); err != nil {
		return err
	}
	st := s.state(a)
	h, ok := st.holder(server)
	if !ok {
		return errNoServer
	}
	if _, free := st.freed(h); !free {
		if err := (&job{s: s, how: howTake}).gone(a, st, h); err != nil {
			return err
		}
	}
	remote, err := s.Cloud.Open(ctx, owner)
	if err != nil {
		return err
	}
	entries, err := remote.Folder(ctx, path.Join(dataDir, server))
	if err != nil {
		return s.Cloud.Explain(ctx, err)
	}
	var names []string
	for _, e := range entries {
		if !fs.ValidPath(e.Path) || e.Path == "." || strings.ContainsAny(e.Path, "\r\n\\") {
			continue
		}
		names = append(names, path.Join(dataDir, server, e.Path))
	}
	// El estado va después: si se corta, el servidor se sigue viendo y se puede volver a borrar.
	var marks []string
	for _, c := range st.claims {
		if c.Server == server {
			marks = append(marks, path.Join(stateDir, c.name()), path.Join(stateDir, c.stopName()))
		}
	}
	for _, f := range st.frees {
		if f.Server == server {
			marks = append(marks, path.Join(stateDir, f.name()))
		}
	}
	for _, l := range st.labels {
		if l.Kind == "server" && l.ID == server {
			marks = append(marks, path.Join(stateDir, l.name()))
		}
	}
	for _, list := range [][]string{names, marks} {
		if len(list) == 0 {
			continue
		}
		if err := remote.Delete(ctx, list, true); err != nil {
			return s.Cloud.Explain(ctx, err)
		}
	}
	return nil
}
