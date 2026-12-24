package auth

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/store"
)

var (
	ctx   = context.Background()
	cheap = Params{MemoryKB: 64, Time: 1, Threads: 1}
)

const password = "una clave larga"

func service(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := New(db, bytes.Repeat([]byte{7}, keyBytes), cheap)
	if err != nil {
		t.Fatal(err)
	}
	now := time.UnixMilli(1_800_000_000_000)
	s.now = func() time.Time { return now }
	return s, &now
}

func TestHashAndVerify(t *testing.T) {
	a, b := Hash(password, cheap), Hash(password, cheap)
	if a == b || !strings.HasPrefix(a, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Errorf("huella: %s", a)
	}
	if ok, err := Verify(password, a); err != nil || !ok {
		t.Error("la contraseña buena debe valer")
	}
	if ok, _ := Verify(password+"x", a); ok {
		t.Error("la contraseña mala no debe valer")
	}
	for _, bad := range []string{"", "x", strings.Replace(a, "argon2id", "argon2i", 1), strings.Replace(a, "m=64", "m=99999999", 1),
		strings.Replace(a, "t=1", "t=0", 1), strings.Replace(a, "m=64", "z", 1), a[:len(a)-4], strings.Replace(a, "v=19", "v=1", 1)} {
		if ok, err := Verify(password, bad); ok || err == nil {
			t.Errorf("huella rota aceptada: %q", bad)
		}
	}
	if DefaultParams.MemoryKB < 19<<10 || DefaultParams.Time < 2 {
		t.Error("los costes por defecto están por debajo de lo recomendado")
	}
}

func TestSetupOnlyOnce(t *testing.T) {
	s, _ := service(t)
	u, err := s.Setup(ctx, " Admin ", password)
	if err != nil || u.Username != "admin" || u.Role != store.RoleAdmin {
		t.Fatalf("%+v, %v", u, err)
	}
	if _, err := s.Setup(ctx, "otro", password); !errors.Is(err, store.ErrAlreadySetup) {
		t.Errorf("segunda configuración: %v", err)
	}
}

