package mcwire

import (
	"net"
	"net/netip"

	"github.com/pires/go-proxyproto"
)

// ProxyHeader es la cabecera PROXY v2 con la que se le dice a un servidor de este equipo, que escucha en
// port, de dónde viene de verdad una conexión. Va antes que nada, y solo a un servidor que la espere.
func ProxyHeader(from netip.AddrPort, port int) ([]byte, error) {
	from = netip.AddrPortFrom(from.Addr().Unmap().WithZone(""), from.Port())
	to := net.IPv4(127, 0, 0, 1)
	if from.Addr().Is6() {
		to = net.IPv6loopback // las dos direcciones tienen que ser de la misma familia
	}
	return proxyproto.HeaderProxyFromAddrs(2, net.TCPAddrFromAddrPort(from), &net.TCPAddr{IP: to, Port: port}).Format()
}
