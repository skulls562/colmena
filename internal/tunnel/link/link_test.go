package link

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"math/big"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/pires/go-proxyproto"
)

func certificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

func handshake(t *testing.T, server, client *tls.Config) error {
	t.Helper()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go func() { _ = tls.Server(a, server).Handshake(); a.Close() }()
	_ = b.SetDeadline(time.Now().Add(5 * time.Second))
	return tls.Client(b, client).Handshake()
}

func TestOnlyThePinnedRelayIsTrusted(t *testing.T) {
	good, other := certificate(t), certificate(t)
	pin, err := PinOf(&good)
	if err != nil {
		t.Fatal(err)
	}
	if err := handshake(t, ServerTLS(good), ClientTLS(pin)); err != nil {
		t.Errorf("el relay correcto: %v", err)
	}
	if err := handshake(t, ServerTLS(other), ClientTLS(pin)); !errors.Is(err, ErrPin) {
		t.Errorf("otro relay: %v", err)
	}
	// Presentar el certificado bueno sin tener su clave no sirve.
	stolen := good
	stolen.PrivateKey = other.PrivateKey
	if err := handshake(t, ServerTLS(stolen), ClientTLS(pin)); err == nil {
		t.Error("aceptó un certificado copiado")
	}
	old := ServerTLS(good)
	old.MinVersion, old.MaxVersion = tls.VersionTLS12, tls.VersionTLS12
	if err := handshake(t, old, ClientTLS(pin)); err == nil {
		t.Error("aceptó TLS 1.2")
	}
	plain := ServerTLS(good)
	plain.NextProtos = nil
	if err := handshake(t, plain, ClientTLS(pin)); err == nil {
		t.Error("aceptó un servidor que no es un relay")
	}
	if _, err := PinOf(&tls.Certificate{}); err == nil {
		t.Error("sin certificado no hay huella")
	}
}

func TestPairingCode(t *testing.T) {
	p := Pairing{Address: "relay.ejemplo.com:7443"}
	_, _ = rand.Read(p.Pin[:])
	_, _ = rand.Read(p.Secret[:])
	text := p.String()
	if got, err := ParsePairing("  " + text + "\n"); err != nil || got != p {
		t.Errorf("%+v %v", got, err)
	}
	other := p
	other.Address = "no vale"
	for _, bad := range []string{"", "colmena-", text[8:], text[:40], text + "!", "colmena-AAAA", other.String()} {
		if _, err := ParsePairing(bad); err == nil {
			t.Errorf("%q debía rechazarse", bad)
		}
	}
}

func TestNames(t *testing.T) {
	for s, want := range map[string]bool{
		"amigos": true, "mi-server-2": true, "abc": true, "ab": false, "": false, "Amigos": false, "-abc": false, "abc-": false, "a.b": false, "www": false,
		"xn--abc": false, "ñam": false, strings.Repeat("a", 32): true, strings.Repeat("a", 33): false, "abc\n": false,
	} {
		if ValidName(s) != want {
			t.Errorf("nombre %q", s)
		}
	}
	for s, want := range map[string]bool{"relay.ejemplo.com": true, "a.co": true, "localhost": false, "1.2.3.4": false, "a..b": false, "A.com": false, "-a.com": false, "a.com\n": false} {
		if ValidDomain(s) != want {
			t.Errorf("dominio %q", s)
		}
	}
	for s, want := range map[string]bool{"relay.a.com:7443": true, "1.2.3.4:1": true, "[2001:db8::1]:443": true, "a.com": false, "a.com:0": false, "a.com:99999": false, "x y:1": false, ":80": false} {
		if ValidAddress(s) != want {
			t.Errorf("dirección %q", s)
		}
	}
	if a, b := PlayerAddress("amigos", "a.com", 25565), PlayerAddress("amigos", "a.com", 25790); a != "amigos.a.com" || b != "amigos.a.com:25790" {
		t.Error(a, b)
	}
}

func TestMessages(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, Hello{Version: 1, Token: "x"}); err != nil {
		t.Fatal(err)
	}
	b.WriteString("sigue")
	var h Hello
	if err := Read(&b, &h, MaxHello); err != nil || h.Token != "x" || b.String() != "sigue" {
		t.Errorf("%+v %v %q", h, err, b.String())
	}
	for name, in := range map[string]string{
		"vacío": "\x00\x00\x00\x00", "enorme": "\xff\xff\xff\xff", "cortado": "\x00\x00\x00\x05ab", "no es JSON": "\x00\x00\x00\x02ab", "otro tipo": "\x00\x00\x00\x02[]", "nada": "",
	} {
		if err := Read(strings.NewReader(in), &h, MaxHello); err == nil {
			t.Errorf("%s debía fallar", name)
		}
	}
	if err := Write(io.Discard, make(chan int)); err == nil {
		t.Error("no se puede escribir eso")
	}
}

