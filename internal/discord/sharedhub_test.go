package discord

import (
	"crypto/ed25519"
	"errors"
	"testing"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

func TestParseHub(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	const address, invite = "wss://central.ejemplo.test/colmena", "https://discord.gg/abc-123"
	key := hublink.FormatKey(pub)
	h, err := ParseHub(" "+address+" ", key+"\n", invite)
	if err != nil || h.IsZero() || h.Address != address || h.PublicKey() != key || h.Invite != invite || h.Host() != "central.ejemplo.test" {
		t.Fatalf("%+v %v", h, err)
	}
	for _, c := range []struct {
		address, key, invite string
		want                 error
	}{
		{"", key, "", ErrHubAddress},
		{"ws://central.ejemplo.test/colmena", key, "", ErrHubAddress},
		{"https://central.ejemplo.test/colmena", key, "", ErrHubAddress},
		{"wss://central.ejemplo.test/otra", key, "", ErrHubAddress},
		{"wss://ana:clave@central.ejemplo.test/colmena", key, "", ErrHubAddress},
		{address, "", "", ErrHubKey},
		{address, key[1:], "", ErrHubKey},
		{address, key, "https://discord.gg.ejemplo.test/abc", ErrHubInvite},
		{address, key, "javascript:alert(1)", ErrHubInvite},
	} {
		if h, err := ParseHub(c.address, c.key, c.invite); !errors.Is(err, c.want) || !h.IsZero() {
			t.Errorf("ParseHub(%q, %q, %q) = %+v %v", c.address, c.key, c.invite, h, err)
		}
	}
}

// Sin los datos puestos al compilar no hay central, y entonces no se ofrece el bot compartido.
func TestNoHubUnlessCompiledIn(t *testing.T) {
	if h := CompiledHub(); !h.IsZero() {
		t.Fatalf("hay una central inventada: %+v", h)
	}
	defer func(a, k string) { hubAddress, hubKey = a, k }(hubAddress, hubKey)
	hubAddress = "wss://central.ejemplo.test/colmena"
	if !CompiledHub().IsZero() {
		t.Fatal("dio por buena una central sin clave")
	}
	pub, _, _ := ed25519.GenerateKey(nil)
	hubKey = hublink.FormatKey(pub)
	if CompiledHub().IsZero() {
		t.Fatal("no usó la central puesta al compilar")
	}
}
