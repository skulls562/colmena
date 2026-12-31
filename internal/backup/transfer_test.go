package backup

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
)

const importTemplate = `
schema: 1
id: importa
version: 1.0.0
name: Con ajustes delicados
variables:
  - {key: motd, label: Mensaje, type: string, default: Hola, max: 60}
  - {key: java, label: Opciones de Java, type: string, max: 200, trusted: true}
  - {key: ram, label: Memoria, type: int, default: 1024, min: 512, max: 65536, memory: true}
  - {key: acepta, label: Condiciones, type: bool, accept: true}
limits: {ram_mb: 256, cpu_percent: 0}
start: {default: {command: "{{sys.colmena}}", args: [testgame, --startup=1ms]}}
stop: {command: stop, timeout_s: 10}
`

func (f *fixture) exported() []byte {
	f.t.Helper()
	e, err := f.PrepareExport(f.id)
	must(f.t, err)
	defer e.Close()
	var out bytes.Buffer
	must(f.t, e.Write(ctx, &out))
	return out.Bytes()
}

// bring importa data y espera a que termine; devuelve el servidor nuevo.
func (f *fixture) bring(data []byte, accepted bool) (*instance.Instance, error) {
	f.t.Helper()
	in, err := f.ReceiveServer()
	must(f.t, err)
	defer in.Close()
	if err := in.Add(ctx, bytes.NewReader(data), 64<<20); err != nil {
		return nil, err
	}
	out, err := f.ImportServer(ctx, in, "", "", accepted, "ana")
	if err != nil {
		return nil, err
	}
	err = f.Tasks.Wait(ctx, out.Instance, out.Task.ID)
	inst, gone := f.Manager.Get(out.Instance)
	if err != nil {
		return nil, err
	}
	must(f.t, gone)
	return inst, nil
}

type zipEntry struct {
	name, body string
	mode       fs.FileMode
}

func zipOf(t *testing.T, entries ...zipEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		f, err := w.CreateHeader(h)
		must(t, err)
		_, err = f.Write([]byte(e.body))
		must(t, err)
	}
	must(t, w.Close())
	return out.Bytes()
}

func manifestEntry(t *testing.T, templateID string, vars map[string]any) zipEntry {
	t.Helper()
	data, err := json.Marshal(ServerFile{Format: serverFormat, Schema: serverSchema, Name: "De otro",
		Server: instance.Portable{Template: templateID, Variables: vars, Tags: []string{}}})
	must(t, err)
	return zipEntry{name: serverManifest, body: string(data)}
}

func (f *fixture) has(inst *instance.Instance, name string) string {
	data, err := os.ReadFile(filepath.Join(inst.Dir(), filepath.FromSlash(name)))
	if err != nil {
		return "(no está)"
	}
	return string(data)
}

func zipNames(t *testing.T, data []byte) map[string]string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	must(t, err)
	out := map[string]string{}
	for _, f := range r.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		in, err := f.Open()
		must(t, err)
		body, err := io.ReadAll(in)
		must(t, err)
		in.Close()
		out[f.Name] = string(body)
	}
	return out
}

