package auth

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/cloudauth"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

const (
	testDropboxKey = "abcde12345fghij"
	testClientID   = "11111111-2222-3333-4444-555555555555"
)

// fakeClouds es un Dropbox y un Microsoft de mentira en 127.0.0.1.
type fakeClouds struct {
	mu       sync.Mutex
	refresh  int    // renovaciones pedidas
	answer   string // lo que Microsoft dice al preguntar por el código
	revoked  bool
	during   func() // se llama mientras se atiende una petición de token
	accounts int
}

func (f *fakeClouds) start(t *testing.T, s *Service) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(data))
		f.mu.Lock()
		during := f.during
		f.during = nil
		f.mu.Unlock()
		if during != nil {
			during()
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		reply := func(status int, body string) { w.WriteHeader(status); _, _ = io.WriteString(w, body) }
		switch {
		case r.URL.Path == "/account":
			reply(200, `{"email":"ana@example.com"}`)
		case r.URL.Path == "/approot":
			reply(200, `{"id":"RAIZ1","parentReference":{"driveId":"d1","driveType":"personal"},"createdBy":{"user":{"displayName":"Ana"}}}`)
		case r.URL.Path == "/device":
			reply(200, `{"device_code":"dev","user_code":"ABCD","verification_uri":"https://microsoft.com/devicelogin","expires_in":900,"interval":1}`)
		case form.Get("grant_type") == "refresh_token":
			f.refresh++
			if f.revoked {
				reply(400, `{"error":"invalid_grant"}`)
				return
			}
			next := ""
			if r.URL.Path == "/token" {
				next = `,"refresh_token":"renovar-` + strings.Repeat("x", f.refresh) + `"`
			}
			reply(200, `{"access_token":"acceso","expires_in":3600`+next+`}`)
		case form.Get("grant_type") == "authorization_code":
			if form.Get("code") != "codigo-bueno-123" {
				reply(400, `{"error":"invalid_grant"}`)
				return
			}
			reply(200, `{"access_token":"acceso","refresh_token":"renovar-dropbox","expires_in":14400,"scope":"account_info.read files.metadata.read files.metadata.write files.content.read files.content.write"}`)
		case f.answer != "":
			reply(400, `{"error":"`+f.answer+`"}`)
		default:
			reply(200, `{"access_token":"acceso","refresh_token":"renovar-ms","expires_in":3600}`)
		}
	}))
	t.Cleanup(srv.Close)
	s.Cloud.HTTP = srv.Client()
	s.Cloud.DropboxTokenURL, s.Cloud.DropboxAccountURL = srv.URL+"/dropbox/token", srv.URL+"/account"
	s.Cloud.DeviceURL, s.Cloud.TokenURL, s.Cloud.AppRootURL = srv.URL+"/device", srv.URL+"/token", srv.URL+"/approot"
	s.Cloud.Builtin = map[string]string{cloudauth.Dropbox: testDropboxKey, cloudauth.OneDrive: testClientID}
}

func cloudService(t *testing.T) (*Service, *fakeClouds, store.User, *time.Time) {
	t.Helper()
	s, clock := service(t)
	f := &fakeClouds{}
	f.start(t, s)
	u, err := s.Setup(ctx, "admin", password)
	if err != nil {
		t.Fatal(err)
	}
	return s, f, u, clock
}

func code(err error) string {
	if e, ok := fault.As(err); ok {
		return e.Code
	}
	return ""
}

func connectDropbox(t *testing.T, s *Service, u store.User) {
	t.Helper()
	if _, err := s.StartCloudLink(ctx, u, cloudauth.Dropbox); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishCloudLink(ctx, u.ID, cloudauth.Dropbox, " codigo-bueno-123\n"); err != nil {
		t.Fatal(err)
	}
}

func TestDropboxLink(t *testing.T) {
	s, f, u, clock := cloudService(t)
	start, err := s.StartCloudLink(ctx, u, cloudauth.Dropbox)
	if err != nil || !strings.HasPrefix(start.URL, "https://www.dropbox.com/oauth2/authorize?") || start.UserCode != "" {
		t.Fatalf("%+v %v", start, err)
	}
	if err := s.FinishCloudLink(ctx, u.ID, cloudauth.Dropbox, "codigo-malo-1234"); code(err) != "cloud.paste_code" {
		t.Errorf("%v", err)
	}
	// Un código equivocado no gasta el intento.
	if err := s.FinishCloudLink(ctx, u.ID, cloudauth.Dropbox, "codigo-bueno-123"); err != nil {
		t.Fatal(err)
	}
	if provider, state, account, err := s.CloudLink(ctx, u.ID); err != nil || provider != cloudauth.Dropbox || state != store.DriveOK || account != "ana@example.com" {
		t.Errorf("%s %s %s %v", provider, state, account, err)
	}
	stored, err := s.store.CloudLinkByUser(ctx, u.ID)
	if err != nil || strings.Contains(stored.Sealed, "renovar") {
		t.Errorf("el token va cifrado: %+v %v", stored, err)
	}
	a, err := s.CloudToken(ctx, u.ID)
	if err != nil || a.Access != "acceso" || a.Refresh != "renovar-dropbox" || a.ClientID != testDropboxKey || f.refresh != 1 {
		t.Errorf("%+v %v %d", a, err, f.refresh)
	}
	// El de acceso se reutiliza mientras le quede margen.
	if _, err := s.CloudToken(ctx, u.ID); err != nil || f.refresh != 1 {
		t.Error(err, f.refresh)
	}
	*clock = clock.Add(2 * time.Hour)
	if _, err := s.CloudToken(ctx, u.ID); err != nil || f.refresh != 2 {
		t.Error(err, f.refresh)
	}
	f.revoked = true
	*clock = clock.Add(2 * time.Hour)
	if _, err := s.CloudToken(ctx, u.ID); code(err) != "cloud.link_broken" {
		t.Error(err)
	}
	if _, state, _, err := s.CloudLink(ctx, u.ID); err != nil || state != store.DriveBroken {
		t.Error(state, err)
	}
}

