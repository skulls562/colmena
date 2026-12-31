package cloud

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

type fakeTokens struct {
	provider string
	access   auth.CloudAccess
}

func (f fakeTokens) CloudLink(context.Context, string) (string, string, string, error) {
	return f.provider, store.DriveOK, "ana", nil
}
func (f fakeTokens) DriveToken(context.Context, string) (auth.DriveAccess, error) {
	return auth.DriveAccess{Access: "acceso-drive", Refresh: "renovar-drive"}, nil
}
func (f fakeTokens) CloudToken(context.Context, string) (auth.CloudAccess, error) {
	return f.access, nil
}

// La conexión de cada proveedor llega a rclone por el entorno, sin secreto de app y sin nada en los argumentos.
func TestEveryProviderReachesRclone(t *testing.T) {
	access := auth.CloudAccess{ClientID: "la-app", Access: "acceso-secreto", Refresh: "renovar-secreto", Expires: time.Unix(2000000000, 0),
		DriveID: "d1", DriveType: "personal", RootID: "RAIZ1"}
	for provider, want := range map[string][]string{
		"":         {"TYPE=drive", "SCOPE=drive.file"},
		"drive":    {"TYPE=drive", "SCOPE=drive.file"},
		"dropbox":  {"TYPE=dropbox", "CLIENT_ID=la-app"},
		"onedrive": {"TYPE=onedrive", "CLIENT_ID=la-app", "DRIVE_ID=d1", "DRIVE_TYPE=personal", "ROOT_FOLDER_ID=d1#RAIZ1"},
	} {
		var args, env []string
		access.Provider = provider
		r := &Rclone{Dir: t.TempDir(), Fetch: &fakeFetch{}, Backend: AccountBackend(fakeTokens{provider, access})}
		r.run = func(_ context.Context, _ string, a, e []string, stdin io.Reader, stdout io.Writer) error {
			args, env = append(args, a...), e
			if a[0] == "obscure" {
				_, err := io.Copy(stdout, stdin)
				return err
			}
			return &exitError{1, "falló con acceso-secreto y renovar-secreto"}
		}
		remote, err := r.Connect(context.Background(), "u1", testKey)
		if err != nil {
			t.Fatalf("%q: %v", provider, err)
		}
		err = remote.Put(context.Background(), "local", "a/b.tar.zst")
		if err == nil || ((provider == "dropbox" || provider == "onedrive") && strings.Contains(err.Error(), "secreto")) {
			t.Errorf("%q: %v", provider, err)
		}
		for _, w := range want {
			if !slices.Contains(env, "RCLONE_CONFIG_COLMENABASE_"+w) {
				t.Errorf("%q: falta %s", provider, w)
			}
		}
		if (provider == "dropbox" || provider == "onedrive") && slices.ContainsFunc(env, func(v string) bool { return strings.HasPrefix(v, "RCLONE_CONFIG_COLMENABASE_CLIENT_SECRET") }) {
			t.Errorf("%q: no hay secreto de app", provider)
		}
		for _, a := range args {
			if strings.Contains(a, "secreto") {
				t.Errorf("%q: secreto en los argumentos: %q", provider, a)
			}
		}
	}
}

// Si la cuenta cambia de nube entre preguntar cuál usa y pedir su acceso, el token va a la suya y no a la de antes.
func TestTokenGoesToItsOwnProvider(t *testing.T) {
	access := auth.CloudAccess{Provider: "onedrive", ClientID: "la-app", Access: "a", Refresh: "r", DriveID: "d1", DriveType: "personal", RootID: "RAIZ1"}
	env, _, err := AccountBackend(fakeTokens{"dropbox", access})(context.Background(), "u1")
	if err != nil || env["type"] != "onedrive" || env["drive_id"] != "d1" {
		t.Errorf("%v %v", env, err)
	}
}

func TestFullAndBusyNameTheirProvider(t *testing.T) {
	for _, c := range []struct {
		name, stderr string
		want         error
	}{
		{"Dropbox", "upload failed: path/insufficient_space/..", ErrFull},
		{"Dropbox", "too_many_write_operations/", ErrBusy},
		{"OneDrive", "quotaLimitReached: the user has reached their quota limit", ErrFull},
		{"OneDrive", "activityLimitReached: throttled", ErrBusy},
	} {
		err := classify(&exitError{1, c.stderr}, c.name)
		e, ok := fault.As(err)
		if !errors.Is(err, c.want) || !ok || !strings.Contains(e.Message, c.name) || e.Params["provider"] != c.name {
			t.Errorf("%s: %v %+v", c.name, err, e)
		}
	}
}

// La sincronización necesita las fechas de Google: con otra nube se niega y lo dice, sin llegar a conectar.
func TestSyncNeedsDrive(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, provider := range []string{"dropbox", "onedrive"} {
		svc, err := New(Options{Store: db, Sealer: fakeSealer{}, Accounts: &fakeAccounts{state: store.DriveOK, provider: provider},
			Log: slog.New(slog.DiscardHandler), Dir: t.TempDir(),
			Connect: func(context.Context, string, Key) (Remote, error) {
				t.Error("no debía conectar")
				return stubRemote{}, nil
			}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.Open(context.Background(), "u1")
		if e, ok := fault.As(err); !ok || e.Code != "sync.provider" {
			t.Errorf("%s: %v", provider, err)
		}
	}
}
