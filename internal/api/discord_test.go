package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
)

const botToken = "MTAx.abcdef.token-de-prueba_muy-secreto"

// fakeBot hace de discord.Bot: no abre ninguna conexión.
type fakeBot struct {
	config discord.Config
	fail   error

	mu      sync.Mutex
	started bool
	stopped bool
	events  []discord.Event
}

func (f *fakeBot) Observe(e discord.Event) { f.set(func() { f.events = append(f.events, e) }) }

func (f *fakeBot) Run(ctx context.Context) error {
	f.set(func() { f.started = true })
	if f.fail != nil {
		return f.fail
	}
	<-ctx.Done()
	f.set(func() { f.stopped = true })
	return nil
}

func (f *fakeBot) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeBot) is(get func() bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return get()
}

func (f *fakeBot) Status() discord.Status {
	if f.fail != nil {
		return discord.Status{Problem: f.fail.Error()}
	}
	return discord.Status{Connected: true, Name: "Abeja", ApplicationID: "123456789"}
}

type bots struct {
	mu   sync.Mutex
	list []*fakeBot
	fail error
}

func (b *bots) all() []*fakeBot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]*fakeBot(nil), b.list...)
}

func (h *harness) discord() (*DiscordService, *bots) {
	h.t.Helper()
	made := &bots{}
	d := NewDiscord(DiscordOptions{
		Store: h.api.Store, Auth: h.api.Auth, Manager: h.api.Manager, Players: h.api.Tracker,
		Log: slog.New(slog.NewTextHandler(h.log, nil)), Version: "prueba",
		newBot: func(c discord.Config) (discordRunner, error) {
			if _, err := discord.New(c); err != nil { // la validación de verdad, que no conecta
				return nil, err
			}
			made.mu.Lock()
			defer made.mu.Unlock()
			f := &fakeBot{config: c, fail: made.fail}
			made.list = append(made.list, f)
			return f, nil
		},
	})
	h.t.Cleanup(d.Shutdown)
	return d, made
}

// serveDiscord deja el bot puesto en el servidor de prueba.
func (h *harness) serveDiscord(d *DiscordService) { h.api.useDiscord(d) }

func setToken(token, pass string) string {
	return body(m{"token": token, "admin_password": pass})
}

func TestDiscordSettingsAreOnlyForTheMachineOwner(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	other := h.owner("ana")
	d, made := h.discord()
	h.serveDiscord(d)

	for _, c := range []struct{ method, body string }{
		{"GET", ""}, {"PUT", setToken(botToken, password)}, {"DELETE", body(m{"admin_password": password})},
	} {
		other.want(403, c.method, "/api/settings/discord", c.body)
		(&client{h: h}).want(401, c.method, "/api/settings/discord", c.body)
	}
	if len(made.all()) != 0 {
		t.Fatal("se arrancó un bot sin permiso")
	}
	adm.want(400, "PUT", "/api/settings/discord", setToken(botToken, "otra contraseña"))
	adm.want(400, "PUT", "/api/settings/discord", setToken("con espacios dentro", password))
	adm.want(400, "PUT", "/api/settings/discord", setToken("", password))
	if len(made.all()) != 0 {
		t.Fatal("se arrancó un bot con un token o una contraseña malos")
	}
}

