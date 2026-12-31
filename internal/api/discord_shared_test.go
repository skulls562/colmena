package api

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/discord/hublink"
)

// fakeShared hace de discord.Shared: no abre ninguna conexión.
type fakeShared struct {
	fakeBot
	config discord.SharedConfig
	deaf   bool // la central no contesta
	status discord.Status
}

func (f *fakeShared) Status() discord.Status { return f.status }

func (f *fakeShared) WaitCode(context.Context, string) error {
	if f.deaf {
		return errors.New("sin conexión")
	}
	return nil
}

type sharedBots struct {
	mu     sync.Mutex
	list   []*fakeShared
	deaf   bool
	status discord.Status
}

func (b *sharedBots) all() []*fakeShared {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]*fakeShared(nil), b.list...)
}

// sharedDiscord es discord con los dos bots de mentira; hub es la central incluida al compilar.
func (h *harness) sharedDiscord(hub discord.Hub) (*DiscordService, *bots, *sharedBots) {
	h.t.Helper()
	d, own := h.discord()
	made := &sharedBots{status: discord.Status{Connected: true}}
	d.o.Hub = hub
	d.o.newShared = func(c discord.SharedConfig) (discordRunner, error) {
		if _, err := discord.NewShared(c); err != nil {
			return nil, err
		}
		made.mu.Lock()
		defer made.mu.Unlock()
		f := &fakeShared{config: c, deaf: made.deaf, status: made.status}
		made.list = append(made.list, f)
		return f, nil
	}
	h.serveDiscord(d)
	return d, own, made
}

// testHub es una central que no existe: ningún bot de estas pruebas se conecta.
func testHub(t *testing.T, address string) discord.Hub {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	hub, err := discord.ParseHub(address, hublink.FormatKey(pub), "https://discord.gg/colmena")
	if err != nil {
		t.Fatal(err)
	}
	return hub
}

func setMode(mode discordMode) string { return body(m{"mode": mode, "admin_password": password}) }

func hubBody(h discord.Hub) string {
	return body(m{"address": h.Address, "key": h.PublicKey(), "invite_url": h.Invite, "admin_password": password})
}

func (c *client) discordSettings() (v discordSettingsView) {
	c.h.t.Helper()
	c.want(200, "GET", "/api/settings/discord", "").into(c.h.t, &v)
	return v
}

func (c *client) discordAccount() (v discordAccountView) {
	c.h.t.Helper()
	c.want(200, "GET", "/api/me/discord", "").into(c.h.t, &v)
	return v
}

func (c *client) discordCode() string {
	c.h.t.Helper()
	var v discordCodeView
	c.want(200, "POST", "/api/me/discord/code", body(m{"password": password})).into(c.h.t, &v)
	return v.Code
}

// Sin central no hay bot compartido: ni se ofrece ni se puede elegir.
func TestSharedDiscordIsHiddenWithoutAHub(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	_, own, shared := h.sharedDiscord(discord.Hub{})
	if v := adm.discordSettings(); v.Hub != nil || v.Mode != discordOff {
		t.Fatalf("%+v", v)
	}
	if r := adm.want(409, "PUT", "/api/settings/discord", setMode(discordShared)); !strings.Contains(r.body, "api.discord_hub_missing") {
		t.Fatal(r.body)
	}
	adm.want(400, "PUT", "/api/settings/discord", setMode("otro"))
	adm.want(400, "PUT", "/api/settings/discord", setMode(discordOwn)) // sin token
	if len(own.all())+len(shared.all()) != 0 {
		t.Fatal("arrancó un bot")
	}
}

func TestSharedDiscordHubIsCheckedAndOnlyForTheOwner(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	ana := h.owner("ana")
	h.sharedDiscord(discord.Hub{})
	hub := testHub(t, "wss://central.ejemplo.test/colmena")

	ana.want(403, "PUT", "/api/settings/discord/hub", hubBody(hub))
	ana.want(403, "DELETE", "/api/settings/discord/hub", body(m{"admin_password": password}))
	ana.want(403, "PUT", "/api/settings/discord", setMode(discordShared))
	adm.want(400, "PUT", "/api/settings/discord/hub", strings.Replace(hubBody(hub), password, "otra clave", 1))
	for field, bad := range map[string]m{
		"address":    {"address": "ws://central.ejemplo.test/colmena", "key": hub.PublicKey()},
		"key":        {"address": hub.Address, "key": "corta"},
		"invite_url": {"address": hub.Address, "key": hub.PublicKey(), "invite_url": "https://ejemplo.test/x"},
	} {
		bad["admin_password"] = password
		if r := adm.want(400, "PUT", "/api/settings/discord/hub", body(bad)); !strings.Contains(r.body, `"field":"`+field+`"`) {
			t.Errorf("%s: %s", field, r.body)
		}
	}
	if v := adm.discordSettings(); v.Hub != nil {
		t.Fatalf("guardó una central mala: %+v", v.Hub)
	}

	var v discordSettingsView
	adm.want(200, "PUT", "/api/settings/discord/hub", hubBody(hub)).into(t, &v)
	if v.Hub == nil || *v.Hub != (discordHubView{hub.Address, hub.PublicKey(), hub.Invite, true}) || v.Mode != discordOff {
		t.Fatalf("%+v %+v", v, v.Hub)
	}
}

