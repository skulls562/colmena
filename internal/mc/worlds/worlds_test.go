package worlds

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/worlds/nbt"
)

var ctx = context.Background()

// ---- NBT de mentira ----

const (
	tagLong     = 4
	tagString   = 8
	tagList     = 9
	tagCompound = 10
)

func text(s string) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(s))), s...)
}

func tag(kind byte, name string, payload []byte) []byte {
	return slices.Concat([]byte{kind}, text(name), payload)
}

func compound(name string, children ...[]byte) []byte {
	return tag(tagCompound, name, append(bytes.Join(children, nil), 0))
}

func texts(name string, list ...string) []byte {
	b := binary.BigEndian.AppendUint32([]byte{tagString}, uint32(len(list)))
	for _, s := range list {
		b = append(b, text(s)...)
	}
	return tag(tagList, name, b)
}

func long(name string, n int64) []byte {
	return tag(tagLong, name, binary.BigEndian.AppendUint64(nil, uint64(n)))
}

func packed(b []byte) string {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.String()
}

// levelDat es un level.dat como los de verdad.
func levelDat(version string, enabled ...string) string {
	return packed(compound("", compound("Data", long("RandomSeed", 42), long("LastPlayed", 1798147815760),
		compound("Version", tag(tagString, "Name", text(version))),
		compound("DataPacks", texts("Enabled", enabled...), texts("Disabled", "file/apagado.zip")))))
}

// ---- instancias de mentira ----

type fixture struct {
	t    *testing.T
	s    *Service
	dir  string
	root *os.Root
}

const lockPaper = `{"schema":1,"minecraft":{"software":"paper","mc_version":"1.21.11","build":"1","java_major":21,"launch":{"jar":"server.jar"}}}`

func setup(t *testing.T, tree map[string]string) *fixture {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	must(t, err)
	t.Cleanup(func() { root.Close() })
	f := &fixture{t, New(), dir, root}
	f.write(map[string]string{server.LockFile: lockPaper})
	f.write(tree)
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) write(tree map[string]string) {
	f.t.Helper()
	for name, body := range tree {
		full := filepath.Join(f.dir, filepath.FromSlash(name))
		must(f.t, os.MkdirAll(filepath.Dir(full), 0o750))
		must(f.t, os.WriteFile(full, []byte(body), 0o600))
	}
}

// tree lista los archivos de la instancia, sin la carpeta privada ni el registro de lo instalado.
func (f *fixture) tree() string {
	f.t.Helper()
	var out []string
	must(f.t, fs.WalkDir(f.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == files.Private {
			return fs.SkipDir
		}
		if !d.IsDir() && p != server.LockFile {
			out = append(out, p)
		}
		return nil
	}))
	return strings.Join(out, " ")
}

// clean comprueba que no quedaron restos en la zona de trabajo.
func (f *fixture) clean() {
	f.t.Helper()
	items, err := os.ReadDir(filepath.Join(f.dir, files.Private, "tmp"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		f.t.Fatal(err)
	}
	if len(items) > 0 {
		f.t.Errorf("quedan %d restos en la carpeta temporal", len(items))
	}
}

func (f *fixture) list() Listing {
	f.t.Helper()
	l, err := f.s.List(ctx, f.root, "")
	must(f.t, err)
	return l
}

func names(l Listing) string {
	var out []string
	for _, w := range l.Worlds {
		out = append(out, w.Name)
	}
	return strings.Join(out, " ")
}

func wantKind(t *testing.T, err error, kind fault.Kind, text string) {
	t.Helper()
	if !fault.Is(err, kind) || !strings.Contains(err.Error(), text) {
		t.Errorf("error %v; quería la clase %d con «%s»", err, kind, text)
	}
}

// oldPaper es un mundo de Paper hasta 1.21, con tres carpetas.
func oldPaper() map[string]string {
	return map[string]string{
		"server.properties": "level-seed=abc\n",
		"world/level.dat":   levelDat("1.21.11", "vanilla", "file/bueno.zip"), "world/region/r.0.0.mca": strings.Repeat("a", 100), "world/session.lock": "x",
		"world_nether/level.dat": levelDat("1.21.11"), "world_nether/DIM-1/region/r.0.0.mca": strings.Repeat("b", 50),
		"world_the_end/level.dat": levelDat("1.21.11"), "world_the_end/DIM1/region/r.0.0.mca": strings.Repeat("c", 25),
	}
}

// ---- listar ----

func TestList(t *testing.T) {
	f := setup(t, oldPaper())
	f.write(map[string]string{"antiguo/level.dat": "roto", "plugins/x/config.yml": "", "suelto_nether/level.dat": levelDat("1.20.1")})
	l := f.list()
	if names(l) != "world antiguo suelto_nether" || l.NextSeed != "abc" {
		t.Fatalf("%s, semilla %q", names(l), l.NextSeed)
	}
	w := l.Worlds[0]
	if !w.Active || !w.Exists || w.Seed != "42" || w.MCVersion != "1.21.11" || w.ModifiedAt.Year() != 2026 || strings.Join(w.Folders, " ") != "world world_nether world_the_end" {
		t.Errorf("%+v", w)
	}
	if len(w.Dimensions) != 3 || w.Dimensions[0].ID != Overworld || w.Dimensions[1].ID != Nether || w.Dimensions[1].Size <= 50 || w.Dimensions[2].ID != End ||
		w.Size != w.Dimensions[0].Size+w.Dimensions[1].Size+w.Dimensions[2].Size {
		t.Errorf("%+v", w.Dimensions)
	}
	if broken := l.Worlds[1]; broken.Active || !broken.Exists || broken.MCVersion != "" || broken.Seed != "" {
		t.Errorf("%+v", broken)
	}
	if _, err := f.s.Find(ctx, f.root, "", "plugins"); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("%v", err)
	}
	f.write(map[string]string{"world/region/r.1.1.mca": "nuevo"})
	if again := f.list(); again.Worlds[0].Size != w.Size {
		t.Error("el tamaño se recuerda un rato")
	}
	f.write(map[string]string{"world/level.dat": "guardado otra vez, y dañado"})
	if again := f.list(); again.Worlds[0].Size == w.Size {
		t.Error("al guardar el mundo se vuelve a medir")
	}
}

