package auth

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

func TestRFC6238Vectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for at, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got := hotp(secret, uint64(at/totpPeriod)); got != want {
			t.Errorf("T=%d: %s; quería %s", at, got, want)
		}
		if step, ok := matchStep(secret, want, time.Unix(at, 0)); !ok || step != at/totpPeriod {
			t.Errorf("T=%d: %d %v", at, step, ok)
		}
	}
	now := time.Unix(10_000*totpPeriod, 0)
	for offset, want := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		if _, ok := matchStep(secret, hotp(secret, uint64(10_000+offset)), now); ok != want {
			t.Errorf("paso %+d: %v", offset, ok)
		}
	}
}

// enrolled devuelve una cuenta con segundo factor activo y cómo generar sus códigos.
func enrolled(t *testing.T) (s *Service, now *time.Time, u store.User, code func() string, recovery []string) {
	t.Helper()
	s, now = service(t)
	u, err := s.Setup(ctx, "admin", password)
	if err != nil {
		t.Fatal(err)
	}
	secret, address, err := s.BeginTOTP(ctx, "1.1.1.1", u, password)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "otpauth" || parsed.Host != "totp" || parsed.Path != "/Colmena:admin" || parsed.Query().Get("secret") != secret {
		t.Fatalf("%s %v", address, err)
	}
	raw, err := b32.DecodeString(secret)
	if err != nil || len(raw) != totpSecret {
		t.Fatal(err)
	}
	code = func() string { return hotp(raw, uint64(now.Unix()/totpPeriod)) }
	if _, err := s.ConfirmTOTP(ctx, u, "", "000000"); err == nil {
		t.Fatal("confirmó con un código cualquiera")
	}
	if recovery, err = s.ConfirmTOTP(ctx, u, "", code()); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	return s, now, u, code, recovery
}

