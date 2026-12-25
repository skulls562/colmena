package mcwire

import (
	"bufio"
	"bytes"
	"net/netip"
	"testing"

	"github.com/pires/go-proxyproto"
)

func TestProxyHeader(t *testing.T) {
	for from, want := range map[string]string{
		"203.0.113.7:54321":          "203.0.113.7:54321",
		"[::ffff:203.0.113.7]:1":     "203.0.113.7:1", // así llega una IPv4 a un puerto abierto también en IPv6
		"[2001:db8:1:2:a:b:c:d]:443": "[2001:db8:1:2:a:b:c:d]:443",
		"[fe80::1%eth0]:5":           "[fe80::1]:5",
		"127.0.0.1:0":                "127.0.0.1:0",
	} {
		data, err := ProxyHeader(netip.MustParseAddrPort(from), 35565)
		if err != nil {
			t.Fatalf("%s: %v", from, err)
		}
		r := bufio.NewReader(bytes.NewReader(append(data, "resto"...)))
		h, err := proxyproto.Read(r)
		if err != nil || h.Version != 2 || !h.Command.IsProxy() || h.SourceAddr.String() != want {
			t.Errorf("%s: %+v %v", from, h, err)
			continue
		}
		if rest, _ := r.ReadString(0); rest != "resto" {
			t.Errorf("%s: la cabecera no mide lo que dice: %q", from, rest)
		}
	}
}
