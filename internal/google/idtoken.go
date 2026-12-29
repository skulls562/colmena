package google

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	clockSkew       = 5 * time.Minute
	forcedReload    = 5 * time.Minute
	defaultKeysLife = time.Hour
	maxKeysLife     = 24 * time.Hour
	minKeyBits      = 2048
	maxUnix         = 1e12
)

var (
	// ErrIDToken: la identidad recibida no se puede dar por buena.
	ErrIDToken = errors.New("la identidad que llegó de Google no es válida")
	// ErrClock: la firma es buena pero las fechas no cuadran con la hora de este equipo.
	ErrClock = errors.New("la identidad de Google no está vigente: revisa la hora de este equipo")
)

// Identity es quién aprobó el código. La cuenta se busca por Subject, nunca por el correo.
type Identity struct {
	Subject string
	Email   string
}

type keyCache struct {
	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	expires time.Time
	forced  time.Time
}

// VerifyIDToken comprueba firma, emisor, destinatario (el clientID del intento) y fechas.
func (c *Client) VerifyIDToken(ctx context.Context, clientID, idToken string) (Identity, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 || len(idToken) > maxBody {
		return Identity{}, ErrIDToken
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if !decodePart(parts[0], &header) || header.Alg != "RS256" || header.Kid == "" {
		return Identity{}, ErrIDToken
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Identity{}, ErrIDToken
	}
	key, err := c.key(ctx, header.Kid)
	if err != nil {
		return Identity{}, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return Identity{}, ErrIDToken
	}
	var claims struct {
		Iss           string  `json:"iss"`
		Aud           string  `json:"aud"`
		Sub           string  `json:"sub"`
		Email         string  `json:"email"`
		EmailVerified any     `json:"email_verified"`
		Exp           float64 `json:"exp"`
		Iat           float64 `json:"iat"`
		Nbf           float64 `json:"nbf"`
	}
	if !decodePart(parts[1], &claims) {
		return Identity{}, ErrIDToken
	}
	verified := claims.EmailVerified == true || claims.EmailVerified == "true"
	if (claims.Iss != "https://accounts.google.com" && claims.Iss != "accounts.google.com") ||
		clientID == "" || claims.Aud != clientID || claims.Sub == "" || claims.Email == "" || !verified ||
		claims.Exp <= 0 || claims.Iat <= 0 || claims.Exp > maxUnix || claims.Iat > maxUnix {
		return Identity{}, ErrIDToken
	}
	now := c.Now()
	if claims.Nbf != 0 {
		if claims.Nbf < 0 || claims.Nbf > maxUnix {
			return Identity{}, ErrIDToken
		}
		if now.Add(clockSkew).Before(time.Unix(int64(claims.Nbf), 0)) {
			return Identity{}, ErrClock
		}
	}
	if now.After(time.Unix(int64(claims.Exp), 0).Add(clockSkew)) || now.Add(clockSkew).Before(time.Unix(int64(claims.Iat), 0)) {
		return Identity{}, ErrClock
	}
	return Identity{Subject: claims.Sub, Email: claims.Email}, nil
}

func decodePart(part string, out any) bool {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	return err == nil && json.Unmarshal(raw, out) == nil
}

// key da la clave pública de un kid. Recarga al caducar la caché; ante un kid nuevo, como mucho cada 5 min.
func (c *Client) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	c.keys.mu.Lock()
	defer c.keys.mu.Unlock()
	now := c.Now()
	switch {
	case !now.Before(c.keys.expires):
		if err := c.loadKeys(ctx); err != nil {
			return nil, err
		}
	case c.keys.keys[kid] == nil && now.Sub(c.keys.forced) >= forcedReload:
		c.keys.forced = now
		if err := c.loadKeys(ctx); err != nil {
			return nil, err
		}
	}
	if k := c.keys.keys[kid]; k != nil {
		return k, nil
	}
	return nil, ErrIDToken
}

func (c *Client) loadKeys(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.CertsURL, nil)
	if err != nil {
		return err
	}
	status, header, body, err := c.do(req)
	if err != nil {
		return err
	}
	var set struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Use string `json:"use"`
			Alg string `json:"alg"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &set) != nil {
		return fmt.Errorf("no se pudieron leer las claves de Google (%d)", status)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		n, errN := base64.RawURLEncoding.DecodeString(k.N)
		e, errE := base64.RawURLEncoding.DecodeString(k.E)
		if k.Kty != "RSA" || k.Kid == "" || (k.Use != "" && k.Use != "sig") || (k.Alg != "" && k.Alg != "RS256") ||
			errN != nil || errE != nil || len(e) == 0 || len(e) > 3 {
			continue
		}
		key := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if key.N.BitLen() < minKeyBits || key.E < 3 || key.E%2 == 0 {
			continue
		}
		keys[k.Kid] = key
	}
	if len(keys) == 0 {
		return errors.New("Google no publicó ninguna clave utilizable")
	}
	c.keys.keys = keys
	c.keys.expires = c.Now().Add(keysLife(header.Get("Cache-Control")))
	return nil
}

func keysLife(cacheControl string) time.Duration {
	for _, part := range strings.Split(cacheControl, ",") {
		value, ok := strings.CutPrefix(strings.TrimSpace(part), "max-age=")
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(value); err == nil && n > 0 {
			return seconds(min(n, int(maxKeysLife/time.Second)))
		}
	}
	return defaultKeysLife
}
