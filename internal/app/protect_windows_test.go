package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

const (
	sidEveryone      = "S-1-1-0"
	sidAuthenticated = "S-1-5-11"
	sidUsers         = "S-1-5-32-545"
	otherPerson      = "S-1-5-21-1-2-3-1001"
)

func whoami(t *testing.T) string {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return user.User.Sid.String()
}

// setSDDL pone una lista de permisos escrita en SDDL.
func setSDDL(t *testing.T, path, text string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(text)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := setACL(path, acl, strings.HasPrefix(text, "D:P")); err != nil {
		t.Fatal(err)
	}
}

func sddl(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

func icacls(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command("icacls", path).CombinedOutput()
	if err != nil {
		t.Fatalf("icacls: %v: %s", err, out)
	}
	return string(out)
}

// openToEveryone imita la raíz de un disco: control total para todos y Modificar para cualquier cuenta.
func openToEveryone(t *testing.T, dir string) {
	t.Helper()
	setSDDL(t, dir, "D:P(A;OICI;FA;;;WD)(A;OICI;0x1301bf;;;AU)(A;OICI;0x1200a9;;;BU)(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
}

func closedToOthers(t *testing.T, path string) bool {
	t.Helper()
	p, err := readPermissions(path)
	if err != nil {
		t.Fatal(err)
	}
	return p.private(whoami(t))
}

func TestSecureDirOnWindows(t *testing.T) {
	dir, me := t.TempDir(), whoami(t)
	openToEveryone(t, dir)
	jar := filepath.Join(dir, "instances", "a", "server.jar")
	write(t, jar, "jar")
	t.Logf("antes: %s", icacls(t, dir))
	if closedToOthers(t, jar) {
		t.Fatal("la prueba no parte de una carpeta abierta")
	}
	if err := secureDir(dir); err != nil {
		t.Fatal(err)
	}
	t.Logf("después: %s", icacls(t, dir))
	p, err := readPermissions(dir)
	if err != nil || !p.exactly(me, inheritable) {
		t.Fatalf("%+v, %v", p, err)
	}
	after := map[string]string{}
	created := filepath.Join(dir, "nuevo", "archivo.txt")
	write(t, created, "")
	for _, path := range []string{dir, filepath.Dir(jar), jar, created} {
		p, err := readPermissions(path)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, e := range p.list {
			got[e.sid] = e.allow && e.mask == fullAccess
		}
		for _, sid := range []string{sidEveryone, sidAuthenticated, sidUsers} {
			if _, ok := got[sid]; ok {
				t.Errorf("%s sigue abierto a %s", path, sid)
			}
		}
		for _, sid := range []string{me, sidSystem, sidAdministrators} {
			if !got[sid] {
				t.Errorf("%s: falta %s", path, sid)
			}
		}
		after[path] = sddl(t, path)
	}
	if err := os.RemoveAll(filepath.Dir(created)); err != nil {
		t.Error(err)
	}
	delete(after, created)
	// Otra vez no cambia nada.
	if err := secureDir(dir); err != nil {
		t.Fatal(err)
	}
	for path, want := range after {
		if got := sddl(t, path); got != want {
			t.Errorf("%s cambió: %s -> %s", path, want, got)
		}
	}
}

func TestSharedFolderIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	openToEveryone(t, dir)
	write(t, filepath.Join(dir, "fotos", "playa.jpg"), "")
	before := sddl(t, dir)
	if err := secureDir(dir); err == nil || !strings.Contains(err.Error(), "fotos") {
		t.Error(err)
	}
	if got := sddl(t, dir); got != before {
		t.Errorf("cambió: %s -> %s", before, got)
	}
	// Con otras cosas dentro, pero donde ya no entra nadie más: ni se toca ni se avisa.
	setSDDL(t, dir, "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;"+whoami(t)+")")
	before = sddl(t, dir)
	if err := secureDir(dir); err != nil || sddl(t, dir) != before {
		t.Errorf("%v: %s -> %s", err, before, sddl(t, dir))
	}
	setSDDL(t, dir, "D:P(A;OICI;FA;;;"+whoami(t)+")")
}

// TestRollback: si con la lista nueva no se puede trabajar, vuelve la de antes, también en lo de dentro.
func TestRollback(t *testing.T) {
	for name, text := range map[string]string{"propia": "D:P(A;OICI;FA;;;WD)", "heredada": "D:"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "datos")
			jar := filepath.Join(dir, "server.jar")
			write(t, jar, "")
			setSDDL(t, dir, text)
			before, beforeJar := sddl(t, dir), sddl(t, jar)
			now, err := readPermissions(dir)
			if err != nil {
				t.Fatal(err)
			}
			acl, err := privateACL(whoami(t), inheritable)
			if err != nil {
				t.Fatal(err)
			}
			broken := errors.New("no se puede escribir")
			if err := replaceACL(dir, now, acl, func() error { return broken }); !errors.Is(err, broken) {
				t.Error(err)
			}
			if got := sddl(t, dir); got != before {
				t.Errorf("carpeta: %s -> %s", before, got)
			}
			if got := sddl(t, jar); got != beforeJar {
				t.Errorf("archivo: %s -> %s", beforeJar, got)
			}
		})
	}
}

