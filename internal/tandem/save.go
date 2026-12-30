package tandem

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
)

const (
	saveEvery = 5 * time.Minute
	// saveShare: entre punto y punto pasan al menos estas veces lo que tardó el anterior.
	saveShare = 4
	// retryFreeze es lo que se espera si el juego no confirmó que guardó.
	retryFreeze = 15 * time.Minute
	warnOffline = 5 * time.Minute

	firstRetry = 30 * time.Second
	maxRetry   = 15 * time.Minute

	// spare es lo que debe quedar libre en la nube después de subir.
	spare = 500 << 20

	// speedShare es la parte de la velocidad medida que se usa, para no dejar sin Internet a quien juega.
	speedShare  = 0.7
	measureSize = 8 << 20
	measureFor  = 24 * time.Hour
)

const savingWhy = "se está guardando para tus otros equipos; espera un momento"

// tend atiende a un servidor: sube, suelta el turno o pone a salvo lo que haga falta. Quien llama tiene su turno de trabajo.
func (s *Service) tend(ctx context.Context, sv *server) {
	inst, err := s.Manager.Get(sv.id)
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.set(sv, func(sv *server) { sv.cancel = cancel })
	err = (&job{s: s, sv: sv, inst: inst}).tend(ctx)
	s.step(sv, PhaseNone, 0)
	if ctx.Err() != nil || errors.Is(err, errWait) {
		return
	}
	if errors.Is(err, errLost) {
		s.Poke() // el siguiente repaso lo pone a salvo
		return
	}
	if err != nil {
		s.Log.Warn("sincronizar", "instance", sv.id, "error", err)
	}
	s.set(sv, func(sv *server) {
		if sv.problem = err; err == nil {
			sv.fails, sv.retryAt = 0, time.Time{}
			return
		}
		sv.fails++
		sv.retryAt = s.Now().Add(backoff(sv.fails))
	})
}

// errWait es que todavía no toca hacer nada: lo que se sabía sigue igual.
var errWait = errors.New("no toca")

func backoff(fails int) time.Duration {
	d := min(maxRetry, firstRetry<<min(fails-1, 10))
	return d/2 + rand.N(d/2+1)
}

func (j *job) tend(ctx context.Context) error {
	s, sv := j.s, j.sv
	a := s.account(sv.owner)
	s.mu.Lock()
	offline, st, retry := a.offline, a.state, sv.retryAt
	s.mu.Unlock()
	if !offline.IsZero() {
		j.warnOffline(offline)
		return errWait
	}
	remote, err := s.Cloud.Open(ctx, sv.owner)
	if err != nil {
		return err
	}
	l := s.read(sv)
	if l.Held != nil && st.lost(*l.Held) {
		return j.evict(ctx, remote, st)
	}
	if s.Now().Before(retry) {
		return errWait
	}
	if err := j.settle(ctx, remote); err != nil {
		return err
	}
	l = s.read(sv)
	switch {
	case l.Evicted:
		return j.evict(ctx, remote, st)
	case l.Held != nil && l.Behind:
		return j.release(ctx, remote, l.Held.Base)
	case l.Held != nil:
		return j.keepUp(ctx, remote)
	case l.Loose:
		return j.regularize(ctx, a, remote, st)
	case l.Seen == 0:
		h, _ := st.holder(l.Server) // solo puede ser una toma propia que no se llegó a confirmar
		return j.claim(ctx, a, remote, h.Epoch, ref{})
	}
	return nil
}

func (j *job) warnOffline(since time.Time) {
	if j.s.Now().Sub(since) < warnOffline || !j.inst.Online() {
		return
	}
	j.s.mu.Lock()
	said := j.sv.saidOffline.Equal(since)
	j.sv.saidOffline = since
	j.s.mu.Unlock()
	if !said {
		j.inst.Say("Sin conexión con tu nube. Si enciendes este servidor en otro equipo, lo de aquí quedará como copia aparte.")
	}
}