func TestDiscordNeverRunsBothBots(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	d, own, shared := h.sharedDiscord(testHub(t, "wss://central.ejemplo.test/colmena"))

	adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))
	if v := adm.discordSettings(); v.Mode != discordOwn || v.Hub == nil || v.Hub.Custom {
		t.Fatalf("%+v", v)
	}
	adm.want(200, "PUT", "/api/settings/discord", setMode(discordShared))
	first := own.all()[0]
	if !first.is(func() bool { return first.stopped }) || len(shared.all()) != 1 {
		t.Fatal("el propio siguió en marcha con el compartido")
	}
	if v := adm.discordSettings(); v.Mode != discordShared || !v.TokenSet || v.InviteURL != "https://discord.gg/colmena" {
		t.Fatalf("%+v", v)
	}
	// Quitar el token guardado no toca el compartido.
	adm.want(200, "DELETE", "/api/settings/discord", body(m{"admin_password": password}))
	if v := adm.discordSettings(); v.Mode != discordShared || v.TokenSet || !v.Connected {
		t.Fatalf("%+v", v)
	}

	// Un arranque nuevo sigue con el elegido, y con la misma identidad.
	d.Shutdown()
	again, _, shared2 := h.sharedDiscord(d.o.Hub)
	again.Start(ctx)
	if len(shared2.all()) != 1 || !shared2.all()[0].config.Key.Equal(shared.all()[0].config.Key) {
		t.Fatal("al arrancar cambió de bot o de identidad")
	}
	adm.want(200, "PUT", "/api/settings/discord", setMode(discordOff))
	if x := shared2.all()[0]; !x.is(func() bool { return x.stopped }) || adm.discordSettings().Mode != discordOff || adm.discordAccount().Enabled {
		t.Fatal("siguió en marcha apagado")
	}
	for _, detail := range []string{"se eligió el bot compartido", "se apagó el bot"} {
		if r := adm.want(200, "GET", "/api/audit?limit=100", ""); !strings.Contains(r.body, detail) {
			t.Errorf("falta %q en la auditoría", detail)
		}
	}
}

// Los vínculos de un bot no valen en el otro, y lo que toca a la cuenta quita los dos.
func TestSharedDiscordLinksAreSeparate(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	ana := h.owner("ana")
	d, _, _ := h.sharedDiscord(testHub(t, "wss://central.ejemplo.test/colmena"))
	link := func() {
		t.Helper()
		adm.want(200, "PUT", "/api/settings/discord", setToken(botToken, password))
		if _, err := d.links.Redeem(ctx, ana.discordCode(), "555", "Ana"); err != nil {
			t.Fatal(err)
		}
		adm.want(200, "PUT", "/api/settings/discord", setMode(discordShared))
		if v := ana.discordAccount(); v.Linked || !v.Enabled || v.Mode != discordShared || v.Hub != "central.ejemplo.test" || v.InviteURL == "" {
			t.Fatalf("%+v", v)
		}
		if _, err := d.shared.Redeem(ctx, ana.discordCode(), "555", "Ana"); err != nil {
			t.Fatal(err)
		}
		if !ana.discordAccount().Linked {
			t.Fatal("no quedó unida")
		}
	}
	gone := func(when string) {
		t.Helper()
		a, err1 := d.links.Account(ctx, "555")
		b, err2 := d.shared.Account(ctx, "555")
		if a != "" || b != "" || errors.Join(err1, err2) != nil {
			t.Fatalf("%s: queda %q y %q", when, a, b)
		}
	}
	link()
	ana.want(204, "DELETE", "/api/me/discord", "")
	gone("al desvincular")
	link()
	ana.want(204, "POST", "/api/me/password", body(m{"password": password, "new_password": "otra clave bien larga"}))
	gone("al cambiar la contraseña")
}

// Un código que la central no conoce no serviría de nada: no se enseña.
func TestSharedDiscordCodeNeedsTheHub(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	_, _, shared := h.sharedDiscord(testHub(t, "wss://central.ejemplo.test/colmena"))
	shared.deaf, shared.status = true, discord.Status{Code: discord.HubOffline, Problem: "no contesta"}
	adm.want(200, "PUT", "/api/settings/discord", setMode(discordShared))
	r := adm.want(503, "POST", "/api/me/discord/code", body(m{"password": password}))
	if !strings.Contains(r.body, "api.discord_hub_offline") {
		t.Fatal(r.body)
	}
	if a, s := adm.discordAccount(), adm.discordSettings(); a.ProblemCode != discord.HubOffline || s.ProblemCode != discord.HubOffline || s.Connected {
		t.Fatalf("%+v %+v", a, s)
	}
}