func TestListModernAndModded(t *testing.T) {
	f := setup(t, map[string]string{
		"world/level.dat": levelDat("26.3"), "world/dimensions/minecraft/overworld/region/a": "1234", "world/dimensions/minecraft/the_nether/region/a": "12",
		"world/dimensions/minecraft/the_end/data/x": "1", "world/dimensions/twilightforest/twilight/region/a": "123", "world/dimensions/MAL/x/y": "1",
		"world/DIM-1/region/a": "1", // un mundo a medio convertir tiene las dos
	})
	w := f.list().Worlds[0]
	got := map[string]int64{}
	var order []string
	for _, d := range w.Dimensions {
		got[d.ID] = d.Size
		order = append(order, d.ID)
	}
	if strings.Join(order, " ") != "overworld nether end twilightforest:twilight" || got[Nether] != 3 || got[End] != 1 || got["twilightforest:twilight"] != 3 {
		t.Errorf("%v %v", order, got)
	}
}

func TestListBeforeTheFirstStart(t *testing.T) {
	f := setup(t, nil)
	l := f.list()
	if names(l) != "world" || !l.Worlds[0].Active || l.Worlds[0].Exists || l.Worlds[0].Size != 0 || l.Worlds[0].Datapacks == nil {
		t.Errorf("%+v", l)
	}
}

// server.properties se puede editar a mano: el nombre del mundo no puede llevar a otra carpeta.
func TestHostileLevelNames(t *testing.T) {
	for _, name := range []string{"..", "../..", ".", "a/b", `a\\b`, "/etc", "C:", ".colmena", ".COLMENA", "NUL", "a:b"} {
		f := setup(t, map[string]string{"server.properties": "level-name=" + name + "\n", "otro/level.dat": levelDat("1.21.11"), ".colmena/level.dat": levelDat("1.21.11")})
		if l := f.list(); names(l) != "otro" || l.Worlds[0].Active {
			t.Errorf("%q: %s", name, names(l))
		}
		if err := f.s.Reset(ctx, f.root, "", Reset{World: name}); err == nil {
			t.Errorf("%q: no debía borrar nada", name)
		}
		if VersionOf(f.root, name) != "" {
			t.Errorf("%q: no se lee", name)
		}
	}
}

// Hasta el primer guardado no hay level.dat, pero el mundo ya está ahí.
func TestWorldWithoutLevelYet(t *testing.T) {
	f := setup(t, map[string]string{"world/session.lock": "x", "world/paper-world.yml": "a: 1"})
	if w := f.list().Worlds[0]; !w.Exists || !w.Active || w.Size != 5 || !w.ModifiedAt.IsZero() {
		t.Errorf("%+v", w)
	}
	must(t, f.s.Reset(ctx, f.root, "", Reset{World: "world"}))
	if got := f.tree(); got != "" {
		t.Errorf("quedó %s", got)
	}
	// Una carpeta del servidor no pasa por mundo aunque la elijan como tal.
	f = setup(t, map[string]string{"server.properties": "level-name=plugins\n", "plugins/region/x": "1"})
	if l := f.list(); len(l.Worlds) != 0 {
		t.Errorf("%+v", l)
	}
	if err := f.s.Reset(ctx, f.root, "", Reset{World: "plugins"}); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("%v", err)
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		world, mc string
		want      bool
	}{{"26.3", "1.21.11", true}, {"1.21.11", "26.3", false}, {"1.21.11", "1.21.11", false}, {"26w01a", "1.21.11", false}, {"", "1.21", false}, {"1.21.11", "1.21.9", true}} {
		if Newer(c.world, c.mc) != c.want {
			t.Errorf("%+v", c)
		}
	}
	f := setup(t, oldPaper())
	if v := VersionOf(f.root, "world"); v != "1.21.11" {
		t.Error(v)
	}
}

// ---- empezar de nuevo ----

func TestResetWorld(t *testing.T) {
	f := setup(t, oldPaper())
	f.write(map[string]string{"world/datapacks/bueno.zip": "x", "otro/level.dat": levelDat("1.21.11")})
	f.list() // recuerda los tamaños
	seed := "123"
	must(t, f.s.Reset(ctx, f.root, "", Reset{World: "world", Seed: &seed}))
	if got := f.tree(); got != "otro/level.dat server.properties world/datapacks/bueno.zip" {
		t.Errorf("quedó %s", got)
	}
	f.clean()
	l := f.list()
	if l.NextSeed != "123" || l.Worlds[0].Exists || !l.Worlds[0].Active || l.Worlds[0].Size != 1 || len(l.Worlds[0].Datapacks) != 1 {
		t.Errorf("%+v", l)
	}
	wantKind(t, f.s.Reset(ctx, f.root, "", Reset{World: "world"}), fault.KindConflict, "todavía no se ha creado")
	must(t, f.s.Reset(ctx, f.root, "", Reset{World: "otro", DropDatapacks: true}))
	if got := f.tree(); got != "server.properties world/datapacks/bueno.zip" {
		t.Errorf("quedó %s", got)
	}
}

func TestResetDimension(t *testing.T) {
	f := setup(t, oldPaper())
	must(t, f.s.Reset(ctx, f.root, "", Reset{World: "world", Dimension: Nether}))
	if got := f.tree(); strings.Contains(got, "nether") || !strings.Contains(got, "world/region") || !strings.Contains(got, "the_end") {
		t.Errorf("quedó %s", got)
	}
	wantKind(t, f.s.Reset(ctx, f.root, "", Reset{World: "world", Dimension: Nether}), fault.KindNotFound, "esa dimensión")

	f = setup(t, map[string]string{"world/level.dat": levelDat("26.3"), "world/dimensions/minecraft/the_end/a": "1", "world/dimensions/minecraft/the_nether/a": "1", "world/DIM1/a": "1", "world/dimensions/mod/luna/a": "1"})
	must(t, f.s.Reset(ctx, f.root, "", Reset{World: "world", Dimension: End}))
	must(t, f.s.Reset(ctx, f.root, "", Reset{World: "world", Dimension: "mod:luna"}))
	if got := f.tree(); got != "world/dimensions/minecraft/the_nether/a world/level.dat" {
		t.Errorf("quedó %s", got)
	}
}

