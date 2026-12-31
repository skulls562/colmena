package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/store"
)

// El bot de Discord: el token es de la máquina y lo pone su dueña; se guarda cifrado y no sale nunca. Lo que cada
// persona puede hacer desde Discord es lo que puede hacer desde la API: aquí no se decide nada aparte.

const (
	discordTokenSetting   = "discord.token"
	discordDetail         = "desde Discord"
	discordCodesPerMinute = 5
)

// discordRunner es lo que se usa de discord.Bot y discord.Shared; las pruebas ponen uno que no se conecta.
type discordRunner interface {
	Run(context.Context) error
	Status() discord.Status
	Observe(discord.Event)
}

// DiscordOptions es lo que necesita el bot.
type DiscordOptions struct {
	Store   *store.Store
	Auth    *auth.Service
	Manager *instance.Manager
	Players *players.Tracker
	Log     *slog.Logger
	Version string
	// Hub es la central del bot compartido incluida al compilar; la de cero si no hay.
	Hub discord.Hub

	newBot    func(discord.Config) (discordRunner, error)
	newShared func(discord.SharedConfig) (discordRunner, error)
	codeWait  time.Duration
}

// DiscordService enciende y apaga el bot elegido, propio o compartido, y es su puerta a Colmena.
type DiscordService struct {
	o DiscordOptions
	// links son los vínculos del bot propio y shared, los del compartido: cambiar de bot exige vincularse otra vez.
	links, shared *discord.Links
	panel         discord.Panel
	// server es la API, para contar de un servidor lo mismo que la web. La pone api.New antes de Start.
	server *Server

	// opMu ordena Start, los cambios y Shutdown: nunca hay dos bots a la vez.
	opMu sync.Mutex

	// mu protege el estado que lee status(); nunca se retiene esperando a <-done.
	mu      sync.Mutex
	closed  bool
	started bool
	bot     discordRunner
	cancel  context.CancelFunc
	done    chan struct{}
	badKey  bool

	// codeMu ata los códigos pendientes a la huella de la contraseña con que se pidieron,
	// para que un restablecimiento desde otro proceso (colmena init --reset) también los invalide.
	codeMu     sync.Mutex
	codeHashes map[string]string
}

// NewDiscord prepara el bot; no abre ninguna conexión hasta Start o hasta que se elija uno.
func NewDiscord(o DiscordOptions) *DiscordService {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.newBot == nil {
		o.newBot = func(c discord.Config) (discordRunner, error) { return discord.New(c) }
	}
	if o.codeWait == 0 {
		o.codeWait = hubCodeWait
	}
	if o.newShared == nil {
		o.newShared = func(c discord.SharedConfig) (discordRunner, error) { return discord.NewShared(c) }
	}
	d := &DiscordService{o: o, links: discord.NewLinks(o.Store), shared: discord.NewSharedLinks(o.Store), codeHashes: map[string]string{}}
	d.panel = &discordPanel{o: o, service: d}
	return d
}

// Start enciende el bot elegido, si lo hay. Que no se pueda no impide arrancar Colmena.
func (d *DiscordService) Start(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	d.opMu.Lock()
	defer d.opMu.Unlock()
	d.mu.Lock()
	skip := d.closed || d.started
	d.mu.Unlock()
	if skip {
		return
	}
	if err := d.launch(ctx); err != nil && ctx.Err() == nil {
		d.o.Log.Warn("arrancar el bot de Discord", "error", err)
	}
}

// launch arranca el bot elegido, si lo hay. Con opMu cogido y ninguno en marcha.
func (d *DiscordService) launch(ctx context.Context) error {
	mode, hub, err := d.choice(ctx)
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.started = true
	d.mu.Unlock()
	var bot discordRunner
	switch mode {
	case discordOff:
		return nil
	case discordShared:
		bot, err = d.buildShared(ctx, hub)
	case discordOwn:
		var sealed, token string
		if sealed, err = d.o.Store.Setting(ctx, discordTokenSetting); err != nil {
			return err
		}
		if token, err = d.o.Auth.OpenSecret(discordTokenSetting, sealed); err != nil {
			d.mu.Lock()
			d.badKey = !d.closed
			d.mu.Unlock()
			d.o.Log.Warn("no se puede leer el token del bot de Discord: vuelve a ponerlo", "error", err)
			return nil
		}
		bot, err = d.build(discord.NewToken(token))
	}
	if err != nil {
		return err
	}
	d.run(bot)
	return nil
}

