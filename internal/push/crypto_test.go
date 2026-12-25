package push

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"
)

func raw(t *testing.T, text string) []byte {
	t.Helper()
	b, err := b64.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// El ejemplo de la RFC 8291, apéndice A.
func TestEncryptMatchesTheStandard(t *testing.T) {
	sender, err := ecdh.P256().NewPrivateKey(raw(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	receiver, err := ecdh.P256().NewPublicKey(raw(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encryptWith([]byte("When I grow up, I want to be a watermelon"), receiver, raw(t, "BTBZMqHH6r4Tts7J_aSIgg"), sender, raw(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if err != nil || b64.EncodeToString(got) != want {
		t.Errorf("%s %v", b64.EncodeToString(got), err)
	}
}

func TestEncryptNeverRepeatsAndHasALimit(t *testing.T) {
	b := newBrowser(t)
	one, err := encrypt([]byte("hola"), b.key.PublicKey(), b.secret)
	if err != nil {
		t.Fatal(err)
	}
	two, _ := encrypt([]byte("hola"), b.key.PublicKey(), b.secret)
	if bytes.Equal(one[:saltBytes], two[:saltBytes]) || bytes.Equal(one[21:86], two[21:86]) {
		t.Error("repitió la sal o la clave")
	}
	if got := b.open(one); got != "hola" {
		t.Errorf("%q", got)
	}
	if _, err := encrypt(make([]byte, recordSize), b.key.PublicKey(), b.secret); err == nil {
		t.Error("aceptó un aviso que no cabe")
	}
}

func TestAuthorization(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	header, err := authorization(key, "https://fcm.googleapis.com", now)
	if err != nil {
		t.Fatal(err)
	}
	claims := readAuthorization(t, header, &key.PublicKey)
	life := time.Unix(int64(claims["exp"].(float64)), 0).Sub(now)
	if claims["aud"] != "https://fcm.googleapis.com" || claims["sub"] != contact || life <= 0 || life > 24*time.Hour {
		t.Errorf("%v %v", claims, life)
	}
}

// readAuthorization comprueba la firma de una cabecera VAPID y devuelve lo que dice.
func readAuthorization(t *testing.T, header string, want *ecdsa.PublicKey) map[string]any {
	t.Helper()
	token, public, ok := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	parts := strings.Split(token, ".")
	if !ok || len(parts) != 3 {
		t.Fatalf("cabecera %q", header)
	}
	if point, _ := want.Bytes(); b64.EncodeToString(point) != public {
		t.Error("otra clave pública")
	}
	signature := raw(t, parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(signature) != 64 || !ecdsa.Verify(want, sum[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		t.Error("la firma no vale")
	}
	var claims map[string]any
	if err := json.Unmarshal(raw(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

// browser hace de navegador: tiene su clave y descifra lo que recibe.
type browser struct {
	t      *testing.T
	key    *ecdh.PrivateKey
	secret []byte
}

func newBrowser(t *testing.T) *browser {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, authBytes)
	_, _ = rand.Read(secret)
	return &browser{t, key, secret}
}

func (b *browser) subscription(endpoint, lang string) Subscription {
	s := Subscription{Endpoint: endpoint, Lang: lang}
	s.Keys.P256DH, s.Keys.Auth = b64.EncodeToString(b.key.PublicKey().Bytes()), b64.EncodeToString(b.secret)
	return s
}

func (b *browser) open(body []byte) string {
	b.t.Helper()
	salt, public, sealed := body[:16], body[21:86], body[86:]
	sender, err := ecdh.P256().NewPublicKey(public)
	if err != nil {
		b.t.Fatal(err)
	}
	shared, _ := b.key.ECDH(sender)
	input, _ := hkdf.Key(sha256.New, shared, b.secret, "WebPush: info\x00"+string(b.key.PublicKey().Bytes())+string(public), 32)
	key, _ := hkdf.Key(sha256.New, input, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, input, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	text, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil || text[len(text)-1] != 2 {
		b.t.Fatalf("no se descifra: %v", err)
	}
	return string(text[:len(text)-1])
}
