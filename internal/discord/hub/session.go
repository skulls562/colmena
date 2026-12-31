package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"github.com/coder/websocket"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/discord/hublink"
)

const (
	outQueue      = 64
	maxOps        = 8 // respuestas de una Colmena que se mandan a Discord a la vez
	maxRefEdits   = 16
	maxRefFollows = 8
)

var emptyCodeHash = hublink.CodeHash("")

// session es la conexión de una Colmena. Las interacciones que se le entregan viven aquí dentro: otra Colmena no tiene
// forma de nombrarlas.
type session struct {
	id       string
	conn     *hublink.Conn
	since    time.Time
	out      chan []byte
	done     chan struct{}
	end      func()
	stopOnce sync.Once
	told     sync.WaitGroup // el cierre con motivo, para no cortarlo antes de que salga
	pace     *rate.Limiter
	ops      chan struct{}

	stranger bool // sin nadie vinculado; con el cerrojo de server

	mu   sync.Mutex
	refs map[string]*ref
}

// ref es una interacción entregada, que espera respuesta.
type ref struct {
	in      discord.Incoming
	expires time.Time
	// linking es que lleva un código y aún no se confirmó: quien escribió todavía no está unido a esta Colmena.
	linking      bool
	edits        int
	follows      int
	answered     chan struct{} // se cierra con la primera respuesta admitida
	markAnswered func()
}

func newSession(id string, conn *hublink.Conn, l limits, stranger bool) *session {
	done := make(chan struct{})
	return &session{
		id: id, conn: conn, since: time.Now(), stranger: stranger,
		out: make(chan []byte, outQueue), done: done, end: sync.OnceFunc(func() { close(done) }),
		pace: rate.NewLimiter(l.frames, l.frameBurst), ops: make(chan struct{}, maxOps), refs: map[string]*ref{},
	}
}

func (x *session) add(in discord.Incoming, linking bool) (string, *ref) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for len(x.refs) >= maxRefs {
		delete(x.refs, slices.MinFunc(slices.Collect(maps.Keys(x.refs)), func(a, b string) int { return x.refs[a].expires.Compare(x.refs[b].expires) }))
	}
	id := strings.ToLower(rand.Text())
	answered := make(chan struct{})
	r := &ref{in: in, expires: time.Now().Add(refLife), linking: linking, answered: answered, markAnswered: sync.OnceFunc(func() { close(answered) })}
	x.refs[id] = r
	return id, r
}

func (x *session) forgetExpired(now time.Time) {
	x.mu.Lock()
	defer x.mu.Unlock()
	maps.DeleteFunc(x.refs, func(_ string, r *ref) bool { return now.After(r.expires) })
}

// answer da la interacción que se quiere contestar. Las sugerencias solo se contestan con sugerencias, y una vez.
func (x *session) answer(id string, suggest bool) (r *ref, linking, ok bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	r = x.refs[id]
	if r == nil || time.Now().After(r.expires) || suggest != (r.in.Kind == hublink.KindSuggest) {
		return nil, false, false
	}
	if suggest {
		delete(x.refs, id)
		r.markAnswered()
	}
	return r, r.linking, true
}

// drop olvida una interacción entregada que falló o no llegó a enviarse.
func (x *session) drop(id string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if r := x.refs[id]; r != nil {
		r.linking = false
		delete(x.refs, id)
	}
}

// expireLinking anula un /vincular que ya caducó sin confirmarse.
func (x *session) expireLinking(id string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if r := x.refs[id]; r != nil && r.linking {
		r.linking = false
		delete(x.refs, id)
	}
}

// consumeLinking gasta el único aviso de rechazo de un /vincular no confirmado, impidiendo confirmarlo o reeditarlo.
func (x *session) consumeLinking(id string) (*ref, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	r := x.refs[id]
	if r == nil || !r.linking || time.Until(r.expires) < refLife-linkWithin {
		return nil, false
	}
	r.linking = false
	delete(x.refs, id)
	r.markAnswered()
	return r, true
}

// reserve descuenta una edición o mensaje aparte de una interacción ya vinculada.
func (x *session) reserve(id string, follow bool) (*ref, hublink.Refusal) {
	x.mu.Lock()
	defer x.mu.Unlock()
	r := x.refs[id]
	if r == nil || r.linking || time.Now().After(r.expires) || r.in.Kind == hublink.KindSuggest {
		return nil, hublink.Expired
	}
	if follow {
		if r.follows >= maxRefFollows {
			return nil, hublink.Busy
		}
		r.follows++
	} else {
		if r.edits >= maxRefEdits {
			return nil, hublink.Busy
		}
		r.edits++
	}
	r.markAnswered()
	return r, ""
}

