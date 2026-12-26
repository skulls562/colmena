package files

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
)

var ctx = context.Background()

// folder crea una instancia de mentira junto a un secreto que nunca se debe poder alcanzar.
func folder(t *testing.T) (*Folder, string) {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "instancia")
	must(t, os.MkdirAll(filepath.Join(dir, "config"), 0o750))
	must(t, os.MkdirAll(filepath.Join(base, "fuera"), 0o750))
	must(t, os.WriteFile(filepath.Join(base, "fuera", "secreto.txt"), []byte("secreto"), 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "config", "a.txt"), []byte("hola"), 0o640))
	f, err := Open(dir)
	must(t, err)
	t.Cleanup(f.Close)
	return f, dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantKind(t *testing.T, what string, err error, kind fault.Kind) {
	t.Helper()
	if !fault.Is(err, kind) {
		t.Errorf("%s: %v; quería la clase %d", what, err, kind)
	}
}

// link crea un enlace a una carpeta: una unión en Windows, que no necesita permisos.
func link(t *testing.T, target, name string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		must(t, os.Symlink(target, name))
		return
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", name, target).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func read(t *testing.T, f *Folder, name string) string {
	t.Helper()
	text, err := f.ReadText(name)
	must(t, err)
	return text.Content
}

func save(f *Folder, name, content string, o SaveOptions) error {
	if o.Limit == 0 {
		o.Limit = 1 << 20
	}
	_, err := f.Save(ctx, name, strings.NewReader(content), o)
	return err
}

// every ejecuta cada operación con una ruta y devuelve sus errores.
func every(f *Folder, p string) map[string]error {
	errs := map[string]error{}
	_, errs["listar"] = f.List(p)
	_, errs["leer"] = f.ReadText(p)
	_, _, errs["abrir"] = f.OpenFile(p)
	_, errs["escribir"] = f.WriteText(ctx, p, "x", "")
	errs["guardar"] = save(f, p, "x", SaveOptions{Overwrite: true})
	_, errs["carpeta"] = f.Mkdir(p)
	_, errs["mover desde"] = f.Move(p, "robado", false)
	_, errs["mover a"] = f.Move("config/a.txt", p, true)
	errs["copiar desde"] = f.Copy(ctx, p, "robado", nil)
	errs["copiar a"] = f.Copy(ctx, "config", p, nil)
	_, errs["borrar"] = f.Trash(p, "")
	errs["comprimir"] = f.Compress(ctx, []string{p}, "robado.zip", nil)
	errs["comprimir a"] = f.Compress(ctx, []string{"config"}, p+"/x.zip", nil)
	errs["extraer"] = f.Extract(ctx, p+"/x.zip", ".", false, nil)
	errs["extraer a"] = f.Extract(ctx, "bueno.zip", p, true, nil)
	errs["zip"] = f.WriteZip(ctx, io.Discard, p)
	return errs
}

func TestMaliciousPaths(t *testing.T) {
	f, dir := folder(t)
	must(t, f.Compress(ctx, []string{"config"}, "bueno.zip", nil))
	secret := filepath.Join(filepath.Dir(dir), "fuera", "secreto.txt")
	for _, p := range []string{
		"..", "../fuera/secreto.txt", "config/../../fuera/secreto.txt", `..\fuera\secreto.txt`, "/etc/passwd", secret, `C:\Windows\win.ini`, "C:win.ini",
		`\\servidor\c$\x`, "//servidor/c$/x", `\\?\C:\x`, `\\.\PhysicalDrive0`, "NUL", "con", "config/COM1.txt", "aux.json", "a.txt::$DATA", "config/a.txt:oculto",
		"a\x00b", "config.", "config /a.txt", ".colmena", ".COLMENA/trash", "./.colmena/tmp", "config/../.colmena", "\xff\xfe", strings.Repeat("a/", 400),
	} {
		for op, err := range every(f, p) {
			wantKind(t, op+" "+shown(p), err, fault.KindInvalid)
		}
	}
	if data, err := os.ReadFile(secret); err != nil || string(data) != "secreto" {
		t.Fatalf("el archivo de fuera cambió: %q %v", data, err)
	}
	if read(t, f, "config/a.txt") != "hola" {
		t.Error("una operación rechazada tocó la instancia")
	}
}

