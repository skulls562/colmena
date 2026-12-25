package update

import (
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"aead.dev/minisign"
)

const (
	sumsFile = "SHA256SUMS"
	// signatureFile es la firma de SHA256SUMS con minisign 2 (SLH-DSA).
	signatureFile = sumsFile + ".minisig2"
	// signedComment va dentro de lo firmado. Ata las huellas a su versión: sin él, quien controle la página podría
	// publicar otra vez una versión vieja, bien firmada, con un número nuevo.
	signedComment = "colmena "
)

// embeddedKey es el minisign2.pub del dueño del proyecto (docs/FIRMA.md). Sin él no hay actualizaciones.
//
//go:embed colmena.pub
var embeddedKey string

// ErrNoKey indica que este programa se compiló sin clave pública.
var ErrNoKey = errors.New("esta Colmena no lleva la clave pública con la que se comprueban las versiones, así que no puede actualizarse sola: " +
	"descarga la versión nueva desde https://github.com/" + repo + "/releases (docs/INSTALACION.md, «Actualizar»)")

func parseKey(text string) (minisign.PublicKey, error) {
	var key minisign.PublicKey
	text = strings.TrimSpace(text)
	if _, rest, _ := strings.Cut(text, "\n"); strings.HasPrefix(text, "untrusted comment:") && strings.TrimSpace(rest) == "" || text == "" {
		return key, ErrNoKey
	}
	if err := key.UnmarshalText([]byte(text)); err != nil {
		return key, fmt.Errorf("la clave pública no es válida: %w", err)
	}
	if key.Algorithm() != minisign.SLHDSA {
		return key, errors.New("la clave pública no es de minisign 2")
	}
	return key, nil
}

// verifySums comprueba que las huellas las firmó el dueño de la clave y que son de esa versión.
func verifySums(key minisign.PublicKey, version string, sums, signature []byte) error {
	if !minisign.Verify(key, sums, signature) {
		return errors.New("la firma de " + sumsFile + " no es válida; no se instala nada")
	}
	var s minisign.Signature
	if err := s.UnmarshalText(signature); err != nil {
		return err
	}
	if s.TrustedComment != signedComment+version {
		return fmt.Errorf("la firma es de otra versión (%q, y se esperaba %q); no se instala nada", s.TrustedComment, signedComment+version)
	}
	return nil
}

// sumOf busca la huella de un archivo en SHA256SUMS («huella  nombre»).
func sumOf(sums []byte, name string) (string, error) {
	for line := range strings.Lines(string(sums)) {
		sum, file, _ := strings.Cut(strings.TrimRight(line, "\r\n"), "  ")
		if file != name {
			continue
		}
		if raw, err := hex.DecodeString(sum); err != nil || len(raw) != 32 {
			return "", fmt.Errorf("la huella de %s no es válida", name)
		}
		return sum, nil
	}
	return "", fmt.Errorf("esa versión no trae %s", name)
}
