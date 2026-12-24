package mcwire

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net/netip"
	"strings"
	"testing"
)

func hello(host string, next int32, extra ...byte) []byte {
	b := AppendString(AppendVarint(nil, 770), host)
	b = binary.BigEndian.AppendUint16(b, 25565)
	return append(AppendVarint(b, next), extra...)
}

func withID(id int32, b []byte) []byte { return append(AppendVarint(nil, id), b...) }

func TestVarint(t *testing.T) {
	for v, want := range map[int32]string{0: "\x00", 1: "\x01", 127: "\x7f", 128: "\x80\x01", 25565: "\xdd\xc7\x01", 2147483647: "\xff\xff\xff\xff\x07", -1: "\xff\xff\xff\xff\x0f"} {
		if got := AppendVarint(nil, v); string(got) != want {
			t.Errorf("%d = % x", v, got)
		}
		c := cursor{b: []byte(want + "x")}
		if got := c.varint(); got != v || c.bad || string(c.b) != "x" {
			t.Errorf("% x = %d %v", want, got, c)
		}
	}
	for _, bad := range []string{"", "\x80", "\xff\xff\xff\xff\xff\x01", "\xff\xff\xff\xff\x1f"} {
		if c := (cursor{b: []byte(bad)}); c.varint() != 0 || !c.bad {
			t.Errorf("% x debía rechazarse", bad)
		}
	}
}

func TestReadPacketLeavesTheRest(t *testing.T) {
	r := bytes.NewReader(append(Packet(5, []byte("hola")), "sigue"...))
	body, err := ReadPacket(r, 10)
	if err != nil || string(body) != "\x05hola" {
		t.Errorf("%q %v", body, err)
	}
	if rest, _ := io.ReadAll(r); string(rest) != "sigue" {
		t.Errorf("se comió %q", rest)
	}
	for name, in := range map[string]string{
		"vacío": "\x00", "grande": "\x0b12345678901", "longitud de 4 bytes": "\xff\xff\xff\x01", "ping antiguo": "\xfe\x01", "cortado": "\x05ab", "nada": "",
	} {
		if _, err := ReadPacket(strings.NewReader(in), 10); err == nil {
			t.Errorf("%s: debía fallar", name)
		}
	}
}

func TestHandshakeRoundTrip(t *testing.T) {
	body := withID(0, hello("mc.example", Login))
	h, err := ParseHandshake(body)
	if err != nil || h != (Handshake{Protocol: 770, Host: "mc.example", Port: 25565, Next: Login}) {
		t.Fatalf("%+v %v", h, err)
	}
	if got := h.Encode(); !bytes.Equal(got[1:], body) {
		t.Errorf("% x", got)
	}
}

func TestHandshakeDropsSmuggledIdentity(t *testing.T) {
	uuid := "b255104a70e83b19914b46689a90df6a"
	for address, want := range map[string]Handshake{
		"mc.example\x00127.0.0.1\x00" + uuid:         {Host: "mc.example"},
		"mc.example\x00FML3\x00":                     {Host: "mc.example", Loader: "FML3"},
		"mc.example\x00FORGE":                        {Host: "mc.example", Loader: "FORGE"},
		"mc.example\x00FML2\x00127.0.0.1\x00" + uuid: {Host: "mc.example", Loader: "FML2"},
		"mc.example\x00127.0.0.1\x00FML\x00" + uuid:  {Host: "mc.example"},
		"mc.example\x00FML2 127.0.0.1\x00" + uuid:    {Host: "mc.example"},
		"mc.example\x00FML2\n\x00" + uuid:            {Host: "mc.example"},
		"\x00127.0.0.1\x00" + uuid:                   {Host: ""},
	} {
		h, err := ParseHandshake(withID(0, hello(address, Login)))
		if err != nil || h.Host != want.Host || h.Loader != want.Loader {
			t.Errorf("%q: %+v %v", address, h, err)
		}
		if out := h.Encode(); bytes.Contains(out, []byte(uuid)) || bytes.Contains(out, []byte("127.0.0.1")) {
			t.Errorf("%q deja pasar la identidad: %q", address, out)
		}
	}
}