func shown(p string) string { return strings.ToValidUTF8(p[:min(len(p), 40)], "?") }

func TestLinksOutsideAreNotFollowed(t *testing.T) {
	f, dir := folder(t)
	must(t, f.Compress(ctx, []string{"config"}, "bueno.zip", nil))
	outside := filepath.Join(filepath.Dir(dir), "fuera")
	link(t, outside, filepath.Join(dir, "enlace"))
	for op, err := range every(f, "enlace/secreto.txt") {
		if err == nil {
			t.Errorf("%s atravesó el enlace", op)
		}
	}
	list, err := f.List(".")
	must(t, err)
	found := false
	for _, e := range list.Entries {
		found = found || (e.Name == "enlace" && e.Type == TypeLink)
	}
	if !found {
		t.Errorf("el enlace debe verse como enlace: %+v", list.Entries)
	}
	var buf bytes.Buffer
	must(t, f.WriteZip(ctx, &buf, "."))
	must(t, f.Copy(ctx, "config", "copia", nil))
	if strings.Contains(zipNames(t, buf.Bytes()), "secreto") {
		t.Error("el zip siguió el enlace")
	}
	// Borrar el enlace quita el enlace, no lo que hay al otro lado.
	_, err = f.Trash("enlace", "admin")
	must(t, err)
	must(t, f.EmptyTrash())
	if _, err := os.Stat(filepath.Join(outside, "secreto.txt")); err != nil {
		t.Fatal("vaciar la papelera borró lo que había fuera")
	}
	// Ni siquiera si el juego reemplaza la carpeta interna por un enlace.
	must(t, os.RemoveAll(filepath.Join(dir, Private)))
	link(t, outside, filepath.Join(dir, Private))
	if err := save(f, "nuevo.txt", "x", SaveOptions{}); err == nil {
		t.Error("escribió a través de una carpeta interna falsa")
	}
	_ = f.EmptyTrash()
	_ = Recover(dir)
	if entries, _ := os.ReadDir(outside); len(entries) != 1 {
		t.Errorf("algo cambió fuera: %v", entries)
	}
}

// TestInternalSymlinkToPrivateIsBlocked comprueba que un enlace interno hacia .colmena no permite
// leer, listar ni sobrescribir la papelera ni los temporales.
func TestInternalSymlinkToPrivateIsBlocked(t *testing.T) {
	f, dir := folder(t)
	must(t, f.Compress(ctx, []string{"config"}, "bueno.zip", nil))
	priv := filepath.Join(dir, Private)
	must(t, os.MkdirAll(filepath.Join(priv, "trash"), 0o750))
	must(t, os.WriteFile(filepath.Join(priv, "trash", "secreto.txt"), []byte("interno"), 0o640))
	link(t, priv, filepath.Join(dir, "atajo"))

	for op, err := range every(f, "atajo/trash/secreto.txt") {
		wantKind(t, op, err, fault.KindInvalid)
	}
	_, err := f.List("atajo")
	wantKind(t, "listar enlace", err, fault.KindInvalid)
	_, _, err = f.OpenFile("atajo")
	wantKind(t, "abrir enlace", err, fault.KindInvalid)
	wantKind(t, "guardar sobre enlace", save(f, "atajo", "x", SaveOptions{Overwrite: true}), fault.KindInvalid)
	wantKind(t, "extraer a enlace", f.Extract(ctx, "bueno.zip", "atajo", true, nil), fault.KindInvalid)

	must(t, save(f, "con_atajo.zip", evilZip(t, "atajo/trash/pwn.txt"), SaveOptions{Overwrite: true}))
	wantKind(t, "extraer por enlace", f.Extract(ctx, "con_atajo.zip", ".", true, nil), fault.KindInvalid)
	if _, err := os.Stat(filepath.Join(priv, "trash", "pwn.txt")); err == nil {
		t.Fatal("la extracción escribió dentro de .colmena a través del enlace")
	}
	if data, err := os.ReadFile(filepath.Join(priv, "trash", "secreto.txt")); err != nil || string(data) != "interno" {
		t.Fatalf("cambió .colmena/trash/secreto.txt: %q %v", data, err)
	}

	if runtime.GOOS != "windows" {
		must(t, os.Symlink(filepath.Join(Private, "trash", "secreto.txt"), filepath.Join(dir, "f_atajo")))
		_, err = f.ReadText("f_atajo")
		wantKind(t, "leer enlace de archivo", err, fault.KindInvalid)
		wantKind(t, "sobrescribir enlace de archivo", save(f, "f_atajo", "x", SaveOptions{Overwrite: true}), fault.KindInvalid)
	}

	// Borrar el propio enlace sigue funcionando y no toca .colmena.
	_, err = f.Trash("atajo", "admin")
	must(t, err)
	if data, err := os.ReadFile(filepath.Join(priv, "trash", "secreto.txt")); err != nil || string(data) != "interno" {
		t.Fatalf("borrar el enlace tocó .colmena: %q %v", data, err)
	}
}

