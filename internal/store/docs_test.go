package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func withInstance(t *testing.T) *Store {
	t.Helper()
	s := open(t)
	if err := s.SaveInstance(ctx, InstanceRecord{ID: "i", Config: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestUpgradeFromFirstVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(migrations[0] + "INSERT INTO users VALUES ('1','admin','h','admin',5); PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if u, err := s.UserByName(ctx, "admin"); err != nil || u.ID != "1" {
		t.Errorf("%+v %v", u, err)
	}
	if err := s.SetSetting(ctx, "a", "b"); err != nil {
		t.Error(err)
	}
}

func TestDocs(t *testing.T) {
	s := withInstance(t)
	doc := Doc{ID: "d", InstanceID: "i", Data: []byte(`{"a":1}`), CreatedAt: time.UnixMilli(5).UTC()}
	if err := s.PutDoc(ctx, Backups, doc); err != nil {
		t.Fatal(err)
	}
	doc.Data = []byte(`{"a":2}`)
	if err := s.PutDoc(ctx, Backups, doc); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Doc(ctx, Backups, "d"); err != nil || string(got.Data) != `{"a":2}` || got.InstanceID != "i" || !got.CreatedAt.Equal(doc.CreatedAt) {
		t.Errorf("%+v %v", got, err)
	}
	if err := s.UpdateDoc(ctx, Backups, "d", []byte("{}")); err != nil {
		t.Error(err)
	}
	if err := s.PutDoc(ctx, Webhooks, Doc{ID: "w", Data: []byte("{}")}); err != nil {
		t.Errorf("sin instancia: %v", err)
	}
	for _, err := range []error{s.PutDoc(ctx, Backups, Doc{ID: "x", InstanceID: "nada"}), s.UpdateDoc(ctx, Backups, "x", nil), s.DeleteDoc(ctx, Backups, "x")} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%v", err)
		}
	}
	if list, err := s.Docs(ctx, Backups, ""); err != nil || len(list) != 1 {
		t.Errorf("%v %v", list, err)
	}
	if list, _ := s.Docs(ctx, Backups, "otra"); len(list) != 0 {
		t.Errorf("%v", list)
	}
	if err := s.DeleteInstance(ctx, "i"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Doc(ctx, Backups, "d"); !errors.Is(err, ErrNotFound) {
		t.Error("borrar la instancia debe llevarse sus documentos")
	}
}

func TestRunsAreBounded(t *testing.T) {
	s := withInstance(t)
	for _, id := range []string{"a", "b"} {
		if err := s.PutDoc(ctx, Schedules, Doc{ID: id, InstanceID: "i", Data: []byte("{}")}); err != nil {
			t.Fatal(err)
		}
	}
	other, _ := s.AddRun(ctx, "b", []byte("otra"), 3)
	var last int64
	for i := range 6 {
		id, err := s.AddRun(ctx, "a", []byte{byte('0' + i)}, 3)
		if err != nil {
			t.Fatal(err)
		}
		last = id
	}
	if err := s.UpdateRun(ctx, last, []byte("fin")); err != nil {
		t.Fatal(err)
	}
	runs, err := s.Runs(ctx, "a", 10)
	if err != nil || len(runs) != 3 || string(runs[0].Data) != "fin" || string(runs[2].Data) != "3" {
		t.Errorf("%v %v", runs, err)
	}
	if runs, _ := s.Runs(ctx, "b", 10); len(runs) != 1 || runs[0].ID != other {
		t.Errorf("recortó las de otra tarea: %v", runs)
	}
	if _, err := s.AddRun(ctx, "nada", nil, 3); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func TestSettings(t *testing.T) {
	s := open(t)
	if v, err := s.Setting(ctx, "x"); err != nil || v != "" {
		t.Errorf("%q %v", v, err)
	}
	_ = s.SetSetting(ctx, "x", "1")
	_ = s.SetSetting(ctx, "x", "2")
	if v, _ := s.Setting(ctx, "x"); v != "2" {
		t.Errorf("%q", v)
	}
}

func TestTOTPRecords(t *testing.T) {
	s := open(t)
	u := user("1", RoleAdmin)
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	now := time.UnixMilli(1000)
	for _, token := range []string{"t1", "t2"} {
		if err := s.CreateSession(ctx, token, u, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.TOTP(ctx, "1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	for _, secret := range []string{"s1", "s2"} { // empezar otra vez cambia el secreto
		if err := s.BeginTOTP(ctx, "1", secret, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ConfirmTOTP(ctx, "1", 7, []string{"c1", "c2"}, "t1"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.TOTP(ctx, "1"); err != nil || got != (TOTP{"s2", true, 7, 2}) {
		t.Errorf("%+v %v", got, err)
	}
	if err := s.BeginTOTP(ctx, "1", "s3", 1); !errors.Is(err, ErrDuplicate) {
		t.Errorf("reemplazó uno activo: %v", err)
	}
	if err := s.ConfirmTOTP(ctx, "1", 8, nil, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("confirmó dos veces: %v", err)
	}
	if _, err := s.SessionByToken(ctx, "t1"); err != nil {
		t.Error("cerró la sesión actual")
	}
	if _, err := s.SessionByToken(ctx, "t2"); !errors.Is(err, ErrNotFound) {
		t.Error("dejó viva otra sesión")
	}
	if err := s.UseTOTPStep(ctx, "1", 8); err != nil {
		t.Error(err)
	}
	if err := s.UseTOTPStep(ctx, "1", 8); !errors.Is(err, ErrNotFound) {
		t.Error("el mismo paso valió dos veces")
	}
	if err := s.UseRecoveryCode(ctx, "1", "c1"); err != nil {
		t.Error(err)
	}
	if err := s.UseRecoveryCode(ctx, "1", "c1"); !errors.Is(err, ErrNotFound) {
		t.Error("el mismo código valió dos veces")
	}
	if err := s.ReplaceRecoveryCodes(ctx, "1", []string{"n"}); err != nil {
		t.Error(err)
	}
	if err := s.UseRecoveryCode(ctx, "1", "c2"); !errors.Is(err, ErrNotFound) {
		t.Error("un código anterior siguió valiendo")
	}
	if on, err := s.UsersWithTOTP(ctx); err != nil || !on["1"] {
		t.Errorf("%v %v", on, err)
	}
	if err := s.DeleteTOTP(ctx, "1", ""); err != nil {
		t.Error(err)
	}
	if err := s.DeleteTOTP(ctx, "1", ""); !errors.Is(err, ErrNotFound) {
		t.Error("borró dos veces")
	}
	if _, err := s.SessionByToken(ctx, "t1"); !errors.Is(err, ErrNotFound) {
		t.Error("quitar el segundo factor debe cerrar las sesiones")
	}
}