func TestDiscordTokenIsSealedAndNeverReturned(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	d, made := h.discord()
	h.serveDiscord(d)

	replies := []reply{
		adm.want(200, "PUT", "/api/settings/discord", setToken("  "+botToken+"\n", password)),
		adm.want(200, "GET", "/api/settings/discord", ""),
		adm.want(200, "GET", "/api/me/discord", ""),
		adm.want(200, "GET", "/api/audit?limit=500", ""),
	}
	for _, r := range replies {
		if strings.Contains(r.body, "secreto") {
			t.Fatalf("el token salió en una respuesta: %s", r.body)
		}
	}
	saved, err := h.api.Store.Setting(ctx, discordTokenSetting)
	if err != nil || saved == "" || strings.Contains(saved, "secreto") {
		t.Fatalf("guardado sin cifrar o sin guardar: %q %v", saved, err)
	}
	if opened, err := h.api.Auth.OpenSecret(discordTokenSetting, saved); err != nil || opened != botToken {
		t.Fatalf("no se puede abrir: %q %v", opened, err)
	}
	if strings.Contains(h.log.String(), "secreto") {
		t.Fatal("el token llegó al registro")
	}
	all, _ := h.api.Store.Audit(ctx, []string{"settings.discord"}, 10)
	if len(all) == 0 || strings.Contains(body(all), "secreto") {
		t.Fatalf("auditoría del token: %s", body(all))
	}
	var v discordSettingsView
	replies[1].into(t, &v)
	if !v.TokenSet || !v.Connected || v.Name != "Abeja" || v.InviteURL != discord.InviteURL("123456789") {
		t.Fatalf("estado: %+v", v)
	}
	if len(made.all()) != 1 {
		t.Fatalf("bots: %d", len(made.all()))
	}
}

func TestDiscordBotRestartsWithTheToken(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	d, made := h.discord()
	h.serveDiscord(d)

	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))
	soon(t, "arranque", func() bool { f := made.all()[0]; return f.is(func() bool { return f.started }) })
	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken+"2", password))
	first := made.all()[0]
	if !first.is(func() bool { return first.stopped }) || len(made.all()) != 2 {
		t.Fatal("el bot anterior no paró antes de arrancar el nuevo")
	}

	// Un arranque nuevo de Colmena lee el token guardado.
	d.Shutdown()
	again, made2 := h.discord()
	again.Start(ctx)
	if len(made2.all()) != 1 {
		t.Fatal("no arrancó con el token guardado")
	}
	h.serveDiscord(again)

	r := adm.want(200, "DELETE", "/api/settings/discord", body(m{"admin_password": password}))
	second := made2.all()[0]
	var v discordSettingsView
	r.into(t, &v)
	if v.TokenSet || v.Connected || v.InviteURL != "" || !second.is(func() bool { return second.stopped }) {
		t.Fatalf("tras quitarlo: %+v", v)
	}
	if saved, _ := h.api.Store.Setting(ctx, discordTokenSetting); saved != "" {
		t.Fatal("el token sigue guardado")
	}
}

func TestDiscordReportsWhyItStopped(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	d, made := h.discord()
	made.fail = discord.ErrToken
	h.serveDiscord(d)

	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))
	var v discordSettingsView
	adm.want(200, "GET", "/api/settings/discord", "").into(t, &v)
	if v.Connected || v.ProblemCode != "token" || v.Problem == "" {
		t.Fatalf("estado: %+v", v)
	}
}

func TestDiscordStartWithAnUnreadableToken(t *testing.T) {
	h := setup(t, "")
	h.admin()
	if err := h.api.Store.SetSetting(ctx, discordTokenSetting, "esto no es un secreto"); err != nil {
		t.Fatal(err)
	}
	d, made := h.discord()
	d.Start(ctx)
	v := d.settings(ctx)
	if len(made.all()) != 0 || v.ProblemCode != "key" || !v.TokenSet {
		t.Fatalf("estado: %+v", v)
	}
}