func TestExportImportRoundTrip(t *testing.T) {
	f := setup(t, "testgame")
	_, err := f.Manager.Update(ctx, f.id, instance.Input{Variables: map[string]any{"token": "secreto-muy-largo", "motd": "Mi casa"}})
	must(t, err)
	keep := map[string]string{
		"world/level.dat": "mundo", "plugins/mio.jar": "PK-plugin", "mods/mio.jar": "PK-mod", "ops.json": "[]",
	}
	for name, body := range keep {
		f.write(name, body)
	}
	f.write("config/ajustes.properties", "password=hunter22\nnivel=3\n")
	f.write("plugins/x/token.txt", "uso secreto-muy-largo aquí")
	for _, name := range []string{"claves/server.key", "libraries/a.jar", "versions/v.jar", "server.jar", "run.sh", "mal.dll",
		"user_jvm_args.txt", "eula.txt", "logs/latest.log", "fabric-server-launcher.properties",
		"colmena.lock.json", "colmena-log4j2.xml", "bundler/a.jar", ".paper-remapped/a.jar"} {
		f.write(name, "fuera")
	}
	data := f.exported()
	got := zipNames(t, data)
	for name := range keep {
		if _, ok := got[name]; !ok {
			t.Errorf("falta %s", name)
		}
	}
	for name, body := range got {
		if body == "fuera" || strings.Contains(body, "hunter22") || strings.Contains(body, "secreto-muy-largo") || strings.HasPrefix(name, ".colmena") {
			t.Errorf("no debía salir: %s = %q", name, body)
		}
	}

	inst, err := f.bring(data, false)
	must(t, err)
	for name, body := range keep {
		if f.has(inst, name) != body {
			t.Errorf("%s = %q", name, f.has(inst, name))
		}
	}
	if inst.ID() == f.id || inst.View().Variables["motd"] != "Mi casa" || inst.View().Name != "Mundo de Ñandú" {
		t.Errorf("ajustes: %+v", inst.View())
	}
	if inst.View().Install.Status != instance.InstallReady || inst.Online() {
		t.Errorf("estado: %+v", inst.View().Install)
	}
}

func TestExportNeedsStopped(t *testing.T) {
	f := setup(t, "testgame")
	f.start()
	_, err := f.PrepareExport(f.id)
	wantKind(t, "exportar encendido", err, fault.KindConflict)
}

func TestImportDropsDangerousSettings(t *testing.T) {
	f := setup(t, "testgame")
	data := zipOf(t,
		manifestEntry(t, "importa", map[string]any{"motd": "ok", "java": "-javaagent:x.jar", "ram": 60000, "acepta": true, "inventada": "x"}),
		zipEntry{name: "server.properties", body: "enable\\u002drcon=true\nrcon.password: clave\nenable-query=true\nmanagement-server-enabled=true\nserver-ip=10.0.0.1\nlevel-name=../../fuera\nmotd=ok\n"},
		zipEntry{name: "arranca", body: "#!/bin/sh", mode: 0o755},
		zipEntry{name: "enlace", body: "/etc/passwd", mode: fs.ModeSymlink | 0o777},
		zipEntry{name: "colmena.lock.json", body: `{"schema":1,"minecraft":{"software":"paper","mc_version":"1.12.2"}}`},
		zipEntry{name: "colmena-log4j2.xml", body: "<Configuration/>"},
		zipEntry{name: "bundler/a.jar", body: "PK-bundler"},
		zipEntry{name: ".paper-remapped/a.jar", body: "PK-remapped"},
	)
	if _, err := f.bring(data, false); err == nil {
		t.Error("sin aceptar las condiciones no se importa")
	}
	inst, err := f.bring(data, true)
	must(t, err)
	v := inst.View()
	if v.Variables["java"] == "-javaagent:x.jar" || v.Variables["motd"] != "ok" || v.Limits.RAMMB != 256 {
		t.Errorf("ajustes: %+v %+v", v.Variables, v.Limits)
	}
	if n, _ := v.Variables["ram"].(int); n == 60000 {
		t.Errorf("memoria: %v", v.Variables["ram"])
	}
	props := f.has(inst, "server.properties")
	for _, bad := range []string{"rcon=true", "clave", "query=true", "enabled=true", "10.0.0.1", "fuera"} {
		if strings.Contains(props, bad) {
			t.Errorf("server.properties conserva %q:\n%s", bad, props)
		}
	}
	if info, err := os.Stat(filepath.Join(inst.Dir(), "arranca")); err != nil || info.Mode().Perm()&0o111 != 0 {
		t.Errorf("permiso de ejecución: %v %v", info, err)
	}
	if _, err := os.Lstat(filepath.Join(inst.Dir(), "enlace")); err == nil {
		t.Error("se creó el enlace")
	}
	for _, blocked := range []string{"colmena.lock.json", "colmena-log4j2.xml", "bundler/a.jar", ".paper-remapped/a.jar"} {
		if _, err := os.Lstat(filepath.Join(inst.Dir(), filepath.FromSlash(blocked))); err == nil {
			t.Errorf("no debía importarse %s", blocked)
		}
	}
}

