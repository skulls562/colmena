package lab

import (
	"net"
	"testing"
)

// FreePort busca un puerto libre de este equipo. El habitual puede ser el de un Minecraft de verdad.
func FreePort(t testing.TB) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	a, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("dirección rara")
	}
	return a.Port
}