func TestResetRejects(t *testing.T) {
	f := setup(t, oldPaper())
	before := f.tree()
	bad := "a\nenable-rcon=true"
	seed := "1"
	for name, r := range map[string]Reset{
		"otro nombre": {World: "World"}, "vacío": {}, "ruta": {World: "world/region"}, "carpeta aparte": {World: "world_nether"}, "fuera": {World: "../x"},
		"dimensión rara": {World: "world", Dimension: "minecraft:../../.."}, "puntos": {World: "world", Dimension: "..:.."}, "mundo normal": {World: "world", Dimension: Overworld},
		"semilla con salto": {World: "world", Seed: &bad}, "semilla de una dimensión": {World: "world", Dimension: Nether, Seed: &seed},
	} {
		if err := f.s.Reset(ctx, f.root, "", r); err == nil {
			t.Errorf("%s: debía fallar", name)
		} else if _, ok := fault.As(err); !ok {
			t.Errorf("%s: error interno %v", name, err)
		}
	}
	if f.tree() != before {
		t.Errorf("algo cambió: %s", f.tree())
	}
	if data, _ := f.root.ReadFile("server.properties"); strings.Contains(string(data), "rcon") {
		t.Error("coló un ajuste")
	}
}

// Si la segunda carpeta no se deja mover, la primera vuelve a su sitio.
func TestMoverUndoes(t *testing.T) {
	f := setup(t, oldPaper())
	before := f.tree()
	m := &mover{root: f.root}
	must(t, m.move("world", "aparte"))
	err := m.move("no-existe", "x")
	if err = m.undo(err); !fault.Is(err, fault.KindNotFound) || f.tree() != before {
		t.Errorf("%v: %s", err, f.tree())
	}
	must(t, m.root.Rename("world", "perdido"))
	if err := m.undo(errors.New("algo")); err == nil || !strings.Contains(err.Error(), "restaura la copia") {
		t.Errorf("%v", err)
	}
}

func TestSetSeed(t *testing.T) {
	f := setup(t, map[string]string{"server.properties": "motd=hola\n"})
	must(t, SetSeed(f.root, "", "-55 ñ"))
	if l := f.list(); l.NextSeed != "-55 ñ" {
		t.Errorf("%q", l.NextSeed)
	}
	must(t, SetSeed(f.root, "", ""))
	if l := f.list(); l.NextSeed != "" {
		t.Errorf("%q", l.NextSeed)
	}
	var e *fault.Error
	if err := SetSeed(f.root, "", "a\nb"); !errors.As(err, &e) || e.Field != "seed" {
		t.Errorf("%v", err)
	}
}

// ---- subir y bajar ----

func zipOf(t *testing.T, tree map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(tree)) {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if strings.HasSuffix(name, "@enlace") {
			h.SetMode(fs.ModeSymlink | 0o777)
		}
		e, err := w.CreateHeader(h)
		must(t, err)
		_, err = io.WriteString(e, tree[name])
		must(t, err)
	}
	must(t, w.Close())
	return buf.Bytes()
}

func tarGz(t *testing.T, tree map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for name, body := range tree {
		must(t, w.WriteHeader(&tar.Header{Name: name, Size: int64(len(body)), Mode: 0o644, Typeflag: tar.TypeReg}))
		_, err := io.WriteString(w, body)
		must(t, err)
	}
	must(t, errors.Join(w.Close(), gz.Close()))
	return buf.Bytes()
}

func (f *fixture) send(data []byte) *Upload {
	f.t.Helper()
	u, err := Receive(f.dir)
	must(f.t, err)
	must(f.t, u.Add(ctx, bytes.NewReader(data), 1<<30))
	return u
}

func (f *fixture) upload(data []byte, target Target) (string, *Staged, error) {
	f.t.Helper()
	u := f.send(data)
	defer u.Close()
	st, err := u.Open(ctx, "", nil)
	if err != nil {
		return "", nil, err
	}
	name, err := f.s.Place(st, target)
	return name, st, err
}

func TestUploadShapes(t *testing.T) {
	level := levelDat("1.21.11")
	for name, c := range map[string]struct {
		tree map[string]string
		want string
	}{
		"contenido suelto": {map[string]string{"level.dat": level, "region/a": "1", "session.lock": "x"}, "nuevo/level.dat nuevo/region/a server.properties"},
		"una carpeta":      {map[string]string{"Mi mundo/level.dat": level, "Mi mundo/region/a": "1", "__MACOSX/x": "1", "leeme.txt": "x"}, "nuevo/level.dat nuevo/region/a server.properties"},
		"dentro de saves":  {map[string]string{"minecraft/saves/M/level.dat": level, "minecraft/saves/M/region/a": "1"}, "nuevo/level.dat nuevo/region/a server.properties"},
		"las tres de Paper": {map[string]string{"w/level.dat": level, "w_nether/level.dat": level, "w_nether/DIM-1/a": "1", "w_the_end/level.dat": level, "w_the_end/DIM1/a": "1"},
			"nuevo/level.dat nuevo_nether/DIM-1/a nuevo_nether/level.dat nuevo_the_end/DIM1/a nuevo_the_end/level.dat server.properties"},
	} {
		for _, data := range [][]byte{zipOf(t, c.tree), tarGz(t, c.tree)} {
			f := setup(t, nil)
			got, st, err := f.upload(data, Target{Name: "nuevo"})
			if err != nil || got != "nuevo" || f.tree() != c.want {
				t.Errorf("%s: %q, %v, %s", name, got, err, f.tree())
			}
			if err == nil && (st.MCVersion != "1.21.11" || len(st.Notes) != 0) {
				t.Errorf("%s: %+v", name, st)
			}
			if l := f.list(); err == nil && (!l.Worlds[0].Active || l.Worlds[0].Name != "nuevo") {
				t.Errorf("%s: el servidor debe abrirlo: %s", name, names(l))
			}
			f.clean()
		}
	}
}

func TestUploadReplaces(t *testing.T) {
	f := setup(t, oldPaper())
	data := zipOf(t, map[string]string{"level.dat": levelDat("1.20.1"), "region/nuevo": "1"})
	before := f.tree()
	_, _, err := f.upload(data, Target{})
	var e *fault.Error
	if !errors.As(err, &e) || e.Field != "replace" || f.tree() != before {
		t.Fatalf("%v", err)
	}
	name, st, err := f.upload(data, Target{Replace: true})
	if err != nil || name != "world" || f.tree() != "server.properties world/level.dat world/region/nuevo" {
		t.Errorf("%q, %v, %s", name, err, f.tree())
	}
	if len(st.Notes) != 1 || !strings.Contains(st.Notes[0], "se convertirá a 1.21.11") {
		t.Errorf("%q", st.Notes)
	}
	// Con Keep se guarda al lado y el servidor sigue con el suyo.
	if _, _, err := f.upload(data, Target{Name: "museo", Keep: true}); err != nil || names(f.list()) != "world museo" {
		t.Errorf("%v, %s", err, names(f.list()))
	}
	f.clean()
}

