package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/store"
)

// El bot de Discord: el token es de la máquina y lo pone su dueña; se guarda cifrado y no sale nunca. Lo que cada
// persona puede hacer desde Discord es lo que puede hacer desde la API: aquí no se decide nada aparte.

const (
	discordTokenSetting = "discord.token"
	discordDetail       = "desde Discord"
)

// discordRunner es lo que se usa de discord.Bot; las pruebas ponen uno que no se conecta.
type discordRunner interface {
	Run(context.Context) error
	Status() discord.Status
}

// DiscordOptions es lo que necesita el bot.
type DiscordOptions struct {
	Store   *store.Store
	Auth    *auth.Service
	Manager *instance.Manager
	Players *players.Tracker
	Log     *slog.Logger
	Version string

	newBot func(discord.Config) (discordRunner, error)
}

// DiscordService enciende y apaga el bot según haya token, y es su puerta a Colmena.
type DiscordService struct {
	o     DiscordOptions
	links *discord.Links
	panel discord.Panel

	// opMu ordena Start, setToken y Shutdown: nunca hay dos bots a la vez.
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

// NewDiscord prepara el bot; no abre ninguna conexión hasta Start o hasta que se ponga un token.
func NewDiscord(o DiscordOptions) *DiscordService {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.newBot == nil {
		o.newBot = func(c discord.Config) (discordRunner, error) { return discord.New(c) }
	}
	d := &DiscordService{o: o, links: discord.NewLinks(o.Store), codeHashes: map[string]string{}}
	d.panel = &discordPanel{o: o, service: d}
	return d
}

// Start enciende el bot si hay un token guardado. Que no se pueda no impide arrancar Colmena.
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
	sealed, err := d.o.Store.Setting(ctx, discordTokenSetting)
	if err != nil {
		if ctx.Err() == nil {
			d.o.Log.Warn("leer el token del bot de Discord", "error", err)
		}
		return
	}
	d.mu.Lock()
	d.started = true
	closed := d.closed
	d.mu.Unlock()
	if closed || sealed == "" {
		return
	}
	token, err := d.o.Auth.OpenSecret(discordTokenSetting, sealed)
	if err != nil {
		d.mu.Lock()
		if !d.closed {
			d.badKey = true
		}
		d.mu.Unlock()
		d.o.Log.Warn("no se puede leer el token del bot de Discord: vuelve a ponerlo", "error", err)
		return
	}
	bot, err := d.build(discord.NewToken(token))
	if err != nil {
		d.o.Log.Warn("arrancar el bot de Discord", "error", err)
		return
	}
	d.run(bot)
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

// Unlink separa una cuenta de Discord y anula su código. Hay que llamarlo al quitarla y al cambiar su contraseña.
func (d *DiscordService) Unlink(ctx context.Context, accountID string) error {
	d.codeMu.Lock()
	defer d.codeMu.Unlock()
	delete(d.codeHashes, accountID)
	return d.links.Unlink(ctx, accountID)
}

func (d *DiscordService) newCodeFor(u store.User) (string, time.Time) {
	d.codeMu.Lock()
	defer d.codeMu.Unlock()
	d.codeHashes[u.ID] = u.PasswordHash
	return d.links.NewCode(u.ID)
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

// setToken guarda el token cifrado (vacío lo quita) y cambia el bot.
func (d *DiscordService) setToken(ctx context.Context, text string) error {
	d.opMu.Lock()
	defer d.opMu.Unlock()
	d.mu.Lock()
	closed := d.closed
	d.mu.Unlock()
	if closed {
		return fault.Unavailable("Colmena se está apagando")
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
	d.stop()
	d.mu.Lock()
	d.started = true
	d.badKey = false
	closed = d.closed
	d.mu.Unlock()
	if closed {
		return fault.Unavailable("Colmena se está apagando")
	}
	if bot != nil {
		d.run(bot)
	}
	return nil
}

// discordTrim quita los espacios que se cuelan al pegar, como discord.NewToken.
func discordTrim(token string) string { return strings.TrimSpace(token) }

// ---- lo que ve la web ----

type discordSettingsView struct {
	TokenSet  bool   `json:"token_set"`
	Connected bool   `json:"connected"`
	Name      string `json:"name"`
	// InviteURL solo está cuando Discord ya dijo qué aplicación es.
	InviteURL string `json:"invite_url"`
	Problem   string `json:"problem"`
	// ProblemCode es token, refused, key o connection, para traducirlo.
	ProblemCode string `json:"problem_code,omitempty"`
}

type discordAccountView struct {
	// Enabled: la dueña del equipo puso un token.
	Enabled     bool       `json:"enabled"`
	BotName     string     `json:"bot_name"`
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

func (d *DiscordService) configured(ctx context.Context) (bool, error) {
	sealed, err := d.o.Store.Setting(ctx, discordTokenSetting)
	return sealed != "", err
}

func (d *DiscordService) settings(ctx context.Context) discordSettingsView {
	st, badKey := d.status()
	set, err := d.configured(ctx)
	if err != nil {
		d.o.Log.Warn("leer el token del bot de Discord", "error", err)
	}
	v := discordSettingsView{TokenSet: set, Connected: st.Connected, Name: st.Name, Problem: st.Problem}
	if st.ApplicationID != "" {
		v.InviteURL = discord.InviteURL(st.ApplicationID)
	}
	switch {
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
		err = discord.NewLinks(s.Store).Unlink(ctx, accountID)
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
		Token string `json:"token"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if discordTrim(in.Token) == "" {
		return errDiscordToken
	}
	return d.change(s, w, r, in.adminProof, in.Token, "se puso el token del bot")
}

func (d *DiscordService) deleteSettings(s *Server, w http.ResponseWriter, r *http.Request) error {
	var in adminProof
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return d.change(s, w, r, in, "", "se quitó el bot")
}

func (d *DiscordService) change(s *Server, w http.ResponseWriter, r *http.Request, p adminProof, token, detail string) error {
	if err := s.confirmActor(r, p, "settings.discord", ""); err != nil {
		return err
	}
	if err := d.setToken(r.Context(), token); err != nil {
		return err
	}
	s.audited(r, "settings.discord", "", detail, nil)
	return d.getSettings(s, w, r)
}

func (d *DiscordService) getAccount(s *Server, w http.ResponseWriter, r *http.Request) error {
	set, err := d.configured(r.Context())
	if err != nil {
		return err
	}
	link, linked, err := d.links.Of(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	st, _ := d.status()
	v := discordAccountView{Enabled: set, BotName: st.Name, Linked: linked, DiscordName: link.DiscordName}
	if linked {
		v.LinkedAt = &link.LinkedAt
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (d *DiscordService) newCode(s *Server, w http.ResponseWriter, r *http.Request) error {
	set, err := d.configured(r.Context())
	if err != nil {
		return err
	}
	if !set {
		return errDiscordOff
	}
	u := currentUser(r)
	code, expires := d.newCodeFor(u)
	s.audited(r, "discord.code", u.Username, "", nil)
	s.writeJSON(w, http.StatusOK, discordCodeView{code, expires})
	return nil
}

func (d *DiscordService) unlinkAccount(s *Server, w http.ResponseWriter, r *http.Request) error {
	u := currentUser(r)
	_, linked, err := d.links.Of(r.Context(), u.ID)
	if err != nil {
		return err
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

// ---- panel: la puerta del bot a Colmena ----

type discordPanel struct {
	o       DiscordOptions
	service *DiscordService
}

// needRoutes dice a qué ruta equivale cada cosa que pide el bot. Apagar pide lo mismo que encender (una prueba lo
// comprueba).
var needRoutes = map[discord.Need]struct{ method, path string }{
	discord.NeedView:    {http.MethodGet, instancePath},
	discord.NeedPlayers: {http.MethodGet, instancePath + "/minecraft/players"},
	discord.NeedPower:   {http.MethodPost, instancePath + "/start"},
}

func routeFor(method, path string) *route {
	i := slices.IndexFunc(routes, func(r route) bool { return r.method == method && r.path == path })
	if i < 0 {
		return nil
	}
	return &routes[i]
}

var errDiscordAccount = &discord.Refusal{Message: "Tu cuenta de Colmena ya no puede entrar. Vuelve a unir tu Discord desde otra."}

// refuse convierte lo que la API diría a la persona en algo que el bot puede repetirle; lo demás va al registro.
func refuse(err error) error {
	if ae := toAPIError(err); err != nil && ae.Status < http.StatusInternalServerError {
		return &discord.Refusal{Message: ae.Message}
	}
	return err
}

func (p *discordPanel) user(ctx context.Context, accountID string) (store.User, error) {
	u, err := p.o.Store.UserByID(ctx, accountID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && u.Removing) {
		return store.User{}, errDiscordAccount
	}
	if err != nil {
		return store.User{}, err
	}
	if p.service != nil && !p.service.samePassword(accountID, u.PasswordHash) {
		if uerr := p.service.Unlink(context.WithoutCancel(ctx), accountID); uerr != nil {
			p.o.Log.Error("quitar el vínculo de Discord", "error", uerr)
		}
		return store.User{}, errDiscordAccount
	}
	return u, nil
}

func (p *discordPanel) AccountName(ctx context.Context, accountID string) (string, error) {
	u, err := p.user(ctx, accountID)
	return u.Username, err
}

func (p *discordPanel) Permit(ctx context.Context, accountID, serverID string, need discord.Need) error {
	want, ok := needRoutes[need]
	rt := routeFor(want.method, want.path)
	if !ok || rt == nil {
		return errForbidden
	}
	u, err := p.user(ctx, accountID)
	if err != nil {
		return err
	}
	if err := permit(ctx, p.o.Auth, u, *rt, serverID); err != nil {
		return refuse(err)
	}
	if _, err := p.o.Manager.Get(serverID); err != nil {
		return refuse(err)
	}
	return nil
}

func (p *discordPanel) Servers(context.Context) ([]discord.Server, error) {
	out := []discord.Server{}
	for _, v := range p.o.Manager.List() {
		s := discord.Server{ID: v.ID, Name: v.Name, State: string(v.State)}
		if p.o.Players != nil && v.State == instance.StateRunning {
			for _, x := range p.o.Players.Online(v.ID) {
				s.Players = append(s.Players, x.Name)
			}
		}
		out = append(out, s)
	}
	return out, nil
}

func (p *discordPanel) Power(ctx context.Context, accountID, serverID string, on bool) error {
	u, err := p.user(ctx, accountID)
	if err != nil {
		return err
	}
	name, path, do := "instance.stop", instancePath+"/stop", p.o.Manager.Stop
	if on {
		name, path, do = "instance.start", instancePath+"/start", p.o.Manager.Start
	}
	rt := routeFor(http.MethodPost, path)
	if rt == nil {
		return errForbidden
	}
	if err := permit(ctx, p.o.Auth, u, *rt, serverID); err != nil {
		return refuse(err)
	}
	if _, err := p.o.Manager.Get(serverID); err != nil {
		return refuse(err)
	}
	_, err = do(serverID)
	detail := discordDetail
	if err != nil {
		detail += ": " + toAPIError(err).Message
	}
	Audit(p.o.Store, p.o.Log, "", u.Username, name, serverID, detail, err)
	return refuse(err)
}
