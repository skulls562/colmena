package api

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
)

func TestDiscordPanelDetailsHideWhatTheAPIHides(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	h.shareWith("mirona", store.Grant{Caps: store.CapView, Level: store.LevelViewer})
	h.shareWith("portera", store.Grant{Caps: store.CapView | store.CapPlayers, Level: store.LevelViewer})
	h.owner("ajena")
	if err := h.api.Store.SetSetting(ctx, playitSetting+id, "colmena.playit.gg:25565"); err != nil {
		t.Fatal(err)
	}
	d, _ := h.discord()
	h.serveDiscord(d)

	full, err := d.panel.Details(ctx, "id-portera", id)
	if err != nil || full.Address != "colmena.playit.gg:25565" {
		t.Fatalf("con la entrada: %+v %v", full, err)
	}
	if full.LocalAddress == "" || externalAddress(full.LocalAddress) || full.Software == "" || full.MCVersion == "" {
		t.Fatalf("red de casa y versión: %+v", full)
	}
	// Sin la parte de jugadores no salen las direcciones de fuera, como en el resumen de la web.
	var web overviewView
	adm.want(200, "GET", "/api/instances/"+id+"/minecraft/overview", "").into(t, &web)
	less, err := d.panel.Details(ctx, "id-mirona", id)
	if err != nil || less.Address != "" || (less.LocalAddress != "" && externalAddress(less.LocalAddress)) {
		t.Fatalf("sin la entrada: %+v %v", less, err)
	}
	if web.Address["playit"] == "" || web.Software.MCVersion != full.MCVersion || full.RAMMaxMB != web.Health.RAMMaxMB {
		t.Errorf("no coincide con la web: %+v / %+v", full, web)
	}
	var refusal *discord.Refusal
	if got, err := d.panel.Details(ctx, "id-ajena", id); !errors.As(err, &refusal) || got != (discord.Details{}) {
		t.Fatalf("ajena: %+v %v", got, err)
	}
	if got, err := (&discordPanel{}).Details(ctx, "id-portera", id); err == nil || got != (discord.Details{}) {
		t.Fatalf("sin servicio: %+v %v", got, err)
	}
}

func TestDiscordPanelRestarts(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	h.shareWith("opera", store.Grant{Caps: store.CapView | store.CapPower, Level: store.LevelOperator})
	h.shareWith("mirona", store.Grant{Caps: store.CapView | store.CapPower, Level: store.LevelViewer})
	d, _ := h.discord()

	// Las tres órdenes piden lo mismo: el panel solo pregunta por NeedPower.
	start := routeFor(http.MethodPost, instancePath+"/start")
	for _, path := range []string{"/stop", "/restart"} {
		r := routeFor(http.MethodPost, instancePath+path)
		if r == nil || r.access != start.access || r.area != start.area {
			t.Fatalf("%s ya no pide lo mismo que start", path)
		}
	}
	var refusal *discord.Refusal
	if err := d.panel.Power(ctx, "id-mirona", id, discord.ActionRestart); !errors.As(err, &refusal) {
		t.Fatalf("reiniciar sin permiso: %v", err)
	}
	if err := d.panel.Power(ctx, "id-opera", id, discord.Action("kill")); err == nil {
		t.Fatal("aceptó una orden desconocida")
	}
	if err := d.panel.Power(ctx, "id-opera", id, discord.ActionRestart); err != nil {
		t.Fatal(err)
	}
	adm.state(id, instance.StateRunning)
	entries, err := h.api.Store.AuditOf(ctx, id, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		found = found || (e.Action == "instance.restart" && e.User == "opera" && e.OK && strings.Contains(e.Detail, "Discord"))
	}
	if !found {
		t.Errorf("el reinicio no quedó en la auditoría: %+v", entries)
	}
}

func TestDiscordServiceForwardsEvents(t *testing.T) {
	h := setup(t, "")
	d, made := h.discord()
	h.serveDiscord(d)
	d.Observe(instance.Event{Instance: "x", Kind: instance.EventReady}) // sin bot no pasa nada
	h.admin().want(200, "PUT", "/api/settings/discord", setToken(botToken, password))
	for _, k := range []instance.EventKind{instance.EventReady, instance.EventStopped, instance.EventCrashed,
		instance.EventJoin, instance.EventLeave, instance.EventLine, instance.EventDeleted} {
		e := instance.Event{Instance: "x", Kind: k, Text: "secreto"}
		if k == instance.EventJoin || k == instance.EventLeave {
			e.Player = "Ana"
		}
		d.Observe(e)
	}
	bot := made.all()[0]
	bot.mu.Lock()
	defer bot.mu.Unlock()
	want := []discord.Event{{Server: "x", Kind: discord.EventReady}, {Server: "x", Kind: discord.EventStopped},
		{Server: "x", Kind: discord.EventCrashed}, {Server: "x", Kind: discord.EventJoin, Player: "Ana"},
		{Server: "x", Kind: discord.EventLeave, Player: "Ana"}}
	if len(bot.events) != len(want) {
		t.Fatalf("sucesos = %+v", bot.events)
	}
	for i := range want {
		if bot.events[i] != want[i] {
			t.Errorf("suceso %d = %+v, quería %+v", i, bot.events[i], want[i])
		}
	}
}