func zipNames(t *testing.T, data []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	must(t, err)
	var names []string
	for _, e := range zr.File {
		names = append(names, e.Name)
	}
	return strings.Join(names, " ")
}

func TestListAndText(t *testing.T) {
	f, dir := folder(t)
	must(t, save(f, "Zeta.txt", "1", SaveOptions{}))
	must(t, save(f, "alfa.txt", "22", SaveOptions{}))
	list, err := f.List("")
	must(t, err)
	var names []string
	for _, e := range list.Entries {
		names = append(names, e.Name+":"+e.Type)
	}
	if got := strings.Join(names, " "); got != "config:dir alfa.txt:file Zeta.txt:file" || list.Entries[1].Size != 2 || list.Path != "." {
		t.Errorf("%s %+v", got, list)
	}
	text, err := f.ReadText("config/a.txt")
	must(t, err)
	if text.Content != "hola" || text.Path != "config/a.txt" || len(text.SHA256) != 64 {
		t.Errorf("%+v", text)
	}
	if _, err := f.WriteText(ctx, "config/a.txt", "adiós", text.SHA256); err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteText(ctx, "config/a.txt", "tarde", text.SHA256)
	wantKind(t, "cambió mientras tanto", err, fault.KindConflict)
	_, err = f.WriteText(ctx, "nuevo.txt", "x", text.SHA256)
	wantKind(t, "ya no existe", err, fault.KindNotFound)
	_, err = f.WriteText(ctx, "g.txt", strings.Repeat("a", MaxText+1), "")
	wantKind(t, "texto enorme", err, fault.KindTooLarge)
	must(t, os.WriteFile(filepath.Join(dir, "bin"), []byte{1, 0, 2}, 0o640))
	must(t, os.WriteFile(filepath.Join(dir, "latin"), []byte{'a', 0xf1}, 0o640))
	must(t, os.WriteFile(filepath.Join(dir, "grande"), make([]byte, MaxText+1), 0o640))
	for name, kind := range map[string]fault.Kind{"bin": fault.KindNotText, "latin": fault.KindNotText, "grande": fault.KindTooLarge, "config": fault.KindInvalid, "falta": fault.KindNotFound} {
		_, err := f.ReadText(name)
		wantKind(t, name, err, kind)
	}
	_, err = f.List("config/a.txt")
	wantKind(t, "listar un archivo", err, fault.KindInvalid)
	_, err = f.List("falta")
	wantKind(t, "listar lo que no existe", err, fault.KindNotFound)
}

