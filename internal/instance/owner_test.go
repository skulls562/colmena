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

func (f *fixture) account(id string, role store.Role, servers, ramMB int) {
	f.t.Helper()
	u := store.User{ID: id, Username: id, PasswordHash: "h", Role: role, CanCreate: true, MaxServers: servers, MaxRAMMB: ramMB}
	if err := f.store.CreateUser(ctx, u); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) change(id string, c store.UserChange) {
	f.t.Helper()
	if err := f.store.UpdateUser(ctx, id, c); err != nil {
		f.t.Fatal(err)
	}
}

func owned(owner, name string) Input {
	id := "testgame"
	return Input{Owner: owner, Name: &name, Template: &id}
}

func (f *fixture) make(in Input) View { return f.view(f.create(in)) }

func TestOwnerLimits(t *testing.T) {
	f := setup(t)
	f.account("jefa", store.RoleAdmin, 0, 0)
	f.account("ana", store.RoleMember, 2, 600)

	a := f.make(owned("ana", "A"))
	if i, _ := f.Get(a.ID); i.Owner() != "ana" {
		t.Fatal("falta el dueño")
	}
	big := owned("ana", "Grande")
	big.Limits = &template.Limits{RAMMB: 700}
	if _, err := f.Create(ctx, big); !fault.Is(err, fault.KindConflict) {
		t.Errorf("más memoria que la de su cuenta: %v", err)
	}
	free := owned("ana", "Sin límite")
	free.Limits = &template.Limits{}
	if _, err := f.Create(ctx, free); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("sin límite de memoria: %v", err)
	}
	dir := t.TempDir()
	placed := owned("ana", "Carpeta")
	placed.Dir = &dir
	if _, err := f.Create(ctx, placed); !fault.Is(err, fault.KindForbidden) {
		t.Errorf("eligió carpeta: %v", err)
	}
	b := f.make(owned("ana", "B"))
	if _, err := f.Create(ctx, owned("ana", "C")); !fault.Is(err, fault.KindConflict) {
		t.Errorf("tercer servidor: %v", err)
	}
	if _, _, err := f.Duplicate(ctx, a.ID, Input{Name: ptr("copia")}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("una copia también cuenta: %v", err)
	}
	if len(f.OwnedBy("ana")) != 2 || len(f.OwnedBy("jefa")) != 0 {
		t.Error("OwnedBy")
	}

	// Editar no sirve para pasarse, pero bajar o cambiar otra cosa siempre se puede.
	if _, err := f.Update(ctx, a.ID, Input{Limits: &template.Limits{RAMMB: 601}}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("subió por encima: %v", err)
	}
	if _, err := f.Update(ctx, a.ID, Input{Limits: &template.Limits{RAMMB: 500}}); err != nil {
		t.Error(err)
	}
	f.change("ana", store.UserChange{MaxRAMMB: ptr(300)})
	if _, err := f.Update(ctx, a.ID, Input{Variables: map[string]any{"motd": "otro"}}); err != nil {
		t.Errorf("con el límite rebajado no podía cambiar nada: %v", err)
	}

	// La memoria total se cuenta entre los encendidos, también si los enciende otro o una programación.
	f.change("ana", store.UserChange{MaxRAMMB: ptr(600)})
	if _, err := f.Start(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Start(b.ID); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "756 MB") {
		t.Errorf("500 + 256 no caben en 600: %v", err)
	}
	if v := f.view(b.ID); v.State != StateStopped {
		t.Errorf("no llegó a intentarse: %s", v.State)
	}
	f.StopOwned("ana")
	f.idle(a.ID)
	if _, err := f.Start(b.ID); err != nil {
		t.Errorf("al apagar el otro ya cabe: %v", err)
	}

	f.change("ana", store.UserChange{Suspended: ptr(true)})
	f.StopOwned("ana")
	f.idle(b.ID)
	if _, err := f.Start(b.ID); !fault.Is(err, fault.KindConflict) {
		t.Errorf("suspendida y encendió: %v", err)
	}
	if err := f.DeleteOwned(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	if trash, err := os.ReadDir(f.trashDir()); err != nil || len(trash) != 2 || len(f.List()) != 0 {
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

// Muchas cuentas, cada una dentro de su límite, tampoco pueden quedarse con la memoria del equipo.
func TestMembersShareTheMachine(t *testing.T) {
	f := setup(t)
	f.totalRAM = 600 // caben 450 MB entre todas
	f.account("jefa", store.RoleAdmin, 0, 0)
	f.account("ana", store.RoleMember, 2, 4096)
	f.account("beto", store.RoleMember, 2, 4096)
	a, b, c := f.make(owned("ana", "A")), f.make(owned("beto", "B")), f.make(owned("jefa", "C"))
	if _, err := f.Start(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Start(b.ID); !fault.Is(err, fault.KindConflict) || strings.Contains(err.Error(), "«A»") {
		t.Errorf("%v", err)
	}
	if _, err := f.Start(c.ID); err != nil {
		t.Errorf("a quien administra el equipo no le cuenta: %v", err)
	}
}

func TestOnlyAdminsTouchTrustedOptions(t *testing.T) {
	f := setup(t)
	f.account("jefa", store.RoleAdmin, 0, 0)
	f.account("ana", store.RoleMember, 5, 8192)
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
		"mucha memoria":   {map[string]any{"ram_mb": 8000}, fault.KindConflict}, // Java ocupa una cuarta parte más
		"justo cabe":      {map[string]any{"ram_mb": 6500}, 0},
	} {
		err := f.checkNew(ctx, "ana", tpl, config(c.vars), nil)
		if (c.kind == 0) != (err == nil) || (c.kind != 0 && !fault.Is(err, c.kind)) {
			t.Errorf("%s: %v", name, err)
		}
		if err := f.checkNew(ctx, "jefa", tpl, config(c.vars), nil); err != nil {
			t.Errorf("%s, quien administra: %v", name, err)
		}
	}
	if err := f.checkNew(ctx, "nadie", tpl, config(map[string]any{}), nil); err == nil {
		t.Error("una cuenta que no existe no puede ser dueña")
	}
}

// Los errores de puertos no dicen qué servidores tienen los demás.
func TestPortErrorsNameOnlyYourServers(t *testing.T) {
	f := setup(t)
	f.account("ana", store.RoleMember, 5, 4096)
	f.account("beto", store.RoleMember, 5, 4096)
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
