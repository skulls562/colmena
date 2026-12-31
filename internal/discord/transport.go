package discord

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/url"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

// transport es por donde salen las respuestas del bot: la API de Discord con el token propio, o la central de un bot
// compartido (shared.go).
type transport interface {
	// register deja publicadas las órdenes de barra.
	register(ctx context.Context, applicationID string, list []definition) error
	// admit es la primera contestación a una interacción, que Discord espera en 3 s.
	admit(ctx context.Context, i interaction, label string, body any) error
	// suggest contesta con sugerencias a quien está escribiendo una orden.
	suggest(ctx context.Context, i interaction, list []choice) error
	// linked dice que la persona de i acaba de quedar unida a una cuenta. Si falla, el vínculo no vale.
	linked(ctx context.Context, i interaction) error
	// edit cambia la respuesta a una orden o el mensaje en el que se pulsó.
	edit(ctx context.Context, i interaction, label string, m reply) error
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

func (t restTransport) suggest(ctx context.Context, i interaction, list []choice) error {
	body := map[string]any{"type": answerChoices, "data": map[string]any{"choices": list}}
	return t.admit(ctx, i, "sugerir servidores", body)
}

// linked no hace nada: con el bot propio, los vínculos solo están aquí.
func (restTransport) linked(context.Context, interaction) error { return nil }

func (t restTransport) edit(ctx context.Context, i interaction, label string, m reply) error {
	path := "/webhooks/" + i.ApplicationID + "/" + url.PathEscape(i.Token) + "/messages/@original"
	return t.b.request(ctx, "PATCH", path, label, false, m, nil)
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

// Central es la conexión con Discord de un bot compartido. Mantiene el Gateway y las órdenes como el bot propio, pero
// entrega cada interacción a quien las reparte y solo sabe contestar en privado: no hay forma de escribir en un canal.
type Central struct{ b *Bot }

// interactionToken protege el token de una interacción para que no salga en registros ni al imprimir Incoming.
type interactionToken struct{ value *string }

func (t interactionToken) reveal() string {
	if t.value == nil {
		return ""
	}
	return *t.value
}

func (interactionToken) String() string               { return hidden }
func (interactionToken) GoString() string             { return hidden }
func (interactionToken) MarshalText() ([]byte, error) { return []byte(hidden), nil }
func (interactionToken) LogValue() slog.Value         { return slog.StringValue(hidden) }

// Incoming es una interacción recibida. Lleva dentro su token, que no sale de este paquete.
type Incoming struct {
	hublink.Interaction
	i     interaction
	token interactionToken
}

func (in Incoming) raw() interaction {
	i := in.i
	i.Token = in.token.reveal()
	return i
}

// maxCentral son las interacciones que se reparten a la vez. Repartir no espera a ninguna Colmena.
const maxCentral = 256

// NewCentral prepara la conexión; handle se llama con cada interacción, en su propia goroutine.
func NewCentral(token Token, version string, log *slog.Logger, handle func(context.Context, Incoming)) (*Central, error) {
	// Sin cuentas ni servidores propios: con forward, nada llega a usar el panel ni los vínculos.
	b, err := New(Config{Token: token, Panel: struct{ Panel }{}, Links: &Links{}, Log: log, Version: version})
	if err != nil {
		return nil, err
	}
	b.busy = make(chan struct{}, maxCentral)
	b.forward = func(ctx context.Context, i interaction) {
		if in, ok := incoming(i); ok {
			handle(ctx, in)
		}
	}
	return &Central{b}, nil
}

func incoming(i interaction) (Incoming, bool) {
	who := i.who()
	if !safeID(i.ID) || !safeID(i.ApplicationID) || !safeID(who.ID) || !safeToken(i.Token) {
		return Incoming{}, false
	}
	tok := i.Token
	i.Token = ""
	in := Incoming{i: i, token: interactionToken{&tok}, Interaction: hublink.Interaction{Person: who.ID, Username: who.Username, Locale: i.Locale, Name: i.Data.Name}}
	switch i.Type {
	case kindCommand:
		in.Kind = hublink.KindCommand
	case kindAutocomplete:
		in.Kind = hublink.KindSuggest
	case kindComponent:
		in.Kind, in.CustomID, in.Values = hublink.KindButton, i.Data.CustomID, i.Data.Values
		in.Private = i.Message.Flags&ephemeral != 0
		return in, safeID(i.Message.ID)
	default:
		return Incoming{}, false
	}
	in.Options = map[string]string{}
	for _, o := range i.Data.Options {
		if s, ok := o.Value.(string); ok {
			in.Options[o.Name] = strings.TrimSpace(s)
		}
	}
	return in, true
}

// Run es Bot.Run.
func (c *Central) Run(ctx context.Context) error { return c.b.Run(ctx) }

// Admit es la primera contestación, que Discord espera en 3 s. La respuesta la verá solo quien escribió o pulsó.
func (c *Central) Admit(ctx context.Context, in Incoming) error {
	body := map[string]any{"type": answerDeferred, "data": map[string]any{"flags": ephemeral}}
	if in.Kind == hublink.KindButton && in.Private {
		body = map[string]any{"type": answerDeferredUpdate}
	}
	return c.b.out.admit(ctx, in.raw(), "admitir la interacción", body)
}

// Suggest contesta con sugerencias a quien está escribiendo una orden.
func (c *Central) Suggest(ctx context.Context, in Incoming, list []hublink.Choice) error {
	if list == nil {
		list = []hublink.Choice{}
	}
	return c.b.out.suggest(ctx, in.raw(), list)
}

// Edit cambia la respuesta a una orden o el mensaje en el que se pulsó.
func (c *Central) Edit(ctx context.Context, in Incoming, m hublink.Message) error {
	r, err := toReply(m)
	if err != nil {
		return err
	}
	return c.b.out.edit(ctx, in.raw(), "contestar en privado", r)
}

// Follow manda otro mensaje, que solo ve quien pulsó.
func (c *Central) Follow(ctx context.Context, in Incoming, m hublink.Message) error {
	r, err := toReply(m)
	if err != nil {
		return err
	}
	_, err = c.b.followUp(ctx, in.raw(), r, true)
	return err
}

// Direct escribe por mensaje directo a una persona.
func (c *Central) Direct(ctx context.Context, person string, m hublink.Message) error {
	r, err := toReply(m)
	if err != nil {
		return err
	}
	return c.b.dm(ctx, person, r)
}

// toReply pasa el mensaje al del bot, que tiene los mismos nombres. Nunca menciona a nadie.
func toReply(m hublink.Message) (reply, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return reply{}, err
	}
	r := textReply("")
	if err := json.Unmarshal(data, &r); err != nil {
		return reply{}, err
	}
	// Una edición tiene que mandar las listas vacías para quitar lo que hubiera.
	if r.Embeds == nil {
		r.Embeds = []embed{}
	}
	if r.Components == nil {
		r.Components = []component{}
	}
	return r, nil
}

// Simulate cambia Discord por uno falso de este equipo. Solo en las pruebas: el token acabaría en otra parte.
func (c *Central) Simulate(api string) {
	if !testing.Testing() || !strings.HasPrefix(api, "http://127.0.0.1:") {
		panic("Simulate es solo para las pruebas")
	}
	c.b.api = api
	c.b.gatewayAllowed = func(u string) bool { return strings.HasPrefix(u, "ws"+strings.TrimPrefix(api, "http")+"/") }
	c.b.minBackoff, c.b.maxBackoff, c.b.identifyGap = c.b.minHeartbeat/100, c.b.minHeartbeat/10, 0
}
