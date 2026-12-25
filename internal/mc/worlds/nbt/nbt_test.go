package nbt

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// tag escribe una etiqueta con nombre.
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

func text(s string) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(s))), s...)
}

func packed(b []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.Bytes()
}

func decode(b []byte, want ...string) (Doc, error) {
	return Decode(bytes.NewReader(packed(b)), want...)
}

func TestDecode(t *testing.T) {
	noise := bytes.Join([][]byte{
		tag(tagFloat, "d", float32(1)), tag(tagDouble, "e", float64(1)), tag(tagBytes, "g", int32(3), []byte("abc")),
		tag(tagInts, "h", int32(1), int32(7)), tag(tagLongs, "i", int32(1), int64(7)), tag(tagList, "k", uint8(tagEnd), int32(0)),
		tag(tagList, "l", uint8(tagCompound), int32(2), tag(tagLong, "seed", int64(5)), []byte{tagEnd}, []byte{tagEnd}),
	}, nil)
	doc, err := decode(compound("", noise, compound("Data", noise,
		tag(tagLong, "RandomSeed", int64(-5374617749295463763)), tag(tagByte, "hardcore", int8(1)), tag(tagShort, "s", int16(-2)), tag(tagInt, "DataVersion", int32(4671)),
		tag(tagString, "LevelName", text("Ñandú\xff")),
		compound("DataPacks", tag(tagList, "Enabled", uint8(tagString), int32(2), text("vanilla"), text("file/a.zip"))),
		compound("Otra", tag(tagLong, "RandomSeed", int64(9))),
	), tag(tagLong, "RandomSeed", int64(1))),
		"Data/RandomSeed", "Data/hardcore", "Data/s", "Data/DataVersion", "Data/LevelName", "Data/DataPacks/Enabled", "Data/DataPacks", "Data/falta")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int64{"Data/RandomSeed": -5374617749295463763, "Data/hardcore": 1, "Data/s": -2, "Data/DataVersion": 4671} {
		if n, ok := doc.Int(path); !ok || n != want {
			t.Errorf("%s = %d, %v", path, n, ok)
		}
	}
	if s := doc.Text("Data/LevelName"); s != "Ñandú?" {
		t.Errorf("%q", s)
	}
	if l := doc.List("Data/DataPacks/Enabled"); !slices.Equal(l, []string{"vanilla", "file/a.zip"}) {
		t.Errorf("%q", l)
	}
	if !doc.Has("Data/DataPacks") || doc.Has("Data/falta") || len(doc) != 7 {
		t.Errorf("%v", doc)
	}
	if _, ok := doc.Int("Data/LevelName"); ok || doc.Text("Data/s") != "" || doc.List("Data/s") != nil {
		t.Error("cada valor es de su tipo")
	}
}

func TestDecodeRejects(t *testing.T) {
	deep := tag(tagLong, "x", int64(1))
	for range MaxDepth + 5 {
		deep = compound("a", deep)
	}
	lists := []byte{}
	for range MaxDepth + 5 { // listas de listas: también gastan pila
		lists = append(lists, tagList, 0, 0, 0, 1)
	}
	for name, data := range map[string][]byte{
		"vacío": nil, "sin comprimir": []byte("hola"), "otra raíz": packed([]byte{tagInt, 0, 0}), "cortado": packed(compound("", compound("Data"))[:8]),
		"sin cerrar": packed(tag(tagCompound, "")), "tipo raro": packed(compound("", tag(99, "z"))), "muy hondo": packed(compound("", deep)),
		"listas muy hondas": packed(compound("", tag(tagList, "z", lists))),
		"longitud negativa": packed(compound("", tag(tagBytes, "z", int32(-1)))), "lista cortada": packed(compound("", tag(tagList, "z", uint8(tagInt), int32(1<<30)))),
		"lista sin tipo": packed(compound("", tag(tagList, "z", uint8(tagEnd), int32(5)))),
		"texto cortado":  packed(tag(tagCompound, "", tag(tagString, "z", uint16(500)))),
	} {
		done := make(chan error, 1)
		go func() { _, err := Decode(bytes.NewReader(data), "z", "a/a/x"); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: debía fallar", name)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: se quedó colgado", name)
		}
	}
}

// Un archivo pequeño puede descomprimirse en gigas, o declarar listas y textos enormes.
func TestBombsAreCheap(t *testing.T) {
	const n = maxPlain * 2
	bomb := compound("", tag(tagList, "z", uint8(tagByte), int32(n), make([]byte, n)))
	start := time.Now()
	if _, err := decode(bomb, "z"); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("%v en %s", err, time.Since(start))
	}
	many := bytes.Repeat(text(strings.Repeat("a", 1000)), 5000)
	doc, err := decode(compound("", tag(tagList, "z", uint8(tagString), int32(5000), many)), "z")
	if err != nil {
		t.Fatal(err)
	}
	if got := len(doc.List("z")); got != maxItems {
		t.Errorf("se guardaron %d textos", got)
	}
	long, err := decode(compound("", tag(tagString, "z", text(strings.Repeat("a", 60000)))), "z")
	if err != nil || len(long.Text("z")) != maxText {
		t.Errorf("%d, %v", len(long.Text("z")), err)
	}
}

func TestHostileTagCountRejected(t *testing.T) {
	// Millones o cientos de miles de etiquetas diminutas comprimidas a unos pocos KB.
	small := bytes.Repeat([]byte{tagByte, 0, 0, 0}, MaxTags+50)
	start := time.Now()
	if _, err := decode(compound("", small, tag(tagString, "z", text("ok"))), "z"); err != ErrInvalid {
		t.Errorf("compuesto con demasiadas etiquetas: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("tardó demasiado: %s", time.Since(start))
	}
	// Lista de compuestos vacíos que supera MaxTags.
	emptyCompounds := bytes.Repeat([]byte{tagEnd}, MaxTags+50)
	if _, err := decode(compound("", tag(tagList, "l", uint8(tagCompound), int32(MaxTags+50), emptyCompounds)), "z"); err != ErrInvalid {
		t.Errorf("lista con demasiados elementos: %v", err)
	}
}

func TestOpen(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := os.WriteFile(filepath.Join(dir, "level.dat"), packed(compound("", tag(tagInt, "a", int32(7)))), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(root, "level.dat", "a")
	if n, _ := doc.Int("a"); err != nil || n != 7 {
		t.Errorf("%d, %v", n, err)
	}
	if _, err := Open(root, "../x", "a"); err == nil {
		t.Error("no debe salir de la carpeta")
	}
	if _, err := Open(root, ".", "a"); err == nil {
		t.Error("una carpeta no es un archivo")
	}
	if err := os.Truncate(filepath.Join(dir, "level.dat"), maxPacked+1); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root, "level.dat", "a"); err == nil {
		t.Error("demasiado grande")
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(compound("", compound("Data", tag(tagLong, "RandomSeed", int64(1)), tag(tagList, "l", uint8(tagString), int32(1), text("a")))))
	f.Fuzz(func(_ *testing.T, data []byte) { _, _ = decode(data, "Data/RandomSeed", "Data/l") })
}