func TestDiscordLinkFromMyAccount(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	ana := h.owner("ana")
	d, _ := h.discord()
	h.serveDiscord(d)

	ana.want(409, "POST", "/api/me/discord/code", "")
	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))

	var code discordCodeView
	ana.want(200, "POST", "/api/me/discord/code", body(m{"password": password})).into(t, &code)
	if code.Code == "" || code.ExpiresAt.IsZero() {
		t.Fatalf("código: %+v", code)
	}
	account, err := d.links.Redeem(ctx, code.Code, "555", "Ana#1")
	if err != nil || account != "id-ana" {
		t.Fatalf("canjear: %q %v", account, err)
	}
	var v discordAccountView
	ana.want(200, "GET", "/api/me/discord", "").into(t, &v)
	if !v.Enabled || !v.Linked || v.DiscordName != "Ana#1" || v.LinkedAt == nil || v.BotName != "Abeja" {
		t.Fatalf("vínculo: %+v", v)
	}
	// El de otra cuenta no se ve ni se quita.
	var mine discordAccountView
	adm.want(200, "GET", "/api/me/discord", "").into(t, &mine)
	if mine.Linked {
		t.Fatal("la dueña del equipo ve el vínculo de otra cuenta")
	}
	adm.want(204, "DELETE", "/api/me/discord", "")
	if got, _ := d.links.Account(ctx, "555"); got != "id-ana" {
		t.Fatal("quitar el propio vínculo quitó el ajeno")
	}
	ana.want(204, "DELETE", "/api/me/discord", "")
	if got, _ := d.links.Account(ctx, "555"); got != "" {
		t.Fatal("el vínculo sigue")
	}
	for _, action := range []string{"discord.code", "discord.unlink"} {
		if list, _ := h.api.Store.Audit(ctx, []string{action}, 10); len(list) == 0 {
			t.Errorf("falta %s en la auditoría", action)
		}
	}
}

// El panel no decide nada por su cuenta: contesta lo mismo que las rutas de la API.
func TestDiscordPanelPermitsWhatTheAPIPermits(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	h.shareWith("mirona", store.Grant{Caps: store.CapView | store.CapPlayers, Level: store.LevelViewer})
	h.shareWith("opera", store.Grant{Caps: store.CapView | store.CapPower, Level: store.LevelOperator})
	h.owner("ajena")
	d, _ := h.discord()
	p := d.panel

	cases := []struct {
		account string
		need    discord.Need
		ok      bool
	}{
		{"id-mirona", discord.NeedView, true},
		{"id-mirona", discord.NeedPlayers, true},
		{"id-mirona", discord.NeedPower, false},
		{"id-opera", discord.NeedPower, true},
		{"id-opera", discord.NeedPlayers, false},
		{"id-ajena", discord.NeedView, false},
		{"id-no-existe", discord.NeedView, false},
		{"id-opera", discord.Need(0), false},
	}
	for _, c := range cases {
		err := p.Permit(ctx, c.account, id, c.need)
		if (err == nil) != c.ok {
			t.Errorf("Permit(%s, %d) = %v; quería permitido=%v", c.account, c.need, err, c.ok)
		}
		var refusal *discord.Refusal
		if err != nil && c.account != "id-no-existe" && c.need != 0 && !errors.As(err, &refusal) {
			t.Errorf("Permit(%s, %d): el motivo no se le puede decir: %v", c.account, c.need, err)
		}
	}
	if err := p.Permit(ctx, "id-opera", "no-existe", discord.NeedView); err == nil {
		t.Error("permitió un servidor que no existe")
	}

	// Apagar pide lo mismo que encender.
	start, stop := routeFor(http.MethodPost, instancePath+"/start"), routeFor(http.MethodPost, instancePath+"/stop")
	if start == nil || stop == nil || start.access != stop.access || start.area != stop.area {
		t.Fatal("start y stop ya no piden lo mismo: el panel solo mira start")
	}

	// Una cuenta que se está quitando ya no puede nada.
	if err := h.api.Store.SetRemoving(ctx, "id-opera", true); err != nil {
		t.Fatal(err)
	}
	if p.Permit(ctx, "id-opera", id, discord.NeedView) == nil {
		t.Error("permitió una cuenta que se está quitando")
	}
	if _, err := p.AccountName(ctx, "id-opera"); err == nil {
		t.Error("dio el nombre de una cuenta que se está quitando")
	}
}

