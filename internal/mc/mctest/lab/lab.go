package lab

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // es la huella que publica Mojang
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/library"
	"github.com/skulls562/colmena/internal/mc/mctest"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/templates"
)

const (
	agent    = "Colmena/prueba"
	patience = 60 * time.Second
	modrinth = "https://api.modrinth.com/v2/"
)

// Lab es el Colmena de una prueba.
type Lab struct {
	T         testing.TB
	Ctx       context.Context
	Dir       string
	MC        *mctest.Fake
	Store     *store.Store
	Manager   *instance.Manager
	Tasks     *task.Runner
	Backups   *backup.Service
	Library   *library.Library
	Minecraft *server.Module
	Doctor    *doctor.Doctor
	Log       *slog.Logger

	mu       sync.Mutex
	audits   []string
	projects []*project
}

type noSeal struct{}

func (noSeal) SealSecret(_, secret string) string          { return secret }
func (noSeal) OpenSecret(_, sealed string) (string, error) { return sealed, nil }

// New monta un Lab, que se desmonta al acabar la prueba.
func New(t testing.TB) *Lab {
	t.Helper()
	l := &Lab{T: t, Ctx: context.Background(), Dir: t.TempDir(), MC: mctest.New(t), Log: slog.New(slog.DiscardHandler)}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var err error
	l.Store, err = store.Open(filepath.Join(l.Dir, "a.db"))
	must(err)
	catalog, err := template.LoadCatalog(templates.FS)
	must(err)
	iso, err := isolate.New(isolate.Options{Confine: true})
	must(err)
	exe, err := os.Executable()
	must(err)
	homes := []string{l.plantJava(exe, 21), l.plantJava(exe, 25)}
	installer := install.New(l.MC.Client(), agent)
	l.Minecraft = server.New(server.Options{DataDir: l.Dir, UserAgent: agent, Installer: installer, Isolator: iso, HTTP: l.MC.Client(), JavaHomes: func() []string { return homes }})
	l.Manager, err = instance.NewManager(l.Ctx, instance.Options{
		Store: l.Store, Catalog: catalog, Isolator: iso, Installer: installer, Log: l.Log, DataDir: l.Dir, Exe: exe, SampleEvery: 50 * time.Millisecond, StoreEvery: time.Second,
	})
	must(err)
	l.Library, err = library.New(l.Ctx, library.Options{DataDir: l.Dir, UserAgent: agent, Fetcher: installer, Settings: l.Store, Sealer: noSeal{}, HTTP: l.MC.Client()})
	must(err)
	l.Tasks = task.NewRunner(l.Log, l.Manager.PublishTask)
	l.Backups, err = backup.New(backup.Options{Store: l.Store, Manager: l.Manager, Tasks: l.Tasks, Log: l.Log, Dir: filepath.Join(l.Dir, "copias"), Audit: l.Audit})
	must(err)
	l.Doctor = doctor.New(doctor.Options{Host: doctor.FromManager(l.Manager), Settings: l.Store, Log: l.Log, Discover: 20 * time.Millisecond, Poll: 50 * time.Millisecond})
	l.Doctor.Start(l.Ctx)
	t.Cleanup(func() {
		l.Doctor.Stop()
		l.Tasks.Shutdown()
		down, cancel := context.WithTimeout(l.Ctx, patience)
		defer cancel()
		l.Manager.Shutdown(down)
		l.Store.Close()
	})
	return l
}

// Audit guarda lo que se audita; ver Audited.
func (l *Lab) Audit(user, action, target, detail string, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.audits = append(l.audits, fmt.Sprintf("%s %s %s %s ok=%v", user, action, target, detail, err == nil))
}

// Audited dice si se auditó algo que contenga todos esos textos.
func (l *Lab) Audited(parts ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.ContainsFunc(l.audits, func(line string) bool {
		return !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(line, p) })
	})
}

