package loan

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/cloud/cloudtest"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/internal/testgame"
	"github.com/skulls562/colmena/templates"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	testgame.MaybeRun()
	os.Exit(m.Run())
}

var ctx = context.Background()

const mundo = `
schema: 1
id: mundo
version: 1.0.0
name: Mundo
variables:
  - {key: clave, type: secret}
  - {key: mc_version, type: string, default: "1.21"}
  - {key: cargador, type: string}
  - {key: dificultad, type: string, default: normal}
  - {key: java, type: string, trusted: true}
  - {key: ram, type: int, default: 1024, min: 512, max: 65536, memory: true}
start: {default: {command: "{{sys.colmena}}", args: [testgame, --startup=1ms, --bots=0]}}
console: {ready: 'Servidor listo'}
stop: {command: stop, timeout_s: 10}
backup: {exclude: [basura/**]}
`

// pc es la Colmena de una persona. La nube solo lleva el archivo de una a otra.
type pc struct {
	*Service
	t    *testing.T
	name string
	dir  string
	net  *cloudtest.Computer
	db   *store.Store
	user store.User
	shut bool

	mu     sync.Mutex
	synced map[string]bool
}

func newPC(t *testing.T, d *cloudtest.Drive, name string) *pc {
	t.Helper()
	p := &pc{t: t, name: name, dir: t.TempDir(), net: d.Computer(), synced: map[string]bool{},
		user: store.User{ID: name, Username: name, PasswordHash: "h", Role: store.RoleOwner, CreatedAt: time.Now()}}
	p.open()
	must(t, p.SetOn(ctx, true))
	t.Cleanup(p.close)
	return p
}

func (p *pc) open() {
	t := p.t
	t.Helper()
	db, err := store.Open(filepath.Join(p.dir, "a.db"))
	must(t, err)
	if _, err := db.UserByID(ctx, p.user.ID); errors.Is(err, store.ErrNotFound) {
		must(t, db.CreateUser(ctx, p.user))
	}
	catalog, err := template.LoadCatalog(templates.FS, fs.FS(fstest.MapFS{"mundo.yaml": {Data: []byte(mundo)}}))
	must(t, err)
	iso, err := isolate.New(isolate.Options{Confine: true})
	must(t, err)
	exe, err := os.Executable()
	must(t, err)
	log := slog.New(slog.DiscardHandler)
	if testing.Verbose() {
		log = slog.New(slog.NewTextHandler(t.Output(), nil)).With("pc", p.name)
	}
	m, err := instance.NewManager(ctx, instance.Options{Store: db, Catalog: catalog, Isolator: iso, Installer: install.New(nil, ""), Log: log, DataDir: p.dir, Exe: exe})
	must(t, err)
	tasks := task.NewRunner(log, m.PublishTask)
	copies, err := backup.New(backup.Options{Store: db, Manager: m, Tasks: tasks, Log: log, Dir: filepath.Join(p.dir, "backups"), Audit: func(string, string, string, string, error) {}})
	must(t, err)
	copies.Recover(ctx)
	keys, err := auth.New(db, bytes.Repeat([]byte(p.name[:1]), 32), auth.Params{MemoryKB: 64, Time: 1, Threads: 1})
	must(t, err)
	p.Service, err = New(ctx, Options{Store: db, Manager: m, Backups: copies, Tasks: tasks, Sealer: keys, Log: log, Dir: filepath.Join(p.dir, "loans"),
		Synced: func(id string) bool { p.mu.Lock(); defer p.mu.Unlock(); return p.synced[id] },
		Pinned: func(i *instance.Instance) map[string]any {
			v, _ := i.Portable()
			return map[string]any{"mc_version": v.Variables["mc_version"], "cargador": v.Variables["cargador"]}
		},
		Audit: func(_, _, _, _ string, _ error) {}})
	must(t, err)
	m.SetKeeper(p.Service)
	p.db, p.shut = db, false
}