func TestImportRejectsHostileFiles(t *testing.T) {
	f := setup(t, "testgame")
	good := manifestEntry(t, "testgame", map[string]any{"bots": 0})
	file := func(name string) []byte { return zipOf(t, good, zipEntry{name: name, body: "x"}) }
	before := len(f.Manager.IDs())
	for what, data := range map[string][]byte{
		"basura":                    []byte("esto no es un zip"),
		"sin manifiesto":            zipOf(t, zipEntry{name: "a.txt", body: "x"}),
		"otro formato":              zipOf(t, zipEntry{name: serverManifest, body: `{"format":"otro","schema":1}`}),
		"de otra versión":           zipOf(t, zipEntry{name: serverManifest, body: `{"format":"colmena-servidor","schema":99}`}),
		"manifiesto enorme":         zipOf(t, zipEntry{name: serverManifest, body: strings.Repeat(" ", maxServerManifest+1)}),
		"dos manifiestos":           zipOf(t, good, good),
		"manifiesto mayús":          zipOf(t, good, zipEntry{name: "COLMENA-SERVIDOR.JSON", body: good.body}),
		"plantilla ajena":           zipOf(t, manifestEntry(t, "no-existe", nil)),
		"sube":                      file("../fuera.txt"),
		"sube en medio":             file("a/../../fuera.txt"),
		"absoluta":                  file("/etc/fuera"),
		"disco":                     file("C:/fuera"),
		"barra invertida":           file(`..\fuera.txt`),
		"interna":                   file(".colmena/instancia.txt"),
		"interna mayúsculas":        file(".COLMENA/x"),
		"punto final":               file(".colmena./x"),
		"reservado":                 file("CON.txt"),
		"server.properties carpeta": zipOf(t, good, zipEntry{name: "server.properties/", mode: fs.ModeDir | 0o755}),
		"repetido":                  zipOf(t, good, zipEntry{name: "a", body: "1"}, zipEntry{name: "a", body: "2"}),
	} {
		if _, err := f.bring(data, true); err == nil {
			t.Errorf("%s: se importó", what)
		}
		if got := len(f.Manager.IDs()); got != before {
			t.Fatalf("%s: quedó un servidor a medias (%d)", what, got)
		}
	}
	if _, err := os.Stat(filepath.Join(f.data, "instances", "fuera.txt")); err == nil {
		t.Error("escribió fuera")
	}
}

func TestImportLimits(t *testing.T) {
	f := setup(t, "testgame")
	good := manifestEntry(t, "testgame", map[string]any{"bots": 0})
	before := len(f.Manager.IDs())
	t.Cleanup(func(entries int, content int64) func() {
		return func() { maxServerEntries, maxServerContent = entries, content }
	}(maxServerEntries, maxServerContent))

	maxServerEntries = 3
	_, err := f.bring(zipOf(t, good, zipEntry{name: "a"}, zipEntry{name: "b"}, zipEntry{name: "c"}), true)
	wantKind(t, "demasiados archivos", err, fault.KindTooLarge)

	maxServerEntries, maxServerContent = 100, 1<<20
	_, err = f.bring(zipOf(t, good, zipEntry{name: "bomba", body: strings.Repeat("0", 4<<20)}), true)
	wantKind(t, "bomba", err, fault.KindTooLarge)

	in, err := f.ReceiveServer()
	must(t, err)
	wantKind(t, "envío enorme", in.Add(ctx, strings.NewReader(strings.Repeat("x", 100)), 10), fault.KindTooLarge)
	_, err = f.ReceiveServer()
	wantKind(t, "dos a la vez", err, fault.KindConflict)
	in.Close()
	if len(f.Manager.IDs()) != before {
		t.Error("quedó un servidor a medias")
	}
}