// plantJava pone un «java» que es este mismo ejecutable.
func (l *Lab) plantJava(exe string, major int) string {
	l.T.Helper()
	home, name, arch := l.T.TempDir(), "java", "x86_64"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if runtime.GOARCH == "arm64" {
		arch = "aarch64"
	}
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		l.T.Fatal(err)
	}
	if err := copyFile(exe, filepath.Join(bin, name)); err != nil {
		l.T.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "release"), fmt.Appendf(nil, "JAVA_VERSION=\"%d.0.1\"\nOS_ARCH=%q\n", major, arch), 0o600); err != nil {
		l.T.Fatal(err)
	}
	return home
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func sum256(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// Paper publica una compilación de Paper para una versión de Minecraft.
func (l *Lab) Paper(mc string, build int) {
	l.T.Helper()
	jar := fmt.Appendf(nil, "paper %s %d", mc, build)
	url := fmt.Sprintf("https://fill-data.papermc.io/v1/objects/%s-%d/paper.jar", mc, build)
	l.MC.Set(url, jar)
	l.MC.Set("https://fill.papermc.io/v3/projects/paper/versions/"+mc+"/builds",
		fmt.Appendf(nil, `[{"id":%d,"channel":"STABLE","downloads":{"server:default":{"url":%q,"checksums":{"sha256":%q}}}}]`, build, url, sum256(jar)))
	l.ForgetSources()
}

// Fabric deja instalar Fabric en Minecraft 26.3, con el cargador de las respuestas guardadas.
func (l *Lab) Fabric() {
	l.T.Helper()
	const maven = "https://maven.fabricmc.net/net/fabricmc/fabric-installer/2.0.1/fabric-installer-2.0.1.jar"
	l.MC.Set(maven, []byte("instalador"))
	l.MC.Set(maven+".sha256", []byte(sum256([]byte("instalador"))))
	const vanilla, record = "https://piston-data.mojang.com/v1/objects/x/server.jar", "https://piston-meta.mojang.com/v1/packages/x/26.3.json"
	l.MC.Set(vanilla, []byte("servidor"))
	hash := func(s string) string { h := sha1.Sum([]byte(s)); return hex.EncodeToString(h[:]) } //nolint:gosec // ver el import
	body := fmt.Sprintf(`{"id":"26.3","downloads":{"server":{"sha1":%q,"url":%q}},"javaVersion":{"majorVersion":25}}`, hash("servidor"), vanilla)
	l.MC.Set(record, []byte(body))
	l.MC.Set("https://piston-meta.mojang.com/mc/game/version_manifest_v2.json", fmt.Appendf(nil, `{"versions":[{"id":"26.3","type":"release","url":%q,"sha1":%q}]}`, record, hash(body)))
}

// ForgetSources borra lo que se guardó de las fuentes, como si hubiera pasado el tiempo.
func (l *Lab) ForgetSources() {
	l.T.Helper()
	if err := os.RemoveAll(filepath.Join(l.Dir, "cache")); err != nil {
		l.T.Fatal(err)
	}
}

type project struct {
	id, loader string
	versions   []map[string]any
	sums       []string
}

// Release es una versión que publicar en la tienda de mentira.
type Release struct {
	ID, Version string
	// Loader es paper si no se dice.
	Loader string
	// MC son sus versiones de Minecraft; por defecto, 26.3.
	MC []string
	// Needs son los proyectos que necesita y Mark, lo que lleva en su ficha (Breaks, Kills…).
	Needs []string
	Mark  string
	// ClientOnly lo marca como solo para el cliente.
	ClientOnly bool
}

// Publish pone una versión en el Modrinth de mentira; la última que se publica es la más nueva.
func (l *Lab) Publish(r Release) {
	l.T.Helper()
	if r.Loader == "" {
		r.Loader = "paper"
	}
	if r.MC == nil {
		r.MC = []string{"26.3"}
	}
	i := slices.IndexFunc(l.projects, func(p *project) bool { return p.id == r.ID })
	if i < 0 {
		i, l.projects = len(l.projects), append(l.projects, &project{id: r.ID, loader: r.Loader})
	}
	p := l.projects[i]
	body := Jar(l.T, r.Loader, r.ID, r.Version, r.Mark)
	h := sha512.Sum512(body)
	sum := hex.EncodeToString(h[:])
	url := "https://cdn.modrinth.com/data/" + r.ID + "/" + r.Version + ".jar"
	l.MC.Set(url, body)
	deps := []map[string]any{}
	for _, need := range r.Needs {
		deps = append(deps, map[string]any{"project_id": need, "dependency_type": "required"})
	}
	server := "required"
	if r.ClientOnly {
		server = "unsupported"
	}
	v := map[string]any{
		"id": r.ID + "-" + strings.ReplaceAll(r.Version, ".", "_"), "project_id": r.ID, "version_number": r.Version, "version_type": "release", "loaders": []string{r.Loader}, "game_versions": r.MC,
		"date_published": time.Date(2026, 1, 1+len(p.versions), 0, 0, 0, 0, time.UTC).Format(time.RFC3339), "dependencies": deps,
		"files": []map[string]any{{"hashes": map[string]string{"sha512": sum}, "url": url, "filename": r.ID + "-" + r.Version + ".jar", "primary": true, "size": len(body)}},
	}
	p.versions, p.sums = append(p.versions, v), append(p.sums, sum)
	set := func(path string, v any) {
		data, err := json.Marshal(v)
		if err != nil {
			l.T.Fatal(err)
		}
		l.MC.Set(modrinth+path, data)
	}
	cards, latest, all := []map[string]any{}, map[string]any{}, []map[string]any{}
	for _, p := range l.projects {
		cards = append(cards, map[string]any{"id": p.id, "slug": strings.ToLower(p.id), "title": p.id, "server_side": server, "client_side": "optional", "description": "Hace " + p.id})
		for _, sum := range p.sums {
			latest[sum] = p.versions[len(p.versions)-1]
		}
		all = append(all, p.versions...)
	}
	set("projects", cards)
	set("versions", all)
	set("version_files/update", latest)
	set("version_files", map[string]any{})
	set("project/"+r.ID+"/version", slices.Collect(reversed(p.versions)))
	set("version/"+v["id"].(string), v)
	l.ForgetSources()
}

func reversed(list []map[string]any) func(func(map[string]any) bool) {
	return func(yield func(map[string]any) bool) {
		for _, v := range slices.Backward(list) {
			if !yield(v) {
				return
			}
		}
	}
}

// Jar hace un plugin o mod de mentira con su ficha.
func Jar(t testing.TB, loader, name, version, mark string) []byte {
	t.Helper()
	file, text := "plugin.yml", fmt.Sprintf("name: %s\nversion: '%s'\nmain: x\n%s\n", name, version, mark)
	if loader == "fabric" {
		file, text = "fabric.mod.json", fmt.Sprintf(`{"schemaVersion":1,"id":%q,"version":%q,"name":%q,"description":%q}`, strings.ToLower(name), version, name, mark)
	}
	return Zip(t, map[string]string{file: text})
}

// Zip comprime unos archivos.
func Zip(t testing.TB, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range files {
		w, err := z.Create(name)
		if err == nil {
			_, err = io.WriteString(w, body)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Server crea un servidor y espera a que se instale. El puerto lo elige el sistema.
func (l *Lab) Server(software, mc string) *instance.Instance {
	l.T.Helper()
	name, id := "Supervivencia", "minecraft-java"
	v, err := l.Manager.Create(l.Ctx, instance.Input{Name: &name, Template: &id, Ports: map[string]int{"game": FreePort(l.T)},
		Variables: map[string]any{"eula_accepted": true, "software": software, "mc_version": mc, "ram_mb": 1024}})
	if err != nil {
		l.T.Fatal(err)
	}
	inst, err := l.Manager.Get(v.ID)
	if err != nil {
		l.T.Fatal(err)
	}
	l.Until("instalado", func() bool {
		s := inst.View().Install
		if s.Status == instance.InstallFailed {
			l.T.Fatal(s.Error)
		}
		return s.Status == instance.InstallReady
	})
	l.Until("vigilado por el doctor", func() bool { return l.Doctor.Watching(v.ID) })
	return inst
}

// Until espera a que se cumpla algo.
func (l *Lab) Until(what string, cond func() bool) {
	l.T.Helper()
	for deadline := time.Now().Add(patience); !cond(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			l.T.Fatalf("no llegó a: %s", what)
		}
	}
}

// Wait espera a que termine una tarea y devuelve su error.
func (l *Lab) Wait(id string, t task.Task) error {
	l.T.Helper()
	ctx, cancel := context.WithTimeout(l.Ctx, patience)
	defer cancel()
	return l.Tasks.Wait(ctx, id, t.ID)
}

// Start enciende un servidor y espera a que esté listo.
func (l *Lab) Start(i *instance.Instance) {
	l.T.Helper()
	_, err := l.Manager.Start(i.ID())
	if err == nil {
		err = i.AwaitReady(l.Ctx)
	}
	if err != nil {
		l.T.Fatal(err)
	}
}

// Write escribe un archivo en la carpeta de un servidor y Read lo lee, o «» si no está.
func (l *Lab) Write(i *instance.Instance, name, body string) {
	l.T.Helper()
	full := filepath.Join(i.Dir(), filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		l.T.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
		l.T.Fatal(err)
	}
}

// Read lee un archivo de un servidor, o «» si no está.
func (l *Lab) Read(i *instance.Instance, name string) string {
	data, err := os.ReadFile(filepath.Join(i.Dir(), filepath.FromSlash(name)))
	if err != nil {
		return ""
	}
	return string(data)
}

// Jars son los nombres de los plugins o mods de un servidor.
func (l *Lab) Jars(i *instance.Instance) string {
	var out []string
	for _, dir := range []string{"plugins", "mods"} {
		names, _ := filepath.Glob(filepath.Join(i.Dir(), dir, "*.jar"))
		for _, n := range names {
			out = append(out, filepath.Base(n))
		}
	}
	return strings.Join(out, " ")
}
