package push

import (
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/netguard"
)

const maxEndpoint = 2000

// Servicios de avisos de los navegadores. La dirección la manda el navegador, así que podría ser cualquiera: solo se
// escribe a estos. Los que empiezan por punto valen para sus subdominios.
var services = []string{
	"fcm.googleapis.com", "jmt17.google.com", // Chrome, Brave, Edge en Android, Samsung Internet, Opera
	".push.services.mozilla.com", // Firefox
	".push.apple.com",            // Safari e iPhone
	".notify.windows.com",        // Edge
}

// Subscription es lo que da el navegador al activar los avisos.
type Subscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256DH string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	// Lang es el idioma en que ese navegador quiere los avisos.
	Lang string `json:"lang"`
}

// target es una suscripción ya comprobada.
type target struct {
	url    *url.URL
	key    *ecdh.PublicKey
	secret []byte
	lang   string
}

// policy es para todas las conexiones: aunque el nombre sea de los permitidos, no puede llevar a la red local.
var policy = netguard.Policy{HTTPSOnly: true}

func checkEndpoint(text string) (*url.URL, error) {
	if len(text) > maxEndpoint {
		return nil, errors.New("la dirección es demasiado larga")
	}
	u, err := policy.CheckURL(text)
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(u.Host) // con el puerto, si lo trae: solo vale el normal
	known := slices.ContainsFunc(services, func(s string) bool {
		if s[0] == '.' {
			return strings.HasSuffix(host, s) && host != s
		}
		return host == s
	})
	if !known {
		return nil, errors.New("Colmena no conoce el servicio de avisos de este navegador")
	}
	return u, nil
}

func (s Subscription) check() (target, error) {
	u, err := checkEndpoint(s.Endpoint)
	if err != nil {
		return target{}, fault.Invalid("endpoint", "%v", err)
	}
	raw, err := decode(s.Keys.P256DH)
	if err != nil {
		return target{}, fault.Invalid("keys.p256dh", "la clave no es válida")
	}
	key, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return target{}, fault.Invalid("keys.p256dh", "la clave no es válida")
	}
	secret, err := decode(s.Keys.Auth)
	if err != nil || len(secret) != authBytes {
		return target{}, fault.Invalid("keys.auth", "la clave no es válida")
	}
	if s.Lang != "es" && s.Lang != "en" {
		return target{}, fault.Invalid("lang", "debe ser es o en")
	}
	return target{u, key, secret, s.Lang}, nil
}

// decode acepta base64url con relleno o sin él, como lo mandan los distintos navegadores.
func decode(text string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(text, "="))
}

func identify(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:16])
}

func sealName(id string) string { return "push:" + id }

func (s *Service) seal(id string, sub Subscription) string {
	data, _ := json.Marshal(sub) // solo lleva textos
	return s.Sealer.SealSecret(sealName(id), string(data))
}

func (s *Service) unseal(id, sealed string) (target, error) {
	text, err := s.Sealer.OpenSecret(sealName(id), sealed)
	if err != nil {
		return target{}, err
	}
	var sub Subscription
	if err := json.Unmarshal([]byte(text), &sub); err != nil {
		return target{}, err
	}
	return sub.check() // otra vez: la lista de servicios puede haber cambiado de una versión a otra
}
