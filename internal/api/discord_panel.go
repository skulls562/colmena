package api

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/store"
)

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

func (p *discordPanel) Power(ctx context.Context, accountID, serverID string, action discord.Action) error {
	u, err := p.user(ctx, accountID)
	if err != nil {
		return err
	}
	do := map[discord.Action]func(string) (instance.View, error){
		discord.ActionStart: p.o.Manager.Start, discord.ActionStop: p.o.Manager.Stop, discord.ActionRestart: p.o.Manager.Restart,
	}[action]
	if do == nil {
		return errForbidden
	}
	name, path := "instance."+string(action), instancePath+"/"+string(action)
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

// Details cuenta lo mismo que el resumen de la web y con sus recortes: pide ver esa ruta, y sin la parte de jugadores no
// salen las direcciones de fuera.
func (p *discordPanel) Details(ctx context.Context, accountID, serverID string) (discord.Details, error) {
	var out discord.Details
	rt := routeFor(http.MethodGet, instancePath+"/minecraft/overview")
	if p.service == nil || p.service.server == nil || rt == nil {
		return out, errForbidden
	}
	s := p.service.server
	u, err := p.user(ctx, accountID)
	if err != nil {
		return out, err
	}
	if err := permit(ctx, p.o.Auth, u, *rt, serverID); err != nil {
		return out, refuse(err)
	}
	inst, err := p.o.Manager.Get(serverID)
	if err != nil {
		return out, refuse(err)
	}
	view := inst.View()
	out.RAMMaxMB = view.Limits.RAMMB
	if view.State == instance.StateRunning && view.StartedAt != nil {
		out.StartedAt = *view.StartedAt
	}
	if view.Metrics != nil {
		out.RAMMB, out.RAMMaxMB = view.Metrics.RAMMB, view.Metrics.RAMMaxMB
		out.PlayersMax = view.Metrics.PlayersMax
	}
	if s.Minecraft == nil {
		return out, nil
	}
	_, now, err := s.situation(inst)
	if err != nil {
		return out, nil // no es de Minecraft: no hay más que contar
	}
	sum, err := s.Minecraft.Inspector.Summary(ctx, now)
	if err != nil {
		return out, err
	}
	out.RAMMaxMB = java.Footprint(now.RAMMB)
	if now.LimitMB > 0 {
		out.RAMMaxMB = now.LimitMB
	}
	software, version := sum.Installed.Software, sum.Installed.MCVersion
	if software == "" { // sin instalar, lo elegido, como en el resumen de la web
		software, version = now.Software, now.Version
	}
	out.Software, out.MCVersion = software, version
	if known, ok := versions.Find(software); ok {
		out.Software = known.Name
	}
	out.TPS = s.ticks.Read(inst, sum.Installed.Software, sum.Installed.MCVersion).TPS
	addresses, err := s.joinAddresses(ctx, u, serverID, now.Port, sum.Address)
	if err != nil {
		return out, err
	}
	// java es la de casa, salvo que el equipo tenga una pública. De las de fuera, la primera que sirva desde más lejos.
	if java := addresses["java"]; java != "" && externalAddress(java) {
		out.Address = java
	} else {
		out.LocalAddress = java
	}
	for _, kind := range []string{"tailscale", "tunnel", "playit"} {
		if a := addresses[kind]; a != "" {
			out.Address = a
		}
	}
	return out, nil
}