func TestSave(t *testing.T) {
	f, dir := folder(t)
	must(t, save(f, "mods/nuevos/a.jar", "abc", SaveOptions{SHA256: "BA7816BF8F01CFEA414140DE5DAE2223B00361A396177A9CB410FF61F20015AD"}))
	wantKind(t, "sin permiso para reemplazar", save(f, "mods/nuevos/a.jar", "x", SaveOptions{}), fault.KindConflict)
	wantKind(t, "carpeta", save(f, "mods", "x", SaveOptions{Overwrite: true}), fault.KindConflict)
	wantKind(t, "huella", save(f, "b", "x", SaveOptions{SHA256: strings.Repeat("0", 64)}), fault.KindInvalid)
	wantKind(t, "límite", save(f, "b", "12345", SaveOptions{Limit: 4}), fault.KindTooLarge)
	must(t, save(f, "b", "1234", SaveOptions{Limit: 4}))
	must(t, save(f, "mods/nuevos/a.jar", "otro", SaveOptions{Overwrite: true}))
	if read(t, f, "mods/nuevos/a.jar") != "otro" {
		t.Error("no reemplazó")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.Save(canceled, "c", strings.NewReader("x"), SaveOptions{Limit: 9}); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, ".colmena", "tmp")); len(left) != 0 {
		t.Errorf("quedaron archivos a medias: %v", left)
	}
	must(t, os.WriteFile(filepath.Join(dir, ".colmena", "tmp", "resto"), nil, 0o640))
	must(t, Recover(dir))
	if _, err := os.Stat(filepath.Join(dir, ".colmena", "tmp")); err == nil {
		t.Error("Recover no limpió")
	}
	if Recover(filepath.Join(dir, "falta")) == nil {
		t.Error("carpeta inexistente")
	}
	wantKind(t, "espacio", Room(dir, 1<<61, 0), fault.KindNoSpace)
}

func TestMkdirMoveCopy(t *testing.T) {
	f, _ := folder(t)
	if e, err := f.Mkdir("a/b"); err != nil || e.Type != TypeDir || e.Path != "a/b" {
		t.Fatalf("%+v %v", e, err)
	}
	_, err := f.Mkdir("a")
	wantKind(t, "repetida", err, fault.KindConflict)
	_, err = f.Mkdir("config/a.txt/x")
	if err == nil {
		t.Error("carpeta dentro de un archivo")
	}
	must(t, save(f, "a/b/x.txt", "x", SaveOptions{}))
	_, err = f.Move("a", "a/b/c", false)
	wantKind(t, "dentro de sí misma", err, fault.KindInvalid)
	_, err = f.Move("a", "falta/a", false)
	wantKind(t, "destino sin carpeta", err, fault.KindInvalid)
	_, err = f.Move("falta", "z", false)
	wantKind(t, "origen", err, fault.KindNotFound)
	_, err = f.Move("a/b/x.txt", "config/a.txt", false)
	wantKind(t, "destino ocupado", err, fault.KindConflict)
	_, err = f.Move("a", "config", true)
	wantKind(t, "carpeta sobre carpeta", err, fault.KindConflict)
	if e, err := f.Move("a/b/x.txt", "a/b/X.txt", false); err != nil || e.Name != "X.txt" {
		t.Errorf("cambiar mayúsculas: %+v %v", e, err)
	}
	must(t, f.Copy(ctx, "a", "copia", nil))
	must(t, f.Copy(ctx, "config/a.txt", "suelto.txt", nil))
	wantKind(t, "copia ocupada", f.Copy(ctx, "a", "copia", nil), fault.KindConflict)
	if read(t, f, "copia/b/X.txt") != "x" || read(t, f, "suelto.txt") != "hola" {
		t.Error("copia incorrecta")
	}
	_, err = f.Move("a/b/X.txt", "config/a.txt", true)
	must(t, err)
	if read(t, f, "config/a.txt") != "x" {
		t.Error("no reemplazó")
	}
}