func TestHostileHandshakes(t *testing.T) {
	for name, body := range map[string][]byte{
		"sobra algo":          withID(0, hello("x", Login, 'z', 'z')),
		"otro paquete":        withID(1, hello("x", Login)),
		"intención rara":      withID(0, hello("x", 7)),
		"intención negativa":  withID(0, hello("x", -1)),
		"dirección enorme":    withID(0, hello(strings.Repeat("a", 256), Login)),
		"texto no UTF-8":      withID(0, hello("\xff\xfe", Login)),
		"longitud negativa":   append(withID(0, AppendVarint(nil, 770)), AppendVarint(nil, -1)...),
		"longitud imposible":  append(withID(0, AppendVarint(nil, 770)), AppendVarint(nil, 1<<30)...),
		"sin puerto":          withID(0, AppendString(AppendVarint(nil, 770), "x")),
		"vacío":               {},
		"una petición de web": []byte("GET / HTTP/1.1\r\n\r\n"),
	} {
		if h, err := ParseHandshake(body); !errors.Is(err, ErrFormat) || h != (Handshake{}) {
			t.Errorf("%s: %+v %v", name, h, err)
		}
	}
}

func TestParseLogin(t *testing.T) {
	body := withID(0, append(AppendString(nil, "Amigo_1"), make([]byte, 16)...))
	player, packet, err := ParseLogin(body)
	if err != nil || player != "Amigo_1" || !bytes.Equal(packet[1:], body) {
		t.Errorf("%q % x %v", player, packet, err)
	}
	// La misma longitud escrita con bytes de más: se arma de nuevo en su forma normal.
	padded := append([]byte{0, 0x83, 0x80, 0x00}, "Ana"...)
	if player, packet, err := ParseLogin(padded); err != nil || player != "Ana" || string(packet) != "\x05\x00\x03Ana" {
		t.Errorf("%q %q %v", player, packet, err)
	}
	if player, _, err := ParseLogin(withID(0, AppendString(nil, ".Bedrock_1"))); err != nil || player != ".Bedrock_1" {
		t.Errorf("%q %v", player, err)
	}
	for _, bad := range []string{"", "bad name!", strings.Repeat("x", 17), "a\n", "..x", "ñandú", "a\x00b"} {
		if _, _, err := ParseLogin(withID(0, AppendString(nil, bad))); err == nil {
			t.Errorf("%q debía rechazarse", bad)
		}
	}
	if _, _, err := ParseLogin(withID(1, AppendString(nil, "Ana"))); err == nil {
		t.Error("otro paquete no vale")
	}
}

func TestReplies(t *testing.T) {
	for want, packet := range map[string][]byte{
		`{"text":"Hola \"tú\"\nadiós","color":"yellow"}`:                                                            Disconnect("Hola \"tú\"\nadiós"),
		`{"version":{"name":"Privado","protocol":-1},"players":{"max":0,"online":0},"description":{"text":"Nada"}}`: StatusReply("Privado", "Nada"),
	} {
		body, err := ReadPacket(bytes.NewReader(packet), 4096)
		c := cursor{b: body}
		if id, text := c.varint(), c.text(); err != nil || id != 0 || text != want || c.bad || len(c.b) != 0 {
			t.Errorf("%d %s %v", id, text, err)
		}
	}
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		"1.2.3.4": "1.2.3.4", "::ffff:1.2.3.4": "1.2.3.4", "2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "::1": "::1",
		"fe80::1%eth0": "fe80::1", "fd00:1:2:3::9": "fd00:1:2:3::/64",
	} {
		if got := Address(netip.MustParseAddr(in)); got != want {
			t.Errorf("%s = %s", in, got)
		}
	}
}

func FuzzHandshake(f *testing.F) {
	f.Add(withID(0, hello("mc.example\x00FML2\x00", Login)))
	f.Add([]byte("\x00\xff\xff\xff\xff\x0f\x01"))
	f.Fuzz(func(t *testing.T, body []byte) {
		h, err := ParseHandshake(body)
		if err != nil {
			return
		}
		out, err := ReadPacket(bytes.NewReader(h.Encode()), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		if again, err := ParseHandshake(out); err != nil || again != h {
			t.Errorf("%+v pasó a %+v (%v)", h, again, err)
		}
	})
}