// keepUp guarda lo que toque de un servidor que tiene el turno aquí.
func (j *job) keepUp(ctx context.Context, remote cloud.Remote) error {
	s, sv := j.s, j.sv
	now := s.Now()
	if j.inst.Online() {
		s.set(sv, func(sv *server) { sv.idleSince = time.Time{} })
		if err := j.noteStop(ctx, remote, false); err != nil {
			return err
		}
		s.mu.Lock()
		due := !now.Before(sv.saveAt)
		s.mu.Unlock()
		if !due || j.inst.View().State != instance.StateRunning {
			return nil
		}
		return j.hot(ctx, remote)
	}
	if !j.inst.Quiet() {
		s.set(sv, func(sv *server) { sv.idleSince = time.Time{} })
		return nil
	}
	s.mu.Lock()
	if sv.idleSince.IsZero() {
		sv.idleSince = now
	}
	waited := now.Sub(sv.idleSince) >= settleQuiet
	s.mu.Unlock()
	if !waited {
		return nil
	}
	return j.wrapUp(ctx)
}

// noteStop pone o quita la nota de que se está subiendo lo último.
func (j *job) noteStop(ctx context.Context, remote cloud.Remote, on bool) error {
	held := j.s.read(j.sv).Held
	j.s.mu.Lock()
	noted := j.sv.stopNoted
	j.s.mu.Unlock()
	if held == nil || noted == on {
		return nil
	}
	var err error
	if on {
		err = j.s.mark(ctx, remote, held.stopName())
	} else {
		err = remote.Delete(ctx, []string{path.Join(stateDir, held.stopName())}, false)
	}
	if err != nil {
		return j.s.Cloud.Explain(ctx, err)
	}
	j.s.set(j.sv, func(sv *server) { sv.stopNoted = on })
	return nil
}

// stager prepara el siguiente punto de la carpeta.
func (j *job) stager(ctx context.Context, hot bool) (*stager, error) {
	held := j.s.read(j.sv).Held
	if held == nil {
		return nil, errLost
	}
	work := j.s.work(j.sv.id)
	old := readTable(j.s.Sealer, work)
	if old.Point != held.Base && old.Point.Nonce != held.Nonce {
		return nil, errBehind // no parte de lo último: subirlo lo taparía
	}
	exclude := j.inst.Template().Backup.Exclude
	if exclude == nil {
		exclude = []string{}
	}
	return &stager{ctx: ctx, seal: j.s.Sealer, dir: j.inst.Dir(), work: work, old: old, hot: hot, server: j.inst.Travel(), exclude: exclude,
		claim: *held, device: held.Device}, nil
}

// pending da lo que quedó preparado de este turno. Lo de otro turno ya no vale: sigue en la carpeta, o en una copia aparte.
func (j *job) pending() (batch, bool, error) {
	work := j.s.work(j.sv.id)
	b, ok := readBatch(work)
	held := j.s.read(j.sv).Held
	if ok && held != nil && b.Ref.Nonce == held.Nonce {
		return b, true, nil
	}
	return batch{}, false, dropBatch(work)
}

// hot guarda con el juego encendido. Solo si confirma que dejó de escribir; si no, se salta el turno.
func (j *job) hot(ctx context.Context, remote cloud.Remote) error {
	s, sv := j.s, j.sv
	began := s.Now()
	b, ok, err := j.pending()
	if err != nil {
		return err
	}
	if !ok {
		var none bool
		none, err = j.freeze(ctx)
		if err != nil || none {
			if err == nil {
				s.saved(sv, began)
			}
			return err
		}
		if b, ok = readBatch(s.work(sv.id)); !ok {
			return nil // no confirmó el guardado o había otra operación: ya se puso cuándo volver
		}
	}
	if err := j.upload(ctx, remote, b); err != nil {
		return err
	}
	s.saved(sv, began)
	return nil
}

func (s *Service) saved(sv *server, began time.Time) {
	now := s.Now()
	at := began.UTC().Truncate(time.Second)
	if err := s.change(sv, func(l *link) { l.SavedAt = &at }); err != nil {
		s.Log.Warn("apuntar el último guardado", "instance", sv.id, "error", err)
	}
	s.set(sv, func(sv *server) { sv.saveAt = now.Add(max(saveEvery, saveShare*now.Sub(began))) })
}

