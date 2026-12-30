package tandem

import (
	"context"
	"path"
	"slices"
	"time"

	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// job es un trabajo con un servidor. Quien lo crea tiene su turno de trabajo (server.lock).
type job struct {
	s    *Service
	sv   *server
	inst *instance.Instance
	how  how
	p    *task.Progress
	// still indica que no se le pueden cambiar los archivos: quien llama trabaja con ellos.
	still bool
	// blocked indica que la carpeta quedó a medias: la instancia ya está bloqueada y no se suelta.
	blocked bool
}

func conflict(code, message string, params map[string]string) error {
	return fault.WithCode(fault.Conflict("%s", message), code, params)
}

var (
	// No dicen en cuál: lo puede leer cualquiera con quien se comparta. A su dueña se lo dice Status.
	errElsewhere = conflict("sync.elsewhere", "ya está funcionando en otro equipo", nil)
	errStale     = conflict("sync.stale", "lo tenía otro equipo que no da señales; su dueña puede tomar el control", nil)
	errBehind    = conflict("sync.behind", "a la nube le falta algo que este equipo ya había visto; no se tocó nada", nil)
	errNotYet    = conflict("sync.not_visible", "todavía no se ve en la nube lo último que guardó el otro equipo; prueba en un minuto", nil)
	errUnknown   = conflict("sync.checking", "no se puede saber todavía si el otro equipo sigue encendido; prueba en unos minutos", nil)
	errOffline   = conflict("sync.offline", "sin conexión con tu nube no se puede comprobar si funciona en otro equipo", nil)
	errNewer     = conflict("sync.newer", "hay una versión más nueva en la nube; enciende el servidor una vez y vuelve a intentarlo", nil)
	errLost      = conflict("sync.lost", "otro equipo tomó el control de este servidor", nil)
	errNewState  = conflict("sync.not_visible", "la nube todavía no enseña lo que acaba de guardar este equipo; prueba en un minuto", nil)
)

func (j *job) step(p Phase, text, code string, total int64) {
	j.s.step(j.sv, p, total)
	if j.p != nil {
		j.p.StepCoded(text, code, nil, total)
	}
}

func (j *job) add(n int64) {
	j.s.set(j.sv, func(sv *server) { sv.done += n })
	j.p.Add(n)
}

// acquire consigue el turno y pone en la carpeta lo último de la nube. Si no puede, deja todo como estaba.
func (j *job) acquire(ctx context.Context) error {
	s, sv := j.s, j.sv
	j.step(PhaseClaiming, "Mirando si funciona en otro equipo", "sync.step.check", 0)
	a := s.account(sv.owner)
	if err := s.pass(ctx, a); err != nil {
		return j.unreachable(ctx, err)
	}
	remote, err := s.Cloud.Open(ctx, sv.owner)
	if err != nil {
		return err
	}
	if err := j.settle(ctx, remote); err != nil {
		return err
	}
	st := s.state(a)
	l := s.read(sv)
	h, taken := st.holder(l.Server)
	switch {
	case l.Held == nil:
	case taken && h.Nonce == l.Held.Nonce:
		if l.Behind {
			return j.catchUp(ctx, remote, l.Held.Base)
		}
		s.set(sv, func(sv *server) { sv.verified = s.Now() })
		return nil // el turno ya era de aquí, y lo último es lo de esta carpeta
	case !st.lost(*l.Held):
		return errBehind
	default:
		if err := s.change(sv, lose); err != nil {
			return err
		}
	}
	if err := intact(l, h, taken, readTable(s.Sealer, s.work(sv.id)).Point); err != nil {
		return err
	}
	target, err := j.pick(ctx, remote, a, st, h, taken)
	if err != nil {
		return err
	}
	if j.still && target != readTable(s.Sealer, s.work(sv.id)).Point {
		return errNewer
	}
	if err := j.claim(ctx, a, remote, h.Epoch, target); err != nil {
		return err
	}
	return j.catchUp(ctx, remote, target)
}

// catchUp pone en la carpeta el punto del que parte el turno. Si no puede, suelta el turno sin haber cambiado nada.
func (j *job) catchUp(ctx context.Context, remote cloud.Remote, target ref) error {
	if j.s.read(j.sv).Behind {
		if err := j.bring(ctx, remote, target); err != nil {
			limited, cancel := context.WithTimeout(context.WithoutCancel(ctx), startWait)
			defer cancel()
			if rerr := j.release(limited, remote, target); rerr != nil {
				j.s.Log.Warn("soltar el turno", "instance", j.sv.id, "error", rerr)
			}
			return err
		}
	}
	return j.s.change(j.sv, func(l *link) { l.Behind, l.Evicted, l.Loose = false, false, false })
}

// lose apunta que el turno ya no es de este equipo y que falta poner a salvo lo suyo.
func lose(l *link) { l.Held, l.Freeing, l.Behind, l.Loose, l.Evicted = nil, nil, false, false, true }

// lost dice si otro equipo se quedó con el turno. Que la toma propia no salga en la lista no basta: la nube puede tardar.
func (s state) lost(held claim) bool {
	h, ok := s.holder(held.Server)
	if !ok || h.Nonce == held.Nonce || h.Epoch < held.Epoch {
		return false
	}
	return h.Epoch > held.Epoch || slices.ContainsFunc(s.claims, func(c claim) bool { return c.Nonce == held.Nonce })
}

func (s *Service) state(a *account) state {
	s.mu.Lock()
	defer s.mu.Unlock()
	return a.state
}

// intact comprueba que a la nube no le falte nada de lo que este equipo ya vio.
func intact(l link, h claim, taken bool, have ref) error {
	if (!taken && (l.Seen > 0 || !have.none())) || (taken && h.Epoch < l.Seen) {
		return errBehind
	}
	return nil
}

// unreachable decide qué hacer sin poder ver la nube.
func (j *job) unreachable(ctx context.Context, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	l := j.s.read(j.sv)
	if l.Evicted {
		return cause
	}
	if (l.Held != nil && l.Freeing == nil && !l.Behind) || l.Loose {
		// Lo último que se supo es que el turno era de aquí: seguir jugando no necesita Internet.
		j.s.set(j.sv, func(sv *server) { sv.verified = j.s.Now() })
		return nil
	}
	if j.how != howOffline {
		return errOffline
	}
	return j.s.change(j.sv, func(l *link) { l.Loose = true })
}

// settle termina lo que quedó a medias con el turno: una toma sin confirmar o uno que se estaba soltando.
func (j *job) settle(ctx context.Context, remote cloud.Remote) error {
	l := j.s.read(j.sv)
	if t := l.Trying; t != nil {
		// No se sabe si llegó a subir ni si ganó: se suelta, que vale para los dos casos.
		if err := j.s.mark(ctx, remote, freed{t.Server, t.Epoch, t.Device, t.Nonce, t.Base}.name()); err != nil {
			return j.s.Cloud.Explain(ctx, err)
		}
		if err := j.s.change(j.sv, func(l *link) { l.Trying, l.Tried = nil, max(l.Tried, t.Epoch) }); err != nil {
			return err
		}
	}
	if f := l.Freeing; f != nil {
		if err := j.s.mark(ctx, remote, f.name()); err != nil {
			return j.s.Cloud.Explain(ctx, err)
		}
		return j.s.change(j.sv, func(l *link) { l.Held, l.Freeing, l.Behind = nil, nil, false })
	}
	return nil
}

// pick mira si se puede tomar el turno y dice de qué punto hay que partir.
func (j *job) pick(ctx context.Context, remote cloud.Remote, a *account, st state, h claim, taken bool) (ref, error) {
	if !taken {
		return ref{}, nil
	}
	entries, err := remote.Folder(ctx, path.Join(dataDir, h.Server))
	if err != nil {
		return ref{}, j.s.Cloud.Explain(ctx, err)
	}
	data := parseData(entries)
	f, loose := st.freed(h)
	target := f.Last
	if !loose {
		if err := j.gone(a, st, h); err != nil {
			return ref{}, err
		}
		target = latest(h, data)
		if have := readTable(j.s.Sealer, j.s.work(j.sv.id)).Point; have.Nonce == h.Nonce && compareRef(target, have) < 0 {
			return ref{}, errNewState // falta en la lista lo que subió este equipo: partir de lo anterior lo desharía
		}
	}
	if !target.none() && !slices.ContainsFunc(data, func(x stored) bool { return x.point == target }) {
		return ref{}, errNotYet
	}
	return target, nil
}

// gone falla si el equipo que tiene el turno sigue, o si puede seguir. Una toma de este mismo equipo que ya no recuerda no
// es de nadie más.
func (j *job) gone(a *account, st state, h claim) error {
	if j.s.own(a, h) {
		return nil
	}
	switch l, _ := j.s.look(a, st, h.Device); l {
	case lifeOn:
		return errElsewhere
	case lifeUnknown:
		return errUnknown
	default:
		if j.how != howTake {
			return errStale
		}
		return nil
	}
}

func (s *Service) look(a *account, st state, device string) (life, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return a.watch.look(st, device, a.mine, s.Now())
}

// own dice si una toma la hizo este equipo.
func (s *Service) own(a *account, c claim) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return c.Device == a.me.ID
}

