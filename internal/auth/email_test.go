package auth

import (
	"testing"
	"time"
)

func TestMailCodes(t *testing.T) {
	s, now := service(t)
	code, err := s.newCode(codeSignup, "ana@ejemplo.com")
	if err != nil || len(code) != 6 {
		t.Fatal(code, err)
	}
	// Cada código vale para un propósito y un correo.
	if s.spendCode(codeRecover, "ana@ejemplo.com", code) || s.spendCode(codeSignup, "beto@ejemplo.com", code) {
		t.Fatal("el código valió para otra cosa")
	}
	*now = now.Add(mailCodeLife + time.Second)
	if s.spendCode(codeSignup, "ana@ejemplo.com", code) {
		t.Fatal("valió caducado")
	}
	code, _ = s.newCode(codeSignup, "ana@ejemplo.com")
	if !s.spendCode(codeSignup, "ana@ejemplo.com", " "+code+" ") || s.spendCode(codeSignup, "ana@ejemplo.com", code) {
		t.Fatal("tiene que valer una sola vez")
	}
	// Los pendientes tienen un tope.
	for i := range maxMailCodes + 10 {
		*now = now.Add(time.Millisecond)
		if _, err := s.newCode(codeSignup, time.Duration(i).String()); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.codes.m) != maxMailCodes {
		t.Fatal(len(s.codes.m))
	}
}