func streams(t *testing.T) (a, b Stream) {
	t.Helper()
	x, y := net.Pipe()
	client, err1 := yamux.Client(x, MuxConfig())
	server, err2 := yamux.Server(y, MuxConfig())
	if err := errors.Join(err1, err2); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close(); server.Close() })
	out, err := client.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	in, err := server.AcceptStream()
	if err != nil {
		t.Fatal(err)
	}
	return Stream{out}, Stream{in}
}

func TestPlayerHeader(t *testing.T) {
	for _, from := range []string{"203.0.113.7:4242", "[2001:db8::7]:4242"} {
		a, b := streams(t)
		src := netip.MustParseAddrPort(from)
		if err := WritePlayer(a, src, netip.MustParseAddrPort("198.51.100.1:25565"), "amigos"); err != nil {
			t.Fatal(err)
		}
		_, _ = a.Write([]byte("hola"))
		_ = a.CloseWrite()
		p, err := ReadPlayer(b, 5*time.Second)
		if err != nil || p.From != src.Addr() || p.Tunnel != "amigos" {
			t.Fatalf("%+v %v", p, err)
		}
		if rest, err := io.ReadAll(p); err != nil || string(rest) != "hola" {
			t.Errorf("%q %v", rest, err)
		}
	}
}

func TestBadPlayerHeaders(t *testing.T) {
	src, dst := &net.TCPAddr{IP: net.IPv4(1, 2, 3, 4), Port: 1}, &net.TCPAddr{IP: net.IPv4(1, 2, 3, 5), Port: 2}
	format := func(h *proxyproto.Header, tunnel string) string {
		if tunnel != "" {
			if err := h.SetTLVs([]proxyproto.TLV{{Type: proxyproto.PP2_TYPE_AUTHORITY, Value: []byte(tunnel)}}); err != nil {
				t.Fatal(err)
			}
		}
		out, err := h.Format()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	for name, in := range map[string]string{
		"basura":     "GET / HTTP/1.1\r\n\r\n",
		"versión 1":  format(proxyproto.HeaderProxyFromAddrs(1, src, dst), ""),
		"sin túnel":  format(proxyproto.HeaderProxyFromAddrs(2, src, dst), ""),
		"túnel raro": format(proxyproto.HeaderProxyFromAddrs(2, src, dst), "../x"),
		"local":      format(&proxyproto.Header{Version: 2, Command: proxyproto.LOCAL, TransportProtocol: proxyproto.UNSPEC}, "amigos"),
	} {
		a, b := streams(t)
		_, _ = a.Write([]byte(in))
		_ = a.CloseWrite()
		if p, err := ReadPlayer(b, 5*time.Second); err == nil {
			t.Errorf("%s: %+v", name, p)
		}
	}
	_, b := streams(t)
	if _, err := ReadPlayer(b, 20*time.Millisecond); err == nil {
		t.Error("sin cabecera debe vencer")
	}
}

func TestGuardLetsNormalTrafficThrough(t *testing.T) {
	x, y := net.Pipe()
	client, err1 := yamux.Client(Guard(x), MuxConfig())
	server, err2 := yamux.Server(Guard(y), MuxConfig())
	if err := errors.Join(err1, err2); err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	defer server.Close()
	go func() {
		for {
			s, err := server.AcceptStream()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(s, s); s.Close() }()
		}
	}()
	// Datos que parecen cabeceras de ping no cuentan como pings.
	payload := bytes.Repeat([]byte{0, muxPing, 0, muxSYN, 0, 0, 0, 0, 0, 0, 0, 1}, 50_000)
	for range 3 {
		s, err := client.OpenStream()
		if err != nil {
			t.Fatal(err)
		}
		go func() { _, _ = s.Write(payload); s.Close() }()
		if got, err := io.ReadAll(s); err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("llegaron %d de %d: %v", len(got), len(payload), err)
		}
		if _, err := client.Ping(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGuardCutsAPingFlood(t *testing.T) {
	x, y := net.Pipe()
	server, err := yamux.Server(Guard(y), MuxConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	go func() { _, _ = io.Copy(io.Discard, x) }()
	ping := []byte{0, muxPing, 0, muxSYN, 0, 0, 0, 0, 0, 0, 0, 1}
	for range 200 {
		if _, err := x.Write(append(ping, ping...)[:]); err != nil {
			break
		}
	}
	select {
	case <-server.CloseChan():
	case <-time.After(5 * time.Second):
		t.Error("siguió atendiendo una avalancha de pings")
	}
}
