package discord

import (
	"context"
	"net/url"
)

// transport es por donde salen las respuestas del bot. Hoy es la API de Discord con el token propio; un bot
// compartido tendría otro.
type transport interface {
	// register deja publicadas las órdenes de barra.
	register(ctx context.Context, applicationID string, list []definition) error
	// admit es la primera contestación a una interacción, que Discord espera en 3 s.
	admit(ctx context.Context, i interaction, label string, body any) error
	// edit cambia la respuesta a una orden o el mensaje en el que se pulsó.
	edit(ctx context.Context, i interaction, label string, body any) error
	// followUp manda otro mensaje tras una pulsación y devuelve su id.
	followUp(ctx context.Context, i interaction, m reply) (string, error)
	// openDM abre el mensaje directo con una persona y devuelve el canal.
	openDM(ctx context.Context, person string) (string, error)
	send(ctx context.Context, channel string, m reply) error
}

type restTransport struct{ b *Bot }

func (t restTransport) register(ctx context.Context, applicationID string, list []definition) error {
	return t.b.request(ctx, "PUT", "/applications/"+applicationID+"/commands", "registrar las órdenes", true, list, nil)
}

func (t restTransport) admit(ctx context.Context, i interaction, label string, body any) error {
	path := "/interactions/" + i.ID + "/" + url.PathEscape(i.Token) + "/callback"
	return t.b.request(ctx, "POST", path, label, false, body, nil)
}

func (t restTransport) edit(ctx context.Context, i interaction, label string, body any) error {
	path := "/webhooks/" + i.ApplicationID + "/" + url.PathEscape(i.Token) + "/messages/@original"
	return t.b.request(ctx, "PATCH", path, label, false, body, nil)
}

func (t restTransport) followUp(ctx context.Context, i interaction, m reply) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	path := "/webhooks/" + i.ApplicationID + "/" + url.PathEscape(i.Token)
	err := t.b.request(ctx, "POST", path, "mandar un mensaje", false, m, &out)
	return out.ID, err
}

func (t restTransport) openDM(ctx context.Context, person string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	body := map[string]string{"recipient_id": person}
	err := t.b.request(ctx, "POST", "/users/@me/channels", "abrir un mensaje directo", true, body, &out)
	return out.ID, err
}

func (t restTransport) send(ctx context.Context, channel string, m reply) error {
	return t.b.request(ctx, "POST", "/channels/"+channel+"/messages", "mandar un mensaje directo", true, m, nil)
}
