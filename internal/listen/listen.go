// Package listen decide dónde se abren los puertos que Colmena ofrece a otros equipos. En las pruebas solo se abren
// en este: en Windows, escuchar en la red saca el aviso del cortafuegos con cada ejecutable de prueba. En la
// integración continua (variable CI) escuchan como en producción.
package listen

import (
	"net"
	"os"
	"testing"
)

var local = testing.Testing() && os.Getenv("CI") == ""

// Host devuelve la dirección en la que escuchar cuando se pide host.
func Host(host string) string {
	if local && (host == "" || host == "0.0.0.0" || host == "::") {
		return "127.0.0.1"
	}
	return host
}

// Addr es Host para una dirección «equipo:puerto»; lo que no tenga esa forma se deja para que falle al escuchar.
func Addr(address string) string {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return address
	}
	return net.JoinHostPort(Host(host), port)
}
