// Package google habla con Google para «Entrar con Google» y las copias en Drive: flujo de código de
// dispositivo, comprobación del id_token y renovación del acceso. Solo usa la biblioteca estándar.
package google

import (
	"errors"
	"regexp"
)

// clientID y clientSecret se ponen al compilar, con -ldflags -X (scripts/build.*). No son secretos de verdad:
// cualquiera los saca del binario, así que ninguna defensa puede depender de ellos.
var clientID, clientSecret string

// desktopClientID y desktopClientSecret son el segundo cliente, de tipo «App de escritorio»: el que deja elegir la
// cuenta sin escribir ningún código cuando el navegador está en el mismo equipo.
var desktopClientID, desktopClientSecret string

var (
	clientIDForm     = regexp.MustCompile(`^[0-9]+-[a-z0-9]+\.apps\.googleusercontent\.com$`)
	clientSecretForm = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

const maxCredential = 256

// ErrCredential indica que el identificador o el secreto del cliente no tienen la forma de Google.
var ErrCredential = errors.New("la credencial de Google no es válida: copia el ID y el secreto de un cliente «TV y dispositivos limitados»")

// Credential es el cliente OAuth de Google con el que se piden los permisos.
type Credential struct {
	ClientID     string
	ClientSecret string `json:"-"`
}

// Validate comprueba la forma, no que Google la acepte.
func (c Credential) Validate() error {
	if len(c.ClientID) > maxCredential || len(c.ClientSecret) > maxCredential ||
		!clientIDForm.MatchString(c.ClientID) || !clientSecretForm.MatchString(c.ClientSecret) {
		return ErrCredential
	}
	return nil
}

// builtin y builtinDesktop son las credenciales incluidas al compilar; la de cero si el binario salió sin ella o está
// mal escrita.
func builtin() Credential { return checked(Credential{ClientID: clientID, ClientSecret: clientSecret}) }
func builtinDesktop() Credential {
	return checked(Credential{ClientID: desktopClientID, ClientSecret: desktopClientSecret})
}

func checked(c Credential) Credential {
	if c.Validate() != nil {
		return Credential{}
	}
	return c
}