// confirm gasta la espera de un código. Solo vale para una interacción que lo llevaba, a tiempo y una vez.
func (x *session) confirm(id string) (person string, ok bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	r := x.refs[id]
	if r == nil || !r.linking || time.Until(r.expires) < refLife-linkWithin {
		return "", false
	}
	r.linking = false
	return r.in.Person, true
}

// attend mueve los mensajes de una conexión hasta que se corta.
func (s *server) attend(x *session) {
	ctx, cancel := context.WithCancel(s.ctx)
	var work sync.WaitGroup
	defer work.Wait()
	defer cancel()
	defer func() {
		if s.ctx.Err() != nil { // al parar hay que decir por qué: cortar aquí se adelantaría al aviso
			s.stop(x, websocket.StatusGoingAway)
			x.told.Wait()
			return
		}
		x.conn.CloseNow()
	}()
	work.Go(func() { x.conn.KeepAlive(ctx) })
	work.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case frame := <-x.out:
				if x.conn.Write(ctx, frame) != nil {
					x.conn.CloseNow()
					return
				}
			}
		}
	})
	// La lectura no depende de ctx: cancelarla cortaría sin decir por qué, y al parar ya se cierra cada conexión.
	read := context.WithoutCancel(s.ctx)
	for {
		if x.pace.Wait(ctx) != nil {
			return
		}
		f, err := x.conn.Read(read)
		if err == nil {
			err = s.frame(ctx, x, f, &work)
		}
		if err != nil {
			if errors.Is(err, hublink.ErrProtocol) {
				s.log.Warn("una Colmena mandó algo que no se entiende", "colmena", x.id)
				x.conn.Close(hublink.CloseProtocol)
			}
			return
		}
	}
}

// frame atiende un mensaje de una Colmena. Un error es que no se entiende y cierra la conexión; lo que se entiende pero no
// se admite se contesta con el motivo.
func (s *server) frame(ctx context.Context, x *session, f hublink.Frame, work *sync.WaitGroup) error {
	reply := func(why hublink.Refusal) { s.tell(x, hublink.TypeResult, f.ID, hublink.Result{Error: why}) }
	// Lo que pasa por Discord va aparte, para no dejar de leer mientras contesta.
	aside := func(do func(context.Context) hublink.Refusal) {
		select {
		case x.ops <- struct{}{}:
			work.Go(func() {
				defer func() { <-x.ops }()
				ctx, cancel := context.WithTimeout(ctx, restWithin)
				defer cancel()
				reply(do(ctx))
			})
		default:
			reply(hublink.Busy)
		}
	}
	switch f.Type {
	case hublink.TypeCode:
		in, err := hublink.Decode[hublink.Code](f.Data)
		if err != nil {
			return err
		}
		reply(s.announce(x, in))
	case hublink.TypeLinked:
		in, err := hublink.Decode[hublink.Ref](f.Data)
		if err != nil {
			return err
		}
		reply(s.linked(ctx, x, in.Ref))
	case hublink.TypeUnlink:
		in, err := hublink.Decode[hublink.Person](f.Data)
		if err != nil {
			return err
		}
		// Igual si no estaba: no se cuenta nada de quien es de otra Colmena.
		if _, err := s.db.unlink(ctx, in.Person, x.id); err != nil {
			s.log.Error("desvincular a una persona", "error", err)
			reply(hublink.Failed)
			return nil
		}
		reply("")
	case hublink.TypeEdit, hublink.TypeFollow:
		in, err := hublink.Decode[hublink.Answer](f.Data)
		if err != nil {
			return err
		}
		aside(func(ctx context.Context) hublink.Refusal { return s.message(ctx, x, in, f.Type == hublink.TypeFollow) })
	case hublink.TypeChoices:
		in, err := hublink.Decode[hublink.Choices](f.Data)
		if err != nil {
			return err
		}
		aside(func(ctx context.Context) hublink.Refusal { return s.choices(ctx, x, in) })
	case hublink.TypeDirect:
		in, err := hublink.Decode[hublink.Direct](f.Data)
		if err != nil {
			return err
		}
		aside(func(ctx context.Context) hublink.Refusal { return s.direct(ctx, x, in) })
	default:
		return hublink.ErrProtocol
	}
	return nil
}

