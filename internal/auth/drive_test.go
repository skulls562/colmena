package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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

func TestDriveTokenDoesNotBlockOtherUsersDuringRefresh(t *testing.T) {
	s, _ := service(t)
	admin, err := s.Setup(ctx, "admin", password)
	if err != nil {
		t.Fatal(err)
	}
	ana, err := s.create("ana", password, store.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	cred := google.Credential{ClientID: "123-abc.apps.googleusercontent.com", ClientSecret: "GOCSPX-secreto"}
	if err := s.SetGoogleCredential(ctx, cred); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		u     store.User
		sub   string
		token string
	}{
		{admin, "sub-admin", "renovar-admin"},
		{ana, "sub-ana", "renovar-ana"},
	} {
		if err := s.store.LinkGoogle(ctx, store.GoogleAccount{
			UserID:        x.u.ID,
			Subject:       x.sub,
			Email:         x.sub + "@ejemplo.com",
			SealedRefresh: s.SealSecret("google.refresh."+x.u.ID, x.token),
			DriveState:    store.DriveOK,
		}); err != nil {
			t.Fatal(err)
		}
	}

	adminStarted := make(chan struct{})
	releaseAdmin := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rt := r.PostFormValue("refresh_token")
		if rt == "renovar-admin" {
			once.Do(func() { close(adminStarted) })
			<-releaseAdmin
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-admin", "expires_in": 3600})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-ana", "expires_in": 3600})
	}))
	defer srv.Close()
	t.Cleanup(func() {
		select {
		case <-releaseAdmin:
		default:
			close(releaseAdmin)
		}
	})
	s.Google.HTTP, s.Google.TokenURL = srv.Client(), srv.URL

	adminErr := make(chan error, 1)
	go func() {
		_, err := s.DriveToken(ctx, admin.ID)
		adminErr <- err
	}()
	<-adminStarted

	// Mientras admin espera la respuesta HTTP de Google, ana renueva y desconecta sin bloquearse.
	done := make(chan error, 1)
	go func() {
		tok, err := s.DriveToken(ctx, ana.ID)
		if err != nil {
			done <- err
			return
		}
		if tok.Access != "tok-ana" {
			done <- errors.New("token inesperado: " + tok.Access)
			return
		}
		done <- s.DisconnectDrive(ctx, ana.ID)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ana falló mientras admin renovaba: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("DriveToken o DisconnectDrive de ana se bloqueó esperando a admin")
	}

	// Desconectar a admin mientras su renovación está en vuelo tampoco bloquea ni deja token en caché.
	if err := s.DisconnectDrive(ctx, admin.ID); err != nil {
		t.Fatal(err)
	}
	close(releaseAdmin)
	if err := <-adminErr; !errors.Is(err, ErrNoDrive) {
		t.Fatalf("tras desconectar en vuelo, DriveToken devolvió: %v", err)
	}
	s.driveMu.Lock()
	_, cached := s.drive[admin.ID]
	s.driveMu.Unlock()
	if cached {
		t.Fatal("quedó el token de admin en caché tras desconectar en vuelo")
	}
}
