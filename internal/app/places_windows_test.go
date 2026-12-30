package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/skulls562/colmena/internal/files"
)

func TestPlacesRejectDangerousFolders(t *testing.T) {
	home, err := windows.KnownFolderPath(windows.FOLDERID_Profile, 0)
	if err != nil {
		t.Fatal(err)
	}
	drive := os.Getenv("SystemDrive")
	t.Setenv("OneDrive", filepath.Join(home, "colmena-prueba-nube"))
	link := filepath.Join(t.TempDir(), "enlace")
	bad := []string{
		"", "Servidores", `\\servidor\carpeta`, `//servidor/carpeta`, `\\?\C:\x`, `\Servidores`, drive + "Servidores", drive + `\`, drive + `/`,
		drive + `\Windows`, drive + `\windows\Temp\x`, drive + `\Program Files\x`, drive + `\PROGRA~1\x`, drive + `\ProgramData\x`, drive + `\Users`, drive + `\Users\Public\x`,
		home, filepath.Join(home, "AppData", "Local", "x"), filepath.Join(home, "Desktop"), filepath.Join(home, "Documents"), filepath.Join(home, "colmena-prueba-nube", "x"),
		drive + `\a\..\b`, drive + `\a:b`, drive + `\con`, drive + `\punto.`, drive + `\$Recycle.Bin\x`, drive + `\x\.colmena-papelera\y`, drive + "\\a\nb",
		drive + `\` + strings.Repeat("larga", 30), filepath.Join(home, "no-existe") + `\..`,
	}
	if os.Symlink(drive+`\Windows`, link) == nil {
		bad = append(bad, link)
	}
	for _, dir := range bad {
		if got, err := (places{}).Check(dir); err == nil {
			t.Errorf("%q aceptada como %q", dir, got)
		}
	}
	for _, dir := range []string{filepath.Join(home, "colmena-prueba-no-existe", "Mundo"), drive + `/colmena-prueba-no-existe/`} {
		if got, err := (places{}).Check(dir); err != nil || !strings.Contains(got, "colmena-prueba-no-existe") || strings.HasSuffix(got, `\`) {
			t.Errorf("%q: %q %v", dir, got, err)
		}
	}
}

func TestPlacesPrepareClosesTheFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Servidores", "Mundo")
	if err := (places{}).Prepare(dir); err != nil {
		t.Fatal(err)
	}
	_, me, err := permissionTarget(dir)
	if err != nil {
		t.Fatal(err)
	}
	if now, err := readPermissions(dir); err != nil || !now.exactly(me, inheritable) {
		t.Errorf("%+v %v", now, err)
	}
	if list, err := (places{}).Browse(filepath.Dir(dir)); err != nil || len(list.Folders) != 1 || list.Folders[0].Name != "Mundo" || list.Parent == "" {
		t.Errorf("%+v %v", list, err)
	}
	if list, err := (places{}).Browse(""); err != nil || len(list.Folders) == 0 {
		t.Errorf("%+v %v", list, err)
	}
	if _, err := (places{}).Browse(`\\servidor\x`); err == nil {
		t.Error("una ruta de red no se toca")
	}
}

func TestPlacesPrepareRejectsJunctions(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "ajeno")
	if err := os.MkdirAll(target, 0o750); err != nil {
		t.Fatal(err)
	}
	openToEveryone(t, target)
	before := sddl(t, target)
	link := filepath.Join(base, ".colmena-papelera")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := (places{}).Prepare(link); err == nil {
		t.Error("Prepare aceptó una junction")
	}
	if err := (places{}).Prepare(filepath.Join(link, "sub")); err == nil {
		t.Error("Prepare aceptó una carpeta bajo una junction")
	}
	if got := sddl(t, target); got != before {
		t.Errorf("se cambiaron las ACLs del destino de la junction: %s -> %s", before, got)
	}
	if _, err := os.Stat(filepath.Join(target, "sub")); err == nil {
		t.Error("se creó una subcarpeta en el destino de la junction")
	}
}

// La carpeta de un servidor puede ser de otra persona: ni se enseña ni se entra en ella.
func TestBrowseHidesServerFolders(t *testing.T) {
	root := t.TempDir()
	server := filepath.Join(root, "k3f9x2m7qa")
	if err := os.MkdirAll(filepath.Join(server, files.Private), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(server, files.Private, "instancia.txt"), []byte("k3f9x2m7qa"), 0o600); err != nil {
		t.Fatal(err)
	}
	if list, err := (places{}).Browse(root); err != nil || len(list.Folders) != 0 {
		t.Errorf("%+v %v", list, err)
	}
	for _, dir := range []string{server, filepath.Join(server, files.Private)} {
		if list, err := (places{}).Browse(dir); err == nil {
			t.Errorf("entró en %s: %+v", dir, list)
		}
	}
}