// TestLinks: se protege el destino de un enlace a la carpeta de datos, pero no lo que haya detrás
// de los enlaces que tenga dentro.
func TestLinks(t *testing.T) {
	base := t.TempDir()
	dir, link, outside := filepath.Join(base, "datos"), filepath.Join(base, "enlace"), filepath.Join(base, "fuera")
	write(t, filepath.Join(outside, "ajeno.txt"), "")
	openToEveryone(t, outside)
	if err := os.MkdirAll(filepath.Join(dir, "instances"), 0o755); err != nil {
		t.Fatal(err)
	}
	openToEveryone(t, dir)
	for from, to := range map[string]string{link: dir, filepath.Join(dir, "instances", "mundo"): outside} {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", from, to).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	before := sddl(t, outside)
	if err := secureDir(link); err != nil {
		t.Fatal(err)
	}
	if !closedToOthers(t, dir) || !closedToOthers(t, filepath.Join(dir, "instances")) {
		t.Errorf("el destino sigue abierto: %s", sddl(t, dir))
	}
	if got := sddl(t, outside); got != before || closedToOthers(t, filepath.Join(outside, "ajeno.txt")) {
		t.Errorf("se cambió una carpeta de fuera: %s -> %s", before, got)
	}
}

func TestSecureFileOnWindows(t *testing.T) {
	dir, me := t.TempDir(), whoami(t)
	if err := secureDir(dir); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(dir, "session.key")
	write(t, key, "k")
	inherited := sddl(t, key)
	if err := secureFile(key); err != nil || sddl(t, key) != inherited {
		t.Errorf("lo que ya hereda bien no se toca: %v", err)
	}
	// Un permiso puesto a mano en el archivo sobrevive al cambio de la carpeta.
	setSDDL(t, key, "D:(A;;FA;;;WD)")
	if err := secureFile(key); err != nil {
		t.Fatal(err)
	}
	if p, err := readPermissions(key); err != nil || !p.exactly(me, 0) {
		t.Errorf("%+v, %v", p, err)
	}
	if text, err := os.ReadFile(key); err != nil || string(text) != "k" {
		t.Errorf("%q, %v", text, err)
	}
}

func TestOtherPeoplesFoldersAreRecognized(t *testing.T) {
	const me = "S-1-5-21-1-2-3-1000"
	allow := func(sids ...string) []permission {
		var list []permission
		for _, sid := range sids {
			list = append(list, permission{sid, true, fullAccess, inheritable})
		}
		return list
	}
	for name, c := range map[string]struct {
		me string
		p  permissions
		ok bool
	}{
		"propia":                          {me, permissions{owner: me, list: allow(me, sidSystem, sidAdministrators)}, true},
		"creada como administrador":       {me, permissions{owner: sidAdministrators, list: allow(sidUsers, sidAdministrators)}, true},
		"sin lista":                       {me, permissions{owner: me, open: true}, true},
		"compartida con otra persona":     {me, permissions{owner: me, list: allow(me, otherPerson)}, true},
		"de otra persona":                 {me, permissions{owner: otherPerson, list: allow(me, sidSystem)}, false},
		"reservada para otra persona":     {me, permissions{owner: sidAdministrators, protected: true, list: allow(otherPerson, sidSystem, sidAdministrators)}, false},
		"en el perfil de otra persona":    {me, permissions{owner: sidAdministrators, list: allow(sidSystem, sidAdministrators, otherPerson)}, false},
		"reservada, y corro como SYSTEM":  {sidSystem, permissions{owner: sidAdministrators, protected: true, list: allow(otherPerson, sidSystem, sidAdministrators)}, false},
		"de SYSTEM, y corro como SYSTEM":  {sidSystem, permissions{owner: sidSystem, protected: true, list: allow(sidSystem, sidAdministrators)}, true},
		"reservada para una cuenta Entra": {me, permissions{owner: sidAdministrators, list: allow("S-1-12-1-1-2-3-4", sidSystem)}, false},
	} {
		if err := c.p.mine(c.me); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	if (permissions{owner: me, open: true}).private(me) || (permissions{owner: me, list: []permission{{allow: true}}}).private(me) {
		t.Error("sin lista o con entradas desconocidas no es privada")
	}
}

func TestPrivateACLAsSystem(t *testing.T) {
	acl, err := privateACL(sidSystem, inheritable)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := listACL(acl); err != nil || len(list) != 2 {
		t.Errorf("%+v, %v", list, err)
	}
	if _, err := privateACL("S-1-no-vale", inheritable); err == nil {
		t.Error("una cuenta inválida debe fallar antes de tocar nada")
	}
}