func TestDiscordPanelAsksForTheSecondFactor(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	h.shareWith("opera", store.Grant{Caps: store.CapView, Level: store.LevelViewer})
	d, _ := h.discord()
	if err := d.panel.Permit(ctx, "id-opera", id, discord.NeedView); err != nil {
		t.Fatal(err)
	}
	admin, err := h.api.Store.UserByName(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.api.Auth.SetRequiredRoles(ctx, admin, []store.Role{store.RoleMember}); err != nil {
		t.Fatal(err)
	}
	var refusal *discord.Refusal
	if err := d.panel.Permit(ctx, "id-opera", id, discord.NeedView); !errors.As(err, &refusal) {
		t.Fatalf("sin segundo factor: %v", err)
	}
}

func TestDiscordPanelPowerIsAudited(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	h.shareWith("opera", store.Grant{Caps: store.CapView | store.CapPower, Level: store.LevelOperator})
	d, _ := h.discord()

	list, err := d.panel.Servers(ctx)
	if err != nil || len(list) != 1 || list[0].ID != id || list[0].Name != "Mundo" || list[0].State != string(instance.StateStopped) {
		t.Fatalf("servidores: %+v %v", list, err)
	}
	if name, err := d.panel.AccountName(ctx, "id-opera"); err != nil || name != "opera" {
		t.Fatalf("nombre: %q %v", name, err)
	}
	if err := d.panel.Power(ctx, "id-opera", id, discord.ActionStart); err != nil {
		t.Fatal(err)
	}
	adm.state(id, instance.StateRunning)
	// Encender lo ya encendido falla: se dice el motivo y queda anotado como fallo.
	var refusal *discord.Refusal
	if err := d.panel.Power(ctx, "id-opera", id, discord.ActionStart); !errors.As(err, &refusal) || refusal.Message == "" {
		t.Fatalf("segundo encendido: %v", err)
	}
	if err := d.panel.Power(ctx, "id-opera", id, discord.ActionStop); err != nil {
		t.Fatal(err)
	}
	adm.state(id, instance.StateStopped)

	entries, err := h.api.Store.AuditOf(ctx, id, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, e := range entries {
		if e.User == "opera" && strings.Contains(e.Detail, "Discord") {
			seen[e.Action+map[bool]string{true: "", false: " fallo"}[e.OK]]++
		}
	}
	want := map[string]int{"instance.start": 1, "instance.start fallo": 1, "instance.stop": 1}
	for k, n := range want {
		if seen[k] != n {
			t.Errorf("auditoría %q: %d; quería %d (%v)", k, seen[k], n, seen)
		}
	}
}

func TestDiscordInviteAsksForNoPermissions(t *testing.T) {
	const want = "https://discord.com/oauth2/authorize?client_id=1&permissions=0&scope=bot+applications.commands"
	if got := discord.InviteURL("1"); got != want {
		t.Fatalf("InviteURL = %s", got)
	}
}

func TestDiscordUnlinksWhenTheAccountChanges(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	ana := h.owner("ana")
	d, _ := h.discord()
	h.serveDiscord(d)
	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))

	link := func(c *client, pass, discordID string) {
		var code discordCodeView
		c.want(200, "POST", "/api/me/discord/code", body(m{"password": pass})).into(t, &code)
		if _, err := d.links.Redeem(ctx, code.Code, discordID, "x"); err != nil {
			t.Fatal(err)
		}
	}
	linked := func(discordID string) string {
		id, err := d.links.Account(ctx, discordID)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	link(ana, password, "1")
	ana.want(204, "POST", "/api/me/password", body(m{"password": password, "new_password": "otra clave bien larga"}))
	if linked("1") != "" {
		t.Fatal("sigue unido tras cambiar la contraseña")
	}
	link(ana, "otra clave bien larga", "1")
	adm.want(204, "DELETE", "/api/users/id-ana", body(m{"servers": 0, "admin_password": password}))
	if linked("1") != "" {
		t.Fatal("sigue unido tras quitar la cuenta")
	}
}

func TestDiscordPanelPowerEnforcesPermissions(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	h.shareWith("mirona", store.Grant{Caps: store.CapView | store.CapPower, Level: store.LevelViewer})
	h.shareWith("sinpower", store.Grant{Caps: store.CapView | store.CapPlayers, Level: store.LevelOperator})
	h.shareWith("opera", store.Grant{Caps: store.CapView | store.CapPower, Level: store.LevelOperator})
	h.owner("ajena")
	d, _ := h.discord()

	for _, who := range []string{"id-mirona", "id-sinpower", "id-ajena", "id-no-existe"} {
		var refusal *discord.Refusal
		if err := d.panel.Power(ctx, who, id, discord.ActionStart); !errors.As(err, &refusal) {
			t.Errorf("Power(%s, start) = %v; debía rechazar", who, err)
		}
		if err := d.panel.Power(ctx, who, id, discord.ActionStop); !errors.As(err, &refusal) {
			t.Errorf("Power(%s, stop) = %v; debía rechazar", who, err)
		}
	}
	if inst, err := h.api.Manager.Get(id); err != nil || inst.View().State != instance.StateStopped {
		t.Fatalf("el servidor cambió de estado sin permiso: %+v %v", inst.View().State, err)
	}
	if entries, err := h.api.Store.AuditOf(ctx, id, 100); err != nil {
		t.Fatal(err)
	} else {
		for _, e := range entries {
			if strings.Contains(e.Detail, "Discord") {
				t.Errorf("un rechazo sin permiso se anotó en la auditoría del servidor: %+v", e)
			}
		}
	}

	// Si se exige 2FA después, Power también bloquea aunque el llamador no llame antes a Permit.
	admin, err := h.api.Store.UserByName(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.api.Auth.SetRequiredRoles(ctx, admin, []store.Role{store.RoleMember}); err != nil {
		t.Fatal(err)
	}
	var refusal *discord.Refusal
	if err := d.panel.Power(ctx, "id-opera", id, discord.ActionStart); !errors.As(err, &refusal) {
		t.Fatalf("Power sin 2FA obligatorio = %v", err)
	}
}

func TestDiscordPermitDoesNotLeakExistenceBeforeSecondFactor(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	h.owner("ajena")
	admin, err := h.api.Store.UserByName(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.api.Auth.SetRequiredRoles(ctx, admin, []store.Role{store.RoleMember}); err != nil {
		t.Fatal(err)
	}
	d, _ := h.discord()
	realErr := d.panel.Permit(ctx, "id-ajena", id, discord.NeedView)
	fakeErr := d.panel.Permit(ctx, "id-ajena", "no-existe", discord.NeedView)
	if realErr == nil || fakeErr == nil || realErr.Error() != fakeErr.Error() {
		t.Fatalf("oráculo de existencia antes de 2FA: real=%v fake=%v", realErr, fakeErr)
	}
}

func TestDiscordUnlinksOnRecoveryOutOfBandResetAndNilService(t *testing.T) {
	h, adm, s := mailer(t)
	d, _ := h.discord()
	h.serveDiscord(d)
	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))

	ana := &client{h: h}
	ana.want(202, "POST", "/api/register/code", emailBody("ana@ejemplo.com", password, ""))
	ana.want(201, "POST", "/api/register", emailBody("ana@ejemplo.com", password, lastCode(t, s, "ana@ejemplo.com")))

	var code discordCodeView
	ana.want(200, "POST", "/api/me/discord/code", body(m{"password": password})).into(t, &code)
	if _, err := d.links.Redeem(ctx, code.Code, "dc-ana", "Ana"); err != nil {
		t.Fatal(err)
	}
	var pending discordCodeView
	ana.want(200, "POST", "/api/me/discord/code", body(m{"password": password})).into(t, &pending)

	// Recuperar contraseña por correo quita el vínculo y anula el código pendiente.
	(&client{h: h}).want(202, "POST", "/api/recover/code", body(m{"username": "ana@ejemplo.com"}))
	(&client{h: h}).want(204, "POST", "/api/recover", body(m{
		"username": "ana@ejemplo.com", "code": lastCode(t, s, "ana@ejemplo.com"), "password": "una clave nueva y larga",
	}))
	if got, err := d.links.Account(ctx, "dc-ana"); err != nil || got != "" {
		t.Fatalf("sigue unido tras /api/recover: %q %v", got, err)
	}
	if _, err := d.links.Redeem(ctx, pending.Code, "dc-ana", "Ana"); !errors.Is(err, discord.ErrCode) {
		t.Fatalf("el código pendiente sobrevivió a /api/recover: %v", err)
	}

	// Un restablecimiento desde otro proceso (como colmena init --reset) cambia password_hash en la base
	// sin tocar los códigos en memoria: al canjearlo, AccountName lo rechaza y borra el vínculo.
	ana.want(200, "POST", "/api/login", creds("ana@ejemplo.com", "una clave nueva y larga"))
	var stale discordCodeView
	ana.want(200, "POST", "/api/me/discord/code", body(m{"password": "una clave nueva y larga"})).into(t, &stale)
	u, err := h.api.Store.UserByName(ctx, "ana@ejemplo.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.api.Auth.SetPassword(ctx, u.ID, "clave cambiada por terminal"); err != nil {
		t.Fatal(err)
	}
	account, err := d.links.Redeem(ctx, stale.Code, "dc-ana", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	var refusal *discord.Refusal
	if _, err := d.panel.AccountName(ctx, account); !errors.As(err, &refusal) {
		t.Fatalf("el código anterior a SetPassword siguió valiendo: %v", err)
	}
	if got, err := d.links.Account(ctx, "dc-ana"); err != nil || got != "" {
		t.Fatalf("el vínculo quedó guardado tras rechazarlo: %q %v", got, err)
	}

	// Incluso con s.Discord == nil, cambiar la contraseña borra el vínculo guardado en la base.
	ana.want(200, "POST", "/api/login", creds("ana@ejemplo.com", "clave cambiada por terminal"))
	var fresh discordCodeView
	ana.want(200, "POST", "/api/me/discord/code", body(m{"password": "clave cambiada por terminal"})).into(t, &fresh)
	if _, err := d.links.Redeem(ctx, fresh.Code, "dc-ana", "Ana"); err != nil {
		t.Fatal(err)
	}
	h.api.Discord = nil
	ana.want(204, "POST", "/api/me/password", body(m{"password": "clave cambiada por terminal", "new_password": "otra clave distinta y larga"}))
	if got, err := discord.NewLinks(h.api.Store).Account(ctx, "dc-ana"); err != nil || got != "" {
		t.Fatalf("sigue unido con s.Discord == nil: %q %v", got, err)
	}
}

func TestDiscordUnlinkWithoutLinkIsNotAudited(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	ana := h.owner("ana")
	d, _ := h.discord()
	h.serveDiscord(d)
	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))

	for range 3 {
		ana.want(204, "DELETE", "/api/me/discord", "")
	}
	if list, err := h.api.Store.Audit(ctx, []string{"discord.unlink"}, 10); err != nil || len(list) != 0 {
		t.Fatalf("DELETE /api/me/discord sin vínculo llenó la auditoría: %+v %v", list, err)
	}
}