func TestTrash(t *testing.T) {
	f, dir := folder(t)
	if list, err := f.TrashList(); err != nil || len(list) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	e, err := f.Trash("config", "admin")
	must(t, err)
	if list, _ := f.TrashList(); len(list) != 1 || list[0].Path != "config" || list[0].DeletedBy != "admin" || list[0].Type != TypeDir {
		t.Fatalf("%+v", list)
	}
	must(t, save(f, "config", "estorbo", SaveOptions{}))
	_, err = f.Untrash(e.ID)
	wantKind(t, "sitio ocupado", err, fault.KindConflict)
	_, err = f.Move("config", "otro", false)
	must(t, err)
	if back, err := f.Untrash(e.ID); err != nil || back.Path != "config" || read(t, f, "config/a.txt") != "hola" {
		t.Errorf("%+v %v", back, err)
	}
	for _, id := range []string{e.ID, "", "..", "../../fuera", "noexiste00"} {
		_, err = f.Untrash(id)
		wantKind(t, "id "+id, err, fault.KindNotFound)
	}
	// Una ficha manipulada por el juego no puede sacar nada de la carpeta.
	e, err = f.Trash("config", "")
	must(t, err)
	info := filepath.Join(dir, ".colmena", "trash", e.ID, "info.json")
	for _, bad := range []string{`{"path":"../../robado"}`, `{"path":".colmena/x"}`, "basura", strings.Repeat("a", 9<<10)} {
		must(t, os.WriteFile(info, []byte(bad), 0o640))
		_, err = f.Untrash(e.ID)
		wantKind(t, "ficha falsa", err, fault.KindNotFound)
	}
	must(t, f.EmptyTrash())
	if _, err := os.Stat(filepath.Join(dir, ".colmena", "trash")); err == nil {
		t.Error("no se vació")
	}
	_, err = f.Trash(".", "")
	wantKind(t, "borrar la instancia entera", err, fault.KindInvalid)
}

func TestCompressAndExtract(t *testing.T) {
	f, dir := folder(t)
	must(t, save(f, "config/sub/b.txt", "b", SaveOptions{}))
	for _, ext := range []string{".zip", ".tar.gz", ".tar.zst"} {
		must(t, f.Compress(ctx, []string{"config/sub", "config/a.txt"}, "copia"+ext, nil))
		must(t, f.Extract(ctx, "copia"+ext, "dest"+ext, false, nil))
		if read(t, f, "dest"+ext+"/sub/b.txt") != "b" || read(t, f, "dest"+ext+"/a.txt") != "hola" {
			t.Errorf("%s: contenido incorrecto", ext)
		}
	}
	wantKind(t, "extensión", f.Compress(ctx, []string{"config"}, "x.rar", nil), fault.KindInvalid)
	wantKind(t, "ocupado", f.Compress(ctx, []string{"config"}, "copia.zip", nil), fault.KindConflict)
	wantKind(t, "nada", f.Compress(ctx, nil, "x.zip", nil), fault.KindInvalid)
	wantKind(t, "falta", f.Compress(ctx, []string{"falta"}, "x.zip", nil), fault.KindNotFound)

	// Con choques no se escribe nada; con permiso, se mezcla con lo que hay.
	must(t, save(f, "config/solo.txt", "solo", SaveOptions{}))
	must(t, save(f, "config/a.txt", "cambiado", SaveOptions{Overwrite: true}))
	must(t, os.Remove(filepath.Join(dir, "config", "sub", "b.txt")))
	wantKind(t, "choque", f.Extract(ctx, "copia.zip", "config", false, nil), fault.KindConflict)
	if read(t, f, "config/a.txt") != "cambiado" {
		t.Error("tocó algo pese al choque")
	}
	if _, err := f.ReadText("config/sub/b.txt"); err == nil {
		t.Error("extrajo una parte pese al choque")
	}
	must(t, f.Extract(ctx, "copia.zip", "config", true, nil))
	if read(t, f, "config/a.txt") != "hola" || read(t, f, "config/sub/b.txt") != "b" || read(t, f, "config/solo.txt") != "solo" {
		t.Error("mezcla incorrecta")
	}
	must(t, save(f, "x/sub", "archivo", SaveOptions{}))
	wantKind(t, "carpeta sobre archivo", f.Extract(ctx, "copia.zip", "x", true, nil), fault.KindConflict)
	for name, kind := range map[string]fault.Kind{"config": fault.KindInvalid, "config/a.txt": fault.KindInvalid, "falta.zip": fault.KindNotFound} {
		wantKind(t, name, f.Extract(ctx, name, ".", false, nil), kind)
	}
}