func TestAccountValidation(t *testing.T) {
	s, _ := service(t)
	cases := []struct{ user, pass, role, field string }{
		{"ab", password, "admin", "username"}, {"con espacio", password, "admin", "username"}, {"ñandú", password, "admin", "username"},
		{"admin", "corta", "admin", "password"}, {"admin", strings.Repeat("a", 129), "admin", "password"},
		{"unnombrelargo", "UnNombreLargo", "admin", "password"}, {"admin", password, "root", "role"}, {"admin", password, "", "role"},
	}
	for _, c := range cases {
		_, err := s.CreateUser(ctx, c.user, c.pass, store.Role(c.role))
		var ie *InputError
		if !errors.As(err, &ie) || ie.Field != c.field {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestLoginAndSessions(t *testing.T) {
	s, now := service(t)
	u, _ := s.Setup(ctx, "admin", password)
	in, err := s.Login(ctx, "1.1.1.1", "ADMIN", password, "")
	if err != nil || in.User.ID != u.ID || !in.Known {
		t.Fatalf("%v", err)
	}
	cookie := in.Cookie
	if who, err := s.Authenticate(ctx, cookie); err != nil || who.ID != u.ID {
		t.Errorf("%v", err)
	}
	token, _, _ := strings.Cut(cookie, ".")
	for _, bad := range []string{"", ".", token, token + ".", token + ".AAAA", "x" + cookie, cookie + "x"} {
		if _, err := s.Authenticate(ctx, bad); !errors.Is(err, ErrNoSession) {
			t.Errorf("cookie %q: %v", bad, err)
		}
	}
	// Con otra clave de firma ninguna cookie vale, aunque la sesión exista.
	other, _ := New(s.store, bytes.Repeat([]byte{8}, keyBytes), cheap)
	if _, err := other.Authenticate(ctx, cookie); !errors.Is(err, ErrNoSession) {
		t.Error("aceptó una firma ajena")
	}
	*now = now.Add(SessionIdle - time.Hour)
	if _, err := s.Authenticate(ctx, cookie); err != nil {
		t.Errorf("sesión en uso: %v", err)
	}
	*now = now.Add(SessionIdle + time.Second)
	if _, err := s.Authenticate(ctx, cookie); !errors.Is(err, ErrNoSession) {
		t.Error("una sesión abandonada debe vencer")
	}

	in, _ = s.Login(ctx, "1.1.1.1", "admin", password, "")
	cookie = in.Cookie
	if err := s.Logout(ctx, cookie); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, cookie); !errors.Is(err, ErrNoSession) {
		t.Error("la sesión cerrada sigue viva")
	}
	if err := s.Logout(ctx, "basura"); err != nil {
		t.Error(err)
	}
}

func TestSessionHasAbsoluteLimit(t *testing.T) {
	s, now := service(t)
	u, _ := s.Setup(ctx, "admin", password)
	cookie, _ := s.OpenSession(ctx, u)
	for range 8 {
		*now = now.Add(24 * time.Hour)
		if _, err := s.Authenticate(ctx, cookie); errors.Is(err, ErrNoSession) {
			if now.Sub(time.UnixMilli(1_800_000_000_000)) <= SessionLifetime {
				t.Error("venció antes de tiempo")
			}
			return
		}
	}
	t.Error("una sesión no puede durar para siempre por usarla")
}

func TestLoginThrottling(t *testing.T) {
	s, now := service(t)
	_, _ = s.Setup(ctx, "admin", password)
	fail := func(ip, user string) error { _, err := s.Login(ctx, ip, user, "mala mala mala", ""); return err }
	for range maxPerAccount {
		if err := fail("1.1.1.1", "admin"); !errors.Is(err, ErrCredentials) {
			t.Fatal(err)
		}
	}
	var te *ThrottledError
	if _, err := s.Login(ctx, "1.1.1.1", "admin", password, ""); !errors.As(err, &te) || te.RetryAfter > attemptWindow {
		t.Errorf("ni la buena debe pasar tras el límite: %v", err)
	}
	if _, err := s.Login(ctx, "2.2.2.2", "admin", password, ""); err != nil {
		t.Errorf("otra dirección no debe quedar bloqueada: %v", err)
	}
	*now = now.Add(attemptWindow)
	if _, err := s.Login(ctx, "1.1.1.1", "admin", password, ""); err != nil {
		t.Errorf("pasada la ventana debe poder entrar: %v", err)
	}
	n := 0
	for i := range 50 {
		if errors.As(fail("3.3.3.3", "usuario"+string(rune('a'+i%26))+string(rune('a'+i/26))), &te) {
			break
		}
		n++
	}
	if n != maxPerAddress {
		t.Errorf("una dirección pudo probar %d usuarios", n)
	}
	if addressKey("2001:db8::1") != addressKey("2001:db8::ffff") || addressKey("::ffff:1.2.3.4") != "1.2.3.4" || addressKey("raro") != "raro" {
		t.Error("agrupación de direcciones incorrecta")
	}
}

func TestLimiterMemoryIsBounded(t *testing.T) {
	var l limiter
	now := time.Now()
	for i := range maxTrackedCount {
		l.take("ip"+string(rune(i+300)), "u", now)
	}
	if len(l.seen) > maxTrackedCount+2 {
		t.Errorf("%d entradas", len(l.seen))
	}
}

func TestUpdateUser(t *testing.T) {
	s, _ := service(t)
	admin, _ := s.Setup(ctx, "admin", password)
	u, err := s.CreateUser(ctx, "ana", password, store.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser(ctx, "ANA", password, store.RoleViewer); !errors.Is(err, store.ErrDuplicate) {
		t.Errorf("duplicado: %v", err)
	}
	cookie, _ := s.OpenSession(ctx, u)
	role, pass, bad := store.RoleOperator, "otra clave larga", store.Role("x")
	if got, err := s.UpdateUser(ctx, u.ID, &role, &pass); err != nil || got.Role != role {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := s.Authenticate(ctx, cookie); !errors.Is(err, ErrNoSession) {
		t.Error("cambiar la contraseña debe cerrar las sesiones")
	}
	if _, err := s.Login(ctx, "1", "ana", pass, ""); err != nil {
		t.Error(err)
	}
	short := "x"
	for _, err := range []error{
		second(s.UpdateUser(ctx, u.ID, &bad, nil)), second(s.UpdateUser(ctx, u.ID, nil, &short)), second(s.UpdateUser(ctx, "nadie", nil, nil)),
		second(s.UpdateUser(ctx, admin.ID, &role, nil)),
	} {
		if err == nil {
			t.Error("debía fallar")
		}
	}
}

func second(_ store.User, err error) error { return err }

func TestLoadKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k")
	a, err := LoadKey(path)
	if err != nil || len(a) != keyBytes {
		t.Fatal(err)
	}
	if b, err := LoadKey(path); err != nil || !bytes.Equal(a, b) {
		t.Error("la clave debe conservarse")
	}
	_ = os.WriteFile(path, []byte("corta"), 0o600)
	if _, err := LoadKey(path); err == nil {
		t.Error("clave dañada aceptada")
	}
	if _, err := LoadKey(filepath.Join(path, "no", "existe")); err == nil {
		t.Error("ruta imposible aceptada")
	}
}

func TestCanceledLoginDoesNotHang(t *testing.T) {
	s, _ := service(t)
	for range maxHashing {
		s.hashing <- struct{}{}
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.hash(c, "x"); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}
