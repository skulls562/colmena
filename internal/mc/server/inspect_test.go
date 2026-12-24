package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/mctest"
	"github.com/skulls562/colmena/internal/template"
)

type inspection struct {
	*Inspector
	fake  *mctest.Fake
	s     Situation
	javas []string
	free  int
}

func inspect(t *testing.T) *inspection {
	t.Helper()
	x := &inspection{fake: mctest.New(t), free: 8000, javas: []string{plantJava(t, 25)}}
	m := New(Options{DataDir: t.TempDir(), UserAgent: "Colmena/prueba", Installer: install.New(nil, ""), Isolator: &machine{}, HTTP: x.fake.Client(), JavaHomes: func() []string { return x.javas }})
	x.Inspector = m.Inspector
	x.Memory = func() (int, int) { return 16000, x.free }
	x.s = Describe(t.TempDir(), false, map[string]string{
		"software": "paper", "mc_version": "26.3", "eula": "true", "ram_mb": "2048", "port": strconv.Itoa(freePort(t)),
	}, template.Limits{})
	return x
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

const lock263 = `{"schema":1,"minecraft":{"software":"paper","mc_version":"26.3","build":"278","java_major":25,"launch":{"jar":"server.jar"}}}`

func (x *inspection) check(t *testing.T, full bool) map[string]Check {
	t.Helper()
	list, err := x.Preflight(context.Background(), x.s, full)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Check{}
	for _, c := range list {
		if c.Title == "" || c.Detail == "" || (c.State != OK && c.Fix == "") {
			t.Errorf("explica poco: %+v", c)
		}
		out[c.ID] = c
	}
	return out
}

func TestPreflightReady(t *testing.T) {
	x := inspect(t)
	write(t, filepath.Join(x.s.Dir, LockFile), lock263)
	write(t, filepath.Join(x.s.Dir, "server.properties"), "white-list=false\n")
	for _, full := range []bool{false, true} {
		got := x.check(t, full)
		for _, id := range []string{"eula", "version", "java", "port", "ram", "disk"} {
			if got[id].State != OK {
				t.Errorf("completa=%v: %+v", full, got[id])
			}
		}
		if len(got) != 6 {
			t.Errorf("sobran avisos: %+v", got)
		}
	}
	if len(x.fake.Hits()) == 0 {
		t.Error("la completa pregunta por la versión")
	}
}

func TestPreflightProblems(t *testing.T) {
	x := inspect(t)
	want := func(why, id string, full bool, state State, text string) {
		t.Helper()
		if c := x.check(t, full)[id]; c.State != state || !strings.Contains(c.Title+c.Detail+c.Fix, text) {
			t.Errorf("%s: %+v", why, c)
		}
	}
	base := x.s
	want("sin instalar", "version", false, Warn, "Sin instalar")
	want("se puede instalar", "version", true, OK, "26.3")
	x.s.Version = "26.4.1"
	want("sin estable", "version", true, Bad, "no tiene una compilación estable")
	x.s.Version = "latest"
	want("la más nueva", "version", true, OK, "26.3")
	x.s = base
	x.s.EULA = false
	want("EULA", "eula", false, Bad, "EULA")
	x.s = base

	x.javas = nil
	want("Java por descargar", "java", true, OK, "se descargará")
	write(t, filepath.Join(x.s.Dir, LockFile), lock263)
	want("Java desaparecido", "java", false, Bad, "Vuelve a instalar")
	x.fake.Fail(403)
	x.s.Dir = t.TempDir()
	x.s.Version = "1.20.1"
	want("Java sin descarga", "java", true, Bad, "a mano")
	x.Inspector = inspectWith(t, x) // sin nada guardado
	want("sin red", "version", true, Warn, "conexión")
	x.fake.Fail(0)
	x.s = base

	x.s.Version = "1.21.11"
	want("otra versión elegida", "version", false, Warn, "pone Paper 1.21.11")
	x.s.Version, x.s.Software = "26.3", "purpur"
	want("otro software", "version", false, Warn, "Purpur")
	x.s = base
	write(t, filepath.Join(x.s.Dir, LockFile), strings.Replace(lock263, "26.3", "1.19.3", 1))
	x.s.Version = "1.19.3"
	x.fake.Set("https://fill.papermc.io/graphql-paper", []byte(`{"data":{"project":{"versions":{"nodes":[{"key":"26.3","builds":{"nodes":[{"channel":"STABLE"}]}}]}}}}`))
	x.Inspector = inspectWith(t, x)
	want("retirada", "version", true, Warn, "ya no ofrece")
	x.s = base
	write(t, filepath.Join(x.s.Dir, LockFile), lock263)

	for _, host := range []string{"", "127.0.0.1"} {
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(x.s.Port)))
		if err != nil {
			t.Fatal(err)
		}
		want("puerto ocupado en "+host, "port", false, Bad, "ocupado")
		x.s.Online = true
		want("lo usa él mismo", "port", false, OK, "este servidor")
		want("ya en marcha", "ram", false, OK, "en marcha")
		x.s.Online = false
		l.Close()
	}

	x.free = 1000
	want("poca libre", "ram", false, Warn, "quedan 1000")
	x.s.RAMMB = 32000
	want("más que el equipo", "ram", false, Bad, "este equipo tiene 16000")
	x.s = base
	x.free = 8000
	x.s.LimitMB = 2048
	want("límite igual a la memoria", "ram", false, OK, "1536 MB para el juego")
	x.s.LimitMB = 1500
	want("límite por debajo", "ram", false, Warn, "Sube el límite")
	x.s.LimitMB = 600
	want("límite imposible", "ram", false, Bad, "muy bajo")
	x.s = base

	write(t, filepath.Join(x.s.Dir, "server.properties"), "online-mode=false\n")
	want("sin comprobar cuentas", "online_mode", false, Warn, "nombre de un operador")
	want("lista blanca vacía", "whitelist", false, Warn, "26.3")
	write(t, filepath.Join(x.s.Dir, "whitelist.json"), `[{"name":"Ana"}]`)
	if _, ok := x.check(t, false)["whitelist"]; ok {
		t.Error("con alguien en la lista no hay aviso")
	}
	x.s.Dir = filepath.Join(x.s.Dir, "nada")
	if _, err := x.Preflight(ctx, x.s, false); err == nil {
		t.Error("carpeta inexistente")
	}
}

