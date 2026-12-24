package auth

import "encoding/base64"

// SealSecret cifra un secreto de Colmena, como la clave de un servicio, para guardarlo en la
// base de datos: quien robe solo la base no puede leerlo. name dice cuál es, y uno guardado con
// un nombre no se abre con otro.
func (s *Service) SealSecret(name, secret string) string {
	return base64.RawStdEncoding.EncodeToString(sealWith(s.aead("secret"), name, []byte(secret)))
}

// OpenSecret descifra lo que devolvió SealSecret.
func (s *Service) OpenSecret(name, sealed string) (string, error) {
	raw, err := base64.RawStdEncoding.DecodeString(sealed)
	if err != nil {
		return "", errSealed
	}
	secret, err := openWith(s.aead("secret"), name, raw)
	return string(secret), err
}
