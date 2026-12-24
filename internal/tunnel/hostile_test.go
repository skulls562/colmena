package tunnel

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net/netip"
	"testing"
	"time"

	"github.com/hashicorp/yamux"

	"github.com/skulls562/colmena/internal/tunnel/link"
)

// hostileRelay habla el protocolo, pero hace lo que quiera do con cada sesión.
func hostileRelay(t *testing.T, do func(*yamux.Session)) (code string) {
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
	leaf, _ := x509.ParseCertificate(der)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
	l, err := tls.Listen("tcp", "127.0.0.1:0", link.ServerTLS(cert))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				var hello link.Hello
				if link.Read(conn, &hello, link.MaxHello) != nil {
					return
				}
				w := link.Welcome{Account: "x", Domain: domain, GamePort: 25565, MaxTunnels: 3}
				if hello.Code != "" {
					w.Token = "t"
				}
				if link.Write(conn, w) != nil || hello.Code != "" {
					return
				}
				mux, err := yamux.Server(conn, link.MuxConfig())
				if err != nil {
					return
				}
				defer mux.Close()
				control, err := mux.AcceptStream()
				if err != nil {
					return
				}
				var a link.Announce
				if link.Read(control, &a, link.MaxMessage) != nil || link.Write(control, link.Reply{Results: []link.Result{{Name: "amigos"}}}) != nil {
					return
				}
				do(mux)
			}()
		}
	}()
	pin, _ := link.PinOf(&cert)
	return link.Pairing{Address: l.Addr().String(), Pin: pin}.String()
}

// TestHostileRelayCannotPileUpStreams cubre un relay que abre canales sin parar.
func TestHostileRelayCannotPileUpStreams(t *testing.T) {
	cut := make(chan int, 10)
	code := hostileRelay(t, func(mux *yamux.Session) {
		for n := 0; ; n++ {
			s, err := mux.OpenStream()
			if err != nil || n > 5000 {
				cut <- n
				return
			}
			if link.WritePlayer(link.Stream{Stream: s}, netip.MustParseAddrPort("203.0.113.7:1"), netip.MustParseAddrPort("203.0.113.8:1"), "amigos") != nil {
				cut <- n
				return
			}
		}
	})
	h := newHome(t, true)
	if err := h.tunnel.Publish(ctx, "uno", "amigos", true); err != nil {
		t.Fatal(err)
	}
	if err := h.tunnel.Pair(ctx, code); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-cut:
		if n > 4*maxPlayers {
			t.Errorf("aguantó %d canales", n)
		}
	case <-time.After(20 * time.Second):
		t.Error("no cortó")
	}
}

// TestHostileRelayCannotFreezeAShutdown cubre un relay que no lee lo que se le manda: apagar la
// instancia no puede esperarlo, porque se hace con ella bloqueada.
func TestHostileRelayCannotFreezeAShutdown(t *testing.T) {
	ready := make(chan struct{}, 10)
	code := hostileRelay(t, func(mux *yamux.Session) {
		for range 8 {
			if s, err := mux.OpenStream(); err == nil {
				_ = link.WritePlayer(link.Stream{Stream: s}, netip.MustParseAddrPort("203.0.113.7:1"), netip.MustParseAddrPort("203.0.113.8:1"), "amigos")
			}
		}
		time.Sleep(200 * time.Millisecond)
		ready <- struct{}{}
		<-mux.CloseChan()
	})
	h := newHome(t, true)
	if err := h.tunnel.Publish(ctx, "uno", "amigos", true); err != nil {
		t.Fatal(err)
	}
	if err := h.tunnel.Pair(ctx, code); err != nil {
		t.Fatal(err)
	}
	<-ready
	start := time.Now()
	h.open()
	if took := time.Since(start); took > time.Second {
		t.Errorf("cerrar la portería tardó %s", took)
	}
}
