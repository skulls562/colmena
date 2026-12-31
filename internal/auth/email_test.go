package auth

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/mail"
	"github.com/skulls562/colmena/internal/mail/mailtest"
	"github.com/skulls562/colmena/internal/store"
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

func TestMailQuotasAreSeparateForSignupAndRecovery(t *testing.T) {
	s, _ := service(t)
	if _, err := s.Setup(ctx, "admin", password); err != nil {
		t.Fatal(err)
	}
	srv := mailtest.New(t, mailtest.StartTLS)
	s.Mail = mail.Sender{Roots: srv.Roots}
	if err := s.SetSMTP(ctx, mail.Config{
		Host: "127.0.0.1", Port: srv.Port, Security: "starttls",
		Username: "colmena", Password: "clave-smtp", From: "colmena@ejemplo.com",
	}); err != nil {
		t.Fatal(err)
	}
	u, err := s.create("ana@ejemplo.com", password, store.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.SetEmailVerified(ctx, u.ID); err != nil {
		t.Fatal(err)
	}

	// Agotar el cupo de registro para ana@ejemplo.com no bloquea su recuperación.
	for i := range maxMailPerMailbox {
		if err := s.RegisterCode(ctx, fmt.Sprintf("10.1.0.%d", i+1), "ana@ejemplo.com", password); !errors.Is(err, ErrNameTaken) {
			t.Fatalf("registro %d: %v", i, err)
		}
	}
	var te *ThrottledError
	if err := s.RegisterCode(ctx, "10.1.0.99", "ana@ejemplo.com", password); !errors.As(err, &te) {
		t.Fatalf("el 4.º registro debía limitarse: %v", err)
	}
	if sendErr, err := s.RecoverCode(ctx, "10.1.0.1", "ana@ejemplo.com"); sendErr != nil || err != nil {
		t.Fatalf("la recuperación quedó bloqueada por peticiones de registro: sendErr=%v err=%v", sendErr, err)
	}
	if len(srv.Messages()) != 1 {
		t.Fatalf("debía enviar el correo de recuperación: %d mensajes", len(srv.Messages()))
	}

	// Agotar el cupo global de registro tampoco bloquea la recuperación.
	for i := range maxMailGlobal - maxMailPerMailbox {
		ip := fmt.Sprintf("10.2.%d.%d", i/250, i%250+1)
		if err := s.RegisterCode(ctx, ip, fmt.Sprintf("otro%d@ejemplo.com", i), password); err != nil {
			t.Fatalf("registro global %d: %v", i, err)
		}
	}
	if err := s.RegisterCode(ctx, "10.2.9.9", "extra@ejemplo.com", password); !errors.As(err, &te) {
		t.Fatalf("el tope global de registro debía saltar: %v", err)
	}
	if sendErr, err := s.RecoverCode(ctx, "10.3.0.1", "ana@ejemplo.com"); sendErr != nil || err != nil {
		t.Fatalf("el tope global de registro bloqueó la recuperación: sendErr=%v err=%v", sendErr, err)
	}

	// La recuperación conserva su propio tope por buzón.
	if sendErr, err := s.RecoverCode(ctx, "10.3.0.2", "ana@ejemplo.com"); sendErr != nil || err != nil {
		t.Fatalf("tercera recuperación: sendErr=%v err=%v", sendErr, err)
	}
	if _, err := s.RecoverCode(ctx, "10.3.0.3", "ana@ejemplo.com"); !errors.As(err, &te) {
		t.Fatalf("la 4.ª recuperación debía limitarse: %v", err)
	}
}
