package backup

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
)

// unpacked lee un archivo de la nube: nombre → contenido, y su manifiesto.
func unpacked(t *testing.T, data []byte) (map[string]string, Manifest) {
	t.Helper()
	files := map[string]string{}
	var m Manifest
	must(t, archive.Read(ctx, archive.TarZst, bytes.NewReader(data), int64(len(data)), nil, func(e archive.Entry, r io.Reader) error {
		if e.Dir {
			return nil
		}
		body, err := io.ReadAll(r)
		if e.Name == manifestName {
			return json.Unmarshal(body, &m)
		}
		files[e.Name] = string(body)
		return err
	}))
	return files, m
}

func TestExportLeavesSecretsBehind(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/nivel.dat", "mundo")
	f.write("server.properties", "motd=Hola\nrcon.password=clave-rcon\nmanagement-server-secret=abc123\nenable-rcon=true\n")
	f.write("plugins/bot/config.yml", "BotToken: \"tok-discord\"\nmax-tokens: 5\npassword:\n  min: 4\n")
	f.write("plugins/web/settings.json", `{"port":1,"apiKey":"llave-json","name":"x"}`)
	f.write("velocity/forwarding.secret", "s3creto")
	f.write("certs/privada.pem", "PEM-PRIVADO")
	f.write(".env", "TOKEN=env-token")
	f.write("keystore.jks", "jks")
	b := f.backup(Request{User: "admin"})

	var out bytes.Buffer
	got, err := f.Export(ctx, f.id, b.ID, &out, nil)
	must(t, err)
	if got.Backup.ID != b.ID || got.Server.Template != "testgame" || !strings.HasPrefix(got.Name, f.id+"/") || !strings.HasSuffix(got.Name, b.ID+".tar.zst") {
		t.Fatalf("%+v", got)
	}
	files, m := unpacked(t, out.Bytes())
	all := out.String() // comprimido; lo que importa es el contenido
	for name, body := range files {
		all += name + body
	}
	for _, secret := range []string{"clave-rcon", "abc123", "tok-discord", "llave-json", "s3creto", "PEM-PRIVADO", "env-token"} {
		if strings.Contains(all, secret) {
			t.Errorf("salió %q", secret)
		}
	}
	for _, name := range []string{"velocity/forwarding.secret", "certs/privada.pem", ".env", "keystore.jks"} {
		if _, ok := files[name]; ok {
			t.Errorf("salió el archivo %s", name)
		}
		if !slices.Contains(m.Skipped, name) {
			t.Errorf("%s debe quedar como omitido, para que restaurar conserve el que haya", name)
		}
	}
	if !strings.Contains(files["server.properties"], "motd=Hola\nrcon.password=\n") || !strings.Contains(files["server.properties"], "enable-rcon=true") {
		t.Errorf("properties: %q", files["server.properties"])
	}
	if !strings.Contains(files["plugins/bot/config.yml"], "max-tokens: 5\npassword:\n  min: 4\n") {
		t.Errorf("yaml: %q", files["plugins/bot/config.yml"])
	}
	if !json.Valid([]byte(files["plugins/web/settings.json"])) || !strings.Contains(files["plugins/web/settings.json"], `"name":"x"`) {
		t.Errorf("json: %q", files["plugins/web/settings.json"])
	}
	if files["mundo/nivel.dat"] != "mundo" || len(m.Redacted) != 3 {
		t.Errorf("manifiesto: %v", m.Redacted)
	}
	// Las variables secretas de la plantilla no viajan.
	raw, _ := json.Marshal(got.Server)
	if strings.Contains(string(raw), "token") {
		t.Errorf("variables: %s", raw)
	}
}

