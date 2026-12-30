package store

import (
	"errors"
	"testing"
	"time"
)

func TestPushSubscriptions(t *testing.T) {
	s := open(t)
	for _, id := range []string{"1", "2"} {
		if err := s.CreateUser(ctx, user(id, RoleAdmin)); err != nil {
			t.Fatal(err)
		}
	}
	at := time.UnixMilli(1000).UTC()
	put := func(id, owner string, after int) bool {
		t.Helper()
		created, err := s.PutPushSubscription(ctx, PushSubscription{ID: id, UserID: owner, Sealed: "x" + id, SeenAt: at.Add(time.Duration(after) * time.Second)}, 2)
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	owned := func() string {
		t.Helper()
		list, err := s.PushSubscriptions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, p := range list {
			out += p.UserID + p.ID + " "
		}
		return out
	}
	if !put("a", "1", 0) || put("a", "1", 3) || !put("b", "1", 1) || !put("c", "2", 2) {
		t.Error("solo es nuevo la primera vez")
	}
	if p, err := s.PushSubscription(ctx, "1", "a"); err != nil || p.Sealed != "xa" || !p.SeenAt.Equal(at.Add(3*time.Second)) {
		t.Errorf("%+v %v", p, err)
	}
	if _, err := s.PushSubscription(ctx, "2", "a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("el de otra cuenta: %v", err)
	}
	// Al pasarse se va el que hace más que no se ve; el que se acaba de apuntar nunca.
	put("d", "1", 0)
	if got := owned(); got != "1d 1a 2c " {
		t.Error(got)
	}
	// El mismo navegador con otra cuenta deja de ser de la primera.
	if !put("a", "2", 4) || owned() != "1d 2c 2a " {
		t.Error(owned())
	}
	if err := s.DeletePushSubscription(ctx, "1", "a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("borró el de otra cuenta: %v", err)
	}
	if err := s.DeletePushSubscription(ctx, "2", "a"); err != nil {
		t.Error(err)
	}
	if _, err := s.PutPushSubscription(ctx, PushSubscription{ID: "z", UserID: "no existe"}, 2); !errors.Is(err, ErrNotFound) {
		t.Errorf("sin cuenta: %v", err)
	}
	if err := s.DeleteUser(ctx, "2"); err != nil || owned() != "1d " {
		t.Errorf("%s %v", owned(), err)
	}
	if err := s.DeletePushSubscriptions(ctx); err != nil || owned() != "" {
		t.Errorf("%s %v", owned(), err)
	}
}

// Lo que cierra las sesiones de una cuenta deja también de avisar a sus navegadores, y solo eso.
func TestClosingSessionsStopsTheNotices(t *testing.T) {
	s := open(t)
	for _, id := range []string{"1", "2"} {
		if err := s.CreateUser(ctx, user(id, RoleAdmin)); err != nil {
			t.Fatal(err)
		}
	}
	hash, role, create := "otra", RoleMember, true
	for name, c := range map[string]struct {
		do    func() error
		stays bool
	}{
		"contraseña": {func() error { return s.UpdateUser(ctx, "1", UserChange{PasswordHash: &hash}) }, false},
		"rol":        {func() error { return s.UpdateUser(ctx, "1", UserChange{Role: &role}) }, false},
		"permiso":    {func() error { return s.UpdateUser(ctx, "1", UserChange{CanCreate: &create}) }, true},
		"segundo factor": {func() error {
			return errors.Join(s.BeginTOTP(ctx, "1", "s", 1), s.ConfirmTOTP(ctx, "1", 1, nil, ""))
		}, false},
	} {
		for _, id := range []string{"1", "2"} {
			if _, err := s.PutPushSubscription(ctx, PushSubscription{ID: "n" + id, UserID: id}, 5); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.do(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := s.PushSubscription(ctx, "1", "n1"); (err == nil) != c.stays {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := s.PushSubscription(ctx, "2", "n2"); err != nil {
			t.Errorf("%s tocó otra cuenta: %v", name, err)
		}
	}
	if _, err := s.PutPushSubscription(ctx, PushSubscription{ID: "n1", UserID: "1"}, 5); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTOTP(ctx, "1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PushSubscription(ctx, "1", "n1"); err == nil {
		t.Error("quitar el segundo factor de quien perdió el teléfono debe callar ese teléfono")
	}
}
