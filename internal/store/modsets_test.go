package store

import (
	"errors"
	"testing"
	"time"
)

func TestModSetsBelongToOneAccount(t *testing.T) {
	s := open(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, id := range []string{"ana", "luis"} {
		if err := s.CreateUser(ctx, User{ID: id, Username: id, PasswordHash: "h", Role: RoleMember, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	m := ModSet{ID: "x", Name: "Mi pack", Software: "fabric", MCVersion: "26.3", Items: "[]", Rev: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.CreateModSet(ctx, "ana", m, 1); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ModSet(ctx, "ana", "x"); err != nil || got != m {
		t.Errorf("%+v %v", got, err)
	}
	other := m
	other.ID = "y"
	if err := s.CreateModSet(ctx, "ana", other, 1); !errors.Is(err, ErrTooManySets) {
		t.Errorf("tope por cuenta: %v", err)
	}

	// Para otra cuenta no existe: ni se ve, ni se cambia, ni se borra.
	if _, err := s.ModSet(ctx, "luis", "x"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if list, err := s.ModSets(ctx, "luis"); err != nil || len(list) != 0 {
		t.Errorf("%+v %v", list, err)
	}
	if _, err := s.UpdateModSet(ctx, "luis", m); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if err := s.DeleteModSet(ctx, "luis", "x"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}

	m.Name = "Otro"
	if rev, err := s.UpdateModSet(ctx, "ana", m); err != nil || rev != 2 {
		t.Errorf("%d %v", rev, err)
	}
	if _, err := s.UpdateModSet(ctx, "ana", m); !errors.Is(err, ErrStale) { // con la revisión vieja
		t.Error(err)
	}
	if list, err := s.ModSets(ctx, "ana"); err != nil || len(list) != 1 || list[0].Name != "Otro" || list[0].Rev != 2 {
		t.Errorf("%+v %v", list, err)
	}
	if _, err := s.db.Exec("DELETE FROM users WHERE id = 'ana'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ModSet(ctx, "ana", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("se van con su cuenta: %v", err)
	}
}