// inspectWith crea otro Inspector con las mismas fuentes y la caché vacía.
func inspectWith(t *testing.T, x *inspection) *Inspector {
	t.Helper()
	m := New(Options{DataDir: t.TempDir(), UserAgent: "Colmena/prueba", Installer: install.New(nil, ""), Isolator: &machine{}, HTTP: x.fake.Client(), JavaHomes: func() []string { return x.javas }})
	m.Inspector.Memory = func() (int, int) { return 16000, x.free }
	return m.Inspector
}

func TestSummary(t *testing.T) {
	x := inspect(t)
	sum, err := x.Summary(ctx, x.s)
	if err != nil || sum.World != "world" || sum.WorldSize != 0 || sum.Seed != "" || sum.Installed.Software != "" || sum.Difficulty != "easy" {
		t.Errorf("%+v, %v", sum, err)
	}
	write(t, filepath.Join(x.s.Dir, LockFile), lock263)
	write(t, filepath.Join(x.s.Dir, "server.properties"), "level-name=mundo\ndifficulty=hard\ngamemode=creative\nserver-ip=10.0.0.5\nlevel-seed=abc\n")
	write(t, filepath.Join(x.s.Dir, "mundo", "region", "r.0.0.mca"), strings.Repeat("a", 1000))
	write(t, filepath.Join(x.s.Dir, "mundo_nether", "x"), strings.Repeat("a", 24))
	sum, err = x.Summary(ctx, x.s)
	if err != nil || sum.World != "mundo" || sum.WorldSize != 1024 || sum.Difficulty != "hard" || sum.Gamemode != "creative" || sum.Seed != "abc" ||
		sum.Address != "10.0.0.5:"+strconv.Itoa(x.s.Port) || sum.Installed.Build != "278" {
		t.Errorf("%+v, %v", sum, err)
	}
	write(t, filepath.Join(x.s.Dir, "mundo", "más"), "xxx")
	if again, _ := x.Summary(ctx, x.s); again.WorldSize != 1024 {
		t.Error("el tamaño se recuerda un rato")
	}
	// Un nombre de mundo tramposo no sale de la carpeta.
	write(t, filepath.Join(x.s.Dir, "server.properties"), "level-name=../..\n")
	if sum, err := x.Summary(ctx, x.s); err != nil || sum.WorldSize != 0 || sum.Seed != "" {
		t.Errorf("%+v, %v", sum, err)
	}
	if err := os.Remove(filepath.Join(x.s.Dir, "server.properties")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(x.s.Dir, "server.properties"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Summary(ctx, x.s); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
	if _, err := x.Preflight(ctx, x.s, false); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
	if a := localAddress(); a != "localhost" && net.ParseIP(a) == nil {
		t.Errorf("dirección %q", a)
	}
	x.s.Dir = "no-existe"
	if _, err := x.Summary(ctx, x.s); err == nil {
		t.Error("carpeta inexistente")
	}
}

// tag escribe una etiqueta NBT con nombre.
func tag(kind byte, name string, payload ...any) []byte {
	var b bytes.Buffer
	b.WriteByte(kind)
	_ = binary.Write(&b, binary.BigEndian, uint16(len(name)))
	b.WriteString(name)
	for _, p := range payload {
		if raw, ok := p.([]byte); ok {
			b.Write(raw)
			continue
		}
		_ = binary.Write(&b, binary.BigEndian, p)
	}
	return b.Bytes()
}

func compound(name string, children ...[]byte) []byte {
	return tag(tagCompound, name, append(bytes.Join(children, nil), tagEnd))
}

func packed(b []byte) string {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.String()
}

func TestWorldSeed(t *testing.T) {
	seed := int64(-5374617749295463763)
	noise := bytes.Join([][]byte{
		tag(tagByte, "a", int8(1)), tag(tagShort, "b", int16(1)), tag(tagInt, "c", int32(1)), tag(tagFloat, "d", float32(1)), tag(tagDouble, "e", float64(1)),
		tag(tagString, "f", uint16(2), []byte("ñ")), tag(tagBytes, "g", int32(3), []byte("abc")), tag(tagInts, "h", int32(1), int32(7)), tag(tagLongs, "i", int32(1), int64(7)),
		tag(tagList, "j", uint8(tagString), int32(2), uint16(1), []byte("x"), uint16(0)), tag(tagList, "k", uint8(tagEnd), int32(0)),
		compound("l", tag(tagLong, "seed", int64(5))), tag(tagLong, "m", int64(9)),
	}, nil)
	for name, c := range map[string]struct {
		file string
		data []byte
	}{
		"antiguo":  {"level.dat", compound("", compound("Data", noise, tag(tagLong, "RandomSeed", seed)))},
		"1.16":     {"level.dat", compound("", compound("Data", noise, compound("WorldGenSettings", noise, tag(tagLong, "seed", seed))))},
		"26":       {"data/minecraft/world_gen_settings.dat", compound("", noise, compound("data", tag(tagLong, "seed", seed)))},
		"26 Paper": {"dimensions/minecraft/overworld/data/minecraft/world_gen_settings.dat", compound("", compound("data", tag(tagLong, "seed", seed)))},
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "world", filepath.FromSlash(c.file)), packed(c.data))
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := worldSeed(root, "world"); !ok || got != "-5374617749295463763" {
			t.Errorf("%s: %q", name, got)
		}
		root.Close()
	}
}