func TestUploadJoinsDimensionsForPlainServers(t *testing.T) {
	f := setup(t, map[string]string{server.LockFile: strings.Replace(lockPaper, "paper", "fabric", 1)})
	data := zipOf(t, map[string]string{"w/level.dat": levelDat("1.21.11"), "w_nether/level.dat": levelDat("1.21.11"), "w_nether/DIM-1/a": "1", "w_the_end/level.dat": levelDat("1.21.11"), "w_the_end/DIM1/a": "1"})
	_, st, err := f.upload(data, Target{})
	if err != nil || f.tree() != "world/DIM-1/a world/DIM1/a world/level.dat" || len(st.Notes) != 1 {
		t.Errorf("%v, %s, %+v", err, f.tree(), st)
	}
}

func TestUploadRejects(t *testing.T) {
	level := levelDat("1.21.11")
	bomb := map[string]string{"level.dat": level}
	bomb["region/a"] = strings.Repeat("\x00", 1<<20)
	for name, c := range map[string]struct {
		data   []byte
		target Target
		text   string
	}{
		"no es un archivo comprimido": {[]byte("hola, soy un texto"), Target{}, "sube el mundo en"},
		"vacío":                       {nil, Target{}, "sube el mundo en"},
		"zip cortado":                 {zipOf(t, map[string]string{"level.dat": level})[:60], Target{}, "dañado"},
		"sin mundo":                   {zipOf(t, map[string]string{"a.txt": "x"}), Target{}, "falta level.dat"},
		"level.dat falso":             {zipOf(t, map[string]string{"level.dat": "hola"}), Target{}, "dañado"},
		"level.dat sin Data":          {zipOf(t, map[string]string{"level.dat": packed(compound(""))}), Target{}, "dañado"},
		"dos mundos":                  {zipOf(t, map[string]string{"a/level.dat": level, "b/level.dat": level}), Target{}, "2 mundos"},
		"más nuevo":                   {zipOf(t, map[string]string{"level.dat": levelDat("26.3")}), Target{}, "26.3"},
		"se sale":                     {zipOf(t, map[string]string{"level.dat": level, "../../fuera": "x"}), Target{}, "ruta no permitida"},
		"ruta absoluta":               {tarGz(t, map[string]string{"level.dat": level, "/etc/fuera": "x"}), Target{}, "ruta no permitida"},
		"flujo NTFS":                  {zipOf(t, map[string]string{"level.dat": level, "a:b": "x"}), Target{}, "ruta no permitida"},
		"muy hondo":                   {zipOf(t, map[string]string{"a/b/c/d/e/f/level.dat": level}), Target{}, "falta level.dat"},
		"nombre con ruta":             {zipOf(t, map[string]string{"level.dat": level}), Target{Name: "../x"}, "nombre"},
		"nombre privado":              {zipOf(t, map[string]string{"level.dat": level}), Target{Name: ".colmena"}, "nombre"},
		"nombre reservado":            {zipOf(t, map[string]string{"level.dat": level}), Target{Name: "Plugins"}, "nombre"},
		"nombre de dimensión":         {zipOf(t, map[string]string{"level.dat": level}), Target{Name: "x_nether"}, "nombre"},
		"carpeta ajena":               {zipOf(t, map[string]string{"level.dat": level}), Target{Name: "datos", Replace: true}, "no es un mundo"},
		"carpeta ajena sin reemplazo": {zipOf(t, map[string]string{"level.dat": level}), Target{Name: "datos"}, "ya hay"},
	} {
		f := setup(t, map[string]string{"datos/importante.txt": "x"})
		_, _, err := f.upload(c.data, c.target)
		if e, ok := fault.As(err); !ok || !strings.Contains(e.Message, c.text) {
			t.Errorf("%s: %v", name, err)
		}
		if f.tree() != "datos/importante.txt" {
			t.Errorf("%s: cambió %s", name, f.tree())
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(f.dir), "fuera")); err == nil {
			t.Fatalf("%s: escribió fuera", name)
		}
		f.clean()
	}
}

func TestUploadSkipsLinks(t *testing.T) {
	f := setup(t, nil)
	_, st, err := f.upload(zipOf(t, map[string]string{"level.dat": levelDat("1.21.11"), "region@enlace": "../../.."}), Target{})
	if err != nil || len(st.Notes) != 1 || strings.Contains(f.tree(), "enlace") {
		t.Errorf("%v, %+v, %s", err, st, f.tree())
	}
}

func TestReceiveLimits(t *testing.T) {
	f := setup(t, nil)
	u, err := Receive(f.dir)
	must(t, err)
	wantKind(t, u.Add(ctx, strings.NewReader("0123456789"), 5), fault.KindTooLarge, "máximo")
	wantKind(t, u.Add(ctx, strings.NewReader("x"), 5), fault.KindInvalid, "un solo archivo")
	u.Close()
	f.clean()
	u, err = Receive(f.dir)
	must(t, err)
	defer u.Close()
	_, err = u.Open(ctx, "", nil)
	wantKind(t, err, fault.KindInvalid, "no llegó")
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := u.Add(canceled, strings.NewReader("x"), 5); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	if _, err := Receive(filepath.Join(f.dir, "nada")); err == nil {
		t.Error("carpeta inexistente")
	}
}