// claim toma el turno: lo escribe, espera a que todos vean las tomas de los demás y comprueba que ganó.
func (j *job) claim(ctx context.Context, a *account, remote cloud.Remote, over int, base ref) error {
	s, sv := j.s, j.sv
	l := s.read(sv)
	s.mu.Lock()
	c := claim{Server: l.Server, Epoch: max(over, l.Tried, l.Seen) + 1, Device: a.me.ID, Nonce: task.NewID(), Base: base}
	s.mu.Unlock()
	if err := s.change(sv, func(l *link) { l.Trying, l.Tried = &c, c.Epoch }); err != nil {
		return err
	}
	if err := s.mark(ctx, remote, c.name()); err != nil {
		return s.Cloud.Explain(ctx, err)
	}
	if err := s.Wait(ctx, settleTime); err != nil {
		return err
	}
	st, err := s.peek(ctx, a, remote)
	if err != nil {
		return err
	}
	h, ok := st.holder(c.Server)
	if !ok || h.Nonce != c.Nonce {
		seen := slices.ContainsFunc(st.claims, func(x claim) bool { return x.Nonce == c.Nonce })
		if seen { // perdió: su toma no le sirve a nadie
			if err := remote.Delete(ctx, []string{path.Join(stateDir, c.name())}, false); err != nil {
				return s.Cloud.Explain(ctx, err)
			}
			if err := s.change(sv, func(l *link) { l.Trying = nil }); err != nil {
				return err
			}
			if s.own(a, h) {
				return errNewState // perdió contra otra suya, que la nube no enseñaba
			}
			return errElsewhere
		}
		return errNewState
	}
	// Hasta ponerse al día no se puede encender ni subir nada: se guardaría como lo último algo que no parte de ello.
	have := readTable(s.Sealer, s.work(sv.id))
	behind := have.Point != base || have.Aside
	err = s.change(sv, func(l *link) {
		l.Held, l.Trying, l.Seen, l.Behind, l.Loose = &c, nil, c.Epoch, behind, l.Loose && behind
	})
	if err == nil {
		s.set(sv, func(sv *server) {
			sv.verified, sv.idleSince, sv.saveAt, sv.stopNoted = s.Now(), time.Time{}, time.Time{}, false
			if !base.none() {
				sv.saveAt = s.Now().Add(saveEvery)
			}
		})
		s.label(ctx, remote, st, c.Server, j.inst.View().Name)
	}
	return err
}

// label pone al servidor su nombre en la nube, para que se reconozca desde otro equipo.
func (s *Service) label(ctx context.Context, remote cloud.Remote, st state, server, name string) {
	if st.label("server", server) == cutLabel(name) {
		return
	}
	if err := s.mark(ctx, remote, label{Kind: "server", ID: server, Stamp: task.NewID(), Text: name}.name()); err != nil {
		s.Log.Debug("poner nombre a un servidor en la nube", "error", err)
	}
}

// release suelta el turno diciendo que lo último es last. Antes se apunta: si no se sabe si la nota llegó, este equipo no
// puede seguir con ese turno, porque otro puede estar tomando el siguiente.
func (j *job) release(ctx context.Context, remote cloud.Remote, last ref) error {
	held := j.s.read(j.sv).Held
	if held == nil {
		return nil
	}
	f := freed{held.Server, held.Epoch, held.Device, held.Nonce, last}
	if err := j.s.change(j.sv, func(l *link) { l.Freeing = &f }); err != nil {
		return err
	}
	return j.settle(ctx, remote)
}
