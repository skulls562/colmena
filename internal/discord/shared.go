package discord

import (
	"context"
	"crypto/ed25519"
	"errors"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/time/rate"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

// El bot compartido visto desde Colmena: en vez de hablar con Discord, llama a una central que tiene el bot y le pasa
// las órdenes de las personas vinculadas a esta Colmena. Quién puede hacer qué se decide aquí, igual que con el propio.
//
// La central es de confianza para lo que ve y para decir quién escribió, y para nada más: solo puede pedir lo que ya
// pide el bot (ver, encender, apagar y reiniciar), con la cuenta de alguien que se vinculó.

// Qué le pasa a la conexión con la central (Status.Code).
const (
	HubOffline  = "hub_offline"  // no contesta; se vuelve a intentar
	HubRefused  = "hub_refused"  // la central no admite a esta Colmena
	HubVersion  = "hub_version"  // hablan versiones distintas
	HubIdentity = "hub_identity" // no demostró ser la que se esperaba
	HubReplaced = "hub_replaced" // otra Colmena usa la misma identidad: una copia de la carpeta de datos
)

const (
	hubDialWithin = 20 * time.Second
	hubAskWithin  = 25 * time.Second // algo más de lo que la central espera a Discord
	// hubMessage es el mensaje en el que se pulsó: la central no lo cuenta y nunca es un panel fijado.
	hubMessage = "0"
	hubApp     = "central"
	// Las órdenes que se atienden de la central, por segundo y de golpe: sobra para quien pulsa botones. Encender deja
	// una línea en la auditoría aunque no haga nada, y una central hostil podría mandar miles por segundo.
	hubPace, hubBurst = 3, 60
)

var (
	errHubOffline = errors.New("sin conexión con la central del bot compartido")
	errHubIdle    = errors.New("no hay nadie vinculado ni códigos pendientes")
)

// SharedConfig es lo que necesita el bot compartido.
type SharedConfig struct {
	Config // sin Token; Links tiene que ser de NewSharedLinks
	Hub    Hub
	// Key identifica a esta Colmena ante la central.
	Key ed25519.PrivateKey
}

// Shared es la conexión de esta Colmena con un bot compartido. Run se llama una sola vez.
type Shared struct {
	b     *Bot
	links *Links
	hub   Hub
	key   ed25519.PrivateKey
	pace  *rate.Limiter // de lo que manda la central

	// linking ordena lo que se le dice a la central sobre quién está unido. Nunca lo coge quien lee la conexión.
	linking sync.Mutex

	mu        sync.Mutex
	client    *hublink.Client // nil sin conexión
	people    map[string]bool // a quién tiene unido la central
	announced map[string]bool // códigos de los que ya se le habló; false si no los quiso
	changed   chan struct{}   // se cierra cada vez que cambia algo de lo anterior o el estado

	// Lo que cambian las pruebas.
	minBackoff, maxBackoff time.Duration
	slowRetry              time.Duration // cuando reintentar pronto no sirve
	urgent                 time.Duration // lo mínimo entre dos intentos cuando alguien pide un código
	review                 time.Duration
}

// NewShared comprueba la configuración; no abre ninguna conexión.
func NewShared(c SharedConfig) (*Shared, error) {
	if c.Hub.IsZero() || len(c.Key) != ed25519.PrivateKeySize {
		return nil, errors.New("falta la central del bot compartido o la clave de esta Colmena")
	}
	b, err := newBot(c.Config)
	if err != nil {
		return nil, err
	}
	s := &Shared{
		b: b, links: c.Links, hub: c.Hub, key: c.Key, pace: rate.NewLimiter(hubPace, hubBurst), changed: make(chan struct{}),
		minBackoff: 2 * time.Second, maxBackoff: 5 * time.Minute, slowRetry: time.Hour,
		urgent: 5 * time.Second, review: 30 * time.Second,
	}
	b.out = hubTransport{s}
	b.panel = awayPanel{b.panel}
	return s, nil
}

// awayPanel es el panel sin la dirección de la red de casa: a la central no le hace falta para nada.
type awayPanel struct{ Panel }

// Details implementa Panel.
func (p awayPanel) Details(ctx context.Context, accountID, serverID string) (Details, error) {
	d, err := p.Panel.Details(ctx, accountID, serverID)
	d.LocalAddress = ""
	return d, err
}

// Status devuelve cómo está la conexión con la central.
func (s *Shared) Status() Status { return s.b.Status() }

// Observe es Bot.Observe.
func (s *Shared) Observe(e Event) { s.b.Observe(e) }

func (s *Shared) setStatus(st Status) {
	s.b.setStatus(func(old *Status) { *old = st })
	s.update(func() {})
}

// update cambia algo y despierta a quien espera.
func (s *Shared) update(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
	close(s.changed)
	s.changed = make(chan struct{})
}

// Run atiende hasta que se cancele ctx. Solo se conecta mientras haga falta: con alguien vinculado, con un código
// pendiente o para decirle a la central que alguien ya no lo está.
func (s *Shared) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer s.b.handles.Wait()
	defer cancel()
	defer s.b.alerts.Stop()
	s.b.handles.Go(func() { s.b.watchEvents(ctx) })
	s.b.handles.Go(func() { s.b.sendAlerts(ctx) })
	wait, last := s.minBackoff, ""
	for ctx.Err() == nil {
		if !s.needed(ctx) {
			s.setStatus(Status{Idle: true})
			wait, last = s.minBackoff, ""
			s.idle(ctx, s.review)
			continue
		}
		began := time.Now()
		err := s.connect(ctx)
		if ctx.Err() != nil {
			break
		}
		if errors.Is(err, errHubIdle) {
			continue
		}
		st := hubProblem(err)
		s.setStatus(st)
		if st.Code != last { // repetirlo en cada intento llenaría el registro
			s.b.log.Warn("sin conexión con la central del bot compartido", "motivo", st.Problem, "error", err)
			last = st.Code
		}
		if time.Since(began) >= s.b.healthyAfter {
			wait = s.minBackoff
		}
		pause := wait
		if st.Code != HubOffline {
			pause = s.slowRetry
		}
		// Repartidos: al volver la central no llaman todas las Colmena a la vez.
		pause += rand.N(pause/2 + 1)
		if sleep(ctx, min(pause, s.urgent)) && pause > s.urgent {
			s.idle(ctx, pause-s.urgent)
		}
		wait = min(2*wait, s.maxBackoff)
	}
	return nil
}