func TestOneDriveLinkAndRotation(t *testing.T) {
	s, f, u, clock := cloudService(t)
	start, err := s.StartCloudLink(ctx, u, cloudauth.OneDrive)
	if err != nil || start.UserCode != "ABCD" || start.VerificationURL == "" || start.URL != "" {
		t.Fatalf("%+v %v", start, err)
	}
	// Antes del intervalo no se pregunta a Microsoft.
	f.answer = "authorization_declined"
	if done, _, err := s.PollCloudLink(ctx, u.ID, cloudauth.OneDrive); done || err != nil {
		t.Fatal(done, err)
	}
	f.answer = "authorization_pending"
	*clock = clock.Add(2 * time.Second)
	if done, _, err := s.PollCloudLink(ctx, u.ID, cloudauth.OneDrive); done || err != nil {
		t.Fatal(done, err)
	}
	f.answer = ""
	*clock = clock.Add(2 * time.Second)
	if done, _, err := s.PollCloudLink(ctx, u.ID, cloudauth.OneDrive); !done || err != nil {
		t.Fatal(done, err)
	}
	a, err := s.CloudToken(ctx, u.ID)
	if err != nil || a.DriveID != "d1" || a.DriveType != "personal" || a.RootID != "RAIZ1" || a.Refresh != "renovar-x" {
		t.Fatalf("%+v %v", a, err)
	}
	// El token de renovación nuevo se guarda: el siguiente canje lo usa.
	*clock = clock.Add(2 * time.Hour)
	if a, err = s.CloudToken(ctx, u.ID); err != nil || a.Refresh != "renovar-xx" {
		t.Fatalf("%+v %v", a, err)
	}
	stored, _ := s.store.CloudLinkByUser(ctx, u.ID)
	plain, err := s.OpenSecret(cloudSecret(cloudauth.OneDrive, u.ID), stored.Sealed)
	if err != nil || plain != "renovar-xx" {
		t.Errorf("%q %v", plain, err)
	}
}

func TestCloudAttemptsDoNotOutliveDisconnect(t *testing.T) {
	s, f, u, _ := cloudService(t)
	if _, err := s.StartCloudLink(ctx, u, cloudauth.Dropbox); err != nil {
		t.Fatal(err)
	}
	f.during = func() {
		if err := s.DisconnectCloud(ctx, u.ID); err != nil {
			t.Error(err)
		}
	}
	if err := s.FinishCloudLink(ctx, u.ID, cloudauth.Dropbox, "codigo-bueno-123"); code(err) != "cloud.attempt" {
		t.Errorf("%v", err)
	}
	if provider, _, _, err := s.CloudLink(ctx, u.ID); err != nil || provider != "" {
		t.Errorf("%q %v", provider, err)
	}
	// Desconectar mientras se renueva no devuelve el acceso.
	connectDropbox(t, s, u)
	f.during = func() { _ = s.DisconnectCloud(ctx, u.ID) }
	if _, err := s.CloudToken(ctx, u.ID); code(err) != "cloud.no_link" {
		t.Errorf("%v", err)
	}
}

