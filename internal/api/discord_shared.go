package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

// El bot compartido: en vez de poner un bot propio, esta Colmena llama a la central de otra persona. Sin una central
// fijada, por la dueña del equipo o al compilar, no se ofrece.

const (
	discordModeSetting = "discord.mode"
	discordHubSetting  = "discord.hub"
	discordKeySetting  = "discord.shared.key"
	// hubCodeWait es lo que se espera a que la central conozca un código antes de enseñarlo.
	hubCodeWait = 12 * time.Second
)

// discordMode es qué bot se usa. Nunca corren los dos a la vez.
type discordMode string

const (
	discordOff    discordMode = "off"
	discordShared discordMode = "shared"
	discordOwn    discordMode = "own"
)

var (
	errHubMissing = &apiError{Status: http.StatusConflict, Code: "conflict",
		Message: "falta la central del bot compartido: pon antes su dirección y su clave pública", MessageCode: "api.discord_hub_missing"}
	errHubOffline = &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable",
		Message: "la central del bot compartido no contesta; vuelve a probar en unos minutos", MessageCode: "api.discord_hub_offline"}
	errDiscordMode = &apiError{Status: http.StatusBadRequest, Code: "invalid_request", Field: "mode",
		Message: "elige apagado, el bot compartido o tu propio bot", MessageCode: "api.discord_mode"}
)

// hubErrors dice en qué campo está cada fallo de discord.ParseHub.
var hubErrors = []struct {
	err         error
	field, code string
}{
	{discord.ErrHubAddress, "address", "api.discord_hub_address"},
	{discord.ErrHubKey, "key", "api.discord_hub_key"},
	{discord.ErrHubInvite, "invite_url", "api.discord_hub_invite"},
}

type discordHubView struct {
	Address   string `json:"address"`
	Key       string `json:"key"`
	InviteURL string `json:"invite_url"`
	// Custom: la puso la dueña del equipo; si no, viene con Colmena.
	Custom bool `json:"custom"`
}

// savedHub es la central que puso la dueña. Nada de esto es secreto.
type savedHub struct {
	Address string `json:"address"`
	Key     string `json:"key"`
	Invite  string `json:"invite,omitempty"`
}

// hub es la central que se usaría: la que puso la dueña del equipo o la incluida al compilar. Puede no haber.
func (d *DiscordService) hub(ctx context.Context) (hub discord.Hub, custom bool, err error) {
	text, err := d.o.Store.Setting(ctx, discordHubSetting)
	if err != nil || text == "" {
		return d.o.Hub, false, err
	}
	var in savedHub
	if err := json.Unmarshal([]byte(text), &in); err == nil {
		if hub, err := discord.ParseHub(in.Address, in.Key, in.Invite); err == nil {
			return hub, true, nil
		}
	}
	// Nunca la incluida en su lugar: la dueña eligió otra.
	d.o.Log.Warn("la central guardada del bot compartido no vale: vuelve a ponerla")
	return discord.Hub{}, false, nil
}

// choice es el bot elegido y, si es el compartido, su central. Quien ya tenía un token de antes sigue con el propio.
func (d *DiscordService) choice(ctx context.Context) (discordMode, discord.Hub, error) {
	saved, err := d.o.Store.Setting(ctx, discordModeSetting)
	if err != nil {
		return discordOff, discord.Hub{}, err
	}
	switch discordMode(saved) {
	case discordOff:
		return discordOff, discord.Hub{}, nil
	case discordShared:
		hub, _, err := d.hub(ctx)
		if err != nil || hub.IsZero() {
			return discordOff, discord.Hub{}, err
		}
		return discordShared, hub, nil
	}
	token, err := d.o.Store.Setting(ctx, discordTokenSetting)
	if err != nil || token == "" {
		return discordOff, discord.Hub{}, err
	}
	return discordOwn, discord.Hub{}, nil
}

// linksOf son los vínculos que valen con ese bot.
func (d *DiscordService) linksOf(mode discordMode) *discord.Links {
	if mode == discordShared {
		return d.shared
	}
	return d.links
}

// identity es la clave con la que esta Colmena se presenta a una central.
type identity struct {
	Hub  []byte `json:"hub"` // la clave pública de la central para la que se hizo
	Seed []byte `json:"seed"`
}