// botEvents son los sucesos que le interesan al bot; el texto de la consola no le llega nunca.
var botEvents = map[instance.EventKind]discord.EventKind{
	instance.EventReady: discord.EventReady, instance.EventStopped: discord.EventStopped, instance.EventCrashed: discord.EventCrashed,
	instance.EventJoin: discord.EventJoin, instance.EventLeave: discord.EventLeave,
}

// Observe es para instance.Manager.Observe: pasa al bot lo que le pasa a un servidor, sin esperar a nada.
func (d *DiscordService) Observe(e instance.Event) {
	kind, ok := botEvents[e.Kind]
	if !ok {
		return
	}
	d.mu.Lock()
	bot := d.bot
	d.mu.Unlock()
	if bot != nil {
		bot.Observe(discord.Event{Server: e.Instance, Kind: kind, Player: e.Player})
	}
}

// Shutdown para el bot y no deja arrancar otro.
func (d *DiscordService) Shutdown() {
	d.mu.Lock()
	d.closed = true
	cancel := d.cancel
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	d.opMu.Lock()
	defer d.opMu.Unlock()
	d.stop()
}

// Unlink separa una cuenta de los dos bots y anula sus códigos. Hay que llamarlo al quitarla y al cambiar su contraseña.
func (d *DiscordService) Unlink(ctx context.Context, accountID string) error {
	d.codeMu.Lock()
	defer d.codeMu.Unlock()
	delete(d.codeHashes, accountID)
	return errors.Join(d.links.Unlink(ctx, accountID), d.shared.Unlink(ctx, accountID))
}

func (d *DiscordService) newCodeFor(links *discord.Links, u store.User) (string, time.Time) {
	d.codeMu.Lock()
	defer d.codeMu.Unlock()
	d.codeHashes[u.ID] = u.PasswordHash
	return links.NewCode(u.ID)
}

func (d *DiscordService) samePassword(accountID, hash string) bool {
	d.codeMu.Lock()
	want, ok := d.codeHashes[accountID]
	d.codeMu.Unlock()
	return !ok || want == hash
}

func (d *DiscordService) build(token discord.Token) (discordRunner, error) {
	return d.o.newBot(discord.Config{Token: token, Panel: d.panel, Links: d.links, Log: d.o.Log, Version: d.o.Version})
}

// run y stop se llaman con opMu cogido.
func (d *DiscordService) run(bot discordRunner) {
	d.stop()
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	// El bot vive más que la petición que lo arranca; lo para stop.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	d.bot, d.cancel, d.done, d.badKey = bot, cancel, done, false
	d.mu.Unlock()
	go func() {
		defer close(done)
		// El motivo ya lo registra el bot y queda en su Status.
		_ = bot.Run(ctx)
	}()
}

