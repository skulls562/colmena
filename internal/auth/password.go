// Package auth gestiona cuentas, contraseñas, sesiones y el límite de intentos.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Params son los costes de Argon2id. Van dentro de cada huella, así que se pueden
// subir más adelante sin invalidar las contraseñas existentes.
type Params struct {
	MemoryKB uint32
	Time     uint32
	Threads  uint8
}

// DefaultParams supera el mínimo recomendado por OWASP para Argon2id (19 MB y 2 pasadas).
var DefaultParams = Params{MemoryKB: 32 << 10, Time: 3, Threads: 1}

const (
	saltBytes = 16
	hashBytes = 32
	// Topes al leer una huella, para que una base manipulada no agote la memoria.
	maxMemoryKB = 1 << 20
	maxTime     = 20
)

var errBadHash = errors.New("huella de contraseña no válida")

// Hash calcula la huella de una contraseña en formato PHC.
func Hash(password string, p Params) string {
	salt := make([]byte, saltBytes)
	_, _ = rand.Read(salt) // nunca falla (desde Go 1.24 aborta el programa)
	sum := argon2.IDKey([]byte(password), salt, p.Time, p.MemoryKB, p.Threads, hashBytes)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.MemoryKB, p.Time, p.Threads,
		b64.EncodeToString(salt), b64.EncodeToString(sum))
}

// Verify comprueba una contraseña en tiempo constante.
func Verify(password, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, errBadHash
	}
	var p Params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.MemoryKB, &p.Time, &p.Threads); err != nil {
		return false, errBadHash
	}
	if p.MemoryKB > maxMemoryKB || p.Time == 0 || p.Time > maxTime || p.Threads == 0 {
		return false, errBadHash
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) != hashBytes {
		return false, errBadHash
	}
	got := argon2.IDKey([]byte(password), salt, p.Time, p.MemoryKB, p.Threads, hashBytes)
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}
