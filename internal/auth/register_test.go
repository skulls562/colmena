package auth

import (
	"errors"
	"fmt"
	"testing"

	"github.com/skulls562/colmena/internal/store"
)

// El tope global frena a quien cambia de dirección en cada intento.
func TestRegisterHasAGlobalLimit(t *testing.T) {
	s, now := service(t)
	if _, err := s.Setup(ctx, "admin", password); err != nil {
		t.Fatal(err)
	}
	address := func(i int) string { return fmt.Sprintf("10.9.%d.%d", i/250, i%250+1) }
	for i := range maxSignupGlobal {
		if _, err := s.Register(ctx, address(i), fmt.Sprintf("persona%d", i), password); err != nil {
			t.Fatal(i, err)
		}
	}
	var te *ThrottledError
	if _, err := s.Register(ctx, address(1000), "otra", password); !errors.As(err, &te) {
		t.Fatalf("sin tope global: %v", err)
	}
	*now = now.Add(attemptWindow)
	if _, err := s.Register(ctx, address(1000), "otra", password); err != nil {
		t.Errorf("pasada la ventana: %v", err)
	}
}

// El registro no puede quedarse con el sitio del primer administrador, y un nombre cogido no dice nada más.
func TestRegisterRules(t *testing.T) {
	s, _ := service(t)
	if _, err := s.Register(ctx, "1", "primero", password); !errors.Is(err, store.ErrNotSetUp) {
		t.Fatalf("%v", err)
	}
	if _, err := s.Setup(ctx, "jefa@ejemplo.com", password); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Register(ctx, "1", "JEFA@ejemplo.com", password); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("%v", err)
	}
	e, err := s.Register(ctx, "1", " Nueva ", password)
	if err != nil || e.User.Username != "nueva" || e.User.Role != store.RoleViewer || e.User.DefaultCaps != 0 || e.Cookie == "" {
		t.Fatalf("%+v %v", e, err)
	}
	if u, err := s.Authenticate(ctx, e.Cookie); err != nil || u.ID != e.User.ID {
		t.Errorf("%v", err)
	}
}
