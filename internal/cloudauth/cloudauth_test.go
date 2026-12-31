package cloudauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const (
	dropboxTestKey = "abcde12345fghij"
	onedriveTestID = "11111111-2222-3333-4444-555555555555"
)

// fake es un Dropbox y un Microsoft de mentira en 127.0.0.1; answer decide qué contesta cada ruta.
func fake(t *testing.T, answer func(path string, form url.Values, auth string) (int, string)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(data))
		status, body := answer(r.URL.Path, form, r.Header.Get("Authorization"))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	c := New()
	c.HTTP = srv.Client()
	c.DropboxTokenURL, c.DropboxAccountURL = srv.URL+"/db/token", srv.URL+"/db/account"
	c.DeviceURL, c.TokenURL, c.AppRootURL = srv.URL+"/ms/device", srv.URL+"/ms/token", srv.URL+"/ms/approot"
	return c
}

func TestDropboxAddressUsesPKCEWithoutRedirect(t *testing.T) {
	c := New()
	u, err := url.Parse(c.DropboxAddress(dropboxTestKey, "verificador"))
	if err != nil || u.Scheme != "https" || u.Host != "www.dropbox.com" {
		t.Fatal(u, err)
	}
	q := u.Query()
	sum := sha256.Sum256([]byte("verificador"))
	if q.Get("client_id") != dropboxTestKey || q.Get("token_access_type") != "offline" || q.Get("code_challenge_method") != "S256" ||
		q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) || q.Get("response_type") != "code" ||
		q.Has("redirect_uri") || strings.Contains(u.String(), "verificador") {
		t.Errorf("%s", u)
	}
	if q.Get("scope") != "account_info.read files.metadata.read files.metadata.write files.content.read files.content.write" {
		t.Errorf("%q", q.Get("scope"))
	}
}

func TestDropboxExchangeSendsNoSecret(t *testing.T) {
	c := fake(t, func(path string, form url.Values, auth string) (int, string) {
		if path != "/db/token" || form.Has("client_secret") || auth != "" || form.Get("client_id") != dropboxTestKey {
			t.Errorf("%s %v %q", path, form, auth)
		}
		if form.Get("code") != "codigo-bueno-123" || form.Get("code_verifier") != "v" {
			return 400, `{"error":"invalid_grant"}`
		}
		return 200, `{"access_token":"a","refresh_token":"r","expires_in":14400,"scope":"` + dropboxScopes + `"}`
	})
	got, err := c.DropboxExchange(context.Background(), dropboxTestKey, "codigo-bueno-123", "v")
	if err != nil || got.Access != "a" || got.Refresh != "r" {
		t.Fatal(got, err)
	}
	if _, err := c.DropboxExchange(context.Background(), dropboxTestKey, "codigo-malo-123", "v"); !errors.Is(err, ErrCode) {
		t.Error(err)
	}
}

func TestDropboxExchangeWantsEveryPermissionAndARefreshToken(t *testing.T) {
	answer := `{"access_token":"a","refresh_token":"r","expires_in":1,"scope":"account_info.read files.metadata.read"}`
	c := fake(t, func(string, url.Values, string) (int, string) { return 200, answer })
	if _, err := c.DropboxExchange(context.Background(), dropboxTestKey, "codigo-bueno-123", "v"); !errors.Is(err, ErrScope) {
		t.Error(err)
	}
	answer = `{"access_token":"a","expires_in":1,"scope":"` + dropboxScopes + `"}`
	if _, err := c.DropboxExchange(context.Background(), dropboxTestKey, "codigo-bueno-123", "v"); err == nil {
		t.Error("sin token de renovación no vale")
	}
}

