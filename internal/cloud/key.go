// Package cloud sube copias cifradas a Google Drive con rclone y las trae de vuelta. Colmena no confía en lo
// que baja: lo comprueba entero antes de admitirlo (backup.Inspect).
package cloud

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
)

// keySetting es el nombre con el que se guarda, cifrada, la clave de recuperación.
const keySetting = "cloud.key"

// keyLength son caracteres en base32: 130 bits.
const keyLength = 26

// Key es la clave de recuperación. De ella salen las dos contraseñas de rclone, así que basta con ella para
// abrir las copias en otro equipo. Nunca se registra ni se audita.
type Key string

// KeyState dice si este equipo tiene la clave.
type KeyState string

// Estados de la clave. Unreadable es que cambió session.key: hay que volver a escribirla.
const (
	KeyNone       KeyState = "none"
	KeyReady      KeyState = "ready"
	KeyUnreadable KeyState = "unreadable"
)

func newKey() Key { return Key(rand.Text()) }

// String la enseña en grupos, fácil de copiar a mano.
func (k Key) String() string {
	var out []string
	for s := string(k); s != ""; {
		n := min(5, len(s))
		out, s = append(out, s[:n]), s[n:]
	}
	return strings.Join(out, "-")
}

var errKeyForm = fault.WithCode(fault.Invalid("key", "la clave de recuperación son 26 letras y números"), "cloud.key_form", nil)

// ParseKey admite la clave como se enseñó, con o sin guiones y espacios y en cualquier caja.
func ParseKey(text string) (Key, error) {
	clean := strings.ToUpper(strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, text))
	if len(clean) != keyLength || strings.Trim(clean, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" {
		return "", errKeyForm
	}
	return Key(clean), nil
}

// salt es la segunda contraseña de rclone crypt, derivada de la clave.
func (k Key) salt() string {
	mac := hmac.New(sha256.New, []byte(k))
	mac.Write([]byte("colmena-cloud-salt-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}

var (
	errNoKey      = fault.WithCode(fault.Conflict("falta la clave de recuperación: créala o escribe la que ya tienes"), "cloud.no_key", nil)
	errKeyExists  = fault.WithCode(fault.Conflict("ya hay una clave de recuperación; con otra no se podrían abrir las copias subidas"), "cloud.key_exists", nil)
	errKeyUnknown = fault.WithCode(fault.Conflict("la clave guardada no se puede leer: vuelve a escribirla"), "cloud.key_unreadable", nil)
)

func (s *Service) key(ctx context.Context) (Key, KeyState, error) {
	sealed, err := s.Store.Setting(ctx, keySetting)
	if err != nil || sealed == "" {
		return "", KeyNone, err
	}
	text, err := s.Sealer.OpenSecret(keySetting, sealed)
	if err != nil {
		return "", KeyUnreadable, nil
	}
	return Key(text), KeyReady, nil
}

func (s *Service) saveKey(ctx context.Context, k Key) error {
	return s.Store.SetSetting(ctx, keySetting, s.Sealer.SealSecret(keySetting, string(k)))
}

// CreateKey genera la clave de recuperación y la devuelve para enseñarla. No reemplaza una que ya haya.
func (s *Service) CreateKey(ctx context.Context) (Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, state, err := s.key(ctx)
	if err != nil {
		return "", err
	}
	if state != KeyNone {
		return "", errKeyExists
	}
	k := newKey()
	return k, s.saveKey(ctx, k)
}

// RevealKey devuelve la clave guardada para volver a apuntarla.
func (s *Service) RevealKey(ctx context.Context) (Key, error) {
	k, state, err := s.key(ctx)
	switch {
	case err != nil:
		return "", err
	case state == KeyNone:
		return "", errNoKey
	case state == KeyUnreadable:
		return "", errKeyUnknown
	}
	return k, nil
}

// ImportKey guarda la clave que trae el administrador, por ejemplo al restaurar en otro equipo.
func (s *Service) ImportKey(ctx context.Context, text string) error {
	k, err := ParseKey(text)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveKey(ctx, k)
}
