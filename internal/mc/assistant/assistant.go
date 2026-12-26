package assistant

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/store"
)

const (
	// maxQuestion es lo más largo que puede ser una pregunta: cabe un error pegado.
	maxQuestion = 4000
	maxAnswer   = 4000
	// maxMessages son los mensajes que se guardan de cada instancia y maxHistory, los que se recuerdan al
	// modelo.
	maxMessages = 60
	maxHistory  = 8
	maxTurn     = 1500
)

// Chats guarda las conversaciones, una por instancia. Es store.Store.
type Chats interface {
	Doc(ctx context.Context, t store.Table, id string) (store.Doc, error)
	PutDoc(ctx context.Context, t store.Table, d store.Doc) error
	DeleteDoc(ctx context.Context, t store.Table, id string) error
}

// Releases dice qué versiones hay de cada software. Es versions.Service.
type Releases interface {
	Versions(ctx context.Context, software string) (versions.List, error)
}

// Options configura el asistente.
type Options struct {
	Store  Store
	Chats  Chats
	Sealer Sealer
	// Get busca una instancia.
	Get       func(id string) (Instance, error)
	Content   *content.Service
	Releases  Releases
	Incidents func(id string) []doctor.Incident
	UserAgent string
	Log       *slog.Logger

	// Lo que sigue solo se cambia en pruebas.
	Connect   func(s Settings, key string) (Provider, error)
	HostRAMMB func() int
	Now       func() time.Time
}

// Service es el asistente.
type Service struct {
	o      Options
	limits *limiter

	// mu cuida lo que se lee, se cambia y se guarda: ajustes, consumo y conversaciones.
	mu       sync.Mutex
	applying map[string]bool
	drafts   map[string]Draft
	// reserved son los tokens que pueden gastar las preguntas en marcha.
	reserved int
}

// New crea el asistente. Sin ajustes guardados está apagado.
func New(o Options) *Service {
	if o.Connect == nil {
		o.Connect = func(s Settings, key string) (Provider, error) { return NewProvider(s, key, o.UserAgent) }
	}
	if o.HostRAMMB == nil {
		o.HostRAMMB = isolate.TotalRAMMB
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o, limits: newLimiter(o.Now), applying: map[string]bool{}, drafts: map[string]Draft{}}
}

// Message es una intervención de una conversación.
type Message struct {
	ID     string            `json:"id"`
	Role   string            `json:"role"`
	Text   string            `json:"text"`
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	At     time.Time         `json:"at"`
	// User es quién preguntó o quién aplicó algo.
	User string `json:"user,omitempty"`
	// Incident es el incidente por el que se preguntó.
	Incident  string     `json:"incident,omitempty"`
	Proposals []Proposal `json:"proposals,omitempty"`
	// Notices avisan de lo que Colmena descartó o cambió de la respuesta.
	Notices     []string    `json:"notices,omitempty"`
	NoticeCodes []CodedText `json:"notice_codes,omitempty"`
	Model       string      `json:"model,omitempty"`
	Usage       *Usage      `json:"usage,omitempty"`
	// System marca lo que escribe Colmena y no el modelo.
	System bool `json:"system,omitempty"`
}

// chat es una conversación guardada.
type chat struct {
	Messages []Message `json:"messages"`
	Usage    Usage     `json:"usage"`
}

// Conversation es una conversación tal como se enseña.
type Conversation struct {
	Messages []Message `json:"messages"`
	Usage    Usage     `json:"usage"`
	// Busy indica que hay una pregunta en marcha.
	Busy bool `json:"busy"`
	// Ready y Missing dicen si se puede preguntar y, si no, por qué.
	Ready       bool   `json:"ready"`
	Missing     string `json:"missing,omitempty"`
	MissingCode string `json:"missing_code,omitempty"`
}

func (s *Service) read(ctx context.Context, id string) (chat, error) {
	c := chat{Messages: []Message{}}
	doc, err := s.o.Chats.Doc(ctx, store.AssistantChats, id)
	if errors.Is(err, store.ErrNotFound) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(doc.Data, &c); err != nil {
		s.o.Log.Warn("la conversación guardada no se entiende; se empieza otra", "instance", id, "error", err)
		return chat{Messages: []Message{}}, nil
	}
	return c, nil
}