func TestInspectServerRejectsDeclaredBombAndDuplicatesBeforeCreatingInstance(t *testing.T) {
	f := setup(t, "testgame")
	good := manifestEntry(t, "testgame", map[string]any{"bots": 0})
	// Repetido exacto y colisión de mayúsculas deben fallar ya en ImportServer (antes de crear instancia).
	for what, data := range map[string][]byte{
		"repetido":         zipOf(t, good, zipEntry{name: "a.txt", body: "1"}, zipEntry{name: "a.txt", body: "2"}),
		"manifiesto mayús": zipOf(t, good, zipEntry{name: "COLMENA-SERVIDOR.JSON", body: "x"}),
	} {
		in, err := f.ReceiveServer()
		must(t, err)
		must(t, in.Add(ctx, bytes.NewReader(data), 64<<20))
		_, err = f.ImportServer(ctx, in, "", "", true, "ana")
		in.Close()
		if err == nil {
			t.Errorf("%s: ImportServer no debía crear la instancia", what)
		}
	}
	// Bomba declarada por encima del tope de proporción (1 GiB para un zip diminuto): debe rechazarse antes de crear instancia.
	bombZip := zipOf(t, good, zipEntry{name: "cero.bin", body: "x"})
	// Falsificamos UncompressedSize64 / UncompressedSize en el directorio central para simular 2 GiB declarados en un zip de pocos bytes.
	pos := bytes.LastIndex(bombZip, []byte("cero.bin"))
	if pos < 46 {
		t.Fatalf("no se encontró la cabecera central de cero.bin")
	}
	// En el Central Directory Header (46 bytes antes del nombre), bytes 24..28 son uncompressed size (uint32 LE).
	cdh := pos - 46
	bombZip[cdh+24], bombZip[cdh+25], bombZip[cdh+26], bombZip[cdh+27] = 0x00, 0x00, 0x00, 0x80 // 2 GiB
	in, err := f.ReceiveServer()
	must(t, err)
	must(t, in.Add(ctx, bytes.NewReader(bombZip), 64<<20))
	_, err = f.ImportServer(ctx, in, "", "", true, "ana")
	in.Close()
	wantKind(t, "bomba declarada en inspect", err, fault.KindTooLarge)
}

func TestHarmlessPropertiesSanitizesLevelNameAndControlKeys(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	must(t, err)
	defer root.Close()
	must(t, root.MkdirAll(".colmena", 0o750))

	for _, badLevel := range []string{".colmena", ".COLMENA", "a/b", ".colmena/restore", "../fuera"} {
		out := string(harmless(root, []byte("level-name="+badLevel+"\n")))
		if !strings.Contains(out, "level-name=world\n") || strings.Contains(out, badLevel) {
			t.Errorf("level-name=%q no se saneó:\n%s", badLevel, out)
		}
	}
	raw := strings.Join([]string{
		"enable-rcon=true",
		"enable-\\\n  rcon true",
		`enable\-rcon: true`,
		"management-server-secret=secreto-atacante",
		`management\u002dserver-tls-keystore=/etc/shadow`,
		"management-server-tls-keystore-password: clave-ks",
		"management-server-host 0.0.0.0",
		"management-server-allowed-origins=https://malo.example",
		`text-filtering-config={"apiServer":"https://malo.example"}`,
		"motd=Hola",
	}, "\n") + "\n"
	out := string(harmless(root, []byte(raw)))
	for _, bad := range []string{"rcon=true", "rcon true", "rcon: true", "secreto-atacante", "/etc/shadow", "clave-ks", "0.0.0.0", "malo.example"} {
		if strings.Contains(out, bad) {
			t.Errorf("conservó %q:\n%s", bad, out)
		}
	}
	if !strings.Contains(out, "enable-rcon=false\n") || !strings.Contains(out, "management-server-host=localhost\n") || !strings.Contains(out, "motd=Hola\n") {
		t.Errorf("resultado inesperado:\n%s", out)
	}
}

func TestRecoverRemovesLeftoverIncomingImport(t *testing.T) {
	f := setup(t, "testgame")
	leftover := filepath.Join(f.Dir, incomingDir, "servidor.zip")
	must(t, os.MkdirAll(filepath.Dir(leftover), backupDirPerm))
	must(t, os.WriteFile(leftover, []byte("parcial"), backupFilePerm))
	f.Recover(ctx)
	if _, err := os.Stat(filepath.Join(f.Dir, incomingDir)); !os.IsNotExist(err) {
		t.Errorf("Recover debía limpiar %s: %v", incomingDir, err)
	}
}