func (j *job) freeze(ctx context.Context) (none bool, err error) {
	s, sv := j.s, j.sv
	free, err := s.Tasks.Keep(sv.id, savingWhy)
	if err != nil {
		return false, nil // hay una copia, una restauración o una actualización: se salta este turno
	}
	defer free()
	release, err := j.inst.Use()
	if err != nil {
		return false, nil
	}
	defer release()
	g, err := j.stager(ctx, true)
	if err != nil {
		return false, err
	}
	j.step(PhaseReading, "", "", 0)
	ran := false
	err = s.Backups.Frozen(ctx, j.inst, j.inst.Template().Backup, func() error {
		ran = true
		var err error
		none, err = g.stage(nil)
		return err
	})
	s.set(sv, func(sv *server) { sv.coldOnly = !ran })
	if !ran && ctx.Err() == nil {
		s.set(sv, func(sv *server) { sv.saveAt = s.Now().Add(retryFreeze) })
		return false, nil
	}
	return none, err
}

// wrapUp sube lo último de un servidor apagado, leyéndolo entero, y suelta el turno.
func (j *job) wrapUp(ctx context.Context) error {
	s, sv := j.s, j.sv
	if l := s.read(sv); l.Held == nil || l.Behind || l.Freeing != nil {
		return nil
	}
	remote, err := s.Cloud.Open(ctx, sv.owner)
	if err != nil {
		return err
	}
	if err := j.noteStop(ctx, remote, true); err != nil {
		return err
	}
	began := s.Now()
	if b, ok, err := j.pending(); err != nil {
		return err
	} else if ok {
		if err := j.upload(ctx, remote, b); err != nil {
			return err
		}
	}
	j.step(PhaseReading, "", "", 0)
	// Leerlo todo puede tardar; se hace antes de reservar para que se pueda volver a encender mientras.
	force, err := suspects(ctx, j.inst.Dir(), readTable(s.Sealer, s.work(sv.id)))
	if err != nil {
		return err
	}
	none, busy, err := j.cold(ctx, force)
	if err != nil || busy {
		return err
	}
	if !none {
		b, ok := readBatch(s.work(sv.id))
		if !ok {
			return errors.New("lo preparado para subir no está")
		}
		if err := j.upload(ctx, remote, b); err != nil {
			return err
		}
	}
	s.saved(sv, began)
	if err := j.mineStill(ctx, remote); err != nil {
		return err
	}
	return j.letGo(ctx, remote)
}

func (j *job) cold(ctx context.Context, force map[string]bool) (none, busy bool, err error) {
	free, err := j.s.Tasks.Keep(j.sv.id, savingWhy)
	if err != nil {
		return false, true, nil
	}
	defer free()
	release, err := j.inst.Seize(savingWhy)
	if err != nil {
		return false, true, nil
	}
	defer release()
	if j.inst.Online() {
		return false, true, nil
	}
	g, err := j.stager(ctx, false)
	if err != nil {
		return false, false, err
	}
	none, err = g.stage(force)
	return none, false, err
}

// letGo suelta el turno, salvo que lo hayan vuelto a encender o modificado mientras se subía.
func (j *job) letGo(ctx context.Context, remote cloud.Remote) error {
	held := j.s.read(j.sv).Held
	f := freed{held.Server, held.Epoch, held.Device, held.Nonce, readTable(j.s.Sealer, j.s.work(j.sv.id)).Point}
	if err := j.s.change(j.sv, func(l *link) { l.Freeing = &f }); err != nil {
		return err
	}
	// Desde aquí Holds dice que no. Se reserva un instante para comprobar que no se encendió ni cambió nada mientras subía.
	release, err := j.inst.Seize(savingWhy)
	if err != nil {
		return j.s.change(j.sv, func(l *link) { l.Freeing = nil })
	}
	dirty := j.inst.Online() || j.changed(ctx)
	release()
	if dirty {
		if err := j.s.change(j.sv, func(l *link) { l.Freeing = nil }); err != nil {
			return err
		}
		j.s.Poke()
		return nil
	}
	if err := j.settle(ctx, remote); err != nil {
		return err
	}
	if err := remote.Delete(ctx, []string{path.Join(stateDir, held.stopName())}, false); err != nil {
		j.s.Log.Debug("quitar la nota de subida", "error", err)
	}
	return nil
}

