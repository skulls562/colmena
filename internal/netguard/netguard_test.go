package netguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestPublic(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.9.9.9", "0.0.0.0", "0.1.2.3", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "168.63.129.16", "100.64.0.1", "192.0.0.1",
		"198.18.0.1", "224.0.0.1", "255.255.255.255", "240.0.0.1", "::", "::1", "fe80::1", "fc00::1", "fd12::1", "ff02::1", "fec0::1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "::7f00:1", "64:ff9b::7f00:1", "64:ff9b::a00:1", "2002:7f00:1::", "2002:c0a8:101::1", "2001:db8::1", "2001::1",
	}
	for _, s := range blocked {
		if Public(netip.MustParseAddr(s)) {
			t.Errorf("%s no es de Internet", s)
		}
	}
	for _, s := range []string{"1.1.1.1", "8.8.8.8", "2606:4700::1111", "::ffff:8.8.8.8", "64:ff9b::808:808"} {
		if !Public(netip.MustParseAddr(s)) {
			t.Errorf("%s es de Internet", s)
		}
	}
}

func TestCheckURL(t *testing.T) {
	for _, bad := range []string{
		"", "x", "ftp://a.com/", "file:///etc/passwd", "gopher://a", "http://", "https://u:p@a.com/", "http://127.0.0.1/", "http://[::1]/",
		"http://[::ffff:10.0.0.1]:80/", "http://169.254.169.254/latest", "http:a.com", "javascript:alert(1)", "http://:80/",
	} {
		if _, err := (Policy{}).CheckURL(bad); err == nil {
			t.Errorf("%q debía rechazarse", bad)
		}
	}
	if _, err := (Policy{HTTPSOnly: true}).CheckURL("http://a.com"); err == nil {
		t.Error("http aceptado con HTTPSOnly")
	}
	if _, err := (Policy{AllowPrivate: true}).CheckURL("http://169.254.169.254/"); err == nil {
		t.Error("el enlace local se bloquea siempre")
	}
	for _, host := range []string{"[fd00:ec2::254]", "[64:ff9b::a9fe:a9fe]", "[::ffff:169.254.169.254]", "0.0.0.0", "[::]"} {
		if _, err := (Policy{AllowPrivate: true}).CheckURL("http://" + host + "/"); err == nil {
			t.Errorf("%s se bloquea siempre", host)
		}
	}
	for _, host := range []string{"127.0.0.1", "[::1]", "192.168.1.2", "[fd00::1]"} {
		if _, err := (Policy{AllowPrivate: true}).CheckURL("http://" + host + "/"); err != nil {
			t.Errorf("%s con permiso: %v", host, err)
		}
	}
	for _, good := range []string{"http://a.com/x?y=1", "https://a.com:8443"} {
		if _, err := (Policy{}).CheckURL(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
}

func get(p Policy, url string) error {
	resp, err := p.Client(5 * time.Second).Get(url)
	if err == nil {
		resp.Body.Close()
	}
	return err
}

func TestClientBlocksAtConnectTime(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/meta" {
			http.Redirect(w, r, "http://169.254.169.254/latest", http.StatusFound)
		}
		if r.URL.Path == "/bucle" {
			http.Redirect(w, r, "/bucle", http.StatusFound)
		}
	}))
	defer srv.Close()
	_, port, _ := strings.Cut(strings.TrimPrefix(srv.URL, "http://"), ":")
	// «localhost» pasa la revisión del texto: es la IP resuelta la que lo delata.
	for _, url := range []string{srv.URL, "http://localhost:" + port} {
		if err := get(Policy{}, url); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: %v", url, err)
		}
	}
	if hits != 0 {
		t.Fatal("llegó una petición al servicio local")
	}
	open := Policy{AllowPrivate: true}
	if err := get(open, srv.URL); err != nil {
		t.Errorf("con permiso explícito: %v", err)
	}
	if err := get(open, srv.URL+"/meta"); !errors.Is(err, ErrBlocked) {
		t.Errorf("redirección a la nube: %v", err)
	}
	if err := get(open, srv.URL+"/bucle"); err == nil || !strings.Contains(err.Error(), "demasiadas") {
		t.Errorf("bucle: %v", err)
	}
}

func TestRedirectCannotDropHTTPS(t *testing.T) {
	c := Policy{}.Client(time.Second)
	from, _ := http.NewRequest("GET", "https://a.com", nil)
	to, _ := http.NewRequest("GET", "http://a.com", nil)
	next, _ := http.NewRequest("GET", "https://b.com", nil)
	next.Header.Set("Referer", "https://a.com/clave")
	if err := c.CheckRedirect(next, []*http.Request{from}); err != nil || next.Header.Get("Referer") != "" {
		t.Errorf("la redirección cuenta de dónde viene: %v %v", err, next.Header)
	}
	if err := c.CheckRedirect(to, []*http.Request{from}); err == nil {
		t.Error("aceptó pasar de https a http")
	}
}

func TestOwnAddresses(t *testing.T) {
	if !own(netip.MustParseAddr("127.0.0.1")) || own(netip.MustParseAddr("8.8.8.8")) {
		t.Error("no reconoce las direcciones propias")
	}
	d := Policy{}.Client(time.Second).Transport.(*http.Transport).DialContext
	if _, err := d(context.Background(), "tcp", net.JoinHostPort("::1", "1")); !errors.Is(err, ErrBlocked) {
		t.Errorf("%v", err)
	}
}
