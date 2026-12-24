// Package netguard hace peticiones HTTP a direcciones que elige un usuario sin dejar que
// alcancen este equipo ni su red (SSRF).
//
// La dirección se comprueba al conectar, con la IP ya resuelta: así un dominio que cambia
// de IP entre la comprobación y la conexión, o una redirección, no se la salta.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

const (
	maxRedirects = 5
	dialTimeout  = 15 * time.Second
)

// ErrBlocked indica que el destino es este equipo, la red local o una dirección especial.
var ErrBlocked = errors.New("esa dirección apunta a este equipo o a una red privada y no está permitida")

// Rangos que no son Internet pero que netip considera direcciones normales.
var special = prefixes(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24",
	"203.0.113.0/24", "240.0.0.0/4",
	"168.63.129.16/32", // servicio interno de Azure
	"64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "3fff::/20", "5f00::/16", "fec0::/10",
)

// awsMetadata sirve credenciales en AWS desde una dirección que parece de red local.
var awsMetadata = netip.MustParseAddr("fd00:ec2::254")

// Prefijos IPv6 que llevan una IPv4 dentro, con la posición de sus bytes.
var embedded = []struct {
	prefix netip.Prefix
	at     int
}{
	{netip.MustParsePrefix("64:ff9b::/96"), 12},
	{netip.MustParsePrefix("2002::/16"), 2},
	{netip.MustParsePrefix("::/96"), 12},
}

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(list))
	for _, p := range list {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

// Public indica si una dirección es de Internet.
func Public(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	for _, p := range special {
		if p.Contains(addr) {
			return false
		}
	}
	if inner, ok := unwrap(addr); ok {
		return Public(inner)
	}
	return true
}

// unwrap saca la IPv4 que llevan dentro algunas IPv6.
func unwrap(addr netip.Addr) (netip.Addr, bool) {
	for _, e := range embedded {
		if e.prefix.Contains(addr) {
			raw := addr.As16()
			return netip.AddrFrom4([4]byte(raw[e.at : e.at+4])), true
		}
	}
	return addr, false
}

// Policy dice a dónde se permite ir.
type Policy struct {
	// AllowPrivate permite este equipo y la red local. Las direcciones de enlace local
	// (169.254.x.x, donde las nubes sirven credenciales) siguen bloqueadas.
	AllowPrivate bool
	// HTTPSOnly rechaza http.
	HTTPSOnly bool
}

func (p Policy) check(addr netip.Addr) error {
	addr = addr.Unmap()
	if p.AllowPrivate {
		if addr == awsMetadata {
			return ErrBlocked
		}
		if addr != netip.IPv6Loopback() {
			addr, _ = unwrap(addr)
		}
		if addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
			return ErrBlocked
		}
		return nil
	}
	if !Public(addr) || own(addr) {
		return ErrBlocked
	}
	return nil
}

// own detecta las direcciones públicas de este mismo equipo: por ellas también se llega a
// los servicios locales.
func own(addr netip.Addr) bool {
	list, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range list {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Unmap() == addr {
			return true
		}
	}
	return false
}

// CheckURL valida la forma de una dirección. No resuelve el nombre: eso se mira al conectar.
func (p Policy) CheckURL(text string) (*url.URL, error) {
	u, err := url.Parse(text)
	switch {
	case err != nil || u.Host == "" || u.Hostname() == "" || u.Opaque != "":
		return nil, errors.New("la dirección no es válida")
	case u.Scheme != "https" && (p.HTTPSOnly || u.Scheme != "http"):
		if p.HTTPSOnly {
			return nil, errors.New("la dirección debe empezar por https://")
		}
		return nil, errors.New("la dirección debe empezar por http:// o https://")
	case u.User != nil:
		return nil, errors.New("la dirección no puede llevar usuario ni contraseña")
	}
	if addr, err := netip.ParseAddr(u.Hostname()); err == nil {
		if err := p.check(addr); err != nil {
			return nil, err
		}
	}
	return u, nil
}

// Client crea un cliente que aplica la política en cada conexión y redirección. No usa el
// proxy del sistema: la comprobación vería la IP del proxy y no la del destino.
func (p Policy) Client(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: dialTimeout, ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return ErrBlocked
		}
		return p.check(ap.Addr())
	}}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: dialer.DialContext, TLSHandshakeTimeout: dialTimeout, ResponseHeaderTimeout: 30 * time.Second,
			ForceAttemptHTTP2: true, DisableKeepAlives: true, DisableCompression: true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("demasiadas redirecciones")
			}
			// Go pone aquí la dirección anterior, que puede llevar la clave de un webhook.
			req.Header.Del("Referer")
			strict := p
			strict.HTTPSOnly = p.HTTPSOnly || via[len(via)-1].URL.Scheme == "https"
			if _, err := strict.CheckURL(req.URL.String()); err != nil {
				return fmt.Errorf("redirección rechazada: %w", err)
			}
			return nil
		},
	}
}
