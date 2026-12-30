package tandem

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/cloud"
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

const user = "duena"

// mundo es un juego que sabe pausar el guardado, como Minecraft.
const mundo = `
schema: 1
id: mundo
version: 1.0.0
name: Mundo
variables: [{key: clave, type: secret}, {key: dificultad, type: string, default: normal}]
start: {default: {command: "{{sys.colmena}}", args: [testgame, --startup=1ms, --bots=0]}}
console: {ready: 'Servidor listo'}
stop: {command: stop, timeout_s: 10}
backup: {before: [{command: save caliente, wait: '\] Mundo guardado$', timeout_s: 15}], exclude: [cache/**]}
`

// pc es un equipo entero: su base de datos, sus servidores y su conexión con la nube.
type pc struct {
	*Service
	t     *testing.T
	name  string
	dir   string
	drive *cloudtest.Drive
	net   *cloudtest.Computer
	skew  time.Duration
	db    *store.Store
	shut  bool

	mu     sync.Mutex
	audits []string
}

type opener struct{ net *cloudtest.Computer }

func (o opener) Open(context.Context, string) (cloud.Remote, error) { return o.net, nil }
func (o opener) Explain(_ context.Context, err error) error         { return err }

func newPC(t *testing.T, d *cloudtest.Drive, name string, skew time.Duration) *pc {
	t.Helper()
	p := &pc{t: t, name: name, dir: t.TempDir(), drive: d, net: d.Computer(), skew: skew}
	p.open()
	t.Cleanup(p.close)
	return p
}

