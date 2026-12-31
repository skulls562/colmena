package discord

import (
	"crypto/ed25519"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

// hubAddress, hubKey y hubInvite son la central que lleva fijada el programa. Se ponen al compilar, con -ldflags -X
// (scripts/build.*); sin las dos primeras no hay bot compartido. Ninguna es un secreto.
var hubAddress, hubKey, hubInvite string

// inviteForm es una invitación permanente a un servidor de Discord. La web comprueba lo mismo (web/src/lib/discord.ts).
var inviteForm = regexp.MustCompile(`^https://discord\.gg/[A-Za-z0-9-]{2,64}$`)

// Errores de ParseHub, que se pueden enseñar tal cual.
var (
	ErrHubAddress = errors.New("la dirección de la central debe ser como wss://equipo.red.ts.net" + hublink.Path)
	ErrHubKey     = errors.New("la clave pública de la central no vale: cópiala entera")
	ErrHubInvite  = errors.New("la invitación debe ser como https://discord.gg/codigo")
)

// Hub es la central de un bot compartido con la que se conecta esta Colmena.
type Hub struct {
	Address string
	// Key es su clave pública: a la que no demuestre tenerla no se le manda nada.
	Key ed25519.PublicKey
	// Invite lleva al servidor de Discord donde está el bot; puede ir vacía.
	Invite string
}

// ParseHub comprueba los datos de una central.
func ParseHub(address, key, invite string) (Hub, error) {
	address, err := hublink.CleanAddress(address)
	if err != nil {
		return Hub{}, ErrHubAddress
	}
	pub, err := hublink.ParseKey(strings.TrimSpace(key))
	if err != nil {
		return Hub{}, ErrHubKey
	}
	if invite = strings.TrimSpace(invite); invite != "" && !inviteForm.MatchString(invite) {
		return Hub{}, ErrHubInvite
	}
	return Hub{address, pub, invite}, nil
}

// CompiledHub es la central incluida al compilar; la de cero si el programa salió sin ella o está mal escrita.
func CompiledHub() Hub {
	h, err := ParseHub(hubAddress, hubKey, hubInvite)
	if err != nil {
		return Hub{}
	}
	return h
}

// IsZero indica que no hay central, y por tanto no hay bot compartido.
func (h Hub) IsZero() bool { return h.Address == "" }

// PublicKey es la clave como se escribe.
func (h Hub) PublicKey() string { return hublink.FormatKey(h.Key) }

// Host es el nombre del equipo de la central, para enseñarlo.
func (h Hub) Host() string {
	u, err := url.Parse(h.Address)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
