package store

import (
	"errors"
	"testing"
	"time"
)

func TestFriendsBelongToOneAccount(t *testing.T) {
	s := open(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, id := range []string{"ana", "luis"} {
		if err := s.CreateUser(ctx, User{ID: id, Username: id, PasswordHash: "h", Role: RoleMember, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.FriendKey(ctx, "ana", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("sin identidad: %v", err)
	}
	for _, sealed := range []string{"uno", "dos", ""} { // la primera se queda para siempre
		if got, err := s.FriendKey(ctx, "ana", sealed); err != nil || got != "uno" {
			t.Errorf("%q %v", got, err)
		}
	}
	f := Friend{ID: "x", Name: "Pepe", Code: "codigo", CreatedAt: now}
	if err := s.PutFriend(ctx, "ana", f); err != nil {
		t.Fatal(err)
	}
	f.Name, f.Code = "José", "otro" // el nombre cambia; las claves, nunca
	if err := s.PutFriend(ctx, "ana", f); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Friends(ctx, "ana"); err != nil || len(list) != 1 || list[0].Name != "José" || list[0].Code != "codigo" || !list[0].CreatedAt.Equal(now) {
		t.Errorf("%+v %v", list, err)
	}
	if list, _ := s.Friends(ctx, "luis"); len(list) != 0 {
		t.Errorf("se ven los de otra cuenta: %+v", list)
	}
	if err := s.DeleteFriend(ctx, "luis", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("borra el de otra cuenta: %v", err)
	}
	if err := s.DeleteFriend(ctx, "ana", "x"); err != nil {
		t.Error(err)
	}
}
