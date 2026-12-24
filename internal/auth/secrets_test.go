package auth

import (
	"strings"
	"testing"
)

func TestSecretsAreSealed(t *testing.T) {
	s := &Service{key: []byte(strings.Repeat("k", keyBytes))}
	sealed := s.SealSecret("curseforge", "clave muy secreta")
	if strings.Contains(sealed, "clave") || sealed == s.SealSecret("curseforge", "clave muy secreta") {
		t.Error("debe ir cifrado y no repetirse")
	}
	if got, err := s.OpenSecret("curseforge", sealed); err != nil || got != "clave muy secreta" {
		t.Errorf("%q, %v", got, err)
	}
	other := &Service{key: []byte(strings.Repeat("z", keyBytes))}
	for name, open := range map[string]func() (string, error){
		"otro nombre":  func() (string, error) { return s.OpenSecret("otro", sealed) },
		"otra clave":   func() (string, error) { return other.OpenSecret("curseforge", sealed) },
		"no es base64": func() (string, error) { return s.OpenSecret("curseforge", "ñ") },
		"corto":        func() (string, error) { return s.OpenSecret("curseforge", "YQ") },
	} {
		if got, err := open(); err == nil || got != "" {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}