func TestDiscordRoutesRejectMissingOrForeignOrigin(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	ana := h.owner("ana")
	d, made := h.discord()
	h.serveDiscord(d)

	checkCSRF := func(c *client, method, path, payload string) {
		t.Helper()
		for _, origin := range []string{"", "http://evil.example"} {
			r := c.request(method, path, payload, func(req *http.Request) {
				req.Header.Del("Origin")
				if origin != "" {
					req.Header.Set("Origin", origin)
				}
			})
			if r.status != 403 || r.code() != "bad_origin" {
				t.Errorf("%s %s Origin=%q: %d %s", method, path, origin, r.status, r.body)
			}
		}
	}
	checkCSRF(adm, "PUT", "/api/settings/discord", setToken(botToken, password))
	if len(made.all()) != 0 {
		t.Fatal("CSRF arrancó el bot")
	}
	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))
	checkCSRF(adm, "DELETE", "/api/settings/discord", body(m{"admin_password": password}))
	checkCSRF(ana, "POST", "/api/me/discord/code", "")
	checkCSRF(ana, "DELETE", "/api/me/discord", "")
}

type slowBot struct {
	release chan struct{}
	active  *atomic.Int32
	maxSeen *atomic.Int32
	started chan struct{}
}

func (s *slowBot) Run(ctx context.Context) error {
	cur := s.active.Add(1)
	for {
		old := s.maxSeen.Load()
		if cur <= old || s.maxSeen.CompareAndSwap(old, cur) {
			break
		}
	}
	if s.started != nil {
		close(s.started)
	}
	<-ctx.Done()
	if s.release != nil {
		<-s.release
	}
	s.active.Add(-1)
	return nil
}

