package content

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// allocated mide lo que reserva fn en total.
func allocated(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// Con un decodificador normal, 24 KB de tablas anidadas gastaban 2,3 GB y tiraban Colmena entera.
func TestNestedTOMLIsCheap(t *testing.T) {
	const n = maxDescriptor - 100
	for name, body := range map[string]string{
		"tablas en línea": strings.Repeat("a={", n/3), "claves con puntos": strings.Repeat("a.", n/2) + "a=1", "listas": "a=" + strings.Repeat("[", n-10),
		"cabeceras": strings.Repeat("[a]\n", n/4), "cabecera larga": "[" + strings.Repeat("a.", n/2) + "a]\nx=1", "sin cerrar": `a="` + strings.Repeat("x", n-10),
		"comillas": strings.Repeat(`"'`, n/2), "tres comillas": strings.Repeat(`a="""`, n/5), "iguales": strings.Repeat("=", n), "comentarios": strings.Repeat("#", n),
		"provides": "[[mods]]\nmodId='m'\nprovides=[" + strings.Repeat("'a',", n/4-20) + "]",
	} {
		file := jar(t, map[string]string{"META-INF/neoforge.mods.toml": body})
		if used := allocated(func() { _, _ = look(t, file, "1.21.1") }); used > 32<<20 {
			t.Errorf("%s: reservó %d MB", name, used>>20)
		}
	}
}

// Lo mismo con plugin.yml: 40 KB de claves repetidas gastaban 4 GB.
func TestHostileYAMLIsCheap(t *testing.T) {
	const n = maxDescriptor - 100
	var keys strings.Builder
	for i := 0; keys.Len() < n-20; i++ {
		fmt.Fprintf(&keys, "k%d: 1\n", i)
	}
	for name, body := range map[string]string{
		"repetidas": strings.Repeat("a: 1\n", n/5), "distintas": keys.String(), "listas": "depend: " + strings.Repeat("[", n-10), "tablas": "depend: " + strings.Repeat("{a: ", n/4-10),
		"alias": "x: &x [" + strings.Repeat("a,", 1000) + "]\ndepend: [" + strings.Repeat("*x,", n/3-1000) + "]", "larga": "depend:\n" + strings.Repeat("- a\n", n/4-10),
		"mezcla": "a: &a {b: 1}\n" + strings.Repeat("c: {<<: *a}\n", n/12-10),
	} {
		file := jar(t, map[string]string{"plugin.yml": body})
		start := time.Now()
		if used := allocated(func() { _, _ = look(t, file, "26.3") }); used > 64<<20 || time.Since(start) > 5*time.Second {
			t.Errorf("%s: reservó %d MB en %v", name, used>>20, time.Since(start))
		}
	}
}

func TestParseTOML(t *testing.T) {
	const text = "# comentario\nclientSideOnly = true # sí\nlicense=\"a # b = c\"\n[[mods]] #obligatorio\nmodId=\"m\\\"x\"\nversion = '1.0' # número\n" +
		"displayName=\"\"\"\nVarias\nlíneas\"\"\"\ndescription='''\n[[mods]]\nmodId = \"falso\"\n'''\nprovides = [\n  \"a\", # uno\n  'b',\n  {x=1},\n]\nextra = { modId = \"no\", z = [1, \"]\"] }\n" +
		"[[ dependencies.\"m\" ]]\nmodId=\"lib\"\nmandatory=false\nraro\n"
	got := parseTOML([]byte(text))
	if len(got) != 3 || got[0].values["clientSideOnly"] != true || got[1].name != "mods" || got[2].name != "dependencies.m" {
		t.Fatalf("%+v", got)
	}
	m := got[1].values
	if m["modId"] != `m"x` || m["version"] != "1.0" || !strings.Contains(m["displayName"].(string), "Varias\nlíneas") || !slices.Equal(names(m["provides"]), []string{"a", "b"}) {
		t.Errorf("%+v", m)
	}
	if got[2].values["modId"] != "lib" || got[2].values["mandatory"] != false {
		t.Errorf("%+v", got[2])
	}
}

// Un zip puede repetir la misma entrada: cada ficha se lee una sola vez.
func TestRepeatedEntriesAreReadOnce(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	body := `{"id":"a","depends":{` + strings.Repeat(`"dep":"*",`, 1000) + `"z":"*"}}`
	for range 2000 {
		f, err := w.Create("fabric.mod.json")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	j, err := look(t, b.Bytes(), "26.3")
	if err != nil || len(j.Descriptors) != 1 {
		t.Errorf("%d fichas, %v", len(j.Descriptors), err)
	}
}

func TestCacheIsBounded(t *testing.T) {
	f := setup(t, "paper")
	f.write("plugins/a.jar", string(plugin(t, "A", "")))
	f.held = maxHeld
	f.cache["viejo"] = cached{}
	f.list()
	if len(f.cache) != 1 || f.held >= maxHeld {
		t.Errorf("%d fichas, %d letras", len(f.cache), f.held)
	}
	if (Jar{Bundled: make([]string, 100)}).weight() < 1600 {
		t.Error("las listas también pesan")
	}
}

func TestPanicsBecomeErrors(t *testing.T) {
	err := each(ctx, 3, func(_ context.Context, i int) error {
		if i == 1 {
			panic("ficha rara")
		}
		return nil
	})
	fails(t, err, "ficha rara")
}

func TestUploadBudget(t *testing.T) {
	f := setup(t, "paper")
	up, err := f.Upload(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	up.total = maxUploadTotal - 10
	fails(t, up.Add(ctx, "a.jar", bytes.NewReader(plugin(t, "A", ""))), "no cabe")
	fails(t, up.Add(ctx, "b.jar", bytes.NewReader(plugin(t, "B", ""))), "no cabe")
}