// change lee una conversación, la cambia y la guarda sin que nadie se cruce.
func (s *Service) change(ctx context.Context, id string, do func(*chat) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.read(ctx, id)
	if err != nil {
		return err
	}
	if err := do(&c); err != nil {
		return err
	}
	c.Messages = c.Messages[max(0, len(c.Messages)-maxMessages):]
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	err = s.o.Chats.PutDoc(ctx, store.AssistantChats, store.Doc{ID: id, InstanceID: id, Data: data, CreatedAt: s.o.Now()})
	if errors.Is(err, store.ErrNotFound) {
		return fault.NotFound("la instancia ya no existe")
	}
	return err
}

// Conversation devuelve la conversación de una instancia, con sus propuestas al día.
func (s *Service) Conversation(ctx context.Context, id string) (Conversation, error) {
	inst, err := s.o.Get(id)
	if err != nil {
		return Conversation{}, err
	}
	s.mu.Lock()
	c, err := s.read(ctx, id)
	s.mu.Unlock()
	if err != nil {
		return Conversation{}, err
	}
	x, err := s.load(ctx)
	if err != nil {
		return Conversation{}, err
	}
	phase := string(inst.View().State)
	for i := range c.Messages {
		for n, p := range c.Messages[i].Proposals {
			if p = p.at(phase); s.o.Now().Sub(c.Messages[i].At) > proposalLife {
				p.Available, p.WhyNot, p.WhyNotCode = false, "Es de hace más de un día y el servidor puede haber cambiado: vuelve a preguntar.", "proposal.expired"
			}
			c.Messages[i].Proposals[n] = p
		}
	}
	why, code := x.missingWithCode()
	return Conversation{Messages: c.Messages, Usage: c.Usage, Busy: s.limits.busy(id), Ready: why == "", Missing: why, MissingCode: code}, nil
}

