package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var ctx = context.Background()

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "carpeta con ñ y #", "..", "colmena #1.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func user(id string, role Role) User {
	return User{ID: id, Username: "u" + id, PasswordHash: "h", Role: role, CreatedAt: time.UnixMilli(1000).UTC()}
}

func TestReopenKeepsDataAndRejectsNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUser(ctx, user("1", RoleOwner)); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if has, err := s.HasUsers(ctx); err != nil || !has {
		t.Errorf("se perdieron los usuarios: %v", err)
	}
	if _, err := s.db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "más nueva") {
		t.Errorf("debía rechazar una base más nueva: %v", err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA user_version = -1"); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "dañada") {
		t.Errorf("debía rechazar una versión negativa: %v", err)
	}
}

func TestOnlyOneFirstUserEvenInParallel(t *testing.T) {
	s := open(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	created := 0
	for i := range 8 {
		wg.Go(func() {
			err := s.CreateFirstUser(ctx, user(string(rune('a'+i)), RoleOwner))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				created++
			} else if !errors.Is(err, ErrAlreadySetup) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if created != 1 {
		t.Errorf("se crearon %d primeros usuarios", created)
	}
}

func TestUsersAndLastAdmin(t *testing.T) {
	s := open(t)
	for _, u := range []User{user("1", RoleOwner), user("2", RoleMember)} {
		if err := s.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	dup := user("3", RoleMember)
	dup.Username = "u1"
	if err := s.CreateUser(ctx, dup); !errors.Is(err, ErrDuplicate) {
		t.Errorf("duplicado: %v", err)
	}
	if err := s.CreateUser(ctx, user("4", "rey")); err == nil {
		t.Error("un rol inventado no puede guardarse")
	}
	if err := s.DeleteUser(ctx, "1"); !errors.Is(err, ErrMachineOwner) {
		t.Errorf("borrar a la dueña del equipo: %v", err)
	}
	if err := s.CreateUser(ctx, user("5", RoleOwner)); err == nil {
		t.Error("solo puede haber una dueña del equipo")
	}
	if err := s.SetPassword(ctx, "2", "h2"); err != nil {
		t.Fatal(err)
	}
	if u, err := s.UserByID(ctx, "2"); err != nil || u.Role != RoleMember || u.PasswordHash != "h2" {
		t.Errorf("%+v, %v", u, err)
	}
	if err := s.DeleteUser(ctx, "2"); err != nil {
		t.Error(err)
	}
	if err := s.DeleteUser(ctx, "2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("borrar dos veces: %v", err)
	}
	if err := s.SetPassword(ctx, "9", "h"); !errors.Is(err, ErrNotFound) {
		t.Errorf("editar uno inexistente: %v", err)
	}
	if _, err := s.UserByName(ctx, "u1' OR '1'='1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("inyección: %v", err)
	}
	if list, err := s.Users(ctx); err != nil || len(list) != 1 {
		t.Errorf("%v, %v", list, err)
	}
}

func TestSessionsFollowTheirUser(t *testing.T) {
	s := open(t)
	_ = s.CreateUser(ctx, user("1", RoleOwner))
	_ = s.CreateUser(ctx, user("2", RoleMember))
	now := time.UnixMilli(5000)
	for _, tok := range []string{"a", "b"} {
		if err := s.CreateSession(ctx, tok, user("2", RoleMember), now); err != nil {
			t.Fatal(err)
		}
	}
	stale := user("2", RoleMember)
	stale.PasswordHash = "vieja"
	if err := s.CreateSession(ctx, "c", stale, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("abrió sesión con una contraseña ya cambiada: %v", err)
	}
	if err := s.TouchSession(ctx, "a", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	se, err := s.SessionByToken(ctx, "a")
	if err != nil || se.User.ID != "2" || se.LastSeen.UnixMilli() != 6000 || se.CreatedAt.UnixMilli() != 5000 {
		t.Errorf("%+v, %v", se, err)
	}
	_ = s.DeleteSession(ctx, "a")
	if _, err := s.SessionByToken(ctx, "a"); !errors.Is(err, ErrNotFound) {
		t.Error("la sesión cerrada sigue viva")
	}
	_ = s.SetPassword(ctx, "2", "otra")
	if _, err := s.SessionByToken(ctx, "b"); !errors.Is(err, ErrNotFound) {
		t.Error("cambiar la contraseña debe cerrar las sesiones")
	}
}

func TestInstancesMetricsAuditAndPurge(t *testing.T) {
	s := open(t)
	r := InstanceRecord{ID: "i", Config: []byte(`{"a":1}`), CreatedAt: time.UnixMilli(1), UpdatedAt: time.UnixMilli(1)}
	if err := s.SaveInstance(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.Config, r.UpdatedAt = []byte(`{"a":2}`), time.UnixMilli(2)
	if err := s.SaveInstance(ctx, r); err != nil {
		t.Fatal(err)
	}
	list, err := s.Instances(ctx)
	if err != nil || len(list) != 1 || string(list[0].Config) != `{"a":2}` || list[0].UpdatedAt.UnixMilli() != 2 {
		t.Errorf("%+v, %v", list, err)
	}
	for i, cpu := range []float64{10, 20, 60} {
		if err := s.AddMetric(ctx, "i", MetricPoint{TS: int64(60_000 * (i + 1)), CPU: cpu, RAMMB: 100, Players: i}); err != nil {
			t.Fatal(err)
		}
	}
	points, err := s.Metrics(ctx, "i", time.UnixMilli(0), 3*time.Minute)
	if err != nil || len(points) != 2 || points[0].CPU != 15 || points[1].TS != 180_000 {
		t.Errorf("%+v, %v", points, err)
	}
	if err := s.AddMetric(ctx, "otra", MetricPoint{}); err == nil {
		t.Error("una métrica necesita una instancia")
	}
	for i := range 3 {
		_ = s.AddAudit(ctx, AuditEntry{TS: int64(i), User: "u", Action: "x", OK: i == 2})
	}
	entries, err := s.Audit(ctx, []string{"x"}, 2)
	if err != nil || len(entries) != 2 || entries[0].TS != 2 || !entries[0].OK || entries[1].OK {
		t.Errorf("%+v, %v", entries, err)
	}
	if err := s.Purge(ctx, time.UnixMilli(120_000), time.UnixMilli(2), time.UnixMilli(1), time.UnixMilli(1)); err != nil {
		t.Fatal(err)
	}
	if none, err := s.Audit(ctx, []string{"y"}, 10); err != nil || len(none) != 0 {
		t.Errorf("solo las acciones pedidas: %+v %v", none, err)
	}
	points, _ = s.Metrics(ctx, "i", time.UnixMilli(0), time.Minute)
	entries, _ = s.Audit(ctx, []string{"x"}, 10)
	if len(points) != 2 || len(entries) != 1 {
		t.Errorf("purga: %d puntos, %d entradas", len(points), len(entries))
	}
	if err := s.DeleteInstance(ctx, "i"); err != nil {
		t.Fatal(err)
	}
	if points, _ = s.Metrics(ctx, "i", time.UnixMilli(0), time.Minute); len(points) != 0 {
		t.Error("las métricas deben borrarse con su instancia")
	}
	if err := s.DeleteInstance(ctx, "i"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func ptr[T any](v T) *T { return &v }

// Dos cuentas creadas en el mismo milisegundo salen en el orden en que se crearon.
func TestUsersKeepCreationOrder(t *testing.T) {
	s := open(t)
	ids := []string{"z", "m", "a"}
	for _, id := range ids {
		if err := s.CreateUser(ctx, user(id, RoleMember)); err != nil { // todas con la misma hora
			t.Fatal(err)
		}
	}
	users, err := s.Users(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, u := range users {
		got = append(got, u.ID)
	}
	if !slices.Equal(got, ids) {
		t.Errorf("orden %v; quería %v", got, ids)
	}
}