func (s *slowBot) Status() discord.Status { return discord.Status{Connected: true, Name: "Abeja"} }

func (s *slowBot) Observe(discord.Event) {}

func TestDiscordRestartSerializationStartAndShutdown(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()

	var active, maxSeen atomic.Int32
	var created atomic.Int32
	firstRelease := make(chan struct{})
	firstStarted := make(chan struct{})
	d := NewDiscord(DiscordOptions{
		Store: h.api.Store, Auth: h.api.Auth, Manager: h.api.Manager, Players: h.api.Tracker,
		Log: slog.New(slog.NewTextHandler(h.log, nil)), Version: "prueba",
		newBot: func(c discord.Config) (discordRunner, error) {
			if _, err := discord.New(c); err != nil {
				return nil, err
			}
			n := created.Add(1)
			sb := &slowBot{active: &active, maxSeen: &maxSeen}
			if n == 1 {
				sb.release = firstRelease
				sb.started = firstStarted
			}
			return sb, nil
		},
	})
	t.Cleanup(func() {
		select {
		case <-firstRelease:
		default:
			close(firstRelease)
		}
		d.Shutdown()
	})
	h.serveDiscord(d)

	// Poner un token antes de Start (como en un arranque con tráfico) y luego llamar a Start dos veces
	// no debe arrancar un segundo bot ni filtrar el primero.
	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))
	<-firstStarted
	d.Start(ctx)
	d.Start(ctx)
	if created.Load() != 1 || active.Load() != 1 {
		t.Fatalf("Start duplicó el bot: creados=%d activos=%d", created.Load(), active.Load())
	}

	// Mientras un reinicio espera a que pare el bot anterior, GET /api/settings/discord no se queda bloqueado.
	restarting := make(chan reply, 1)
	go func() {
		restarting <- adm.do("PUT", "/api/settings/discord", setToken(botToken+"-nuevo", password))
	}()
	soon(t, "bot limpiado al parar", func() bool {
		st, _ := d.status()
		return !st.Connected
	})
	statusDone := make(chan reply, 1)
	go func() { statusDone <- adm.do("GET", "/api/settings/discord", "") }()
	select {
	case r := <-statusDone:
		if r.status != 200 {
			t.Fatalf("GET durante reinicio = %d %s", r.status, r.body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("GET /api/settings/discord se bloqueó mientras paraba el bot")
	}
	close(firstRelease)
	if r := <-restarting; r.status != 200 {
		t.Fatalf("reinicio = %d %s", r.status, r.body)
	}

	// Varios cambios simultáneos nunca dejan dos bots a la vez.
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := d.setToken(ctx, fmt.Sprintf("%s-%d", botToken, i)); err != nil {
				t.Errorf("setToken %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	if maxSeen.Load() != 1 {
		t.Fatalf("llegó a haber %d bots a la vez", maxSeen.Load())
	}

	// Tras Shutdown no se guarda un token nuevo ni arranca otro bot.
	savedBefore, err := h.api.Store.Setting(ctx, discordTokenSetting)
	if err != nil {
		t.Fatal(err)
	}
	d.Shutdown()
	if active.Load() != 0 {
		t.Fatalf("quedaron %d bots tras Shutdown", active.Load())
	}
	adm.want(503, "PUT", "/api/settings/discord", setToken(botToken+"-tarde", password))
	if savedAfter, _ := h.api.Store.Setting(ctx, discordTokenSetting); savedAfter != savedBefore {
		t.Fatal("PUT tras Shutdown cambió el token guardado")
	}
	if active.Load() != 0 {
		t.Fatal("arrancó un bot tras Shutdown")
	}
}

func TestDiscordReportsWrappedRefusedCode(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	d, made := h.discord()
	made.fail = fmt.Errorf("%w (código 4014)", discord.ErrRefused)
	h.serveDiscord(d)

	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))
	var v discordSettingsView
	adm.want(200, "GET", "/api/settings/discord", "").into(t, &v)
	if v.ProblemCode != "refused" {
		t.Fatalf("ProblemCode = %q; quería refused (%+v)", v.ProblemCode, v)
	}
}