func (s *server) announce(x *session, in hublink.Code) hublink.Refusal {
	if raw, err := hex.DecodeString(in.Hash); err != nil || len(raw) != 32 || in.Hash != strings.ToLower(in.Hash) ||
		in.Hash == emptyCodeHash || in.Seconds < 1 || in.Seconds > int(hublink.MaxCodeLife/time.Second) {
		return hublink.Refused
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now, mine := time.Now(), 0
	maps.DeleteFunc(s.codes, func(_ string, c code) bool { return now.After(c.expires) })
	for _, c := range s.codes {
		if c.from == x {
			mine++
		}
	}
	if _, taken := s.codes[in.Hash]; taken || s.sessions[x.id] != x {
		return hublink.Refused // el primero que lo anunció se lo queda
	}
	if mine >= maxCodes {
		return hublink.Busy
	}
	s.codes[in.Hash] = code{x, now.Add(time.Duration(in.Seconds) * time.Second)}
	return ""
}

func (s *server) linked(ctx context.Context, x *session, id string) hublink.Refusal {
	person, ok := x.confirm(id)
	if !ok {
		return hublink.Expired
	}
	before, err := s.db.link(ctx, person, x.id, time.Now())
	if err != nil {
		x.drop(id)
		if !errors.Is(err, errNotNow) {
			s.log.Error("guardar un vínculo", "error", err)
			return hublink.Failed
		}
		return hublink.Refused
	}
	s.mu.Lock()
	x.stranger = false
	s.mu.Unlock()
	if before != "" {
		s.unlinked(before, person)
	}
	return ""
}

// tagFor da la marca de los botones de una persona si está unida a esta Colmena. Se mira cada vez en la base de datos:
// desvincular, bloquear o suspender vale desde ese momento.
func (s *server) tagFor(ctx context.Context, x *session, person string) (string, hublink.Refusal) {
	to, err := s.db.routeOf(ctx, person)
	if err != nil {
		s.log.Error("buscar un vínculo", "error", err)
		return "", hublink.Failed
	}
	if to.colmena != x.id {
		return "", hublink.Unlinked
	}
	return to.tag, ""
}

// message manda la respuesta a una interacción que se entregó a esta conexión.
func (s *server) message(ctx context.Context, x *session, in hublink.Answer, follow bool) hublink.Refusal {
	r, linking, ok := x.answer(in.Ref, false)
	if !ok {
		return hublink.Expired
	}
	if linking {
		// Con el código sin confirmar solo cabe decir por escrito una vez que no valía.
		if follow {
			return hublink.Refused
		}
		m, ok := rebuild(in.Message, "")
		if !ok {
			return hublink.Refused
		}
		blocked, err := s.db.isBlocked(ctx, r.in.Person)
		if err != nil {
			s.log.Error("buscar a una persona", "error", err)
			return hublink.Failed
		}
		disabled, err := s.db.isDisabled(ctx, x.id)
		if err != nil {
			s.log.Error("comprobar una Colmena", "error", err)
			return hublink.Failed
		}
		if blocked || disabled {
			x.expireLinking(in.Ref)
			return hublink.Unlinked
		}
		r, ok = x.consumeLinking(in.Ref)
		if !ok {
			return hublink.Expired
		}
		return s.sent(s.discord.Edit(ctx, r.in, m))
	}
	tag, why := s.tagFor(ctx, x, r.in.Person)
	if why != "" {
		return why
	}
	m, ok := rebuild(in.Message, tag)
	if !ok {
		return hublink.Refused
	}
	r, why = x.reserve(in.Ref, follow)
	if why != "" {
		return why
	}
	do := s.discord.Edit
	if follow {
		do = s.discord.Follow
	}
	return s.sent(do(ctx, r.in, m))
}

func (s *server) choices(ctx context.Context, x *session, in hublink.Choices) hublink.Refusal {
	list, valid := rebuildChoices(in.Choices)
	if !valid {
		return hublink.Refused
	}
	r, _, ok := x.answer(in.Ref, true)
	if !ok {
		return hublink.Expired
	}
	if _, why := s.tagFor(ctx, x, r.in.Person); why != "" {
		return why
	}
	return s.sent(s.discord.Suggest(ctx, r.in, list))
}

func (s *server) direct(ctx context.Context, x *session, in hublink.Direct) hublink.Refusal {
	tag, why := s.tagFor(ctx, x, in.Person)
	if why != "" {
		return why
	}
	m, ok := rebuild(in.Message, tag)
	if !ok {
		return hublink.Refused
	}
	if !s.dmFrom.allow(x.id) || !s.dmPerson.allow(in.Person) || !s.dmAll.Allow() {
		return hublink.Busy
	}
	return s.sent(s.discord.Direct(ctx, in.Person, m))
}

func (s *server) sent(err error) hublink.Refusal {
	if err != nil {
		s.log.Warn("contestar a Discord", "error", err)
		return hublink.Failed
	}
	return ""
}