func (p *pc) close() {
	if p.shut {
		return
	}
	p.shut = true
	p.Tasks.Shutdown()
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	p.Manager.Shutdown(c)
	p.db.Close()
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func codeOf(err error) string {
	if e, ok := fault.As(err); ok {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func (p *pc) wantCode(err error, want string) {
	p.t.Helper()
	if codeOf(err) != want {
		p.t.Errorf("%s: %v (%q), quería %q", p.name, err, codeOf(err), want)
	}
}

func (p *pc) inst(id string) *instance.Instance {
	p.t.Helper()
	i, err := p.Manager.Get(id)
	must(p.t, err)
	return i
}

func (p *pc) create() string {
	p.t.Helper()
	name, tpl := "Mundo de "+p.name, "mundo"
	v, err := p.Manager.Create(ctx, instance.Input{Owner: p.user.ID, Name: &name, Template: &tpl,
		Variables: map[string]any{"clave": "s3creta-de-" + p.name, "java": "-Dmia=1"}})
	must(p.t, err)
	for deadline := time.Now().Add(20 * time.Second); p.inst(v.ID).View().Install.Status != instance.InstallReady; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			p.t.Fatal("no se instaló")
		}
	}
	return v.ID
}

func (p *pc) path(id, name string) string {
	return filepath.Join(p.inst(id).Dir(), filepath.FromSlash(name))
}

func (p *pc) write(id, name, text string) {
	p.t.Helper()
	must(p.t, os.MkdirAll(filepath.Dir(p.path(id, name)), 0o750))
	must(p.t, os.WriteFile(p.path(id, name), []byte(text), 0o640))
}

const none = "(no está)"

func (p *pc) read(id, name string) string {
	data, err := os.ReadFile(p.path(id, name))
	if err != nil {
		return none
	}
	return string(data)
}

func (p *pc) wantFiles(id string, want map[string]string) {
	p.t.Helper()
	for name, text := range want {
		if got := p.read(id, name); got != text {
			p.t.Errorf("%s: %s = %q, quería %q", p.name, name, got, text)
		}
	}
}

func (p *pc) wait(id string, t task.Task, err error) error {
	p.t.Helper()
	if err != nil {
		return err
	}
	return p.Tasks.Wait(ctx, id, t.ID)
}

// knows apunta a otra persona por su código.
func (p *pc) knows(o *pc) string {
	p.t.Helper()
	me, err := o.Me(ctx, o.user.ID)
	must(p.t, err)
	f, err := p.AddFriend(ctx, p.user.ID, o.name, me.Code)
	must(p.t, err)
	if f.Number != me.Number {
		p.t.Error("las dos no ven la misma huella")
	}
	return f.ID
}

func (p *pc) lends(id string, to *pc) error {
	t, err := p.Lend(ctx, id, p.knows(to), p.user.Username)
	return p.wait(id, t, err)
}

func (p *pc) returns(id string) error {
	t, err := p.Return(id, p.user.Username)
	return p.wait(id, t, err)
}

func (p *pc) recovers(id string) error {
	t, err := p.Recover(id, p.user.Username)
	return p.wait(id, t, err)
}

// parcel descarga el archivo de un servidor soltado.
func (p *pc) parcel(id string) []byte {
	p.t.Helper()
	x, err := p.Parcel(id)
	must(p.t, err)
	defer x.Close()
	var out bytes.Buffer
	must(p.t, x.Write(ctx, &out))
	return out.Bytes()
}

// gets recibe un archivo y espera a que termine. Devuelve a qué servidor fue.
func (p *pc) gets(data []byte) (Received, error) {
	p.t.Helper()
	in, err := p.Backups.ReceiveServer()
	must(p.t, err)
	defer in.Close()
	must(p.t, in.Add(ctx, bytes.NewReader(data), 1<<30))
	out, err := p.Receive(ctx, in, p.user, true)
	if err != nil {
		return out, err
	}
	return out, p.Tasks.Wait(ctx, out.Instance, out.Task.ID)
}

// ships lleva el archivo por la nube, que lo guarda como cualquier otro.
func ships(data []byte, from, to *pc) []byte {
	from.t.Helper()
	name := from.name + ".colmena-prestamo"
	must(from.t, from.net.PutBytes(ctx, name, data))
	var out bytes.Buffer
	must(from.t, to.net.Get(ctx, name, &out))
	return out.Bytes()
}

func (p *pc) decides(id string, paths ...string) {
	p.t.Helper()
	var yes []Approval
	for _, i := range p.Status(id, true).Review {
		if slices.Contains(paths, i.Path) {
			yes = append(yes, Approval{i.Path, i.SHA256})
		}
	}
	if len(yes) != len(paths) {
		p.t.Fatalf("%s: no esperan revisión %v: %+v", p.name, paths, p.Status(id, true).Review)
	}
	must(p.t, p.Decide(ctx, id, yes))
}

func (p *pc) waiting(id string) string {
	var out []string
	for _, i := range p.Status(id, true).Review {
		out = append(out, i.Path+":"+string(i.Kind)+":"+string(i.Change))
	}
	return strings.Join(out, " ")
}

// starts enciende y apaga; devuelve por qué no se pudo.
func (p *pc) starts(id string) error {
	p.t.Helper()
	if _, err := p.Manager.Start(id); err != nil {
		return err
	}
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := p.inst(id).AwaitReady(c); err != nil {
		return err
	}
	return p.inst(id).Drain(ctx)
}

func (p *pc) others(id string) []string {
	return slices.DeleteFunc(p.Manager.IDs(), func(x string) bool { return x == id })
}

const (
	jar  = "PK\x03\x04 plugin de casa"
	evil = "PK\x03\x04 plugin malo"
)

// prestado deja un servidor de ana en manos de luis, ya revisado y listo para jugar.
func prestado(t *testing.T) (ana, luis *pc, a, b string) {
	t.Helper()
	d := cloudtest.New()
	ana, luis = newPC(t, d, "ana"), newPC(t, d, "luis")
	luis.knows(ana)
	a = ana.create()
	for name, text := range map[string]string{
		"world/level.dat": "nivel", "world/region/r.0.0.mca": "v1", "plugins/casa.jar": jar, "plugins/casa/config.yml": "db:\n  password: hunter22\n  user: ana\n",
		"plugins/casa/datos.yml": "a: 1", "plugins/casa/clave.key": "privada", "ops.json": "[]", "server.properties": "rcon.password=rconrcon\nenable-rcon=true\nwhite-list=true\nfunction-permission-level=4\ndifficulty=easy\n",
		"server.jar": "programa", "basura/x": "no sale", "nota.txt": "la clave es s3creta-de-ana",
	} {
		ana.write(a, name, text)
	}
	must(t, ana.lends(a, luis))
	got, err := luis.gets(ships(ana.parcel(a), ana, luis))
	must(t, err)
	return ana, luis, a, got.Instance
}