// Con otra central se empieza de cero: otra identidad y ningún vínculo.
func TestSharedDiscordStartsOverWithAnotherHub(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	d, _, shared := h.sharedDiscord(testHub(t, "wss://central.ejemplo.test/colmena"))
	adm.want(200, "PUT", "/api/settings/discord", setMode(discordShared))
	if _, err := d.shared.Redeem(ctx, adm.discordCode(), "555", "Ana"); err != nil {
		t.Fatal(err)
	}
	other := testHub(t, "wss://otra.ejemplo.test/colmena")
	adm.want(200, "PUT", "/api/settings/discord/hub", hubBody(other))
	all := shared.all()
	if len(all) != 2 || all[1].config.Hub.Address != other.Address || all[0].config.Key.Equal(all[1].config.Key) || !all[0].is(func() bool { return all[0].stopped }) {
		t.Fatalf("%d bots", len(all))
	}
	if id, _ := d.shared.Account(ctx, "555"); id != "" {
		t.Fatal("la central nueva heredó un vínculo")
	}

	// La clave de Colmena se guarda cifrada y no sale.
	saved, err := h.api.Store.Setting(ctx, discordKeySetting)
	if err != nil || saved == "" || strings.Contains(saved, "seed") {
		t.Fatalf("%q %v", saved, err)
	}

	// Quitar la propia vuelve a la incluida; si no hay, el bot compartido se apaga.
	adm.want(200, "DELETE", "/api/settings/discord/hub", body(m{"admin_password": password}))
	if v := adm.discordSettings(); v.Mode != discordShared || v.Hub == nil || v.Hub.Custom || len(shared.all()) != 3 {
		t.Fatalf("%+v", v)
	}
	adm.want(200, "PUT", "/api/settings/discord/hub", hubBody(other))
	d.o.Hub = discord.Hub{}
	adm.want(200, "DELETE", "/api/settings/discord/hub", body(m{"admin_password": password}))
	last := shared.all()[3]
	if v := adm.discordSettings(); v.Mode != discordOff || v.Hub != nil || !last.is(func() bool { return last.stopped }) {
		t.Fatalf("%+v", v)
	}
}

// Elegir el compartido valía para la central que había: tras quitarla, poner otra no lo enciende sin preguntar, ni
// entonces ni en el siguiente arranque.
func TestSharedDiscordStaysOffAfterTheHubWasRemoved(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	d, _, shared := h.sharedDiscord(discord.Hub{})
	first, other := testHub(t, "wss://central.ejemplo.test/colmena"), testHub(t, "wss://otra.ejemplo.test/colmena")
	adm.want(200, "PUT", "/api/settings/discord/hub", hubBody(first))
	adm.want(200, "PUT", "/api/settings/discord", setMode(discordShared))
	adm.want(200, "DELETE", "/api/settings/discord/hub", body(m{"admin_password": password}))

	adm.want(200, "PUT", "/api/settings/discord/hub", hubBody(other))
	if v := adm.discordSettings(); v.Mode != discordOff || v.Hub == nil {
		t.Fatalf("poner otra central encendió el bot compartido: %+v", v)
	}
	d.Shutdown()
	again, _, shared2 := h.sharedDiscord(discord.Hub{})
	again.Start(ctx)
	if len(shared.all()) != 1 || len(shared2.all()) != 0 {
		t.Fatal("el bot compartido arrancó sin que nadie lo eligiera")
	}

	// Lo mismo si la elección quedó guardada de antes sin ninguna central.
	adm.want(200, "DELETE", "/api/settings/discord/hub", body(m{"admin_password": password}))
	if err := h.api.Store.SetSetting(ctx, discordModeSetting, string(discordShared)); err != nil {
		t.Fatal(err)
	}
	adm.want(200, "PUT", "/api/settings/discord/hub", hubBody(other))
	if v := adm.discordSettings(); v.Mode != discordOff {
		t.Fatalf("%+v", v)
	}
	adm.want(200, "PUT", "/api/settings/discord", setMode(discordShared))
	if len(shared2.all()) != 1 {
		t.Fatal("no se pudo volver a elegir")
	}
}

// Con el cliente de verdad y nadie al otro lado: lo dice, no se cuelga y se deja parar.
func TestSharedDiscordWithTheHubDown(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := "ws://" + free.Addr().String() + hublink.Path
	_ = free.Close()
	d := NewDiscord(DiscordOptions{Store: h.api.Store, Auth: h.api.Auth, Manager: h.api.Manager, Players: h.api.Tracker,
		Log: slog.New(slog.NewTextHandler(h.log, nil)), Hub: testHub(t, address), codeWait: 5 * time.Second})
	t.Cleanup(d.Shutdown)
	h.serveDiscord(d)
	adm.want(200, "PUT", "/api/settings/discord", setMode(discordShared))
	soon(t, "que espere sin conectarse", func() bool { return adm.discordSettings().Idle })
	got := make(chan reply, 1)
	go func() { got <- adm.do("POST", "/api/me/discord/code", body(m{"password": password})) }()
	soon(t, "que diga que no contesta", func() bool { return adm.discordSettings().ProblemCode == discord.HubOffline })
	if r := <-got; r.status != 503 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	d.Shutdown()
}