// open abre Colmena en ese equipo; se puede cerrar y volver a abrir.
func (p *pc) open() {
	t := p.t
	t.Helper()
	db, err := store.Open(filepath.Join(p.dir, "a.db"))
	must(t, err)
	if _, err := db.UserByID(ctx, user); errors.Is(err, store.ErrNotFound) {
		must(t, db.CreateUser(ctx, store.User{ID: user, Username: user, PasswordHash: "h", Role: store.RoleOwner, CreatedAt: t0}))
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
	keys, err := auth.New(db, bytes.Repeat([]byte{1}, 32), auth.Params{MemoryKB: 64, Time: 1, Threads: 1})
	must(t, err)
	p.Service, err = New(ctx, Options{Store: db, Manager: m, Backups: copies, Tasks: tasks, Cloud: opener{p.net}, Sealer: keys, Log: log, Dir: filepath.Join(p.dir, "sync"), Device: p.name,
		Audit: func(_, action, _, _ string, err error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.audits = append(p.audits, action)
		},
		Now: func() time.Time { return p.drive.Now().Add(p.skew) },
		Wait: func(_ context.Context, d time.Duration) error {
			time.Sleep(30 * time.Millisecond) // deja que el otro equipo haga lo suyo a la vez
			p.drive.Advance(d)
			return nil
		}})
	must(t, err)
	m.SetKeeper(p.Service)
	p.db, p.shut = db, false
}

// close cierra Colmena de golpe: lo que no dio tiempo se queda para la próxima.
func (p *pc) close() {
	if p.shut {
		return
	}
	p.shut = true
	p.Shutdown()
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

func code(err error) string {
	if e, ok := fault.As(err); ok {
		return e.Code
	}
	return ""
}

func (p *pc) until(what string, cond func() bool) {
	p.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: no llegó a: %s", p.name, what)
		}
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
	name, tpl := "Mundo de casa", "mundo"
	v, err := p.Manager.Create(ctx, instance.Input{Owner: user, Name: &name, Template: &tpl, Variables: map[string]any{"clave": "s3creta"}})
	must(p.t, err)
	p.until("instalado", func() bool { return p.inst(v.ID).View().Install.Status == instance.InstallReady })
	return v.ID
}

func (p *pc) write(id, name, text string) {
	p.t.Helper()
	path := filepath.Join(p.inst(id).Dir(), filepath.FromSlash(name))
	must(p.t, os.MkdirAll(filepath.Dir(path), 0o750))
	must(p.t, os.WriteFile(path, []byte(text), 0o640))
}

func (p *pc) read(id, name string) string {
	data, err := os.ReadFile(filepath.Join(p.inst(id).Dir(), filepath.FromSlash(name)))
	if err != nil {
		return "(no está)"
	}
	return string(data)
}

// repasa hace un repaso y espera a que terminen los trabajos que puso en marcha.
func (p *pc) repasa() {
	p.round(ctx)
	for _, sv := range p.all() {
		must(p.t, sv.lock(ctx))
		sv.unlock()
	}
}

// pasa deja correr el tiempo con los dos equipos trabajando.
func pasa(d time.Duration, pcs ...*pc) {
	for ; d > 0; d -= time.Minute {
		pcs[0].drive.Advance(min(d, time.Minute))
		for _, p := range pcs {
			p.repasa()
		}
	}
}

// enciende pide encender y espera a ver qué pasa.
func (p *pc) enciende(id, force string) error {
	p.t.Helper()
	if force != "" {
		t, err := p.Start(id, force, user)
		if err != nil {
			return err
		}
		if err := p.Tasks.Wait(ctx, id, t.ID); err != nil {
			return err
		}
	} else if _, err := p.Manager.Start(id); err != nil {
		return err
	}
	c, cancel := context.WithTimeout(ctx, 90*time.Second) // de reloj: con muchas simulaciones a la vez el disco va lento
	defer cancel()
	err := p.inst(id).AwaitReady(c)
	if errors.Is(err, context.DeadlineExceeded) {
		buf := make([]byte, 1<<20)
		p.t.Logf("%s: tareas %+v\nestado %+v\nficha %+v\n%s", p.name, p.Tasks.List(id), p.inst(id).View(), p.Service.read(p.get(id)), buf[:runtime.Stack(buf, true)])
	}
	return err
}

func (p *pc) apaga(id string) {
	p.t.Helper()
	must(p.t, p.inst(id).Drain(ctx))
}

// sube apaga y deja que se suba todo y se suelte el turno.
func (p *pc) sube(id string) {
	p.t.Helper()
	p.apaga(id)
	pasa(2*time.Minute, p)
	if l := p.Service.read(p.get(id)); l.Held != nil {
		p.t.Fatalf("%s: no soltó el turno: %+v, %v", p.name, l, p.get(id).problem)
	}
}

// usa trae el único servidor que hay en la nube.
func (p *pc) usa() string {
	p.t.Helper()
	list, err := p.Servers(ctx, user)
	must(p.t, err)
	if len(list) != 1 {
		p.t.Fatalf("%s: servidores en la nube %+v", p.name, list)
	}
	b, err := p.Use(ctx, user, list[0].Server, user)
	must(p.t, err)
	must(p.t, p.Tasks.Wait(ctx, b.Instance, b.Task.ID))
	p.until("en su sitio", func() bool { return p.inst(b.Instance).Quiet() })
	return b.Instance
}

// aparte son los servidores de este equipo que no son id.
func (p *pc) aparte(id string) []string {
	return slices.DeleteFunc(p.Manager.IDs(), func(x string) bool { return x == id })
}

func (p *pc) where(id string) Where {
	must(p.t, p.pass(ctx, p.account(user)))
	return p.Status(id, true).Where
}

func has(list []string, part string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.Contains(s, part) })
}

// dos prepara lo normal: un servidor creado en la sala y usado también en el portátil, apagado en los dos.
func dos(t *testing.T, skew time.Duration) (d *cloudtest.Drive, sala, portatil *pc, a, b string) {
	t.Helper()
	d = cloudtest.New()
	sala, portatil = newPC(t, d, "PC de la sala", 0), newPC(t, d, "Portátil", skew)
	a = sala.create()
	sala.write(a, "mundo/region/r.0.0.mca", "v1")
	sala.write(a, "server.properties", "x=1")
	sala.write(a, "cache/x", "no viaja")
	must(t, sala.Enable(ctx, a))
	pasa(4*time.Minute, sala)
	if l := sala.Service.read(sala.get(a)); l.Held != nil || l.SavedAt == nil {
		t.Fatalf("no se subió: %+v %v", l, sala.get(a).problem)
	}
	b = portatil.usa()
	return d, sala, portatil, a, b
}