func evilZip(t *testing.T, names ...string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		w, err := zw.Create(n)
		must(t, err)
		_, _ = w.Write([]byte("malo"))
	}
	must(t, zw.Close())
	return buf.String()
}

func TestZipSlipLeavesNothing(t *testing.T) {
	f, dir := folder(t)
	for i, names := range [][]string{{"bueno.txt", "../../fuera/secreto.txt"}, {"bueno.txt", ".colmena/trash/x"}, {"bueno.txt", `..\x`}, {"bueno.txt", "NUL"}} {
		must(t, save(f, "malo.zip", evilZip(t, names...), SaveOptions{Overwrite: true}))
		wantKind(t, names[1], f.Extract(ctx, "malo.zip", ".", true, nil), fault.KindInvalid)
		if _, err := os.Stat(filepath.Join(dir, "bueno.txt")); err == nil {
			t.Fatalf("caso %d: dejó archivos a medias", i)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(filepath.Dir(dir), "fuera", "secreto.txt")); string(data) != "secreto" {
		t.Fatal("se salió de la carpeta")
	}
}

// TestShortNamesOfThePrivateFolder: en Windows «.colmena» también se llama COLMEN~1.
func TestShortNamesOfThePrivateFolder(t *testing.T) {
	f, _ := folder(t)
	must(t, save(f, "x", "x", SaveOptions{})) // crea .colmena
	if info, err := f.root.Stat("COLMEN~1"); err != nil || !info.IsDir() {
		t.Skip("este disco no crea nombres cortos")
	}
	if !IsPrivateAlias(f.root, "COLMEN~1") || IsPrivateAlias(f.root, "config") {
		t.Error("IsPrivateAlias no reconoció el alias corto")
	}
	for op, err := range every(f, "COLMEN~1/tmp") {
		if err == nil {
			t.Errorf("%s entró por el nombre corto", op)
		}
	}
	must(t, save(f, "malo.zip", evilZip(t, "COLMEN~1/restore/commit"), SaveOptions{}))
	wantKind(t, "zip con nombre corto", f.Extract(ctx, "malo.zip", ".", true, nil), fault.KindInvalid)
}

func TestExactlyPadsShortFiles(t *testing.T) {
	got, err := io.ReadAll(Exactly(strings.NewReader("abc"), 5))
	if err != nil || string(got) != "abc\x00\x00" {
		t.Errorf("%q %v", got, err)
	}
	if got, _ := io.ReadAll(Exactly(strings.NewReader("abcdef"), 2)); string(got) != "ab" {
		t.Errorf("%q", got)
	}
}

func TestRecoverPreservesViejoDirs(t *testing.T) {
	_, dir := folder(t)
	write := func(rel, body string) {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		must(t, os.MkdirAll(filepath.Dir(full), 0o750))
		must(t, os.WriteFile(full, []byte(body), 0o640))
	}
	write(".colmena/tmp/trabajo1/viejo-world/level.dat", "importante")
	write(".colmena/tmp/viejo-suelto/level.dat", "suelto")
	write(".colmena/tmp/trabajo2/basura.tmp", "x")
	write(".colmena/tmp/archivo-suelto", "x")

	must(t, Recover(dir))

	for _, kept := range []string{".colmena/tmp/trabajo1/viejo-world/level.dat", ".colmena/tmp/viejo-suelto/level.dat"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(kept))); err != nil {
			t.Errorf("Recover borró %s: %v", kept, err)
		}
	}
	for _, gone := range []string{".colmena/tmp/trabajo2", ".colmena/tmp/archivo-suelto"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(gone))); err == nil {
			t.Errorf("Recover no limpió %s", gone)
		}
	}
}
