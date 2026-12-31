package discord

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

// asMessage hace lo que hará una Colmena con el bot compartido: quita lo que pone la central y nada más.
func asMessage(t *testing.T, r reply) hublink.Message {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "allowed_mentions")
	delete(fields, "flags")
	data, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	m, err := hublink.Decode[hublink.Message](data)
	if err != nil {
		t.Fatalf("el protocolo no admite %s", data)
	}
	return m
}

// Si el bot empieza a usar algo que el protocolo no tiene, tiene que fallar aquí y no en casa de alguien.
func TestSharedBotCarriesEveryMessage(t *testing.T) {
	s := Server{ID: "a1", Name: "Casa", State: "running", Players: []string{"Ana"}}
	for name, r := range map[string]reply{
		"texto":        textReply("hola"),
		"confirmación": confirm(english, s, ActionStop, 1, "", "nonce"),
		"panel": embedReply(embed{Title: "Colmena", Fields: []field{{"a", "b"}}},
			row(component{Type: componentSelect, CustomID: "p:sel", Placeholder: "x", Options: []selectOption{{"Casa", "a1", true}}}),
			row(btn(styleDanger, "Apagar", "p:stop:a1", true))),
	} {
		back, err := toReply(asMessage(t, r))
		if err != nil || !reflect.DeepEqual(back, r) {
			t.Errorf("%s: %+v, quería %+v (%v)", name, back, r, err)
		}
	}
	empty, err := toReply(hublink.Message{Content: "x"})
	if data, _ := json.Marshal(empty); err != nil || !strings.Contains(string(data), `"embeds":[],"components":[],"allowed_mentions":{"parse":[]}`) {
		t.Errorf("%s %v", data, err)
	}
}

func TestCentralOnlyAnswersInPrivate(t *testing.T) {
	f := newFake(t)
	got := make(chan Incoming, 10)
	logs := &syncBuffer{}
	c, err := NewCentral(NewToken(testToken), "1", slog.New(slog.NewTextHandler(logs, nil)), func(_ context.Context, in Incoming) { got <- in })
	if err != nil {
		t.Fatal(err)
	}
	c.Simulate(f.srv.URL)
	run(t, c.b)
	gw := take(t, f.conns, "la conexión")
	f.ready(gw, 1)
	order := func(kind int, extra map[string]any) map[string]any {
		d := map[string]any{"id": "10", "application_id": "app1", "type": kind, "token": "secreto-10", "locale": "es-ES",
			"member": map[string]any{"user": map[string]any{"id": "7", "username": "ana"}}, "data": map[string]any{}}
		for k, v := range extra {
			d[k] = v
		}
		return map[string]any{"op": 0, "s": 2, "t": "INTERACTION_CREATE", "d": d}
	}
	gw.send(t, order(kindCommand, map[string]any{"data": map[string]any{"name": "estado",
		"options": []any{map[string]any{"name": "servidor", "value": " Casa "}, map[string]any{"name": "raro", "value": 3}}}}))
	in := take(t, got, "la orden")
	if data, _ := json.Marshal(in); strings.Contains(string(data), "secreto") {
		t.Errorf("el token de la interacción sale en %s", data)
	}
	if printed := fmt.Sprintf("%v %+v %#v", in, in, in); strings.Contains(printed, "secreto") {
		t.Errorf("el token de la interacción se imprime en %s", printed)
	}
	if in.Kind != hublink.KindCommand || in.Person != "7" || !reflect.DeepEqual(in.Options, map[string]string{"servidor": "Casa"}) {
		t.Errorf("%+v", in)
	}
	ctx := context.Background()
	if err := c.Admit(ctx, in); err != nil {
		t.Fatal(err)
	}
	if call := f.nextCall("/callback"); !strings.Contains(call.Raw, `"flags":64`) || call.Body["type"] != 5.0 {
		t.Error(call.Raw)
	}
	if err := c.Follow(ctx, in, hublink.Message{Content: "x"}); err != nil {
		t.Fatal(err)
	}
	if call := f.nextCall("/webhooks/app1/secreto-10"); call.Body["flags"] != 64.0 || call.Auth != "" {
		t.Error(call.Raw)
	}
	// Un botón de un mensaje privado se admite sin crear otro; lo raro ni se entrega.
	gw.send(t, order(9, nil))
	gw.send(t, order(kindComponent, map[string]any{"message": map[string]any{"id": "../x"}}))
	gw.send(t, order(kindComponent, map[string]any{"message": map[string]any{"id": "5", "flags": 64}, "data": map[string]any{"custom_id": "a:b"}}))
	if in = take(t, got, "la pulsación"); in.Kind != hublink.KindButton || !in.Private || in.CustomID != "a:b" {
		t.Errorf("%+v", in)
	}
	if err := c.Admit(ctx, in); err != nil {
		t.Fatal(err)
	}
	if call := f.nextCall("/callback"); call.Body["type"] != 6.0 {
		t.Error(call.Raw)
	}
	if strings.Contains(logs.String(), "secreto") {
		t.Error(logs.String())
	}
}
