package store

import (
	"errors"
	"testing"
	"time"
)

func link(userID, provider, sealed string) CloudLink {
	return CloudLink{UserID: userID, Provider: provider, Account: "ana@example.com", Sealed: sealed, State: DriveOK,
		LinkedAt: time.UnixMilli(5000).UTC()}
}

// Una cuenta usa una nube a la vez: conectar otra se niega y no toca la que hay.
func TestOneCloudPerAccount(t *testing.T) {
	s := open(t)
	if err := s.CreateUser(ctx, user("1", RoleOwner)); err != nil {
		t.Fatal(err)
	}
	g := GoogleAccount{UserID: "1", Subject: "s", Email: "a@b.c", DriveState: DriveOff, LinkedAt: time.UnixMilli(1).UTC()}
	if err := s.LinkGoogle(ctx, g); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCloudLink(ctx, link("1", "dropbox", "x")); err != nil {
		t.Fatalf("Google sin Drive no estorba: %v", err)
	}
	// Volver a vincular Google sin Drive no toca la otra nube.
	if err := s.LinkGoogle(ctx, g); err != nil {
		t.Fatal(err)
	}
	if got, err := s.CloudLinkByUser(ctx, "1"); err != nil || got.Sealed != "x" || got.Provider != "dropbox" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := s.SaveCloudLink(ctx, link("1", "onedrive", "y")); !errors.Is(err, ErrOtherCloud) {
		t.Errorf("OneDrive sobre Dropbox: %v", err)
	}
	if err := s.SaveCloudLink(ctx, link("1", "dropbox", "x2")); err != nil {
		t.Errorf("volver a conectar la misma: %v", err)
	}
	g.DriveState, g.SealedRefresh = DriveOK, "r"
	if err := s.LinkGoogle(ctx, g); !errors.Is(err, ErrOtherCloud) {
		t.Errorf("Drive sobre Dropbox: %v", err)
	}
	if got, err := s.CloudLinkByUser(ctx, "1"); err != nil || got.Sealed != "x2" || got.Provider != "dropbox" {
		t.Errorf("%+v %v", got, err)
	}
	if got, err := s.GoogleByUser(ctx, "1"); err != nil || got.DriveState != DriveOff {
		t.Errorf("%+v %v", got, err)
	}
	if err := s.DeleteCloudLink(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkGoogle(ctx, g); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCloudLink(ctx, link("1", "onedrive", "y")); !errors.Is(err, ErrOtherCloud) {
		t.Errorf("%v", err)
	}
	if err := s.SaveCloudLink(ctx, link("nadie", "dropbox", "y")); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
}

// Con un servidor sincronizado de la cuenta no se guarda otra nube; los de los demás no cuentan.
func TestSyncedAccountsKeepDrive(t *testing.T) {
	s := open(t)
	now := time.UnixMilli(1).UTC()
	for id, role := range map[string]Role{"1": RoleOwner, "2": RoleMember} {
		if err := errors.Join(s.CreateUser(ctx, user(id, role)),
			s.SaveInstance(ctx, InstanceRecord{ID: "de-" + id, Owner: id, Config: []byte("{}"), CreatedAt: now, UpdatedAt: now})); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PutDoc(ctx, SyncServers, Doc{ID: "de-1", InstanceID: "de-1", Data: []byte("{}"), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCloudLink(ctx, link("1", "dropbox", "x")); !errors.Is(err, ErrSynced) {
		t.Errorf("%v", err)
	}
	if err := s.SaveCloudLink(ctx, link("2", "dropbox", "x")); err != nil {
		t.Errorf("%v", err)
	}
}

// Renovar o romper solo tocan el permiso que se usó; si mientras tanto se cambió, el nuevo se queda.
func TestCloudLinkRotationAndBreaking(t *testing.T) {
	s := open(t)
	if err := s.CreateUser(ctx, user("1", RoleOwner)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCloudLink(ctx, link("1", "onedrive", "viejo")); err != nil {
		t.Fatal(err)
	}
	read := func() CloudLink {
		got, err := s.CloudLinkByUser(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if err := s.RotateCloudLink(ctx, "1", "otro", "nuevo"); err != nil || read().Sealed != "viejo" {
		t.Errorf("%+v %v", read(), err)
	}
	if err := s.RotateCloudLink(ctx, "1", "viejo", "nuevo"); err != nil || read().Sealed != "nuevo" {
		t.Errorf("%+v %v", read(), err)
	}
	if err := s.BreakCloudLink(ctx, "1", "viejo"); err != nil || read().State != DriveOK {
		t.Errorf("%+v %v", read(), err)
	}
	if err := s.BreakCloudLinks(ctx, "dropbox"); err != nil || read().State != DriveOK {
		t.Errorf("%+v %v", read(), err)
	}
	if err := s.BreakCloudLinks(ctx, "onedrive"); err != nil || read().State != DriveBroken || read().Sealed != "" {
		t.Errorf("%+v %v", read(), err)
	}
	if err := s.DeleteCloudLink(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloudLinkByUser(ctx, "1"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

// Quien ya tenía Drive abre la base nueva y no nota nada.
func TestUpgradeKeepsDrive(t *testing.T) {
	s := openAt(t, oldBase(t, len(migrations)-1, `INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('1','ana','h','admin',1);
		INSERT INTO google_accounts (user_id, sub, email, sealed_refresh, drive_state, linked_at) VALUES ('1','s','a@b.c','cifrado','ok',1)`))
	g, err := s.GoogleByUser(ctx, "1")
	if err != nil || g.DriveState != DriveOK || g.SealedRefresh != "cifrado" {
		t.Fatalf("%+v %v", g, err)
	}
	if _, err := s.CloudLinkByUser(ctx, "1"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}