// idle espera a que cambien los vínculos o los códigos, o a que pase d.
func (s *Shared) idle(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-s.links.wake:
	case <-t.C:
	}
}

// needed dice si hay motivo para estar conectado.
func (s *Shared) needed(ctx context.Context) bool {
	if len(s.links.pendingCodes()) > 0 {
		return true
	}
	people, err := s.links.people(ctx)
	if err == nil && len(people) == 0 {
		var known bool
		if known, err = s.links.known(ctx); err == nil {
			return known
		}
	}
	if err != nil {
		if ctx.Err() == nil {
			s.b.log.Error("leer los vínculos de Discord", "error", err)
		}
		return false
	}
	return true
}

// hubProblem explica por qué no hay conexión. No repite nada que haya dicho el otro lado.
func hubProblem(err error) Status {
	if errors.Is(err, hublink.ErrHub) {
		return Status{Code: HubIdentity, Problem: hublink.ErrHub.Error()}
	}
	switch websocket.CloseStatus(err) {
	case hublink.CloseVersion:
		return Status{Code: HubVersion, Problem: "la central del bot compartido y esta Colmena no hablan la misma versión; actualiza Colmena"}
	case hublink.CloseDisabled, hublink.CloseIdentity:
		return Status{Code: HubRefused, Problem: "la central del bot compartido no admite a esta Colmena"}
	case hublink.CloseReplaced:
		return Status{Code: HubReplaced, Problem: "otra Colmena con la misma identidad ocupó la conexión: ¿hay una copia de la carpeta de datos en marcha?"}
	}
	return Status{Code: HubOffline, Problem: "no se pudo conectar con la central del bot compartido; se vuelve a intentar solo"}
}