func TestLoginWithSecondFactor(t *testing.T) {
	s, now, u, code, recovery := enrolled(t)
	login := func(c string) (Entry, error) { return s.Login(ctx, "1.1.1.1", "admin", password, c) }
	if e, err := login(""); !errors.Is(err, ErrCodeRequired) || e.Cookie != "" || !e.Known {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := s.Login(ctx, "1.1.1.1", "admin", "mala mala mala", code()); !errors.Is(err, ErrCredentials) {
		t.Errorf("con la contraseña mala no se debe hablar del código: %v", err)
	}
	good := code()
	if e, err := login(good[:3] + " " + good[3:]); err != nil || e.Cookie == "" || e.Recovery {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := login(good); !errors.Is(err, ErrBadCode) {
		t.Errorf("el mismo código valió dos veces: %v", err)
	}
	*now = now.Add(time.Minute)

	if len(recovery) != codeCount || !regexp.MustCompile(`^[a-z2-7]{5}-[a-z2-7]{5}$`).MatchString(recovery[0]) {
		t.Fatalf("%v", recovery)
	}
	if e, err := login(strings.ToUpper(recovery[0])); err != nil || !e.Recovery {
		t.Errorf("%+v %v", e, err)
	}
	if _, err := login(recovery[0]); !errors.Is(err, ErrBadCode) {
		t.Errorf("un código de recuperación valió dos veces: %v", err)
	}
	if f, err := s.Factor(ctx, u); err != nil || f != (Factor{true, false, codeCount - 1}) {
		t.Errorf("%+v %v", f, err)
	}
	stored, _ := s.store.TOTP(ctx, u.ID)
	raw, err := s.unseal(u.ID, stored.Secret)
	if err != nil || strings.Contains(stored.Secret, b32.EncodeToString(raw)) {
		t.Error("el secreto se guarda sin cifrar")
	}
	if _, err := s.unseal("otra", stored.Secret); err == nil {
		t.Error("el secreto de una cuenta vale para otra")
	}
	if _, err := s.unseal(u.ID, "x"); err == nil {
		t.Error("secreto dañado aceptado")
	}
	other, _ := New(s.store, bytes.Repeat([]byte{9}, keyBytes), cheap)
	other.now = s.now
	if _, err := other.Login(ctx, "1", "admin", password, code()); err == nil {
		t.Error("con otra clave no se puede leer el secreto")
	}
}

func TestSecondFactorAttemptsAreLimitedAcrossAddresses(t *testing.T) {
	s, now, _, code, _ := enrolled(t)
	var te *ThrottledError
	tries := 0
	for i := range 30 {
		_, err := s.Login(ctx, "10.0.0."+string(rune('1'+i%9))+string(rune('0'+i/9)), "admin", password, "123456")
		if errors.As(err, &te) {
			break
		}
		if !errors.Is(err, ErrBadCode) {
			t.Fatal(err)
		}
		tries++
	}
	if tries != maxPerFactor {
		t.Errorf("%d intentos permitidos", tries)
	}
	if _, err := s.Login(ctx, "99.0.0.1", "admin", password, code()); !errors.As(err, &te) {
		t.Errorf("ni el bueno debe pasar: %v", err)
	}
	*now = now.Add(attemptWindow)
	if _, err := s.Login(ctx, "99.0.0.1", "admin", password, code()); err != nil {
		t.Error(err)
	}
}

func TestTOTPLimitSurvivesIPFlood(t *testing.T) {
	s, now, _, code, _ := enrolled(t)
	for i := range maxPerFactor {
		ip := fmt.Sprintf("192.0.2.%d", i+1)
		if _, err := s.Login(ctx, ip, "admin", password, "000000"); !errors.Is(err, ErrBadCode) {
			t.Fatalf("intento TOTP %d: %v", i, err)
		}
	}
	// Inundar seen por encima de maxTrackedCount para forzar el recorte en sweep.
	for i := range maxTrackedCount + 2000 {
		s.limiter.take(fmt.Sprintf("10.%d.%d.%d", (i>>16)&255, (i>>8)&255, i&255), fmt.Sprintf("flood%d", i), *now)
	}
	var te *ThrottledError
	if _, err := s.Login(ctx, "198.51.100.77", "admin", password, code()); !errors.As(err, &te) {
		t.Errorf("el límite TOTP fue expulsado por la avalancha de IPs: %v", err)
	}
	*now = now.Add(attemptWindow)
	if _, err := s.Login(ctx, "198.51.100.77", "admin", password, code()); err != nil {
		t.Errorf("tras vencer la ventana debía entrar: %v", err)
	}
}

func wantField(t *testing.T, what string, err error, field string) {
	t.Helper()
	var ie *InputError
	if !errors.As(err, &ie) || ie.Field != field {
		t.Errorf("%s: %v; quería un error en %s", what, err, field)
	}
}

func TestManagingTheFactor(t *testing.T) {
	s, now, u, code, old := enrolled(t)
	if _, _, err := s.BeginTOTP(ctx, "1", u, password); !fault.Is(err, fault.KindConflict) {
		t.Errorf("reemplazó uno activo sin pedir el código: %v", err)
	}
	if _, err := s.ConfirmTOTP(ctx, u, "", code()); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
	_, err := s.RenewRecoveryCodes(ctx, "1", u, "mala mala mala", code())
	wantField(t, "contraseña", err, "password")
	_, err = s.RenewRecoveryCodes(ctx, "1", u, password, "")
	wantField(t, "sin código", err, "code")
	codes, err := s.RenewRecoveryCodes(ctx, "1", u, password, code())
	if err != nil || len(codes) != codeCount {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	if _, err := s.Login(ctx, "2", "admin", password, old[1]); !errors.Is(err, ErrBadCode) {
		t.Errorf("un código anterior siguió valiendo: %v", err)
	}
	mine, _ := s.OpenSession(ctx, u)
	other, _ := s.OpenSession(ctx, u)
	wantField(t, "quitar sin código", s.DisableTOTP(ctx, "3", u, mine, password, "111111"), "code")
	if err := s.DisableTOTP(ctx, "3", u, mine, password, codes[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, mine); err != nil {
		t.Error("cerró la sesión desde la que se hizo")
	}
	if _, err := s.Authenticate(ctx, other); !errors.Is(err, ErrNoSession) {
		t.Error("dejó otra sesión abierta")
	}
	if _, err := s.Login(ctx, "4", "admin", password, ""); err != nil {
		t.Errorf("sin segundo factor: %v", err)
	}
	for _, err := range []error{s.DisableTOTP(ctx, "3", u, "", password, ""), second(s.ResetTOTP(ctx, u.ID))} {
		if !fault.Is(err, fault.KindConflict) {
			t.Errorf("%v", err)
		}
	}
	if _, err := s.RenewRecoveryCodes(ctx, "3", u, password, ""); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
	if _, err := s.ResetTOTP(ctx, "nadie"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func TestResetAndRequiredRoles(t *testing.T) {
	s, _, admin, _, _ := enrolled(t)
	ana, err := s.CreateUser(ctx, "ana", password, store.RoleOperator, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetRequiredRoles(ctx, ana, []store.Role{store.RoleOperator}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("se dejó fuera a sí misma: %v", err)
	}
	wantField(t, "rol inventado", s.SetRequiredRoles(ctx, admin, []store.Role{"dios"}), "totp_required_roles")
	if err := s.SetRequiredRoles(ctx, admin, []store.Role{store.RoleAdmin, store.RoleOperator, store.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if err := s.Enforce(ctx, ana); !errors.Is(err, ErrFactorSetup) {
		t.Errorf("%v", err)
	}
	if err := s.Enforce(ctx, admin); err != nil {
		t.Errorf("%v", err)
	}
	if err := s.Enforce(ctx, store.User{Role: store.RoleViewer}); err != nil {
		t.Errorf("%v", err)
	}
	if err := s.DisableTOTP(ctx, "1", admin, "", password, ""); !fault.Is(err, fault.KindConflict) {
		t.Errorf("quitó un factor obligatorio: %v", err)
	}
	reopened, err := New(s.store, s.key, cheap)
	if err != nil || len(reopened.RequiredRoles()) != 2 {
		t.Errorf("%v %v", reopened.RequiredRoles(), err)
	}
	cookie, _ := s.OpenSession(ctx, admin)
	if _, err := s.ResetTOTP(ctx, admin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, cookie); !errors.Is(err, ErrNoSession) {
		t.Error("restablecer debe cerrar las sesiones")
	}
}

func TestChangePassword(t *testing.T) {
	s, _, u, code, _ := enrolled(t)
	old, _ := s.OpenSession(ctx, u)
	const next = "otra clave larga"
	for field, try := range map[string]func() error{
		"new_password": func() error { _, err := s.ChangePassword(ctx, "1", u, password, "corta", code()); return err },
		"password":     func() error { _, err := s.ChangePassword(ctx, "1", u, "mala mala mala", next, code()); return err },
		"code":         func() error { _, err := s.ChangePassword(ctx, "1", u, password, next, ""); return err },
	} {
		wantField(t, field, try(), field)
	}
	_, err := s.ChangePassword(ctx, "1", u, password, password, code())
	wantField(t, "la misma", err, "new_password")
	cookie, err := s.ChangePassword(ctx, "2", u, password, next, code())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, old); !errors.Is(err, ErrNoSession) {
		t.Error("la sesión anterior sigue viva")
	}
	if _, err := s.Authenticate(ctx, cookie); err != nil {
		t.Error("la sesión nueva no vale")
	}
	var te *ThrottledError
	fresh, _ := s.store.UserByID(ctx, u.ID)
	for range maxPerAccount {
		_, _ = s.ChangePassword(ctx, "5", fresh, "mala mala mala", next+"x", "")
	}
	if _, err := s.ChangePassword(ctx, "5", fresh, next, next+"x", code()); !errors.As(err, &te) {
		t.Errorf("sin límite de intentos: %v", err)
	}
}

func TestSetupCode(t *testing.T) {
	s, _ := service(t)
	if _, err := s.SetupWithCode(ctx, "1", "", "admin", password); !errors.Is(err, ErrSetupCode) {
		t.Errorf("sin código generado: %v", err)
	}
	first := s.NewSetupCode()
	code := s.NewSetupCode()
	if first == code || !regexp.MustCompile(`^[A-Z2-7]{4}-[A-Z2-7]{4}-[A-Z2-7]{4}$`).MatchString(code) {
		t.Errorf("%s %s", first, code)
	}
	if _, err := s.SetupWithCode(ctx, "1", first, "admin", password); !errors.Is(err, ErrSetupCode) {
		t.Errorf("el código anterior siguió valiendo: %v", err)
	}
	_, err := s.SetupWithCode(ctx, "2", code, "admin", "corta")
	wantField(t, "un dato malo no gasta el código", err, "password")
	if u, err := s.SetupWithCode(ctx, "2", " "+strings.ToLower(code)+" ", "admin", password); err != nil || u.Role != store.RoleAdmin {
		t.Fatalf("%+v %v", u, err)
	}
	if _, err := s.SetupWithCode(ctx, "2", code, "otro", password); !errors.Is(err, store.ErrAlreadySetup) {
		t.Errorf("%v", err)
	}
	s, _ = service(t)
	s.NewSetupCode()
	var te *ThrottledError
	for range maxPerAccount {
		_, _ = s.SetupWithCode(ctx, "1", "AAAA-AAAA-AAAA", "admin", password)
	}
	if _, err := s.SetupWithCode(ctx, "1", "AAAA-AAAA-AAAA", "admin", password); !errors.As(err, &te) {
		t.Errorf("sin límite de intentos: %v", err)
	}
}