// changed indica si la carpeta o los ajustes cambiaron desde la tabla guardada.
func (j *job) changed(ctx context.Context) bool {
	t := readTable(j.s.Sealer, j.s.work(j.sv.id))
	if t.Point.none() {
		return true
	}
	exclude := j.inst.Template().Backup.Exclude
	if exclude == nil {
		exclude = []string{}
	}
	now, err := scan(ctx, j.inst.Dir(), exclude)
	if err != nil {
		return true
	}
	if len(now.files) != len(t.Files) || !slices.Equal(now.dirs, t.Dirs) || !sameTravel(j.inst.Travel(), t.Server) {
		return true
	}
	for name, s := range now.files {
		old, ok := t.Files[name]
		if !ok || old.Size != s.size || old.MTime != s.mtime {
			return true
		}
	}
	return false
}

// mineStill vuelve a leer la nube y comprueba que el turno siga siendo de este equipo.
func (j *job) mineStill(ctx context.Context, remote cloud.Remote) error {
	st, err := j.s.peek(ctx, j.s.account(j.sv.owner), remote)
	if err != nil {
		return err
	}
	if held := j.s.read(j.sv).Held; held == nil || st.lost(*held) {
		return errLost
	}
	return nil
}

// upload sube lo preparado: primero los paquetes y al final el punto, que es lo que lo hace existir.
func (j *job) upload(ctx context.Context, remote cloud.Remote, b batch) error {
	s, sv := j.s, j.sv
	work := s.work(sv.id)
	dir := filepath.Join(work, pendingDir)
	a := s.account(sv.owner)
	server := s.read(sv).Server
	left := slices.DeleteFunc(slices.Clone(b.Packs), func(id string) bool { return slices.Contains(b.Sent, id) })
	var need int64
	sizes := map[string]int64{}
	for _, id := range left {
		info, err := os.Stat(filepath.Join(dir, id))
		if err != nil {
			return errors.Join(err, dropBatch(work)) // se vuelve a preparar
		}
		sizes[id] = info.Size()
		need += info.Size()
	}
	free, known, err := remote.Free(ctx)
	if err != nil {
		return s.Cloud.Explain(ctx, err)
	}
	if known && free < need+spare {
		return cloud.ErrFull
	}
	j.step(PhaseUploading, "", "", need)
	for _, id := range left {
		if err := j.mineStill(ctx, remote); err != nil {
			return err
		}
		began := s.Now()
		rate := s.rate(a)
		if err := remote.Send(ctx, filepath.Join(dir, id), packName(server, id), rate); err != nil {
			return s.Cloud.Explain(ctx, err)
		}
		s.measure(a, rate, sizes[id], s.Now().Sub(began))
		b.Sent = append(b.Sent, id)
		if err := b.write(work); err != nil {
			return files.Explain(err)
		}
		j.add(sizes[id])
	}
	if err := j.mineStill(ctx, remote); err != nil {
		return err
	}
	data, err := readSealed(s.Sealer, filepath.Join(dir, pointFile))
	if err != nil {
		return errors.Join(err, dropBatch(work)) // se vuelve a preparar
	}
	if err := s.putData(ctx, remote, pointName(server, b.Ref), data); err != nil {
		return s.Cloud.Explain(ctx, err)
	}
	if err := s.savePoint(sv, b.Ref, data); err != nil {
		s.Log.Debug("guardar un punto en este disco", "error", err)
	}
	if err := finishBatch(s.Sealer, work, b); err != nil {
		return files.Explain(err)
	}
	if err := j.mineStill(ctx, remote); err != nil {
		return err
	}
	j.clean(ctx, a, remote)
	return nil
}

