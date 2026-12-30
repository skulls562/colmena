package auth

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/google"
	"github.com/skulls562/colmena/internal/store"
)

func seedDriveAttempt(s *Service, id string, u store.User, cookie string) *googleAttempt {
	now := s.Google.Now()
	a := &googleAttempt{
		link:     true,
		drive:    true,
		userID:   u.ID,
		session:  s.currentToken(cookie),
		identity: &google.Identity{Subject: "sub-" + id, Email: "admin@ejemplo.com"},
		refresh:  "renovar-secreto",
		expires:  now.Add(5 * time.Minute),
		created:  now,
	}
	_ = s.pending.add(id, "", a, now)
	return a
}

func TestDisconnectAndCredentialChangeRaceConfirm(t *testing.T) {
	s, _ := service(t)
	u, err := s.Setup(ctx, "admin", password)
	if err != nil {
		t.Fatal(err)
	}
	cookie, err := s.OpenSession(ctx, u)
	if err != nil {
		t.Fatal(err)
	}

	// DisconnectDrive compitiendo con ConfirmGoogleLink nunca deja Drive conectado.
	for i := range 20 {
		id := "disc-" + string(rune('a'+i))
		seedDriveAttempt(s, id, u, cookie)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, _ = s.ConfirmGoogleLink(ctx, id, u, cookie)
		}()
		go func() {
			defer wg.Done()
			<-start
			if err := s.DisconnectDrive(ctx, u.ID); err != nil {
				t.Errorf("DisconnectDrive: %v", err)
			}
		}()
		close(start)
		wg.Wait()
		if state, _, err := s.Drive(ctx, u.ID); err != nil || state != store.DriveOff {
			t.Fatalf("iter %d: tras desconectar Drive quedó en %q (%v)", i, state, err)
		}
	}

	// SetGoogleCredential compitiendo con ConfirmGoogleLink nunca deja Drive en ok ni conserva caché.
	cred := google.Credential{ClientID: "123-abc.apps.googleusercontent.com", ClientSecret: "GOCSPX-secreto"}
	for i := range 20 {
		id := "cred-" + string(rune('a'+i))
		seedDriveAttempt(s, id, u, cookie)
		s.driveMu.Lock()
		s.drive = map[string]cachedDrive{u.ID: {sealed: "viejo", access: DriveAccess{Access: "acceso"}}}
		s.driveMu.Unlock()
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, _ = s.ConfirmGoogleLink(ctx, id, u, cookie)
		}()
		go func() {
			defer wg.Done()
			<-start
			if err := s.SetGoogleCredential(ctx, cred); err != nil {
				t.Errorf("SetGoogleCredential: %v", err)
			}
		}()
		close(start)
		wg.Wait()
		if state, _, err := s.Drive(ctx, u.ID); err != nil || state == store.DriveOK {
			t.Fatalf("iter %d: tras cambiar la credencial Drive quedó en %q (%v)", i, state, err)
		}
		s.driveMu.Lock()
		cached := len(s.drive)
		s.driveMu.Unlock()
		if cached != 0 {
			t.Fatalf("iter %d: quedó el token de Drive en memoria", i)
		}
	}
}

func TestDriveLinkEnforcesRequiredTOTP(t *testing.T) {
	s, now := service(t)
	admin1, err := s.Setup(ctx, "admin1", password)
	if err != nil {
		t.Fatal(err)
	}
	c1, err := s.OpenSession(ctx, admin1)
	if err != nil {
		t.Fatal(err)
	}
	secret, _, err := s.BeginTOTP(ctx, "1.1.1.1", admin1, password)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := b32.DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmTOTP(ctx, admin1, c1, hotp(raw, uint64(now.Unix()/totpPeriod))); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRequiredRoles(ctx, admin1, []store.Role{store.RoleOwner, store.RoleMember}); err != nil {
		t.Fatal(err)
	}
	admin2, err := s.create("admin2", password, store.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := s.OpenSession(ctx, admin2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartGoogleLink(ctx, "1.1.1.1", "", admin2, c2, password, "", GoogleOptions{Drive: true}); !errors.Is(err, ErrFactorSetup) {
		t.Fatalf("StartGoogleLink sin 2FA obligatorio: %v", err)
	}
	seedDriveAttempt(s, "sin-2fa", admin2, c2)
	if _, err := s.ConfirmGoogleLink(ctx, "sin-2fa", admin2, c2); !errors.Is(err, ErrFactorSetup) {
		t.Fatalf("ConfirmGoogleLink sin 2FA obligatorio: %v", err)
	}
}
