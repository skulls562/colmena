package instance

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
)

func (f *fixture) account(id string, role store.Role) {
	f.t.Helper()
	if err := f.store.CreateUser(ctx, store.User{ID: id, Username: id, PasswordHash: "h", Role: role}); err != nil {
		f.t.Fatal(err)
	}
}

func owned(owner, name string) Input {
	id := "testgame"
	return Input{Owner: owner, Name: &name, Template: &id}
}

func (f *fixture) make(in Input) View { return f.view(f.create(in)) }

// Ninguna cuenta tiene topes; la que no es dueña del equipo solo no elige la carpeta.
func TestAccountsHaveNoLimits(t *testing.T) {
	f := setup(t)
	f.totalRAM = 600
	f.account("jefa", store.RoleOwner)
	f.account("ana", store.RoleMember)

	a := f.make(owned("ana", "A"))
	if i, _ := f.Get(a.ID); i.Owner() != "ana" {
		t.Fatal("falta el dueño")
	}
	big := owned("ana", "Grande")
	big.Limits = &template.Limits{RAMMB: 1 << 18}
	f.make(big)
	free := owned("ana", "Sin límite")
	free.Limits = &template.Limits{}
	f.make(free)
	b := f.make(owned("ana", "B"))
	dir := t.TempDir()
	placed := owned("ana", "Carpeta")
	placed.Dir = &dir
	if _, err := f.Create(ctx, placed); !fault.Is(err, fault.KindForbidden) {
		t.Errorf("eligió carpeta: %v", err)
	}
	if len(f.OwnedBy("ana")) != 4 || len(f.OwnedBy("jefa")) != 0 {
		t.Error("OwnedBy")
	}
	for _, id := range []string{a.ID, b.ID} { // los dos a la vez, más memoria que la del equipo
		if _, err := f.Start(id); err != nil {
			t.Fatal(err)
		}
	}

	if err := f.store.SetRemoving(ctx, "ana", true); err != nil {
		t.Fatal(err)
	}
	f.StopOwned("ana")
	f.idle(a.ID)
	f.idle(b.ID)
	if _, err := f.Start(b.ID); !fault.Is(err, fault.KindConflict) {
		t.Errorf("quitándose y encendió: %v", err)
	}
	if _, err := f.Create(ctx, owned("ana", "C")); !fault.Is(err, fault.KindConflict) {
		t.Errorf("quitándose y creó: %v", err)
	}
	if err := f.DeleteOwned(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	if trash, err := os.ReadDir(f.trashDir()); err != nil || len(trash) != 4 || len(f.List()) != 0 {
		t.Errorf("van a la papelera: %v %v", trash, err)
	}
}

func (f *fixture) idle(id string) {
	f.t.Helper()
	i, err := f.Get(id)
	if err != nil {
		f.t.Fatal(err)
	}
	c, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	if err := i.waitIdle(c); err != nil {
		f.t.Fatal(err)
	}
}

func TestOnlyTheMachineOwnerTouchesTrustedOptions(t *testing.T) {
	f := setup(t)
	f.account("jefa", store.RoleOwner)
	f.account("ana", store.RoleMember)
	tpl, ok := f.opts.Catalog.Get("minecraft-java")
	if !ok {
		t.Fatal("falta la plantilla")
	}
	base := Config{Name: "x", Template: tpl.ID, Limits: tpl.Limits}
	config := func(vars map[string]any) Config {
		vars["eula_accepted"] = true
		cfg, err := f.apply(base, tpl, Input{Variables: vars}, "", "ana")
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	for name, c := range map[string]struct {
		vars map[string]any
		kind fault.Kind
	}{
		"normal":          {map[string]any{}, 0},
		"opciones de JVM": {map[string]any{"jvm_profile": "advanced", "jvm_args": "-XX:+UseZGC"}, fault.KindForbidden},
		"recomendadas":    {map[string]any{"jvm_profile": "recommended"}, 0},
		"mucha memoria":   {map[string]any{"ram_mb": 64000}, 0},
	} {
		err := f.checkNew(ctx, "ana", tpl, config(c.vars), nil)
		if (c.kind == 0) != (err == nil) || (c.kind != 0 && !fault.Is(err, c.kind)) {
			t.Errorf("%s: %v", name, err)
		}
		if err := f.checkNew(ctx, "jefa", tpl, config(c.vars), nil); err != nil {
			t.Errorf("%s, la dueña del equipo: %v", name, err)
		}
	}
	if err := f.checkNew(ctx, "nadie", tpl, config(map[string]any{}), nil); err == nil {
		t.Error("una cuenta que no existe no puede ser dueña")
	}
}

// Los errores de puertos no dicen qué servidores tienen los demás.
func TestPortErrorsNameOnlyYourServers(t *testing.T) {
	f := setup(t)
	f.account("ana", store.RoleMember)
	f.account("beto", store.RoleMember)
	f.make(owned("ana", "Secreto"))
	for owner, named := range map[string]bool{"ana": true, "beto": false} {
		in := owned(owner, "Otro")
		in.Ports = map[string]int{"game": 27500}
		_, err := f.Create(ctx, in)
		if !fault.Is(err, fault.KindConflict) || strings.Contains(err.Error(), "Secreto") != named {
			t.Errorf("%s: %v", owner, err)
		}
	}
}

// Una copia hecha por la dueña de un equipo se puede recuperar en otro donde la misma persona no lo es: sin esas opciones.
func TestRecreateDropsTrustedOptionsForOthers(t *testing.T) {
	f := setup(t)
	f.account("jefa", store.RoleOwner)
	f.account("ana", store.RoleMember)
	tpl, ok := f.opts.Catalog.Get("minecraft-java")
	if !ok {
		t.Fatal("falta la plantilla")
	}
	vars := map[string]any{"eula_accepted": true, "jvm_profile": "advanced", "jvm_args": "-XX:+UseZGC", "ram_mb": 3072}
	p := Portable{Template: tpl.ID, Variables: vars, Limits: tpl.Limits, Restart: tpl.Restart, Tags: []string{}}
	for owner, args := range map[string]any{"jefa": "-XX:+UseZGC", "ana": ""} {
		i, release, err := f.Recreate(ctx, owner, "De "+owner, p)
		if err != nil {
			t.Fatalf("%s: %v", owner, err)
		}
		release()
		if got := i.cfg.Variables["jvm_args"]; got != args && !(args == "" && got == nil) {
			t.Errorf("%s: jvm_args = %v", owner, got)
		}
		if i.cfg.Variables["ram_mb"] == nil {
			t.Errorf("%s: perdió la memoria", owner)
		}
	}
	if len(vars) != 4 {
		t.Error("cambió lo que le pasaron")
	}
}