func TestDownloadRoundTrip(t *testing.T) {
	f := setup(t, oldPaper())
	w := f.list().Worlds[0]
	var buf bytes.Buffer
	must(t, w.WriteZip(ctx, f.root, &buf, func() error { return nil }))
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	must(t, err)
	for _, e := range z.File {
		if path.Base(e.Name) == lockFile {
			t.Error("el candado no se copia")
		}
	}
	other := setup(t, nil)
	if _, _, err := other.upload(buf.Bytes(), Target{}); err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(strings.TrimPrefix(f.tree(), "server.properties "), " world/session.lock", "", 1); other.tree() != want {
		t.Errorf("llegó %s\nquería %s", other.tree(), want)
	}
	stop := errors.New("se encendió")
	if err := w.WriteZip(ctx, f.root, io.Discard, func() error { return stop }); !errors.Is(err, stop) {
		t.Errorf("%v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := w.WriteZip(canceled, f.root, io.Discard, func() error { return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	wantKind(t, World{}.WriteZip(ctx, f.root, io.Discard, nil), fault.KindConflict, "no se ha creado")
}

// ---- paquetes de datos ----

const goodMeta = `{"pack":{"pack_format":94,"description":[{"text":"Árboles "},{"text":"§aque caen"}]}}`

func TestDatapacks(t *testing.T) {
	f := setup(t, oldPaper())
	f.write(map[string]string{
		"world/datapacks/bueno.zip": string(zipOf(t, map[string]string{"pack.mcmeta": goodMeta, "data/a/x.json": "{}"})), "world/datapacks/apagado.zip": "roto",
		"world/datapacks/carpeta/pack.mcmeta": `{"pack":{"min_format":[94,1],"max_format":[94,1],"description":"Con carpeta"}}`, "world/datapacks/bukkit/pack.mcmeta": "{}", "world/datapacks/leeme.txt": "x",
	})
	packs := f.list().Worlds[0].Datapacks
	if len(packs) != 3 {
		t.Fatalf("%+v", packs)
	}
	off, good, dir := packs[0], packs[1], packs[2]
	if good.File != "bueno.zip" || good.Description != "Árboles que caen" || good.Format != 94 || good.Enabled == nil || !*good.Enabled || good.Problem != "" || good.Size == 0 {
		t.Errorf("%+v", good)
	}
	if off.Problem == "" || off.Enabled == nil || *off.Enabled {
		t.Errorf("%+v", off)
	}
	if !dir.Folder || dir.Format != 94 || dir.Description != "Con carpeta" || dir.Enabled != nil {
		t.Errorf("%+v", dir)
	}

	w := f.list().Worlds[0]
	must(t, RemovePack(f.root, w, "bueno.zip", "ana"))
	if strings.Contains(f.tree(), "bueno.zip") {
		t.Error("sigue ahí")
	}
	folder, err := files.Open(f.dir)
	must(t, err)
	defer folder.Close()
	if trash, err := folder.TrashList(); err != nil || len(trash) != 1 || trash[0].Path != "world/datapacks/bueno.zip" || trash[0].DeletedBy != "ana" {
		t.Errorf("%+v, %v", trash, err)
	}
	w = f.list().Worlds[0]
	for _, name := range []string{"bueno.zip", "../level.dat", "bukkit", "", "leeme.txt"} {
		wantKind(t, RemovePack(f.root, w, name, "ana"), fault.KindNotFound, "no tiene ese paquete")
	}
}

func TestAddPack(t *testing.T) {
	f := setup(t, nil)
	w := f.list().Worlds[0]
	data := zipOf(t, map[string]string{"pack.mcmeta": goodMeta, "data/a/x.json": "{}"})
	add := func(data []byte, w World, replace bool) (Datapack, error) {
		u := f.send(data)
		defer u.Close()
		return u.AddPack(ctx, w, "p.zip", replace)
	}
	// Antes del primer encendido también vale: el mundo nace con él.
	p, err := add(data, w, false)
	if err != nil || p.Format != 94 || f.tree() != "world/datapacks/p.zip" {
		t.Fatalf("%+v, %v, %s", p, err, f.tree())
	}
	_, err = add(data, w, false)
	var e *fault.Error
	if !errors.As(err, &e) || e.Field != "replace" {
		t.Errorf("%v", err)
	}
	if _, err := add(data, w, true); err != nil {
		t.Error(err)
	}
	if _, err := add(data, World{Name: "nada"}, false); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("%v", err)
	}
	for name, c := range map[string]struct {
		data []byte
		text string
	}{
		"no es zip": {[]byte("hola"), "dañado"}, "sin ficha": {zipOf(t, map[string]string{"data/x": "1"}), "falta pack.mcmeta"},
		"en una carpeta": {zipOf(t, map[string]string{"p/pack.mcmeta": goodMeta}), "dentro de una carpeta"}, "de recursos": {zipOf(t, map[string]string{"pack.mcmeta": goodMeta, "assets/x": "1"}), "de recursos"},
		"ficha rota": {zipOf(t, map[string]string{"pack.mcmeta": "{"}), "dañado"}, "ficha sin formato": {zipOf(t, map[string]string{"pack.mcmeta": `{"pack":{}}`}), "dañado"},
		"ficha enorme": {zipOf(t, map[string]string{"pack.mcmeta": strings.Repeat(" ", maxMeta+1)}), "demasiado grande"},
		"se sale":      {zipOf(t, map[string]string{"pack.mcmeta": goodMeta, "../x": "1"}), "ruta no permitida"},
	} {
		if _, err := add(c.data, w, true); err == nil || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: %v", name, err)
		}
	}
	f.clean()
}

