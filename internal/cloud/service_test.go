package cloud

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/store"
)

// El nombre de una copia traída dice en qué zona va su hora, sea cual sea la de este equipo.
func TestCopyNameSaysItsZone(t *testing.T) {
	at := time.Date(2026, 12, 30, 11, 48, 0, 0, time.FixedZone("", -5*3600))
	if got := copyName("Google Drive", Copy{CreatedAt: at}); got != "Google Drive 2026-12-30 16:48 UTC" {
		t.Error(got)
	}
}

type fakeSealer struct{ failOpen bool }

func (f fakeSealer) SealSecret(name, secret string) string { return name + ":" + secret }
func (f fakeSealer) OpenSecret(name, sealed string) (string, error) {
	if f.failOpen {
		return "", errors.New("unreadable")
	}
	v, ok := strings.CutPrefix(sealed, name+":")
	if !ok {
		return "", errors.New("bad seal")
	}
	return v, nil
}

type fakeAccounts struct {
	// provider es la nube que usa la cuenta; vacío, Drive.
	provider string
	state    string
	email    string
	err      error
}

func (a *fakeAccounts) CloudLink(context.Context, string) (string, string, string, error) {
	return cmp.Or(a.provider, "drive"), a.state, a.email, a.err
}
func (a *fakeAccounts) DisconnectCloud(context.Context, string) error { return nil }

type stubRemote struct {
	entries []Entry
	listErr error
	stored  int
	storErr error
}

func (r stubRemote) List(context.Context) ([]Entry, error)             { return r.entries, r.listErr }
func (r stubRemote) Stored(context.Context) (int, error)               { return r.stored, r.storErr }
func (r stubRemote) Put(context.Context, string, string) error         { return nil }
func (r stubRemote) Get(context.Context, string, io.Writer) error      { return nil }
func (r stubRemote) Folder(context.Context, string) ([]Entry, error)   { return nil, nil }
func (r stubRemote) Send(context.Context, string, string, int64) error { return nil }
func (r stubRemote) Delete(context.Context, []string, bool) error      { return nil }
func (r stubRemote) Free(context.Context) (int64, bool, error)         { return 0, false, nil }

func TestImportKeyDoesNotOverwriteReadyKeyWithoutDriveCheck(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	acc := &fakeAccounts{state: store.DriveOK, email: "ana@example.com"}
	var connectFn func(context.Context, string, Key) (Remote, error)
	svc, err := New(Options{
		Store:    db,
		Sealer:   fakeSealer{},
		Accounts: acc,
		Log:      slog.New(slog.DiscardHandler),
		Dir:      t.TempDir(),
		Connect:  func(ctx context.Context, user string, k Key) (Remote, error) { return connectFn(ctx, user, k) },
	})
	if err != nil {
		t.Fatal(err)
	}

	const user = "u1"
	if err := db.CreateUser(ctx, store.User{ID: user, Username: "ana", PasswordHash: "h", Role: store.RoleOwner, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	const keyA = Key("AAAAAAAAAAAAAAAAAAAAAAAAAA")
	const keyB = Key("BBBBBBBBBBBBBBBBBBBBBBBBBB")
	const keyC = Key("CCCCCCCCCCCCCCCCCCCCCCCCCC")

	// Sin clave previa: aunque Drive falle temporalmente, se puede importar la primera clave.
	connectFn = func(context.Context, string, Key) (Remote, error) {
		return stubRemote{listErr: errors.New("dial tcp: timeout")}, nil
	}
	if err := svc.ImportKey(ctx, user, string(keyA)); err != nil {
		t.Fatalf("importar primera clave sin Drive disponible: %v", err)
	}
	if got, err := svc.RevealKey(ctx, user); err != nil || got != keyA {
		t.Fatalf("clave inicial: %q %v", got, err)
	}

	// Con una clave lista, un fallo de List en Drive NO debe sobrescribirla.
	connectFn = func(context.Context, string, Key) (Remote, error) {
		return stubRemote{listErr: errors.New("dial tcp: no such host")}, nil
	}
	if err := svc.ImportKey(ctx, user, string(keyB)); err == nil {
		t.Fatal("sobrescribió la clave lista cuando List falló")
	}
	if got, err := svc.RevealKey(ctx, user); err != nil || got != keyA {
		t.Fatalf("la clave cambió tras fallo de List: %q %v", got, err)
	}

	// Con una clave lista, un fallo de Stored en Drive tampoco debe sobrescribirla.
	connectFn = func(context.Context, string, Key) (Remote, error) {
		return stubRemote{storErr: errors.New("googleapi 500")}, nil
	}
	if err := svc.ImportKey(ctx, user, string(keyB)); err == nil {
		t.Fatal("sobrescribió la clave lista cuando Stored falló")
	}
	if got, err := svc.RevealKey(ctx, user); err != nil || got != keyA {
		t.Fatalf("la clave cambió tras fallo de Stored: %q %v", got, err)
	}

	// Con una clave lista, un fallo de Connect tampoco debe sobrescribirla.
	connectFn = func(context.Context, string, Key) (Remote, error) {
		return nil, errors.New("token temporalmente caído")
	}
	if err := svc.ImportKey(ctx, user, string(keyB)); err == nil {
		t.Fatal("sobrescribió la clave lista cuando Connect falló")
	}
	if got, err := svc.RevealKey(ctx, user); err != nil || got != keyA {
		t.Fatalf("la clave cambió tras fallo de Connect: %q %v", got, err)
	}

	// Con una clave lista y Drive desconectado, no se puede comprobar la nueva: no debe sobrescribirla.
	acc.state = store.DriveOff
	if err := svc.ImportKey(ctx, user, string(keyB)); err == nil {
		t.Fatal("sobrescribió la clave lista sin Drive conectado")
	}
	if got, err := svc.RevealKey(ctx, user); err != nil || got != keyA {
		t.Fatalf("la clave cambió sin Drive conectado: %q %v", got, err)
	}

	// Con Drive conectado y la nueva clave abriendo las copias, sí sustituye.
	acc.state = store.DriveOK
	connectFn = func(context.Context, string, Key) (Remote, error) {
		return stubRemote{entries: []Entry{{Path: "srv/a.tar.zst", Size: 10}}}, nil
	}
	if err := svc.ImportKey(ctx, user, string(keyB)); err != nil {
		t.Fatalf("debía permitir sustituir tras comprobar contra Drive: %v", err)
	}
	if got, err := svc.RevealKey(ctx, user); err != nil || got != keyB {
		t.Fatalf("clave sustituida: %q %v", got, err)
	}

	// Si la clave guardada es ilegible (cambió session.key), se puede volver a importar aunque Drive no responda.
	svcUnreadable, err := New(Options{
		Store:    db,
		Sealer:   fakeSealer{failOpen: true},
		Accounts: acc,
		Log:      slog.New(slog.DiscardHandler),
		Dir:      t.TempDir(),
		Connect:  func(ctx context.Context, user string, k Key) (Remote, error) { return connectFn(ctx, user, k) },
	})
	if err != nil {
		t.Fatal(err)
	}
	acc.state = store.DriveOff
	if err := svcUnreadable.ImportKey(ctx, user, string(keyC)); err != nil {
		t.Fatalf("con clave ilegible debía poder importar: %v", err)
	}
	if got, err := svc.RevealKey(ctx, user); err != nil || got != keyC {
		t.Fatalf("clave recuperada: %q %v", got, err)
	}
}
