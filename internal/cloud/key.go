// Package cloud sube copias cifradas a Google Drive con rclone y las trae de vuelta. Colmena no confía en lo
// que baja: lo comprueba entero antes de admitirlo (backup.Inspect).
package cloud

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

// keyLength son caracteres en base32: 130 bits.
const keyLength = 26

// Key es la clave de recuperación. De ella salen las dos contraseñas de rclone, así que basta con ella para
// abrir las copias en otro equipo. Nunca se registra ni se audita.
type Key string

// KeyState dice si este equipo tiene la clave de una cuenta.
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
	errNoKey        = fault.WithCode(fault.Conflict("falta la clave de recuperación: créala o escribe la que ya tienes"), "cloud.no_key", nil)
	errKeyExists    = fault.WithCode(fault.Conflict("ya hay una clave de recuperación; con otra no se podrían abrir las copias subidas"), "cloud.key_exists", nil)
	errKeyUnknown   = fault.WithCode(fault.Conflict("la clave guardada no se puede leer: vuelve a escribirla"), "cloud.key_unreadable", nil)
	errKeyElsewhere = fault.WithCode(fault.Conflict("en esa nube ya hay copias de Colmena: escribe la clave con la que se subieron"), "cloud.key_elsewhere", nil)
	errWrongKey     = fault.WithCode(fault.Conflict("esa clave no es la de las copias que hay en tu nube"), "cloud.wrong_key", nil)
	errKeyUnchecked = fault.WithCode(fault.Conflict("conecta tu nube para comprobar la nueva clave antes de sustituir la actual"), "cloud.key_unverified", nil)
)

func (s *Service) key(ctx context.Context, user string) (Key, KeyState, error) {
	name := store.CloudKeySetting(user)
	sealed, err := s.Store.Setting(ctx, name)
	if err != nil || sealed == "" {
		return "", KeyNone, err
	}
	text, err := s.Sealer.OpenSecret(name, sealed)
	if err != nil {
		return "", KeyUnreadable, nil
	}
	return Key(text), KeyReady, nil
}

func (s *Service) saveKey(ctx context.Context, user string, k Key) error {
	return s.Store.SaveCloudKey(ctx, user, s.Sealer.SealSecret(store.CloudKeySetting(user), string(k)))
}

// moveLegacyKey pasa la clave única de antes a la cuenta que la tenía. Va cifrada con su nombre: hay que abrirla y
// volver a cifrarla. Si no se puede abrir (cambió session.key) se mueve igual y su cuenta tendrá que escribirla.
func (s *Service) moveLegacyKey(ctx context.Context) error {
	user, sealed, err := s.Store.LegacyCloudKey(ctx)
	if err != nil || user == "" {
		return err
	}
	if text, err := s.Sealer.OpenSecret("cloud.key", sealed); err == nil {
		sealed = s.Sealer.SealSecret(store.CloudKeySetting(user), text)
	}
	return s.Store.MoveLegacyCloudKey(ctx, user, sealed)
}

// checkFolder comprueba que en la nube de la cuenta no haya copias antes de darle una clave nueva: quedarían
// mezcladas dos claves. Sin nube conectada no hay qué mirar; entries lo dirá al listar.
func (s *Service) checkFolder(ctx context.Context, user string, k Key) error {
	remote, err := s.connected(ctx, user, k)
	if err != nil || remote == nil {
		return err
	}
	n, err := remote.Stored(ctx)
	if err != nil {
		return s.failure(ctx, err)
	}
	if n > 0 {
		return errKeyElsewhere
	}
	return nil
}

// connected abre la nube de la cuenta con k, o nil si no tiene ninguna en marcha.
func (s *Service) connected(ctx context.Context, user string, k Key) (Remote, error) {
	_, state, _, err := s.Accounts.CloudLink(ctx, user)
	if err != nil || state != store.DriveOK {
		return nil, err
	}
	remote, err := s.Connect(ctx, user, k)
	if err != nil {
		return nil, s.failure(ctx, err)
	}
	return remote, nil
}

// CreateKey genera la clave de recuperación de una cuenta y la devuelve para enseñarla. No reemplaza una que ya haya.
func (s *Service) CreateKey(ctx context.Context, user string) (Key, error) {
	free := func() error {
		_, state, err := s.key(ctx, user)
		if err == nil && state != KeyNone {
			err = errKeyExists
		}
		return err
	}
	if err := free(); err != nil {
		return "", err
	}
	k := newKey()
	if err := s.checkFolder(ctx, user, k); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := free(); err != nil {
		return "", err
	}
	return k, s.saveKey(ctx, user, k)
}

// RevealKey devuelve la clave guardada de una cuenta para volver a apuntarla.
func (s *Service) RevealKey(ctx context.Context, user string) (Key, error) {
	k, state, err := s.key(ctx, user)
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

// ImportKey guarda la clave que trae la persona, por ejemplo al restaurar en otro equipo. Si ya hay una clave lista,
// no se sustituye sin haber podido comprobar la nueva contra Drive; sin clave lista, si en Drive hay copias que no
// abre no se guarda y, si no se puede mirar, se dirá al listar.
func (s *Service) ImportKey(ctx context.Context, user, text string) error {
	k, err := ParseKey(text)
	if err != nil {
		return err
	}
	cur, state, err := s.key(ctx, user)
	if err != nil {
		return err
	}
	replacing := state == KeyReady && cur != k
	remote, err := s.connected(ctx, user, k)
	if err != nil && (replacing || ctx.Err() != nil) {
		return err
	}
	checked := false
	switch {
	case remote != nil:
		if _, err := s.entries(ctx, remote); err != nil {
			if replacing || errors.Is(err, errWrongKey) || ctx.Err() != nil {
				return err
			}
		} else {
			checked = true
		}
	case replacing:
		return errKeyUnchecked
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, state, err = s.key(ctx, user)
	if err != nil {
		return err
	}
	if !checked && state == KeyReady && cur != k {
		return errKeyUnchecked
	}
	return s.saveKey(ctx, user, k)
}