// keyFor da la clave de esta Colmena para una central. Cada una tiene la suya: con otra central se empieza de cero, y
// así ni una hereda los vínculos de otra ni dos pueden saber que son la misma Colmena.
func (d *DiscordService) keyFor(ctx context.Context, hub discord.Hub) (ed25519.PrivateKey, error) {
	sealed, err := d.o.Store.Setting(ctx, discordKeySetting)
	if err != nil {
		return nil, err
	}
	if text, err := d.o.Auth.OpenSecret(discordKeySetting, sealed); sealed != "" && err == nil {
		var id identity
		if json.Unmarshal([]byte(text), &id) == nil && bytes.Equal(id.Hub, hub.Key) && len(id.Seed) == ed25519.SeedSize {
			return ed25519.NewKeyFromSeed(id.Seed), nil
		}
	}
	if err := d.shared.Clear(ctx); err != nil {
		return nil, err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	text, err := json.Marshal(identity{hub.Key, key.Seed()})
	if err != nil {
		return nil, err
	}
	return key, d.o.Store.SetSetting(ctx, discordKeySetting, d.o.Auth.SealSecret(discordKeySetting, string(text)))
}

func (d *DiscordService) buildShared(ctx context.Context, hub discord.Hub) (discordRunner, error) {
	key, err := d.keyFor(ctx, hub)
	if err != nil {
		return nil, err
	}
	return d.o.newShared(discord.SharedConfig{Hub: hub, Key: key,
		Config: discord.Config{Panel: d.panel, Links: d.shared, Log: d.o.Log, Version: d.o.Version}})
}

// setMode cambia de bot. El token y los vínculos de cada uno se conservan, para poder volver.
func (d *DiscordService) setMode(ctx context.Context, mode discordMode) error {
	d.opMu.Lock()
	defer d.opMu.Unlock()
	if d.isClosed() {
		return errClosing
	}
	switch mode {
	case discordOff:
	case discordShared:
		if hub, _, err := d.hub(ctx); err != nil {
			return err
		} else if hub.IsZero() {
			return errHubMissing
		}
	case discordOwn:
		if token, err := d.o.Store.Setting(ctx, discordTokenSetting); err != nil {
			return err
		} else if token == "" {
			return errDiscordToken
		}
	default:
		return errDiscordMode
	}
	if err := d.o.Store.SetSetting(ctx, discordModeSetting, string(mode)); err != nil {
		return err
	}
	return d.restart(ctx)
}

// setHub cambia la central; la de cero vuelve a la incluida al compilar, si la hay.
func (d *DiscordService) setHub(ctx context.Context, hub discord.Hub) error {
	d.opMu.Lock()
	defer d.opMu.Unlock()
	if d.isClosed() {
		return errClosing
	}
	before, _, err := d.choice(ctx)
	if err != nil {
		return err
	}
	// Elegir el compartido valía para la central que había. Si no queda ninguna, o ya no la había, la elección se borra:
	// si no, al poner otra se encendería sin que nadie lo pidiera.
	if saved, err := d.o.Store.Setting(ctx, discordModeSetting); err != nil {
		return err
	} else if discordMode(saved) == discordShared && (before != discordShared || hub.IsZero() && d.o.Hub.IsZero()) {
		if err := d.o.Store.SetSetting(ctx, discordModeSetting, string(discordOff)); err != nil {
			return err
		}
	}
	text := ""
	if !hub.IsZero() {
		data, err := json.Marshal(savedHub{hub.Address, hub.PublicKey(), hub.Invite})
		if err != nil {
			return err
		}
		text = string(data)
	}
	if err := d.o.Store.SetSetting(ctx, discordHubSetting, text); err != nil {
		return err
	}
	if before != discordShared {
		return nil
	}
	return d.restart(ctx)
}

// restart para el bot y arranca el elegido, si lo hay, aunque quien lo pidió ya no espere. Con opMu cogido.
func (d *DiscordService) restart(ctx context.Context) error {
	ctx = context.WithoutCancel(ctx)
	d.replace(nil)
	if d.isClosed() {
		return errClosing
	}
	return d.launch(ctx)
}

var errClosing = fault.Unavailable("Colmena se está apagando")

// codeFor da un código que ya se puede escribir en Discord. Con el bot compartido, la central tiene que conocerlo.
func (d *DiscordService) codeFor(ctx context.Context, mode discordMode, u store.User) (discordCodeView, error) {
	links := d.linksOf(mode)
	code, expires := d.newCodeFor(links, u)
	if mode != discordShared {
		return discordCodeView{code, expires}, nil
	}
	d.mu.Lock()
	bot, _ := d.bot.(interface {
		WaitCode(ctx context.Context, code string) error
	})
	d.mu.Unlock()
	if bot != nil {
		wait, cancel := context.WithTimeout(ctx, d.o.codeWait)
		defer cancel()
		if bot.WaitCode(wait, code) == nil {
			return discordCodeView{code, expires}, nil
		}
	}
	links.DropCode(u.ID)
	return discordCodeView{}, errHubOffline
}

// ---- rutas ----

func (d *DiscordService) putHub(s *Server, w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Address   string `json:"address"`
		Key       string `json:"key"`
		InviteURL string `json:"invite_url"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	hub, err := discord.ParseHub(in.Address, in.Key, in.InviteURL)
	for _, e := range hubErrors {
		if errors.Is(err, e.err) {
			return &apiError{Status: http.StatusBadRequest, Code: "invalid_request", Field: e.field, Message: err.Error(), MessageCode: e.code}
		}
	}
	if err != nil {
		return err
	}
	return d.change(s, w, r, in.adminProof, "se cambió la central del bot compartido a "+hub.Host(), func(ctx context.Context) error { return d.setHub(ctx, hub) })
}

func (d *DiscordService) deleteHub(s *Server, w http.ResponseWriter, r *http.Request) error {
	var in adminProof
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return d.change(s, w, r, in, "se quitó la central del bot compartido", func(ctx context.Context) error { return d.setHub(ctx, discord.Hub{}) })
}
