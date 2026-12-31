// Package friend son las claves con las que dos personas se pasan un servidor sin que nadie más lo lea y sabiendo quién
// lo manda. Cada cuenta tiene una identidad: una clave para firmar (Ed25519) y otra para que le cifren (X25519). No tienen
// nada que ver con la clave de su nube, que abre todas sus copias y no se le da a nadie.
//
// La criptografía es la de la biblioteca de Go: HPKE (RFC 9180) para cifrar y Ed25519 con contexto para firmar.
package friend

import (
	"bytes"
	"crypto"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hpke"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"

	"github.com/skulls562/colmena/internal/fault"
)

const (
	keySize = 32
	// codePrefix empieza todos los códigos y dice su versión.
	codePrefix = "colmena1"
	sumSize    = 4
)

var codeText = base32.StdEncoding.WithPadding(base32.NoPadding)

// Identity son las claves secretas de una cuenta en esta Colmena.
type Identity struct {
	sign ed25519.PrivateKey
	box  *ecdh.PrivateKey
}

// Public son las claves públicas de alguien. Se puede comparar con ==.
type Public struct{ sign, box [keySize]byte }

// New inventa una identidad.
func New() (Identity, error) {
	_, sign, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Identity{}, err
	}
	box, err := ecdh.X25519().GenerateKey(rand.Reader)
	return Identity{sign, box}, err
}

// Secret da las claves para guardarlas cifradas; ver Load.
func (i Identity) Secret() string {
	return base64.RawStdEncoding.EncodeToString(append(i.sign.Seed(), i.box.Bytes()...))
}

// Load lee lo que dio Secret.
func Load(secret string) (Identity, error) {
	raw, err := base64.RawStdEncoding.DecodeString(secret)
	if err != nil || len(raw) != 2*keySize {
		return Identity{}, fmt.Errorf("la identidad guardada está dañada")
	}
	box, err := ecdh.X25519().NewPrivateKey(raw[keySize:])
	return Identity{ed25519.NewKeyFromSeed(raw[:keySize]), box}, err
}

// Public son sus claves públicas.
func (i Identity) Public() (p Public) {
	copy(p.sign[:], i.sign.Public().(ed25519.PublicKey))
	copy(p.box[:], i.box.PublicKey().Bytes())
	return p
}

func (p Public) bytes() []byte { return append(append([]byte{}, p.sign[:]...), p.box[:]...) }

func checksum(raw []byte) []byte {
	sum := sha256.Sum256(append([]byte("colmena friend code\x00"), raw...))
	return sum[:sumSize]
}

// Code es lo que se le pasa a la otra persona para que la reconozca. No es secreto.
func (p Public) Code() string {
	raw := p.bytes()
	return codePrefix + strings.ToLower(codeText.EncodeToString(append(raw, checksum(raw)...)))
}

var errCode = fault.WithCode(fault.Invalid("code", "ese código de amigo no es válido; pide que te lo copien entero"), "loan.bad_code", nil)

// ParseCode lee un código. Admite los espacios y saltos de línea que mete un chat al copiarlo.
func ParseCode(code string) (Public, error) {
	code = strings.ToLower(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return r
	}, code))
	text, ok := strings.CutPrefix(code, codePrefix)
	if !ok {
		return Public{}, errCode
	}
	raw, err := codeText.DecodeString(strings.ToUpper(text))
	if err != nil || len(raw) != 2*keySize+sumSize || !bytes.Equal(checksum(raw[:2*keySize]), raw[2*keySize:]) {
		return Public{}, errCode
	}
	var p Public
	copy(p.sign[:], raw)
	copy(p.box[:], raw[keySize:])
	return p, nil
}

// Number es la huella que se comparan las dos personas de viva voz: 30 cifras (unos 100 bits). Si alguien cambió el código por
// el camino, no coincide.
func (p Public) Number() string {
	sum := sha256.Sum256(append([]byte("colmena friend number\x00"), p.bytes()...))
	groups := make([]string, 6)
	for i := range groups {
		var b [8]byte
		copy(b[3:], sum[i*5:i*5+5])
		groups[i] = fmt.Sprintf("%05d", binary.BigEndian.Uint64(b[:])%100_000)
	}
	return strings.Join(groups, " ")
}

// ID la nombra en las rutas y en la base de datos.
func (p Public) ID() string {
	sum := sha256.Sum256(append([]byte("colmena friend id\x00"), p.bytes()...))
	return hex.EncodeToString(sum[:10])
}

// signing separa estas firmas de cualquier otra que se haga algún día con la misma clave.
var signing = &ed25519.Options{Hash: crypto.Hash(0), Context: "colmena loan v1"}

// Sign firma un texto.
func (i Identity) Sign(text []byte) ([]byte, error) { return i.sign.Sign(nil, text, signing) }

// Signed indica si ese texto lo firmó p.
func (p Public) Signed(text, signature []byte) bool {
	return ed25519.VerifyWithOptions(p.sign[:], text, signature, signing) == nil
}

func (p Public) lock() (hpke.PublicKey, error) {
	return hpke.DHKEM(ecdh.X25519()).NewPublicKey(p.box[:])
}

func (i Identity) unlock() (hpke.PrivateKey, error) { return hpke.NewDHKEMPrivateKey(i.box) }