func (d *DiscordService) stop() {
	d.mu.Lock()
	cancel, done := d.cancel, d.done
	d.bot, d.cancel, d.done = nil, nil, nil
	d.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

func (d *DiscordService) isClosed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

// replace para el bot en marcha y arranca bot, si no es nil. Con opMu cogido.
func (d *DiscordService) replace(bot discordRunner) {
	d.stop()
	d.mu.Lock()
	d.started = true
	d.badKey = false
	d.mu.Unlock()
	if bot != nil {
		d.run(bot)
	}
}

// setToken guarda el token cifrado y pasa al bot propio; vacío, lo quita y lo para.
func (d *DiscordService) setToken(ctx context.Context, text string) error {
	d.opMu.Lock()
	defer d.opMu.Unlock()
	if d.isClosed() {
		return errClosing
	}
	mode, _, err := d.choice(ctx)
	if err != nil {
		return err
	}
	var bot discordRunner
	sealed := ""
	if text != "" {
		var err error
		if bot, err = d.build(discord.NewToken(text)); errors.Is(err, discord.ErrToken) {
			return errDiscordToken
		} else if err != nil {
			return err
		}
		sealed = d.o.Auth.SealSecret(discordTokenSetting, discordTrim(text))
	}
	if err := d.o.Store.SetSetting(ctx, discordTokenSetting, sealed); err != nil {
		return err
	}
	switch {
	case bot != nil:
		mode = discordOwn
	case mode == discordOwn:
		mode = discordOff
	default: // el token guardado no era el del bot en marcha
		return nil
	}
	if err := d.o.Store.SetSetting(ctx, discordModeSetting, string(mode)); err != nil {
		return err
	}
	d.replace(bot)
	if d.isClosed() {
		return errClosing
	}
	return nil
}

// discordTrim quita los espacios que se cuelan al pegar, como discord.NewToken.
func discordTrim(token string) string { return strings.TrimSpace(token) }

// ---- lo que ve la web ----

type discordSettingsView struct {
	Mode discordMode `json:"mode"`
	// Hub es la central del bot compartido; sin ella, el bot compartido no se ofrece.
	Hub       *discordHubView `json:"hub"`
	TokenSet  bool            `json:"token_set"`
	Connected bool            `json:"connected"`
	Name      string          `json:"name"`
	// Idle: el bot compartido se conectará cuando alguien pida un código.
	Idle bool `json:"idle"`
	// InviteURL añade el bot propio a un Discord, y solo está cuando Discord ya dijo qué aplicación es. Con el
	// compartido, lleva al Discord donde está el bot.
	InviteURL string `json:"invite_url"`
	Problem   string `json:"problem"`
	// ProblemCode es token, refused, key o connection con el bot propio, y uno de discord.Hub* con el compartido.
	ProblemCode string `json:"problem_code,omitempty"`
}

type discordAccountView struct {
	// Enabled: la dueña del equipo eligió un bot.
	Enabled bool        `json:"enabled"`
	Mode    discordMode `json:"mode"`
	BotName string      `json:"bot_name"`
	// Hub, InviteURL y ProblemCode son del bot compartido: el equipo que lleva la central, el Discord donde está el
	// bot y qué le pasa a la conexión.
	Hub         string     `json:"hub,omitempty"`
	InviteURL   string     `json:"invite_url,omitempty"`
	ProblemCode string     `json:"problem_code,omitempty"`
	Linked      bool       `json:"linked"`
	DiscordName string     `json:"discord_name"`
	LinkedAt    *time.Time `json:"linked_at"`
}

type discordCodeView struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

var (
	errDiscordToken = &apiError{Status: http.StatusBadRequest, Code: "invalid_request", Field: "token",
		Message: "eso no parece el token de un bot de Discord: cópialo entero", MessageCode: "api.discord_token"}
	errDiscordOff = &apiError{Status: http.StatusConflict, Code: "conflict",
		Message: "el bot de Discord no está configurado: pídeselo a la cuenta dueña del equipo", MessageCode: "api.discord_off"}
)

func (d *DiscordService) status() (discord.Status, bool) {
	d.mu.Lock()
	bot, badKey := d.bot, d.badKey
	d.mu.Unlock()
	if bot == nil {
		return discord.Status{}, badKey
	}
	return bot.Status(), false
}

func (d *DiscordService) settings(ctx context.Context) discordSettingsView {
	st, badKey := d.status()
	mode, _, err := d.choice(ctx)
	token, err2 := d.o.Store.Setting(ctx, discordTokenSetting)
	hub, custom, err3 := d.hub(ctx)
	if err := errors.Join(err, err2, err3); err != nil {
		d.o.Log.Warn("leer los ajustes del bot de Discord", "error", err)
	}
	v := discordSettingsView{Mode: mode, TokenSet: token != "", Connected: st.Connected, Idle: st.Idle, Name: st.Name, Problem: st.Problem}
	if !hub.IsZero() {
		v.Hub = &discordHubView{Address: hub.Address, Key: hub.PublicKey(), InviteURL: hub.Invite, Custom: custom}
	}
	if mode == discordShared {
		v.InviteURL = hub.Invite
	} else if st.ApplicationID != "" {
		v.InviteURL = discord.InviteURL(st.ApplicationID)
	}
	switch {
	case st.Code != "":
		v.ProblemCode = st.Code
	case badKey:
		v.ProblemCode, v.Problem = "key", "no se puede leer el token guardado: vuelve a ponerlo"
	case st.Connected || st.Problem == "":
	case st.Problem == discord.ErrToken.Error():
		v.ProblemCode = "token"
	case strings.HasPrefix(st.Problem, discord.ErrRefused.Error()):
		v.ProblemCode = "refused"
	default:
		v.ProblemCode = "connection"
	}
	return v
}

// ---- rutas ----

// discordRoute pone una función del bot en la lista de rutas; sin bot, contesta que no está.
func discordRoute(h func(*DiscordService, *Server, http.ResponseWriter, *http.Request) error) func(*Server, http.ResponseWriter, *http.Request) error {
	return func(s *Server, w http.ResponseWriter, r *http.Request) error {
		if s.Discord == nil {
			return errDiscordOff
		}
		return h(s.Discord, s, w, r)
	}
}

// unlinkDiscord separa una cuenta a la que se le quitó el acceso o se le cambió la contraseña. No deshace lo anterior
// si falla: queda en el registro.
func (s *Server) unlinkDiscord(ctx context.Context, accountID string) {
	ctx = context.WithoutCancel(ctx)
	var err error
	if s.Discord != nil {
		err = s.Discord.Unlink(ctx, accountID)
	} else if s.Store != nil {
		err = discord.UnlinkAll(ctx, s.Store, accountID)
	}
	if err != nil {
		s.Log.Error("quitar el vínculo de Discord", "error", err)
	}
}

func (d *DiscordService) getSettings(s *Server, w http.ResponseWriter, r *http.Request) error {
	s.writeJSON(w, http.StatusOK, d.settings(r.Context()))
	return nil
}

func (d *DiscordService) putSettings(s *Server, w http.ResponseWriter, r *http.Request) error {
	var in struct {
		// Mode es opcional: un token solo ya elige el bot propio.
		Mode  discordMode `json:"mode"`
		Token string      `json:"token"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Mode == "" || in.Mode == discordOwn && in.Token != "" {
		if discordTrim(in.Token) == "" {
			return errDiscordToken
		}
		return d.change(s, w, r, in.adminProof, "se puso el token del bot", func(ctx context.Context) error { return d.setToken(ctx, in.Token) })
	}
	detail, ok := map[discordMode]string{discordOff: "se apagó el bot", discordShared: "se eligió el bot compartido", discordOwn: "se eligió el bot propio"}[in.Mode]
	if !ok || in.Token != "" {
		return errDiscordMode
	}
	return d.change(s, w, r, in.adminProof, detail, func(ctx context.Context) error { return d.setMode(ctx, in.Mode) })
}

func (d *DiscordService) deleteSettings(s *Server, w http.ResponseWriter, r *http.Request) error {
	var in adminProof
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return d.change(s, w, r, in, "se quitó el bot", func(ctx context.Context) error { return d.setToken(ctx, "") })
}

func (d *DiscordService) change(s *Server, w http.ResponseWriter, r *http.Request, p adminProof, detail string, apply func(context.Context) error) error {
	if err := s.confirmActor(r, p, "settings.discord", ""); err != nil {
		return err
	}
	if err := apply(r.Context()); err != nil {
		return err
	}
	s.audited(r, "settings.discord", "", detail, nil)
	return d.getSettings(s, w, r)
}

func (d *DiscordService) getAccount(s *Server, w http.ResponseWriter, r *http.Request) error {
	mode, hub, err := d.choice(r.Context())
	if err != nil {
		return err
	}
	link, linked, err := d.linksOf(mode).Of(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	st, _ := d.status()
	v := discordAccountView{Enabled: mode != discordOff, Mode: mode, BotName: st.Name, Linked: linked, DiscordName: link.DiscordName}
	if mode == discordShared {
		v.Hub, v.InviteURL, v.ProblemCode = hub.Host(), hub.Invite, st.Code
	}
	if linked {
		v.LinkedAt = &link.LinkedAt
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (d *DiscordService) newCode(s *Server, w http.ResponseWriter, r *http.Request) error {
	mode, _, err := d.choice(r.Context())
	if err != nil {
		return err
	}
	if mode == discordOff {
		return errDiscordOff
	}
	var in reauthInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	u := currentUser(r)
	if ok, wait := s.discordCodes.allow(u.ID); !ok {
		secs := strconv.Itoa(int(wait/time.Second) + 1)
		w.Header().Set("Retry-After", secs)
		return &apiError{
			Status:        http.StatusTooManyRequests,
			Code:          "too_many_requests",
			Message:       "has pedido demasiados códigos de Discord; espera " + secs + " s y vuelve a probar",
			MessageCode:   "api.discord_code_rate_limit",
			MessageParams: map[string]string{"seconds": secs},
		}
	}
	err = s.Auth.Reauth(r.Context(), s.clientIP(r), u, in.Password, in.Code)
	s.recordAuth(r, "discord.code", err)
	if err != nil {
		return err
	}
	code, err := d.codeFor(r.Context(), mode, u)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, code)
	return nil
}

func (d *DiscordService) unlinkAccount(s *Server, w http.ResponseWriter, r *http.Request) error {
	u := currentUser(r)
	linked := false
	for _, links := range []*discord.Links{d.links, d.shared} {
		_, yes, err := links.Of(r.Context(), u.ID)
		if err != nil {
			return err
		}
		linked = linked || yes
	}
	if err := d.Unlink(r.Context(), u.ID); err != nil {
		return err
	}
	if linked {
		s.audited(r, "discord.unlink", u.Username, "", nil)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