// Una lista enorme de bytes ocupa muy poco comprimida.
func TestNBTBombIsCheap(t *testing.T) {
	dir := t.TempDir()
	const n = maxNBT * 2
	bomb := tag(tagList, "z", uint8(tagByte), int32(n), make([]byte, n))
	write(t, filepath.Join(dir, "world", "level.dat"), packed(compound("", bomb, compound("Data", tag(tagLong, "RandomSeed", int64(1))))))
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	start := time.Now()
	if _, ok := worldSeed(root, "world"); ok || time.Since(start) > 5*time.Second {
		t.Errorf("leyó más de lo permitido o tardó %s", time.Since(start))
	}
}

func TestBrokenNBT(t *testing.T) {
	deep := tag(tagLong, "x", int64(1))
	for range maxDepth + 5 {
		deep = compound("a", deep)
	}
	list := []byte{tagList, 0, 0, 0, 1, tagEnd, 0, 0, 0, 0}
	for name, data := range map[string]string{
		"vacío": "", "sin comprimir": "hola", "otra raíz": packed([]byte{tagInt, 0, 0}), "cortado": packed(compound("", compound("Data"))[:8]),
		"tipo raro": packed(compound("", tag(99, "z"))), "sin semilla": packed(compound("", compound("Data"))), "muy hondo": packed(compound("", deep)),
		"longitud negativa": packed(compound("", tag(tagBytes, "z", int32(-1)))), "lista cortada": packed(compound("", tag(tagList, "z", uint8(tagInt), int32(1<<30)))),
		"lista de listas": packed(compound("", tag(tagList, "z", uint8(tagList), int32(1), list))),
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "world", "level.dat"), data)
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan bool)
		go func() { _, ok := worldSeed(root, "world"); done <- ok }()
		select {
		case ok := <-done:
			if ok {
				t.Errorf("%s: no debía encontrar semilla", name)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: se quedó colgado", name)
		}
		root.Close()
	}
}