func TestDiscordCodeRequiresReauthAndIsRateLimited(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	ana := h.owner("ana")
	beto := h.owner("beto")
	d, _ := h.discord()
	h.serveDiscord(d)
	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))

	// Sin cuerpo o sin contraseña correcta no se entrega código.
	ana.want(415, "POST", "/api/me/discord/code", "")
	if r := ana.want(400, "POST", "/api/me/discord/code", `{}`); !strings.Contains(r.body, `"field":"password"`) {
		t.Fatalf("sin contraseña: %s", r.body)
	}
	if r := ana.want(400, "POST", "/api/me/discord/code", body(m{"password": "otra clave larga"})); !strings.Contains(r.body, `"field":"password"`) {
		t.Fatalf("contraseña mala: %s", r.body)
	}

	// Con segundo factor activo, también lo exige.
	var begin struct{ Secret string }
	ana.want(200, "POST", "/api/me/totp", body(m{"password": password})).into(t, &begin)
	ana.want(200, "POST", "/api/me/totp/confirm", body(m{"code": appCode(t, begin.Secret, 0)}))
	if r := ana.want(400, "POST", "/api/me/discord/code", body(m{"password": password})); !strings.Contains(r.body, `"field":"code"`) {
		t.Fatalf("sin 2FA: %s", r.body)
	}
	if r := ana.want(400, "POST", "/api/me/discord/code", body(m{"password": password, "code": "000000"})); !strings.Contains(r.body, `"field":"code"`) {
		t.Fatalf("2FA malo: %s", r.body)
	}
	ana.want(200, "POST", "/api/me/discord/code", body(m{"password": password, "code": appCode(t, begin.Secret, 1)}))

	// Límite de ritmo por usuario: 5 códigos por minuto para beto, sin bloquear a la dueña.
	for range discordCodesPerMinute {
		beto.want(200, "POST", "/api/me/discord/code", body(m{"password": password}))
	}
	if r := beto.want(429, "POST", "/api/me/discord/code", body(m{"password": password})); r.header.Get("Retry-After") == "" || !strings.Contains(r.body, "api.discord_code_rate_limit") {
		t.Fatalf("sin límite de ritmo: %v %s", r.header, r.body)
	}
	adm.want(200, "POST", "/api/me/discord/code", body(m{"password": password}))
}
