package store

import (
	"errors"
	"slices"
	"testing"
)

func saveInstances(t *testing.T, s *Store, owner string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := s.SaveInstance(ctx, InstanceRecord{ID: id, Owner: owner, Config: []byte("{}")}); err != nil {
			t.Fatal(err)
		}
	}
}

func createUsers(t *testing.T, s *Store, users ...User) {
	t.Helper()
	for _, u := range users {
		if err := s.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
}

func byID(t *testing.T, s *Store, id string) User {
	t.Helper()
	u, err := s.UserByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestOnlyTheOwnerAndTheInvitedReachAServer(t *testing.T) {
	s := open(t)
	createUsers(t, s, user("jefe", RoleAdmin), user("ana", RoleMember), user("beto", RoleMember))
	saveInstances(t, s, "ana", "a", "b")
	if err := s.SaveShare(ctx, "a", "beto", Grant{Caps: CapConsole, Level: LevelOperator, Modify: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveShare(ctx, "b", "beto", Grant{Caps: CapFiles, Level: LevelViewer, Modify: true}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		user, instance string
		caps           Caps
		reach          Reach
	}{
		{"ana", "a", CapsAll, ReachOwner},
		{"beto", "a", CapView | CapConsole, ReachModify},
		{"beto", "b", CapView | CapFiles, ReachView}, // modificar sin poder usar no existe
		{"jefe", "a", 0, ReachNone},                  // administrar el equipo no da nada
		{"beto", "no-existe", 0, ReachNone},
	}
	for _, c := range cases {
		if u := byID(t, s, c.user); u.CapsOn(c.instance) != c.caps || u.ReachOn(c.instance) != c.reach {
			t.Errorf("%s en %s: %v %v", c.user, c.instance, u.CapsOn(c.instance).Names(), u.ReachOn(c.instance))
		}
	}
	if byID(t, s, "jefe").SeesSomething() || !byID(t, s, "ana").SeesSomething() || !byID(t, s, "beto").SeesSomething() {
		t.Error("ver algo depende de tener servidores")
	}
	jefe := byID(t, s, "jefe")
	if next := jefe.Owning("nuevo"); !next.Owns("nuevo") || jefe.Owns("nuevo") {
		t.Error("Owning debe devolver una copia")
	}

	shares, err := s.Shares(ctx, "a")
	if err != nil || len(shares) != 1 || shares[0].Username != "ubeto" || !shares[0].Modify || shares[0].Level != LevelOperator {
		t.Errorf("%+v %v", shares, err)
	}
	for name, err := range map[string]error{
		"a su dueño":       s.SaveShare(ctx, "a", "ana", Grant{Caps: CapView, Level: LevelViewer}),
		"cuenta que no":    s.SaveShare(ctx, "a", "zeta", Grant{Caps: CapView, Level: LevelViewer}),
		"servidor que no":  s.SaveShare(ctx, "zeta", "beto", Grant{Caps: CapView, Level: LevelViewer}),
		"quitar dos veces": errors.Join(s.DeleteShare(ctx, "b", "beto"), s.DeleteShare(ctx, "b", "beto")),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, g := range []Grant{{Level: LevelViewer}, {Caps: CapView}, {Caps: CapView, Level: "rey"}} {
		if s.SaveShare(ctx, "a", "beto", g) == nil {
			t.Errorf("%+v no debe guardarse", g)
		}
	}

	saveInstances(t, s, "ana", "copia")
	if err := s.CopyShares(ctx, "a", "copia"); err != nil {
		t.Fatal(err)
	}
	if u := byID(t, s, "beto"); u.ReachOn("copia") != ReachModify {
		t.Errorf("la copia la ven los mismos: %+v", u.Grants)
	}
	// Guardar otra vez no cambia de dueño.
	if err := s.SaveInstance(ctx, InstanceRecord{ID: "a", Owner: "jefe", Config: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	if !byID(t, s, "ana").Owns("a") {
		t.Error("guardar un servidor cambió su dueño")
	}
	if err := s.DeleteInstance(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if u := byID(t, s, "beto"); u.ReachOn("a") != ReachNone || len(u.Grants) != 1 {
		t.Errorf("las filas se van con el servidor: %+v", u.Grants)
	}
}

func TestAccountsWithServersAreNotDeleted(t *testing.T) {
	s := open(t)
	createUsers(t, s, user("jefe", RoleAdmin), user("ana", RoleMember))
	saveInstances(t, s, "ana", "a")
	if err := s.DeleteUser(ctx, "ana"); !errors.Is(err, ErrOwnsServers) {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DELETE FROM users WHERE id = 'ana'"); err == nil {
		t.Error("la base tampoco debe dejar un servidor sin dueño")
	}
	for _, owner := range []string{"ana", "jefe"} {
		if err := s.PutDoc(ctx, Webhooks, Doc{ID: "w-" + owner, Data: []byte(`{"owner":"` + owner + `"}`)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(s.DeleteInstance(ctx, "a"), s.DeleteUser(ctx, "ana")); err != nil {
		t.Fatal(err)
	}
	if hooks, err := s.Docs(ctx, Webhooks, ""); err != nil || len(hooks) != 1 || hooks[0].ID != "w-jefe" {
		t.Errorf("sus avisos se van con ella: %+v %v", hooks, err)
	}
}

func TestSuspendedAccountsLoseTheirSessions(t *testing.T) {
	s := open(t)
	createUsers(t, s, user("jefe", RoleAdmin), user("ana", RoleMember))
	ana := byID(t, s, "ana")
	if err := s.CreateSession(ctx, "h", ana, ana.CreatedAt); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateUser(ctx, "ana", UserChange{Suspended: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionByToken(ctx, "h"); !errors.Is(err, ErrNotFound) {
		t.Errorf("su sesión sigue: %v", err)
	}
	if err := s.CreateSession(ctx, "h2", ana, ana.CreatedAt); !errors.Is(err, ErrNotFound) {
		t.Errorf("pudo abrir otra: %v", err)
	}
	for id, c := range map[string]UserChange{"ana": {Role: ptr(RoleAdmin)}, "jefe": {Suspended: ptr(true)}} {
		if err := s.UpdateUser(ctx, id, c); !errors.Is(err, ErrSuspendedAdmin) {
			t.Errorf("%s: %v", id, err)
		}
	}
	if byID(t, s, "jefe").Suspended || byID(t, s, "ana").Role != RoleMember {
		t.Error("el cambio rechazado se quedó a medias")
	}
}

// El tope de registros cuenta a quien nadie ha mirado, tenga o no servidores.
func TestRegisteredAccountsCountUntilReviewed(t *testing.T) {
	s := open(t)
	createUsers(t, s, user("jefe", RoleAdmin), user("invitada", RoleMember))
	register := func(id string) error { return s.CreateRegisteredUser(ctx, user(id, RoleMember), nil, 2) }
	if err := errors.Join(register("1"), register("2")); err != nil {
		t.Fatal(err)
	}
	saveInstances(t, s, "1", "suyo")
	if err := register("3"); !errors.Is(err, ErrTooManyUsers) {
		t.Fatalf("crear un servidor no libra del tope: %v", err)
	}
	if err := s.UpdateUser(ctx, "1", UserChange{PasswordHash: ptr("otra")}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.UnreviewedUsers(ctx); err != nil || n != 2 {
		t.Errorf("cambiar su contraseña no la revisa: %d %v", n, err)
	}
	if err := errors.Join(s.UpdateUser(ctx, "1", UserChange{Reviewed: true}), register("3")); err != nil {
		t.Error(err)
	}
}

func TestParseCaps(t *testing.T) {
	if c, err := ParseCaps([]string{"files"}); err != nil || !slices.Equal(c.Names(), []string{"view", "files"}) {
		t.Errorf("%v, %v", c.Names(), err)
	}
	if c, err := ParseCaps(nil); err != nil || c != 0 {
		t.Errorf("%v, %v", c, err)
	}
	if _, err := ParseCaps([]string{"todo"}); err == nil {
		t.Error("un área desconocida no vale")
	}
}