// connect abre una conexión y la atiende hasta que se corta o deja de hacer falta. Siempre devuelve un error.
func (s *Shared) connect(ctx context.Context) error {
	dial, cancel := context.WithTimeout(ctx, hubDialWithin)
	defer cancel()
	client, err := hublink.Dial(dial, s.hub.Address, s.hub.Key, s.key)
	if err != nil {
		return err
	}
	// Quien no está en la central se desvinculó desde Discord, o se unió a otra Colmena, mientras no había conexión.
	// Antes de atender nada: después podría haber un vínculo a medio hacer.
	if err := s.links.keepOnly(ctx, client.People); err != nil {
		client.Close()
		return err
	}
	people := map[string]bool{}
	for _, id := range client.People {
		people[id] = true
	}
	life, end := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() {
		ended <- client.Run(life, hublink.Handler{Interaction: s.interaction, Unlinked: s.unlinked})
	}()
	s.update(func() { s.client, s.people, s.announced = client, people, map[string]bool{} })
	s.setStatus(Status{Connected: true})
	defer func() {
		s.update(func() { s.client, s.announced = nil, nil })
		end()
		if ended != nil {
			<-ended
		}
	}()
	tick := time.NewTicker(s.review)
	defer tick.Stop()
	for {
		if stay, err := s.sync(life); err != nil {
			if life.Err() == nil {
				s.b.log.Warn("poner al día a la central del bot compartido", "error", err)
			}
		} else if !stay {
			return errHubIdle
		}
		select {
		case err := <-ended:
			ended = nil
			return err
		case <-s.links.wake:
		case <-tick.C:
		}
	}
}

// sync quita de la central a quien ya no está vinculado aquí y le anuncia los códigos nuevos. Devuelve si queda algún
// motivo para seguir conectado.
func (s *Shared) sync(ctx context.Context) (stay bool, err error) {
	s.linking.Lock()
	defer s.linking.Unlock()
	here, err := s.links.people(ctx)
	if err != nil {
		return true, err
	}
	for _, id := range s.gone(here) {
		if err := s.ask(ctx, hublink.TypeUnlink, hublink.Person{Person: id}); err != nil {
			return true, err
		}
		s.update(func() { delete(s.people, id) })
	}
	s.mu.Lock()
	there := len(s.people)
	s.mu.Unlock()
	if there == 0 {
		if known, err := s.links.known(ctx); err != nil {
			return true, err
		} else if known {
			if err := s.links.setKnown(ctx, false); err != nil {
				return true, err
			}
		}
	}
	codes := s.links.pendingCodes()
	for hash, expires := range codes {
		if err := s.announce(ctx, hash, expires); err != nil {
			return true, err
		}
	}
	return there > 0 || len(here) > 0 || len(codes) > 0, nil
}

// gone son las personas que tiene la central y ya no están vinculadas aquí.
func (s *Shared) gone(here map[string]bool) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for id := range s.people {
		if !here[id] {
			out = append(out, id)
		}
	}
	return out
}

func (s *Shared) announce(ctx context.Context, hash string, expires time.Time) error {
	s.mu.Lock()
	_, done := s.announced[hash]
	s.mu.Unlock()
	left := min(time.Until(expires), hublink.MaxCodeLife)
	if done || left < time.Second {
		return nil
	}
	err := s.ask(ctx, hublink.TypeCode, hublink.Code{Hash: hash, Seconds: int(left / time.Second)})
	var why hublink.Refusal
	if err != nil && (!errors.As(err, &why) || why != hublink.Refused) {
		return err // sin conexión o demasiados a la vez: se repite en el próximo repaso
	}
	s.update(func() {
		if s.announced != nil {
			s.announced[hash] = err == nil
		}
	})
	return err
}

// WaitCode espera a que la central conozca un código: hasta entonces, escribirlo en Discord no sirve.
func (s *Shared) WaitCode(ctx context.Context, code string) error {
	hash := hublink.CodeHash(code)
	for {
		s.mu.Lock()
		ready, changed := s.announced[hash], s.changed
		s.mu.Unlock()
		if ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return errHubOffline
		case <-changed:
		}
	}
}

// ask manda algo a la central y espera a que lo haga. Una negativa es un hublink.Refusal.
func (s *Shared) ask(ctx context.Context, kind string, data any) error {
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()
	if client == nil {
		return errHubOffline
	}
	ctx, cancel := context.WithTimeout(ctx, hubAskWithin)
	defer cancel()
	return client.Do(ctx, kind, data)
}

// unlinked atiende que alguien se desvinculó desde Discord o se unió a otra Colmena. Se llama desde la lectura: no
// puede esperar a la central.
func (s *Shared) unlinked(ctx context.Context, person string) {
	s.update(func() { delete(s.people, person) })
	if err := s.links.UnlinkDiscord(context.WithoutCancel(ctx), person); err != nil {
		s.b.log.Error("quitar un vínculo de Discord", "error", err)
	}
	s.links.poke()
}