// Forget borra la conversación de una instancia.
func (s *Service) Forget(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.o.Chats.DeleteDoc(ctx, store.AssistantChats, id); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// Question es una pregunta sobre una instancia.
type Question struct {
	User, Instance, Text string
	// Lang es el idioma de la interfaz ("es" o "en") para las respuestas del modelo.
	Lang string
	// Evidence es el incidente por el que se pregunta, si es por uno.
	Evidence *doctor.Evidence
}

func cleanQuestion(s string) (string, error) {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxQuestion {
		return "", fault.Invalid("text", "escribe una pregunta de hasta %d letras", maxQuestion)
	}
	if s = tidyText(s, maxQuestion); s == "" {
		return "", fault.Invalid("text", "escribe una pregunta")
	}
	return s, nil
}

// Ask contesta una pregunta y guarda las dos cosas. Si se cancela o falla, no se guarda nada.
func (s *Service) Ask(ctx context.Context, q Question) ([]Message, error) {
	question, err := cleanQuestion(q.Text)
	if err != nil {
		return nil, err
	}
	ctx, done, err := s.Admit(ctx, q.User, q.Instance)
	if err != nil {
		return nil, err
	}
	defer done()
	x, err := s.snapshot(ctx, q.Instance)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	past, err := s.read(ctx, q.Instance)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	question = x.red.hide(question)
	out, r, err := s.answer(ctx, x, history(past), question, q.Lang, q.Evidence)
	if err != nil {
		return nil, err
	}
	now := s.o.Now().UTC().Truncate(time.Millisecond)
	asked := Message{ID: newID(), Role: User, Text: question, At: now, User: q.User}
	if q.Evidence != nil {
		asked.Incident = q.Evidence.Incident.ID
	}
	out.ID, out.Role, out.At, out.Model, out.Usage = newID(), Assistant, now, r.Model, &r.Usage
	err = s.change(context.WithoutCancel(ctx), q.Instance, func(c *chat) error {
		c.Messages = append(c.Messages, asked, out)
		c.Usage = c.Usage.plus(r.Usage)
		return nil
	})
	return []Message{asked, out}, err
}

func newID() string { return strings.ToLower(rand.Text()[:12]) }

// history son las últimas intervenciones de una conversación. Las de Colmena no cuentan.
func history(c chat) []Turn {
	var out []Turn
	for _, m := range c.Messages {
		if !m.System {
			out = append(out, Turn{m.Role, tidyText(m.Text, maxTurn)})
		}
	}
	return out[max(0, len(out)-maxHistory):]
}

// answer pregunta al modelo y comprueba lo que contesta. question vacía es «explica este problema»:
// entonces no hay palabras de nadie en las que apoyar una propuesta sobre un jugador.
func (s *Service) answer(ctx context.Context, x Snapshot, past []Turn, question, lang string, ev *doctor.Evidence) (Message, Reply, error) {
	resolved := langOf(ctx, lang)
	ask := question
	if ask == "" {
		if resolved == "en" {
			ask = "Explain what happened and what I should do."
		} else {
			ask = "Explícame qué ha pasado y qué hago."
		}
	}
	turns := append(slices.Clone(past), Turn{User, fence(x.blocks(ev)) + "\nPREGUNTA DE LA PERSONA:\n" + ask})
	r, err := s.chat(ctx, Request{System: chatPrompt(x.Software, resolved), Turns: turns, Schema: chatSchema})
	if err != nil {
		return Message{}, r, err
	}
	a := readAnswer(r)
	c := &checker{s: s, x: x, own: ownRequest(past, question), notices: a.notices, noticeCodes: a.noticeCodes}
	replyText, replyCode := c.say(a.reply)
	m := Message{Text: replyText, Code: replyCode, Proposals: c.check(ctx, a.proposals)}
	m.Notices = c.notices
	m.NoticeCodes = c.noticeCodes
	return m, r, nil
}

// orders busca órdenes de Minecraft sobre alguien dentro de una respuesta: con barra o entre comillas de
// código, que es como las escribe un modelo.
var orders = regexp.MustCompile("(?i)[/`](?:minecraft:)?(?:op|deop|ban|ban-ip|pardon|whitelist add|whitelist remove|gamemode \\w+|lp user|give|tp)\\s+(\\.?[A-Za-z0-9_@]{1,16})\\b")

var (
	power  = regexp.MustCompile(`(?i)\boperador|\bop\b|\badministrador|\bpermisos|\bwhitelist|\blista blanca`)
	quotes = regexp.MustCompile("['\"«“‘`*](\\.?[A-Za-z0-9_]{3,16})['\"»”’`*]")
	// ourWords son palabras que un modelo pone entre comillas y no son de nadie.
	ourWords = regexp.MustCompile(`(?i)^(?:op|ops|deop|operador|admin|administrador|whitelist|paper|purpur|folia|fabric|forge|neoforge|quilt|vanilla|plugins?|mods?|server|true|false|luckperms|essentialsx?|consola|error|exception)$`)
)

// stranger busca en una respuesta a alguien que la persona no nombró y del que se dice algo sobre permisos.
// Es una ayuda para quien lee, no una barrera: el texto no hace nada por sí solo.
func stranger(own, reply string) string {
	for _, m := range orders.FindAllStringSubmatch(reply, -1) {
		if !named(own, m[1]) {
			return m[1]
		}
	}
	for _, sentence := range strings.FieldsFunc(reply, func(r rune) bool { return r == '.' || r == '\n' || r == '!' }) {
		if !power.MatchString(sentence) {
			continue
		}
		for _, m := range quotes.FindAllStringSubmatch(sentence, -1) {
			if !ourWords.MatchString(m[1]) && !named(own, m[1]) {
				return m[1]
			}
		}
	}
	return ""
}

// say limpia el texto de una respuesta y avisa si manda hacer algo que nadie pidió.
func (c *checker) say(reply string) (string, string) {
	reply, removed := unlink(tidyText(reply, maxAnswer))
	if removed {
		c.addNotice(noticeLinks, "notice.links", nil)
	}
	if who := stranger(c.own, reply); who != "" {
		c.rejectCode("notice.stranger", map[string]string{"who": players.Sanitize(who, 40)}, "La respuesta habla de dar o quitar permisos a %s, a quien tú no has nombrado. No lo hagas sin saber quién es: puede que alguien intente engañar al asistente.", quote(who))
	}
	if reply == "" {
		return "El modelo no contestó nada útil. Prueba a preguntarlo de otra forma.", "reply.empty"
	}
	return c.x.red.hide(reply), ""
}

// chat pregunta al modelo configurado, con su tiempo máximo, y anota los tokens.
func (s *Service) chat(ctx context.Context, r Request) (Reply, error) {
	set, p, err := s.ready(ctx)
	if err != nil {
		return Reply{}, err
	}
	r.MaxTokens = set.MaxTokens
	guess := r.guess()
	settle, err := s.reserve(ctx, set.DailyTokens, guess)
	if err != nil {
		return Reply{}, err
	}
	var spent Usage
	defer func() { settle(context.WithoutCancel(ctx), spent) }() // también si el proveedor entra en pánico
	ctx, cancel := context.WithTimeout(ctx, time.Duration(set.TimeoutS)*time.Second)
	defer cancel()
	reply, err := p.Chat(ctx, r)
	switch {
	case reply.Usage != (Usage{}):
	case ctx.Err() != nil: // cortada a mitad: el servicio la cobra igual, y no dice cuánto
		reply.Usage = guess
	case err == nil: // un servicio que no lleva la cuenta
		reply.Usage = Usage{guess.Input, len(reply.Text) / lettersPerToken}
	}
	spent = reply.Usage
	reply.Model = players.Sanitize(reply.Model, 80)
	if reply.Model == "" {
		reply.Model = set.Model
	}
	return reply, err
}

// remedies son las acciones que se pueden proponer para un aviso sin que nadie haya dicho nada.
var remedies = []string{"set_ram", "view_distance", "save", "start", "restart"}

// Explain implementa doctor.Explainer: explica un incidente sin conversación. Quien llama pide antes
// turno con Admit. Solo propone acciones del catálogo: es lo que el doctor sabe enseñar.
func (s *Service) Explain(ctx context.Context, ev doctor.Evidence) (doctor.Explanation, error) {
	x, err := s.snapshot(ctx, ev.Instance)
	if err != nil {
		return doctor.Explanation{}, err
	}
	m, r, err := s.answer(ctx, x, nil, "", "", &ev)
	if err != nil {
		return doctor.Explanation{}, err
	}
	out := doctor.Explanation{Text: m.Text, Model: r.Model, Notices: m.Notices}
	for _, p := range m.Proposals {
		if p.Kind == KindAction && !slices.Contains(remedies, p.Action) {
			out.Notices = append(out.Notices, "También proponía «"+p.Title+"» y se descartó: nadie lo ha pedido.")
			continue
		}
		if p.Kind == KindAction {
			out.Fixes = append(out.Fixes, doctor.Fix{Action: p.Action, Params: p.Params, Detail: p.Detail})
			continue
		}
		out.Notices = append(out.Notices, "También propone «"+p.Title+"»: pregúntale en el chat para aplicarlo desde ahí.")
	}
	return out, nil
}

// ---- propuestas ----

// errGone indica que una propuesta ya no se puede usar.
var errGone = fault.Conflict("esa propuesta ya se aplicó, se descartó, caducó o no existe; vuelve a preguntar")

func (c *chat) proposal(id string, now time.Time) *Proposal {
	for i := range c.Messages {
		if now.Sub(c.Messages[i].At) > proposalLife {
			continue
		}
		for n := range c.Messages[i].Proposals {
			if p := &c.Messages[i].Proposals[n]; p.ID == id && p.State == Open {
				return p
			}
		}
	}
	return nil
}

// Claim reserva una propuesta para aplicarla, para que dos personas a la vez no la apliquen dos veces.
// Hay que devolverla con Settle.
func (s *Service) Claim(ctx context.Context, instance, id string) (Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.read(ctx, instance)
	if err != nil {
		return Proposal{}, err
	}
	p := c.proposal(id, s.o.Now())
	if p == nil || s.applying[id] {
		return Proposal{}, errGone
	}
	s.applying[id] = true
	return *p, nil
}

// Settle termina lo que empezó Claim. Si se aplicó, lo deja escrito en la conversación y devuelve ese
// mensaje; si no, la propuesta sigue abierta.
func (s *Service) Settle(ctx context.Context, instance, user string, p Proposal, applied bool) (Message, error) {
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.applying, p.ID)
	}()
	if !applied {
		return Message{}, nil
	}
	m := Message{ID: newID(), Role: Assistant, System: true, User: user, At: s.o.Now().UTC().Truncate(time.Millisecond), Text: "Hecho: " + p.Command + ".", Code: "system.done", Params: map[string]string{"command": p.Command}}
	err := s.change(ctx, instance, func(c *chat) error {
		if stored := c.proposal(p.ID, m.At); stored != nil {
			stored.State = Applied
		}
		c.Messages = append(c.Messages, m)
		return nil
	})
	return m, err
}

// Dismiss descarta una propuesta.
func (s *Service) Dismiss(ctx context.Context, instance, id string) error {
	return s.change(ctx, instance, func(c *chat) error {
		p := c.proposal(id, s.o.Now())
		if p == nil || s.applying[id] {
			return errGone
		}
		p.State = Dismissed
		return nil
	})
}
