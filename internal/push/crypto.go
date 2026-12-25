package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"time"
)

const (
	recordSize = 4096
	saltBytes  = 16
	authBytes  = 16
	// tokenLife no puede pasar de un día (RFC 8292).
	tokenLife = 12 * time.Hour
	// contact dice a los servicios de avisos quién les escribe, y Apple lo exige. Es la página del proyecto: nada de
	// esta instalación.
	contact = "https://github.com/skulls562/colmena"
)

var b64 = base64.RawURLEncoding

// encrypt cifra un aviso para un navegador (RFC 8291, aes128gcm): el servicio que lo lleva no puede leerlo.
func encrypt(text []byte, receiver *ecdh.PublicKey, secret []byte) ([]byte, error) {
	sender, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, saltBytes)
	_, _ = rand.Read(salt)
	return encryptWith(text, receiver, secret, sender, salt)
}

// encryptWith es encrypt con la clave y la sal elegidas. No se pueden repetir: solo la llaman encrypt y las pruebas.
func encryptWith(text []byte, receiver *ecdh.PublicKey, secret []byte, sender *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	shared, err := sender.ECDH(receiver)
	if err != nil {
		return nil, err
	}
	public := sender.PublicKey().Bytes()
	info := "WebPush: info\x00" + string(receiver.Bytes()) + string(public)
	input, err := hkdf.Key(sha256.New, shared, secret, info, sha256.Size)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, input, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, input, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	header := binary.BigEndian.AppendUint32(append([]byte{}, salt...), recordSize)
	header = append(append(header, byte(len(public))), public...)
	last := append(append([]byte{}, text...), 2) // 2: es el último trozo
	if len(last)+gcm.Overhead() > recordSize {
		return nil, errors.New("el aviso es demasiado largo")
	}
	return gcm.Seal(header, nonce, last, nil), nil
}

// authorization es la cabecera que demuestra que el aviso sale de esta Colmena (VAPID, RFC 8292). origin es el servicio
// al que va: no vale para otro.
func authorization(key *ecdsa.PrivateKey, origin string, now time.Time) (string, error) {
	claims, err := json.Marshal(map[string]any{"aud": origin, "exp": now.Add(tokenLife).Unix(), "sub": contact})
	if err != nil {
		return "", err
	}
	token := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(token))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	signature := append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
	public, err := key.PublicKey.Bytes()
	if err != nil {
		return "", err
	}
	return "vapid t=" + token + "." + b64.EncodeToString(signature) + ", k=" + b64.EncodeToString(public), nil
}