func TestPackName(t *testing.T) {
	for in, want := range map[string]string{"Vein Miner v1.2.zip": "Vein_Miner_v1.2.zip", `C:\x\a.zip`: "a.zip", "a.ZIP": "", "a.jar": "", "../a.zip": "a.zip", ".zip": "", "ñ.zip": "", "a;b.zip": "", "nul.zip": "", "": ""} {
		if got, err := PackName(in); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
}

func TestDescribeTextIsBounded(t *testing.T) {
	deep := strings.Repeat(`{"extra":[`, 100) + `"x"` + strings.Repeat("]}", 100)
	if got := describeText([]byte(deep)); got != "" {
		t.Errorf("%q", got)
	}
	if got := describeText([]byte(`"` + strings.Repeat("ñ", 5000) + `\n\u202e"`)); len([]rune(got)) != maxPackText {
		t.Errorf("%d", len([]rune(got)))
	}
}

// makeLink crea un enlace a carpeta (unión en Windows, enlace simbólico en Unix).
func makeLink(t *testing.T, target, name string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		must(t, os.Symlink(target, name))
		return
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", name, target).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// ---- seguridad y casos límite (1-3) ----

func TestReservedAndHiddenFoldersIgnored(t *testing.T) {
	lvl := levelDat("1.21.11")
	f := setup(t, map[string]string{
		"world/level.dat":   lvl,
		"cache/level.dat":   lvl,
		"LOGS/level.dat":    lvl,
		".fabric/level.dat": lvl,
		".oculto/level.dat": lvl,
	})
	if got := names(f.list()); got != "world" {
		t.Fatalf("listó carpetas reservadas u ocultas: %q", got)
	}
	for _, bad := range []string{"cache", "LOGS", ".fabric", ".oculto"} {
		wantKind(t, f.s.Reset(ctx, f.root, "", Reset{World: bad}), fault.KindNotFound, "no existe")
		if _, err := os.Stat(filepath.Join(f.dir, bad, "level.dat")); err != nil {
			t.Errorf("%s se borró pese a estar reservada u oculta", bad)
		}
	}
	// También si alguien edita server.properties para apuntar a una oculta o reservada.
	for _, bad := range []string{".fabric", "CACHE"} {
		f := setup(t, map[string]string{
			"server.properties": "level-name=" + bad + "\n",
			bad + "/level.dat":  lvl,
			"otro/level.dat":    lvl,
		})
		if l := f.list(); names(l) != "otro" || l.Worlds[0].Active {
			t.Errorf("%q: %s", bad, names(l))
		}
	}
}

func TestResetAndPlaceRejectLinksInWorld(t *testing.T) {
	f := setup(t, oldPaper())
	outside := t.TempDir()
	must(t, os.WriteFile(filepath.Join(outside, "dato.txt"), []byte("valioso"), 0o600))
	makeLink(t, outside, filepath.Join(f.dir, "world", "extra"))

	wantKind(t, f.s.Check(ctx, f.root, "", Reset{World: "world"}), fault.KindConflict, "enlaces")
	wantKind(t, f.s.Reset(ctx, f.root, "", Reset{World: "world"}), fault.KindConflict, "enlaces")
	if _, err := os.Stat(filepath.Join(f.dir, "world", "level.dat")); err != nil {
		t.Fatal("se borró el mundo pese a tener enlaces que la copia omite")
	}

	data := zipOf(t, map[string]string{"level.dat": levelDat("1.21.11"), "region/a": "1"})
	_, _, err := f.upload(data, Target{Replace: true})
	wantKind(t, err, fault.KindConflict, "enlaces")
	if _, err := os.Stat(filepath.Join(f.dir, "world", "region", "r.0.0.mca")); err != nil {
		t.Fatal("Place sustituyó un mundo con enlaces que la copia omite")
	}

	// También rechaza nombres que no son UTF-8 válido.
	info, err := f.root.Lstat("world/level.dat")
	must(t, err)
	wantKind(t, checkEntry("world/\xff\xfe", info), fault.KindConflict, "no UTF-8")
}

func TestShortAliasOfPrivateFolder(t *testing.T) {
	f := setup(t, map[string]string{
		"server.properties":  "level-name=COLMEN~1\n",
		".colmena/level.dat": levelDat("1.21.11"),
		"otro/level.dat":     levelDat("1.21.11"),
	})
	if info, err := f.root.Stat("COLMEN~1"); err != nil || !info.IsDir() {
		t.Skip("este disco no crea nombres cortos 8.3")
	}
	if l := f.list(); names(l) != "otro" || l.Worlds[0].Active {
		t.Fatalf("COLMEN~1 se trató como mundo: %s", names(l))
	}
	if err := f.s.Reset(ctx, f.root, "", Reset{World: "COLMEN~1"}); err == nil {
		t.Error("Reset aceptó COLMEN~1")
	}
	if v := VersionOf(f.root, "COLMEN~1"); v != "" {
		t.Errorf("VersionOf leyó COLMEN~1: %q", v)
	}
	if _, err := f.s.Resolve(f.root, Target{Name: "COLMEN~1"}); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("Resolve aceptó COLMEN~1: %v", err)
	}
}

func TestUpperCaseDimensionSuffixes(t *testing.T) {
	lvl := levelDat("1.21.11")
	f := setup(t, map[string]string{
		"world/level.dat":         lvl,
		"world_NETHER/level.dat":  lvl,
		"world_THE_END/level.dat": lvl,
	})
	if got := names(f.list()); got != "world" {
		t.Fatalf("sufijos en mayúsculas aparecieron como mundos aparte: %q", got)
	}
	for _, bad := range []string{"x_NETHER", "x_The_End", "x_THE_END"} {
		wantKind(t, func() error { _, err := f.s.Resolve(f.root, Target{Name: bad}); return err }(), fault.KindInvalid, "usa el servidor")
	}
	// Subir un archivo con carpetas en mayúsculas también debe reconocerlas como un solo mundo.
	other := setup(t, nil)
	data := zipOf(t, map[string]string{
		"w/level.dat":         lvl,
		"w_NETHER/level.dat":  lvl,
		"w_NETHER/DIM-1/a":    "1",
		"w_THE_END/level.dat": lvl,
		"w_THE_END/DIM1/a":    "1",
	})
	if name, _, err := other.upload(data, Target{Name: "nuevo"}); err != nil || name != "nuevo" {
		t.Errorf("upload con sufijos en mayúsculas: %q %v", name, err)
	}
}

// ---- seguridad y casos límite (4-6) ----

func TestBadJunctionDoesNotBreakListOrOtherResets(t *testing.T) {
	lvl := levelDat("1.21.11")
	outside := t.TempDir()

	// Caso 1: una unión mala dentro de un mundo (datapacks apuntando fuera).
	f := setup(t, map[string]string{
		"world/level.dat": lvl,
		"otro/level.dat":  lvl,
	})
	makeLink(t, outside, filepath.Join(f.dir, "world", "datapacks"))

	l, err := f.s.List(ctx, f.root, "")
	if err != nil {
		t.Fatalf("una unión mala rompió List: %v", err)
	}
	if names(l) != "world otro" {
		t.Fatalf("esperaba ambos mundos, obtuve %q", names(l))
	}
	if l.Worlds[0].Problem == "" || l.Worlds[1].Problem != "" {
		t.Fatalf("esperaba world dañado y otro sano: %+v", l.Worlds)
	}
	wantKind(t, f.s.Reset(ctx, f.root, "", Reset{World: "world"}), fault.KindConflict, "dañado")
	if err := f.s.Reset(ctx, f.root, "", Reset{World: "otro"}); err != nil {
		t.Fatalf("una unión mala en otro mundo rompió Reset: %v", err)
	}

	// Caso 2: la propia carpeta del mundo activo es una unión hacia fuera.
	f2 := setup(t, map[string]string{
		"server.properties": "level-name=roto\n",
		"otro/level.dat":    lvl,
	})
	makeLink(t, outside, filepath.Join(f2.dir, "roto"))
	l2, err := f2.s.List(ctx, f2.root, "")
	if err != nil {
		t.Fatalf("un mundo activo con unión mala rompió List: %v", err)
	}
	if names(l2) != "roto otro" {
		t.Fatalf("esperaba roto y otro, obtuve %q", names(l2))
	}
	if l2.Worlds[0].Problem == "" || l2.Worlds[1].Problem != "" {
		t.Fatalf("esperaba roto dañado y otro sano: %+v", l2.Worlds)
	}
	if err := f2.s.Reset(ctx, f2.root, "", Reset{World: "otro"}); err != nil {
		t.Fatalf("Reset de otro mundo falló: %v", err)
	}
}

func TestUploadDoesNotSilentlyDeleteDatapacksOfUncreatedWorld(t *testing.T) {
	f := setup(t, map[string]string{"world/datapacks/p.zip": "paquete"})
	data := zipOf(t, map[string]string{"level.dat": levelDat("1.21.11"), "region/a": "1"})

	_, _, err := f.upload(data, Target{})
	var e *fault.Error
	if !errors.As(err, &e) || e.Kind != fault.KindConflict || e.Field != "replace" {
		t.Fatalf("esperaba conflicto con field=replace para no perder datapacks; obtuve %v", err)
	}
	if got, rerr := os.ReadFile(filepath.Join(f.dir, "world", "datapacks", "p.zip")); rerr != nil || string(got) != "paquete" {
		t.Fatalf("se perdieron los datapacks sin replace: %q %v", got, rerr)
	}
	if _, _, err := f.upload(data, Target{Replace: true}); err != nil {
		t.Fatalf("con replace=true debía sustituir: %v", err)
	}
	f.clean()

	// Con datapacks vacío no hay nada que perder: sube sin replace.
	f2 := setup(t, nil)
	must(t, os.MkdirAll(filepath.Join(f2.dir, "world", "datapacks"), 0o750))
	if _, _, err := f2.upload(data, Target{}); err != nil {
		t.Fatalf("carpeta datapacks vacía no debería bloquear la subida: %v", err)
	}
	f2.clean()
}

func TestUndoFailureReturnsFault(t *testing.T) {
	f := setup(t, oldPaper())
	m := &mover{root: f.root, wait: 250 * time.Millisecond}
	must(t, m.move("world", "aparte"))
	must(t, m.root.Rename("aparte", "perdido"))
	err := m.undo(errors.New("fallo"))
	wantKind(t, err, fault.KindConflict, "restaura la copia")
	if !m.stuck {
		t.Error("m.stuck debía ser true al fallar undo")
	}

	// undo reintenta si el primer Rename falla temporalmente (p. ej. antivirus en Windows).
	f2 := setup(t, oldPaper())
	before := f2.tree()
	orig := renameFn
	t.Cleanup(func() { renameFn = orig })
	attempts := 0
	renameFn = func(root *os.Root, from, to string) error {
		if from == "aparte" && to == "world" {
			attempts++
			if attempts == 1 {
				return errors.New("ocupado un instante")
			}
		}
		return orig(root, from, to)
	}
	m2 := &mover{root: f2.root, wait: 500 * time.Millisecond}
	must(t, m2.move("world", "aparte"))
	err = m2.undo(fault.Conflict("causa"))
	if !fault.Is(err, fault.KindConflict) || m2.stuck || attempts < 2 || f2.tree() != before {
		t.Fatalf("undo debía reintentar y deshacer: err=%v stuck=%v attempts=%d", err, m2.stuck, attempts)
	}
	renameFn = orig

	// Si undo falla en Place, Close no borra el temporal con viejo-world y devuelve fault.
	f3 := setup(t, oldPaper())
	data := zipOf(t, map[string]string{"level.dat": levelDat("1.21.11"), "region/nuevo": "2"})
	u := f3.send(data)
	st, err := u.Open(ctx, "", nil)
	must(t, err)
	renameFn = func(root *os.Root, from, to string) error {
		if strings.HasSuffix(from, "/x") && to == "world" {
			return fs.ErrNotExist // falla colocar el nuevo mundo
		}
		if strings.Contains(from, "viejo-world") && to == "world" {
			return fs.ErrNotExist // falla la marcha atrás
		}
		return orig(root, from, to)
	}
	_, err = f3.s.Place(st, Target{Replace: true})
	renameFn = orig
	wantKind(t, err, fault.KindConflict, "restaura la copia")
	u.Close()
	if _, statErr := os.Stat(filepath.Join(f3.dir, filepath.FromSlash(u.tmp), "viejo-world", "level.dat")); statErr != nil {
		t.Fatalf("Close borró el temporal con viejo-world tras fallar undo: %v", statErr)
	}

	// Si undo falla en Reset, no borra el temporal con viejo-0 y devuelve fault.
	f4 := setup(t, oldPaper())
	renameFn = func(root *os.Root, from, to string) error {
		if from == "world_nether" {
			return fs.ErrNotExist // falla el segundo movimiento
		}
		if strings.Contains(from, "viejo-0") && to == "world" {
			return fs.ErrNotExist // falla la marcha atrás
		}
		return orig(root, from, to)
	}
	err = f4.s.Reset(ctx, f4.root, "", Reset{World: "world"})
	renameFn = orig
	wantKind(t, err, fault.KindConflict, "restaura la copia")
	matches, globErr := filepath.Glob(filepath.Join(f4.dir, files.Private, "tmp", "*", "viejo-0", "level.dat"))
	if globErr != nil || len(matches) != 1 {
		t.Fatalf("Reset borró el temporal con viejo-0 tras fallar undo: %v %v", matches, globErr)
	}
}

func hostileTagBomb(n int) string {
	var body bytes.Buffer
	// Cada etiqueta byte sin nombre ocupa 4 bytes (\x01\x00\x00\x00) y comprime a casi nada.
	entry := []byte{1, 0, 0, 0}
	for range n {
		body.Write(entry)
	}
	return packed(compound("", body.Bytes(), compound("Data", compound("Version", tag(tagString, "Name", text("1.21.11"))))))
}

func hostileIndexZip(t *testing.T, entries int) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	e, err := w.CreateHeader(&zip.FileHeader{Name: packMeta, Method: zip.Deflate})
	must(t, err)
	_, err = io.WriteString(e, goodMeta)
	must(t, err)
	prefix := strings.Repeat("a", 980)
	for i := range entries {
		h := &zip.FileHeader{Name: prefix + "/" + string(rune('a'+i%26)) + "/" + string(rune('a'+(i/26)%26)) + "/" + string(rune('a'+(i/676)%26)) + ".json", Method: zip.Store}
		_, err := w.CreateHeader(h)
		must(t, err)
	}
	must(t, w.Close())
	return buf.Bytes()
}