// rate es a cuánto se puede subir; 0, sin límite.
func (s *Service) rate(a *account) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.me.Limit > 0 {
		return a.me.Limit
	}
	if a.speed == 0 || s.Now().Sub(a.timed) > measureFor {
		return 0 // una vez al día se sube sin límite un paquete para saber cuánto da la conexión
	}
	return int64(float64(a.speed) * speedShare)
}

func (s *Service) measure(a *account, rate, size int64, took time.Duration) {
	if rate != 0 || size < measureSize || took <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a.speed, a.timed = int64(float64(size)/took.Seconds()), s.Now()
}

// evict pone a salvo lo de este equipo cuando otro tiene el turno: apaga el juego y, si hay algo que el otro no tiene, lo
// deja en un servidor aparte. Hasta que eso esté hecho no se enciende ni se toca nada.
func (j *job) evict(ctx context.Context, remote cloud.Remote, st state) error {
	s, sv := j.s, j.sv
	if err := s.change(sv, lose); err != nil {
		return err
	}
	if j.inst.Online() {
		j.inst.Say("Este servidor sigue ahora en otro equipo; aquí se apaga. Lo jugado aquí no se pierde.")
		if s.Farewell != nil {
			s.Farewell(ctx, sv.id)
		}
		if err := j.inst.Drain(ctx); err != nil {
			return err
		}
	}
	release, err := reserve(ctx, j.inst, "se está guardando aparte lo de este equipo")
	if err != nil {
		return err
	}
	defer release()
	t := readTable(s.Sealer, s.work(sv.id))
	local, err := snapshot(ctx, j.inst.Dir(), cmpExclude(t.Exclude, j.inst.Template().Backup.Exclude))
	if err != nil {
		return files.Explain(err)
	}
	at, lineage, err := j.known(ctx, remote, st)
	if err != nil {
		return err
	}
	if err := j.aside(ctx, t, local, at, lineage); err != nil {
		return err
	}
	if err := dropBatch(s.work(sv.id)); err != nil {
		return err
	}
	return s.change(sv, func(l *link) {
		l.Evicted = false
		if h, ok := st.holder(l.Server); ok {
			l.Seen = max(l.Seen, h.Epoch)
		}
	})
}

// known es lo último que tiene la nube y su historia, para saber si incluye lo de aquí. Si ese punto no se puede leer se
// da solo su nombre: como mucho sobra una copia aparte.
func (j *job) known(ctx context.Context, remote cloud.Remote, st state) (ref, []ref, error) {
	h, ok := st.holder(j.s.read(j.sv).Server)
	if !ok {
		return ref{}, nil, nil
	}
	entries, err := remote.Folder(ctx, path.Join(dataDir, h.Server))
	if err != nil {
		return ref{}, nil, j.s.Cloud.Explain(ctx, err)
	}
	at := latest(h, parseData(entries))
	if at.none() {
		return at, nil, nil
	}
	p, err := j.s.fetchPoint(ctx, remote, j.sv, at)
	if errors.Is(err, errPoint) {
		return at, nil, nil
	}
	return at, p.Lineage, err
}

// regularize consigue el turno de un servidor que se encendió sin Internet, si nadie más lo usó mientras. Si alguien lo
// usó, son dos historias: lo de aquí va aparte.
func (j *job) regularize(ctx context.Context, a *account, remote cloud.Remote, st state) error {
	l := j.s.read(j.sv)
	h, taken := st.holder(l.Server)
	have := readTable(j.s.Sealer, j.s.work(j.sv.id))
	if err := intact(l, h, taken, have.Point); err != nil {
		return err
	}
	f, free := st.freed(h)
	last := f.Last
	if !free && j.s.own(a, h) && (have.Point == h.Base || have.Point.Nonce == h.Nonce) {
		free, last = true, have.Point // la soltó este equipo y la nube todavía no lo enseña
	}
	if !taken || (free && last == have.Point && !have.Aside) {
		return j.claim(ctx, a, remote, h.Epoch, have.Point)
	}
	return j.evict(ctx, remote, st)
}