func TestOneDriveDeviceFlow(t *testing.T) {
	state := `authorization_pending`
	uri := "https://microsoft.com/devicelogin"
	c := fake(t, func(path string, form url.Values, _ string) (int, string) {
		if form.Get("client_id") != onedriveTestID || form.Has("client_secret") {
			t.Errorf("%v", form)
		}
		switch path {
		case "/ms/device":
			if form.Get("scope") != "Files.ReadWrite.AppFolder offline_access" {
				t.Errorf("%q", form.Get("scope"))
			}
			return 200, `{"device_code":"d","user_code":"ABCD","verification_uri":"` + uri + `","expires_in":900,"interval":5}`
		default:
			if state != "" {
				return 400, `{"error":"` + state + `","error_description":"secreto"}`
			}
			return 200, `{"access_token":"a","refresh_token":"r","expires_in":3600}`
		}
	})
	d, err := c.RequestCode(context.Background(), onedriveTestID)
	if err != nil || d.UserCode != "ABCD" || d.DeviceCode != "d" {
		t.Fatal(d, err)
	}
	for in, want := range map[string]error{"authorization_pending": ErrPending, "slow_down": ErrSlowDown, "authorization_declined": ErrDenied, "expired_token": ErrExpired} {
		state = in
		if _, err := c.Poll(context.Background(), onedriveTestID, "d"); !errors.Is(err, want) || strings.Contains(err.Error(), "secreto") {
			t.Errorf("%s: %v", in, err)
		}
	}
	state = ""
	if tok, err := c.Poll(context.Background(), onedriveTestID, "d"); err != nil || tok.Refresh != "r" {
		t.Error(tok, err)
	}
	uri = "https://evil.example/devicelogin"
	if _, err := c.RequestCode(context.Background(), onedriveTestID); !errors.Is(err, ErrVerificationURL) {
		t.Error(err)
	}
}

func TestRefresh(t *testing.T) {
	c := fake(t, func(path string, form url.Values, _ string) (int, string) {
		if form.Get("grant_type") != "refresh_token" || form.Has("client_secret") {
			t.Errorf("%v", form)
		}
		if form.Get("refresh_token") == "muerto" {
			return 400, `{"error":"invalid_grant"}`
		}
		if path == "/ms/token" {
			return 200, `{"access_token":"a","refresh_token":"r2","expires_in":3600}`
		}
		return 200, `{"access_token":"a","expires_in":14400}`
	})
	if tok, err := c.Refresh(context.Background(), Dropbox, dropboxTestKey, "r"); err != nil || tok.Refresh != "" {
		t.Error(tok, err)
	}
	if tok, err := c.Refresh(context.Background(), OneDrive, onedriveTestID, "r"); err != nil || tok.Refresh != "r2" {
		t.Error(tok, err)
	}
	if _, err := c.Refresh(context.Background(), OneDrive, onedriveTestID, "muerto"); !errors.Is(err, ErrInvalidGrant) {
		t.Error(err)
	}
}

func TestAccount(t *testing.T) {
	c := fake(t, func(path string, _ url.Values, auth string) (int, string) {
		if auth != "Bearer a" {
			return 401, `{}`
		}
		if path == "/db/account" {
			return 200, `{"email":"ana@example.com"}`
		}
		return 200, `{"id":"RAIZ!1","parentReference":{"driveId":"d1","driveType":"personal"},"createdBy":{"user":{"displayName":"Ana"}}}`
	})
	if a, err := c.Account(context.Background(), Dropbox, "a"); err != nil || a.Name != "ana@example.com" {
		t.Error(a, err)
	}
	if a, err := c.Account(context.Background(), OneDrive, "a"); err != nil || a != (Account{Name: "Ana", DriveID: "d1", DriveType: "personal", RootID: "RAIZ!1"}) {
		t.Error(a, err)
	}
	if _, err := c.Account(context.Background(), OneDrive, "otro"); err == nil {
		t.Error("un rechazo no es una cuenta")
	}
}

func TestValidIDs(t *testing.T) {
	for _, c := range []struct {
		provider, id string
		ok           bool
	}{
		{Dropbox, dropboxTestKey, true}, {Dropbox, "CON ESPACIOS", false}, {Dropbox, "a", false},
		{OneDrive, onedriveTestID, true}, {OneDrive, dropboxTestKey, false}, {"otro", dropboxTestKey, false},
	} {
		if ValidID(c.provider, c.id) != c.ok {
			t.Errorf("%s %q", c.provider, c.id)
		}
	}
}
