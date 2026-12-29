package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/skulls562/colmena/internal/google"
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

// Acumular cuentas sin permisos tiene un tope; al aprobar una vuelve a quedar sitio.
func TestRegisterCapsWaitingAccounts(t *testing.T) {
	s, now := service(t)
	if _, err := s.Setup(ctx, "admin", password); err != nil {
		t.Fatal(err)
	}
	var first store.User
	for i := range maxPendingAccounts {
		if i > 0 && i%maxSignupGlobal == 0 {
			*now = now.Add(attemptWindow)
		}
		e, err := s.Register(ctx, fmt.Sprintf("10.8.%d.%d", i/250, i%250+1), fmt.Sprintf("espera%d", i), password)
		if err != nil {
			t.Fatal(i, err)
		}
		if i == 0 {
			first = e.User
		}
	}
	*now = now.Add(attemptWindow)
	if _, err := s.Register(ctx, "10.8.9.1", "sobrante", password); !errors.Is(err, store.ErrTooManyUsers) {
		t.Fatalf("sin tope de cuentas en espera: %v", err)
	}
	if _, err := s.UpdateUser(ctx, first.ID, Change{Permissions: &store.Permissions{Default: store.CapView}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Register(ctx, "10.8.9.2", "cabe-una", password); err != nil {
		t.Fatalf("al aprobar una debía dejar entrar otra: %v", err)
	}
	if _, err := s.Register(ctx, "10.8.9.3", "ya-no-cabe", password); !errors.Is(err, store.ErrTooManyUsers) {
		t.Fatalf("volvió a llenarse: %v", err)
	}
}

// Los registros con Google tienen tope global, no expulsan entradas en curso y no bloquean a un administrador.
func TestGoogleStartGlobalLimitAndPools(t *testing.T) {
	s, _ := service(t)
	adm, err := s.Setup(ctx, "admin", password)
	if err != nil {
		t.Fatal(err)
	}
	codes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		codes++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code": fmt.Sprintf("dev-%d", codes), "user_code": "ABCD-EFGH",
			"verification_url": "https://www.google.com/device", "expires_in": 1800, "interval": 5,
		})
	}))
	defer srv.Close()
	s.Google.HTTP, s.Google.DeviceURL = srv.Client(), srv.URL
	if err := s.SetGoogleCredential(ctx, google.Credential{ClientID: "123-abc.apps.googleusercontent.com", ClientSecret: "GOCSPX-secreto_1"}); err != nil {
		t.Fatal(err)
	}

	login, err := s.StartGoogleLogin(ctx, "10.7.0.1", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range maxGoogleStartGlobal - 1 {
		ip := fmt.Sprintf("10.7.%d.%d", (i+2)/250, (i+2)%250+1)
		if _, err := s.StartGoogleSignup(ctx, ip, ""); err != nil {
			t.Fatal(i, err)
		}
	}
	var te *ThrottledError
	if _, err := s.StartGoogleSignup(ctx, "10.7.9.9", ""); !errors.As(err, &te) {
		t.Fatalf("sin tope global en StartGoogleSignup: %v", err)
	}
	if s.pending.get(login.ID) == nil {
		t.Error("los registros con Google expulsaron un intento de inicio de sesión")
	}
	cookie, err := s.OpenSession(ctx, adm)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartGoogleLink(ctx, "10.7.9.10", "", adm, cookie, password, "", true); err != nil {
		t.Errorf("el tope público bloqueó el enlace de un administrador: %v", err)
	}
}