// interaction atiende lo que alguien escribió o pulsó, como si lo hubiera mandado Discord. Va sin Member: en un Discord
// que es de todos no se puede fijar un panel.
func (s *Shared) interaction(ctx context.Context, in hublink.Interaction) {
	if !s.pace.Allow() {
		return // la central le dirá a esa persona que no hubo respuesta
	}
	i := interaction{ID: in.Ref, ApplicationID: hubApp, Token: in.Ref, Locale: in.Locale, User: &discordUser{in.Person, in.Username}}
	switch in.Kind {
	case hublink.KindCommand, hublink.KindSuggest:
		i.Type = kindCommand
		if in.Kind == hublink.KindSuggest {
			i.Type = kindAutocomplete
		}
		i.Data.Name = in.Name
		for name, value := range in.Options {
			i.Data.Options = append(i.Data.Options, commandOption{Name: name, Value: value})
		}
	case hublink.KindButton:
		i.Type, i.Data.CustomID, i.Data.Values = kindComponent, in.CustomID, in.Values
		i.Message.ID = hubMessage
		if in.Private {
			i.Message.Flags = ephemeral
		}
	default:
		return
	}
	s.b.handle(ctx, i)
}

// hubTransport contesta a través de la central.
type hubTransport struct{ s *Shared }

func (hubTransport) register(context.Context, string, []definition) error { return nil }

// admit no hace nada: la central ya admitió la interacción antes de repartirla.
func (hubTransport) admit(context.Context, interaction, string, any) error { return nil }

func (t hubTransport) suggest(ctx context.Context, i interaction, list []choice) error {
	return t.s.ask(ctx, hublink.TypeChoices, hublink.Choices{Ref: i.Token, Choices: list})
}

// linked le confirma a la central un código. Hasta entonces no reparte nada de esa persona aquí.
func (t hubTransport) linked(ctx context.Context, i interaction) error {
	s, person := t.s, i.who().ID
	s.linking.Lock()
	defer s.linking.Unlock()
	if err := s.links.setKnown(ctx, true); err != nil {
		return err
	}
	err := s.ask(ctx, hublink.TypeLinked, hublink.Ref{Ref: i.Token})
	var no hublink.Refusal
	if !errors.As(err, &no) {
		// También si no contestó: puede que lo guardara. Si el vínculo no queda aquí, sync se lo quitará.
		s.update(func() {
			if s.people != nil {
				s.people[person] = true
			}
		})
	}
	s.links.poke()
	return err
}

func (t hubTransport) edit(ctx context.Context, i interaction, _ string, m reply) error {
	return t.s.ask(ctx, hublink.TypeEdit, hublink.Answer{Ref: i.Token, Message: toMessage(m)})
}

func (t hubTransport) followUp(ctx context.Context, i interaction, m reply) (string, error) {
	if m.Flags&ephemeral == 0 {
		return "", errOldPanel // en el bot compartido todo es privado
	}
	return "", t.s.ask(ctx, hublink.TypeFollow, hublink.Answer{Ref: i.Token, Message: toMessage(m)})
}

// openDM no abre nada: la central escribe a la persona, no a un canal.
func (hubTransport) openDM(_ context.Context, person string) (string, error) { return person, nil }

func (t hubTransport) send(ctx context.Context, person string, m reply) error {
	return t.s.ask(ctx, hublink.TypeDirect, hublink.Direct{Person: person, Message: toMessage(m)})
}

// toMessage pasa un mensaje del bot al del protocolo, que tiene los mismos campos.
func toMessage(r reply) hublink.Message {
	m := hublink.Message{Content: r.Content, Embeds: []hublink.Embed{}, Components: toComponents(r.Components)}
	for _, e := range r.Embeds {
		out := hublink.Embed{Title: e.Title, Description: e.Description, Color: e.Color}
		for _, f := range e.Fields {
			out.Fields = append(out.Fields, hublink.Field(f))
		}
		m.Embeds = append(m.Embeds, out)
	}
	return m
}

func toComponents(list []component) []hublink.Component {
	out := make([]hublink.Component, len(list))
	for i, c := range list {
		out[i] = hublink.Component{Type: c.Type, Style: c.Style, Label: c.Label, CustomID: c.CustomID, Disabled: c.Disabled, Placeholder: c.Placeholder}
		for _, o := range c.Options {
			out[i].Options = append(out[i].Options, hublink.Option(o))
		}
		if len(c.Components) > 0 {
			out[i].Components = toComponents(c.Components)
		}
	}
	return out
}

// Hurry acorta las esperas. Solo en las pruebas.
func (s *Shared) Hurry(retry, review time.Duration) {
	if !testing.Testing() {
		panic("Hurry es solo para las pruebas")
	}
	s.minBackoff, s.maxBackoff, s.urgent, s.review = retry, retry, retry, review
}