func TestExportRefusesADamagedBackup(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/nivel.dat", "mundo")
	b := f.backup(Request{User: "admin"})
	path := f.file(b)
	data, err := os.ReadFile(path)
	must(t, err)
	data[len(data)/2] ^= 0xff
	must(t, os.WriteFile(path, data, 0o600))
	var out bytes.Buffer
	if _, err := f.Export(ctx, f.id, b.ID, &out, nil); !fault.Is(err, fault.KindConflict) {
		t.Fatalf("una copia dañada no se sube: %v", err)
	}
	if out.Len() != 0 {
		t.Error("escribió algo de una copia dañada")
	}
	if got, _ := f.Get(ctx, f.id, b.ID); got.Verified == nil || got.Verified.OK {
		t.Errorf("%+v", got.Verified)
	}
}

func TestImportBringsTheCopyBack(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/nivel.dat", "de la nube")
	f.write("certs/privada.pem", "PEM-PRIVADO")
	f.write("server.properties", "rcon.password=clave\n")
	b := f.backup(Request{User: "admin"})
	var out bytes.Buffer
	_, err := f.Export(ctx, f.id, b.ID, &out, nil)
	must(t, err)
	path := filepath.Join(t.TempDir(), "bajada")
	must(t, os.WriteFile(path, out.Bytes(), 0o600))

	got, err := f.Import(ctx, f.id, path, "Desde Drive", "admin", nil)
	must(t, err)
	if got.Status != StatusReady || got.Reason != ReasonCloud || got.Format != archive.TarZst || got.ID == b.ID || len(got.Warnings) != 1 {
		t.Errorf("%+v", got)
	}
	must(t, f.wait(f.Verify(ctx, f.id, got.ID, "admin")))
	f.write("mundo/nivel.dat", "estropeado")
	must(t, f.wait(f.Restore(ctx, f.id, got.ID, RestoreOptions{User: "admin"})))
	if f.read("mundo/nivel.dat") != "de la nube" || f.read("certs/privada.pem") != "PEM-PRIVADO" {
		t.Errorf("%q %q", f.read("mundo/nivel.dat"), f.read("certs/privada.pem"))
	}
}

type evilEntry struct {
	name, body string
}

// evil arma un archivo como el de una copia, con las entradas dadas y un manifiesto que las describe.
func evil(t *testing.T, edit func(*Manifest), entries ...evilEntry) string {
	t.Helper()
	var buf bytes.Buffer
	w, err := archive.NewWriter(archive.TarZst, &buf)
	must(t, err)
	m := Manifest{Schema: manifestSchema, Files: []ManifestFile{}, Skipped: []string{}, Exclude: []string{}}
	for _, e := range entries {
		must(t, w.File(e.name, int64(len(e.body)), false, time.Now(), strings.NewReader(e.body)))
		m.Files = append(m.Files, ManifestFile{e.name, int64(len(e.body)), sumOf(e.body)})
	}
	if edit != nil {
		edit(&m)
	}
	data, err := json.Marshal(m)
	must(t, err)
	must(t, w.File(manifestName, int64(len(data)), false, time.Now(), bytes.NewReader(data)))
	must(t, w.Close())
	path := filepath.Join(t.TempDir(), "mala")
	must(t, os.WriteFile(path, buf.Bytes(), 0o600))
	return path
}