func TestCloudExcludesDriveAndNeedsAnApp(t *testing.T) {
	s, _, u, _ := cloudService(t)
	g := store.GoogleAccount{UserID: u.ID, Subject: "s", Email: "a@b.c", SealedRefresh: "x", DriveState: store.DriveOK, LinkedAt: time.Now()}
	if err := s.store.LinkGoogle(ctx, g); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartCloudLink(ctx, u, cloudauth.Dropbox); code(err) != "cloud.other_provider" {
		t.Errorf("%v", err)
	}
	if provider, state, _, err := s.CloudLink(ctx, u.ID); err != nil || provider != "drive" || state != store.DriveOK {
		t.Errorf("%q %q %v", provider, state, err)
	}
	if err := s.DisconnectCloud(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	s.Cloud.Builtin = map[string]string{}
	if _, err := s.StartCloudLink(ctx, u, cloudauth.Dropbox); code(err) != "cloud.app_missing" {
		t.Errorf("%v", err)
	}
	// Con una propia pegada en Colmena sí; cambiarla obliga a volver a conectar.
	if err := s.SetCloudCredential(ctx, cloudauth.Dropbox, "mala"); err == nil {
		t.Error("se admitió una app key mal escrita")
	}
	if err := s.SetCloudCredential(ctx, cloudauth.Dropbox, testDropboxKey); err != nil {
		t.Fatal(err)
	}
	connectDropbox(t, s, u)
	if _, err := s.StartGoogleLink(ctx, "1.2.3.4", "", u, "", password, "", GoogleOptions{Drive: true}); code(err) != "cloud.other_provider" {
		t.Errorf("Drive con Dropbox conectado: %v", err)
	}
	if err := s.SetCloudCredential(ctx, cloudauth.Dropbox, ""); err != nil {
		t.Fatal(err)
	}
	if _, state, _, err := s.CloudLink(ctx, u.ID); err != nil || state != store.DriveBroken {
		t.Errorf("%q %v", state, err)
	}
}

// Con una nube conectada, otra se niega al empezar y también si el intento ya estaba abierto; la que hay se queda.
func TestCloudsDoNotReplaceEachOther(t *testing.T) {
	s, f, u, clock := cloudService(t)
	if _, err := s.StartCloudLink(ctx, u, cloudauth.OneDrive); err != nil {
		t.Fatal(err)
	}
	f.during = func() {
		if err := s.store.SaveCloudLink(ctx, store.CloudLink{UserID: u.ID, Provider: cloudauth.Dropbox, Sealed: "x", State: store.DriveOK, LinkedAt: *clock}); err != nil {
			t.Error(err)
		}
	}
	*clock = clock.Add(2 * time.Second)
	if _, _, err := s.PollCloudLink(ctx, u.ID, cloudauth.OneDrive); code(err) != "cloud.other_provider" {
		t.Errorf("%v", err)
	}
	if _, err := s.StartCloudLink(ctx, u, cloudauth.OneDrive); code(err) != "cloud.other_provider" {
		t.Errorf("%v", err)
	}
	if provider, _, _, err := s.CloudLink(ctx, u.ID); err != nil || provider != cloudauth.Dropbox {
		t.Errorf("%q %v", provider, err)
	}
	connectDropbox(t, s, u) // la misma se puede volver a conectar
}

// Un permiso dado a una app que se cambió mientras tanto no se guarda.
func TestCloudLinkNeedsTheCurrentApp(t *testing.T) {
	s, f, u, clock := cloudService(t)
	other := "99999999-2222-3333-4444-555555555555"
	f.during = func() { // Microsoft está dando el código
		if err := s.SetCloudCredential(ctx, cloudauth.OneDrive, other); err != nil {
			t.Error(err)
		}
	}
	if _, err := s.StartCloudLink(ctx, u, cloudauth.OneDrive); err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(2 * time.Second)
	if _, _, err := s.PollCloudLink(ctx, u.ID, cloudauth.OneDrive); code(err) != "cloud.attempt" {
		t.Errorf("%v", err)
	}
	if provider, _, _, err := s.CloudLink(ctx, u.ID); err != nil || provider != "" {
		t.Errorf("%q %v", provider, err)
	}
}

// Dos peticiones a la vez con el acceso caducado renuevan una sola vez, y lo que queda en memoria es lo guardado.
func TestConcurrentRefreshesTakeTurns(t *testing.T) {
	s, f, u, clock := cloudService(t)
	if _, err := s.StartCloudLink(ctx, u, cloudauth.OneDrive); err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(2 * time.Second)
	if done, _, err := s.PollCloudLink(ctx, u.ID, cloudauth.OneDrive); !done || err != nil {
		t.Fatal(done, err)
	}
	f.during = func() { time.Sleep(50 * time.Millisecond) }
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if a, err := s.CloudToken(ctx, u.ID); err != nil || a.Refresh != "renovar-x" {
				t.Errorf("%+v %v", a, err)
			}
		})
	}
	wg.Wait()
	if f.refresh != 1 {
		t.Errorf("%d renovaciones", f.refresh)
	}
}

// Empezar un intento olvida los caducados de cualquier cuenta: no se quedan en memoria.
func TestExpiredCloudAttemptsAreForgotten(t *testing.T) {
	s, _, u, clock := cloudService(t)
	s.cloudTries = map[string]*cloudAttempt{"otra": {provider: cloudauth.Dropbox, expires: *clock}}
	if _, err := s.StartCloudLink(ctx, u, cloudauth.Dropbox); err != nil {
		t.Fatal(err)
	}
	if len(s.cloudTries) != 1 || s.cloudTries[u.ID] == nil {
		t.Errorf("%v", s.cloudTries)
	}
}