func TestHostileNBTAndListCancellation(t *testing.T) {
	bomb := hostileTagBomb(150_000)
	start := time.Now()
	if _, err := nbt.Decode(strings.NewReader(bomb), "Data/Version/Name"); !errors.Is(err, nbt.ErrInvalid) {
		t.Errorf("un NBT con 150.000 etiquetas debía rechazarse con ErrInvalid; obtuve %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("tardó demasiado en rechazar el NBT hostil: %s", time.Since(start))
	}

	f := setup(t, map[string]string{
		"world/level.dat": bomb,
		"otro/level.dat":  levelDat("1.21.11"),
	})
	l := f.list()
	if len(l.Worlds) != 2 || l.Worlds[0].MCVersion != "" || l.Worlds[1].MCVersion != "1.21.11" {
		t.Fatalf("resultado inesperado al listar con NBT hostil: %+v", l.Worlds)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.s.List(canceled, f.root, ""); !errors.Is(err, context.Canceled) {
		t.Errorf("List debía respetar la cancelación del contexto entre mundos; obtuve %v", err)
	}

	// La caché por (ruta, tamaño, fecha) se comparte entre List y VersionOf (usado por preflight).
	origOpen := openLevel
	t.Cleanup(func() { openLevel = origOpen })
	decodes := 0
	openLevel = func(root *os.Root, name string, want ...string) (nbt.Doc, error) {
		decodes++
		return origOpen(root, name, want...)
	}
	f2 := setup(t, map[string]string{"world/level.dat": levelDat("1.21.11")})
	if v := f2.list().Worlds[0].MCVersion; v != "1.21.11" || decodes != 1 {
		t.Fatalf("primera lectura: v=%q decodes=%d", v, decodes)
	}
	if v := VersionOf(f2.root, "world"); v != "1.21.11" || decodes != 1 {
		t.Errorf("VersionOf debía reutilizar la caché: v=%q decodes=%d", v, decodes)
	}
	if v := f2.list().Worlds[0].MCVersion; v != "1.21.11" || decodes != 1 {
		t.Errorf("segunda lista debía reutilizar la caché: v=%q decodes=%d", v, decodes)
	}
	f2.write(map[string]string{"world/level.dat": levelDat("26.3")})
	if v := VersionOf(f2.root, "world"); v != "26.3" || decodes != 2 {
		t.Errorf("al cambiar level.dat debía recargar: v=%q decodes=%d", v, decodes)
	}

	// La caché tiene tamaño máximo acotado.
	c := fileCache[int]{limit: 2}
	c.put("a", fileStamp{1, 1}, 1)
	c.put("b", fileStamp{1, 1}, 2)
	c.get("a", fileStamp{1, 1}) // "a" es el más reciente; "b" debe salir
	c.put("c", fileStamp{1, 1}, 3)
	if len(c.items) != 2 {
		t.Errorf("tamaño de caché no acotado: %d", len(c.items))
	}
	if _, ok := c.get("b", fileStamp{1, 1}); ok {
		t.Error("debía expulsar la entrada menos usada")
	}
	if _, ok := c.get("a", fileStamp{1, 1}); !ok {
		t.Error("debía conservar la entrada más reciente")
	}
}

func TestHostileDatapackZipIndexRejected(t *testing.T) {
	// ~4.500 entradas de ~1 KB dan un índice central de ~4,6 MB (> 4 MB de tope para datapacks, < 64 MB general).
	data := hostileIndexZip(t, 4500)
	f := setup(t, map[string]string{
		"world/level.dat":            levelDat("1.21.11"),
		"world/datapacks/hostil.zip": string(data),
	})
	packs := f.list().Worlds[0].Datapacks
	if len(packs) != 1 || packs[0].Problem == "" {
		t.Fatalf("un datapack con índice enorme debía marcarse con problema; obtuve %+v", packs)
	}

	// La ficha del datapack se recuerda por (ruta, tamaño, fecha) y se recarga si cambia el archivo.
	origMeta := readPackedMeta
	t.Cleanup(func() { readPackedMeta = origMeta })
	reads := 0
	readPackedMeta = func(ctx context.Context, root *os.Root, name string) ([]byte, error) {
		reads++
		return origMeta(ctx, root, name)
	}
	goodZip := zipOf(t, map[string]string{"pack.mcmeta": goodMeta, "data/a/x.json": "{}"})
	f2 := setup(t, map[string]string{
		"world/level.dat":           levelDat("1.21.11"),
		"world/datapacks/bueno.zip": string(goodZip),
	})
	if p := f2.list().Worlds[0].Datapacks; len(p) != 1 || p[0].Format != 94 || reads != 1 {
		t.Fatalf("primera lectura de datapack: %+v reads=%d", p, reads)
	}
	if p := f2.list().Worlds[0].Datapacks; len(p) != 1 || p[0].Format != 94 || reads != 1 {
		t.Errorf("segunda lista debía usar la caché de datapacks: %+v reads=%d", p, reads)
	}
	otherZip := zipOf(t, map[string]string{"pack.mcmeta": `{"pack":{"pack_format":48,"description":"Actualizado"}}`, "data/a/x.json": "{}"})
	f2.write(map[string]string{"world/datapacks/bueno.zip": string(otherZip)})
	if p := f2.list().Worlds[0].Datapacks; len(p) != 1 || p[0].Format != 48 || reads != 2 {
		t.Errorf("al cambiar el zip debía recargar: %+v reads=%d", p, reads)
	}
}