func TestImportRejectsHostileArchives(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/nivel.dat", "intacto")
	cases := map[string]string{
		"sale de la carpeta":          evil(t, nil, evilEntry{"../fuera.txt", "x"}),
		"ruta absoluta":               evil(t, nil, evilEntry{"/etc/passwd", "x"}),
		"carpeta interna":             evil(t, nil, evilEntry{".colmena/restore/commit", "{}"}),
		"interna con mayús":           evil(t, nil, evilEntry{".Colmena/x", "x"}),
		"interna con punto":           evil(t, nil, evilEntry{"./.colmena/restore/commit", "{}"}),
		"interna con subir":           evil(t, nil, evilEntry{"a/../.colmena/restore/commit", "{}"}),
		"interna con barra invertida": evil(t, nil, evilEntry{`.colmena\restore\commit`, "{}"}),
		"interna con punto final":     evil(t, nil, evilEntry{".colmena./restore/commit", "{}"}),
		"interna con espacio final":   evil(t, nil, evilEntry{".colmena /restore/commit", "{}"}),
		"punto suelto":                evil(t, nil, evilEntry{".", "x"}),
		"repetido":                    evil(t, nil, evilEntry{"a.txt", "1"}, evilEntry{"a.txt", "1"}),
		"repetido con punto":          evil(t, nil, evilEntry{"a.txt", "1"}, evilEntry{"./a.txt", "1"}),
		"redacted falso":              evil(t, func(m *Manifest) { m.Redacted = []string{"noexiste.properties"} }, evilEntry{"a.txt", "1"}),
		"huella distinta":             evil(t, func(m *Manifest) { m.Files[0].SHA256 = sumOf("otro") }, evilEntry{"a.txt", "1"}),
		"archivo de más":              evil(t, func(m *Manifest) { m.Files = m.Files[:0] }, evilEntry{"a.txt", "1"}),
		"patrón imposible":            evil(t, func(m *Manifest) { m.Exclude = []string{"../x"} }, evilEntry{"a.txt", "1"}),
		"no es un archivo":            write(t, "esto no es zstd"),
		"sin manifiesto":              empty(t),
		"enlace simbólico":            symlinkArchive(t),
		"se infla demasiado":          bomb(t),
		"manifiesto bomba":            manifestBomb(t),
	}
	before, err := f.List(ctx, f.id)
	must(t, err)
	for name, path := range cases {
		if _, err := f.Import(ctx, f.id, path, "x", "admin", nil); err == nil {
			t.Errorf("%s: se aceptó", name)
		}
	}
	after, err := f.List(ctx, f.id)
	must(t, err)
	if len(after) != len(before) {
		t.Errorf("quedaron fichas: %+v", after)
	}
	if entries, _ := os.ReadDir(filepath.Join(f.data, "backups", f.id)); len(entries) != 0 {
		t.Errorf("quedaron archivos: %v", entries)
	}
}

func write(t *testing.T, content string) string {
	path := filepath.Join(t.TempDir(), "x")
	must(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func empty(t *testing.T) string {
	var buf bytes.Buffer
	w, err := archive.NewWriter(archive.TarZst, &buf)
	must(t, err)
	must(t, w.Close())
	return write(t, buf.String())
}

func sumOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func symlinkArchive(t *testing.T) string {
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf)
	must(t, err)
	w := tar.NewWriter(zw)
	must(t, w.WriteHeader(&tar.Header{Typeflag: tar.TypeSymlink, Name: "enlace", Linkname: "/etc", Mode: 0o777}))
	data, err := json.Marshal(Manifest{Schema: manifestSchema})
	must(t, err)
	must(t, w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: manifestName, Size: int64(len(data)), Mode: 0o600}))
	_, err = w.Write(data)
	must(t, err)
	must(t, errors.Join(w.Close(), zw.Close()))
	return write(t, buf.String())
}

// bomb es un archivo pequeño que se infla mucho.
func bomb(t *testing.T) string {
	old := cloudFreeGrowth
	cloudFreeGrowth = 1 << 20
	t.Cleanup(func() { cloudFreeGrowth = old })
	return evil(t, nil, evilEntry{"ceros", strings.Repeat("\x00", 16<<20)})
}

// manifestBomb es un archivo pequeño cuyo manifiesto se infla por encima del límite.
func manifestBomb(t *testing.T) string {
	old := cloudFreeGrowth
	cloudFreeGrowth = 1 << 20
	t.Cleanup(func() { cloudFreeGrowth = old })
	var buf bytes.Buffer
	w, err := archive.NewWriter(archive.TarZst, &buf)
	must(t, err)
	raw, err := json.Marshal(Manifest{Schema: manifestSchema, Files: []ManifestFile{}, Skipped: []string{}, Exclude: []string{}})
	must(t, err)
	padded := append(raw, bytes.Repeat([]byte(" "), 2<<20)...)
	must(t, w.File(manifestName, int64(len(padded)), false, time.Now(), bytes.NewReader(padded)))
	must(t, w.Close())
	return write(t, buf.String())
}
