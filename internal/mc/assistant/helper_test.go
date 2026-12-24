package assistant

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/templates"
)

var ctx = context.Background()

// brain es un modelo de mentira: contesta lo que se le diga y apunta lo que recibió.
type brain struct {
	mu     sync.Mutex
	reply  string
	cut    bool
	err    error
	models []string
	usage  Usage
	got    []Request
	// block, si no es nil, retiene la respuesta hasta que se cierre o se cancele.
	block chan struct{}
}

func (b *brain) Chat(ctx context.Context, r Request) (Reply, error) {
	b.mu.Lock()
	b.got = append(b.got, r)
	reply, err, block := b.reply, b.err, b.block
	b.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return Reply{}, ctx.Err()
		}
	}
	return Reply{Text: reply, Model: "falso", Usage: cmp.Or(b.usage, Usage{100, 20}), Cut: b.cut}, err
}

func (b *brain) Models(context.Context) ([]string, error) { return b.models, b.err }

func (b *brain) say(reply string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reply = reply
}

// heard es todo lo que recibió el modelo la última vez.
func (b *brain) heard() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.got) == 0 {
		return ""
	}
	last := b.got[len(b.got)-1]
	var out strings.Builder
	for _, t := range last.Turns {
		out.WriteString(t.Role + ": " + t.Content + "\n")
	}
	return out.String()
}

// proposals escribe la respuesta de un modelo con esas propuestas.
func proposals(reply string, list ...string) string {
	return `{"reply":` + quoted(reply) + `,"proposals":[` + strings.Join(list, ",") + `]}`
}

func quoted(s string) string { b, _ := json.Marshal(s); return string(b) }

type memory struct {
	mu   sync.Mutex
	data map[string]string
	docs map[string]store.Doc
	fail error
}

func (m *memory) Setting(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data[key], m.fail
}

func (m *memory) SetSetting(_ context.Context, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = value
	return m.fail
}

func (m *memory) Doc(_ context.Context, _ store.Table, id string) (store.Doc, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.docs[id]
	if !ok {
		return store.Doc{}, store.ErrNotFound
	}
	return d, m.fail
}

func (m *memory) PutDoc(_ context.Context, _ store.Table, d store.Doc) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.docs[d.ID] = d
	return m.fail
}

func (m *memory) DeleteDoc(_ context.Context, _ store.Table, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.docs[id]; !ok {
		return store.ErrNotFound
	}
	delete(m.docs, id)
	return m.fail
}

// seal cifra de mentira, pero atado al nombre como el de verdad.
type seal struct{}

func (seal) SealSecret(name, secret string) string {
	return "cifrado:" + name + ":" + strings.ToUpper(secret)
}

func (seal) OpenSecret(name, sealed string) (string, error) {
	rest, ok := strings.CutPrefix(sealed, "cifrado:"+name+":")
	if !ok {
		return "", errors.New("no es de este nombre")
	}
	return strings.ToLower(rest), nil
}

// game es una instancia de Minecraft de mentira con la consola de verdad.
type game struct {
	dir    string
	hub    *console.Hub
	tpl    *template.Template
	parser *console.Parser
	mu     sync.Mutex
	state  instance.State
}

func (g *game) ID() string                                               { return "i1" }
func (g *game) Dir() string                                              { return g.dir }
func (g *game) Template() *template.Template                             { return g.tpl }
func (g *game) Subscribe(n int) ([]console.Event, *console.Subscription) { return g.hub.Subscribe(n) }
func (g *game) ProviderParams() (map[string]string, error) {
	return map[string]string{"software": "paper", "mc_version": "26.3", "ram_mb": "2048", "port": "25565"}, nil
}

func (g *game) View() instance.View {
	g.mu.Lock()
	defer g.mu.Unlock()
	return instance.View{ID: "i1", State: g.state}
}

func (g *game) phase(s instance.State) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.state = s
}

func (g *game) say(lines ...string) {
	for _, text := range lines {
		g.hub.PublishLine(console.Line{TS: time.Now().UnixMilli(), Level: g.parser.Parse(text, true).Level, Text: text, Whole: true})
	}
}

// shop es una tienda de mentira que se hace pasar por Modrinth.
type shop struct {
	projects []content.Project
	versions map[string][]content.Version
	err      error
	asked    []string
}

func (s *shop) Info() content.Info {
	return content.Info{ID: modrinth.ID, Name: "Modrinth", Kinds: []content.Kind{content.Plugin, content.Mod, content.Modpack}}
}
func (s *shop) Hosts() []string { return []string{"cdn.modrinth.com"} }

func (s *shop) Search(_ context.Context, q content.Query) (content.Results, error) {
	s.asked = append(s.asked, q.Text)
	out := content.Results{Hits: []content.Hit{}}
	for _, p := range s.projects {
		if p.Kind == q.Kind && (content.Resembles(p.Name, q.Text) || content.Resembles(p.Slug, q.Text) || strings.Contains(p.Summary, q.Text)) {
			out.Hits = append(out.Hits, content.Hit{Project: p})
		}
	}
	return out, s.err
}

func (s *shop) Projects(_ context.Context, ids []string) ([]content.Project, error) {
	var out []content.Project
	for _, p := range s.projects {
		if slices.Contains(ids, p.ID) || slices.Contains(ids, p.Slug) {
			out = append(out, p)
		}
	}
	return out, s.err
}

func (s *shop) Versions(_ context.Context, id string, t content.Target) ([]content.Version, error) {
	var out []content.Version
	for _, v := range s.versions[id] {
		if t.Software == "" || t.Fits(v) {
			out = append(out, v)
		}
	}
	return out, s.err
}

func (s *shop) Version(_ context.Context, project, id string) (content.Version, error) {
	for _, v := range s.versions[project] {
		if v.ID == id {
			return v, s.err
		}
	}
	return content.Version{}, fault.NotFound("no existe")
}

// add publica algo con una versión para esas versiones de Minecraft.
func (s *shop) add(kind content.Kind, slug, name string, downloads int64, loader string, mc []string, needs ...string) {
	id := "id-" + slug
	s.projects = append(s.projects, content.Project{ID: id, Slug: slug, Name: name, Summary: "Resumen de " + name, Author: "ana", URL: "https://modrinth.com/project/" + id,
		Downloads: downloads, Kind: kind, Loaders: []string{loader}, MCVersions: mc, Side: content.Side{Client: content.SupportOptional, Server: content.SupportRequired}})
	v := content.Version{ID: "v-" + slug, ProjectID: id, Number: "1.0", Channel: content.Release, Loaders: []string{loader}, MCVersions: mc,
		File: content.File{Name: slug + ".jar", URL: "https://cdn.modrinth.com/" + slug + ".jar", Algorithm: "sha512", Sum: strings.Repeat("a", 128), Size: 10}}
	for _, n := range needs {
		v.Dependencies = append(v.Dependencies, content.Dependency{ID: "id-" + n, Kind: content.Required})
	}
	if s.versions == nil {
		s.versions = map[string][]content.Version{}
	}
	s.versions[id] = append(s.versions[id], v)
}

type releases struct {
	list map[string][]string
	err  error
}

func (r releases) Versions(_ context.Context, software string) (versions.List, error) {
	var out versions.List
	for _, id := range r.list[software] {
		out.Versions = append(out.Versions, versions.Version{ID: strings.TrimSuffix(id, "?"), Stable: !strings.HasSuffix(id, "?")})
	}
	return out, r.err
}

type rig struct {
	*Service
	t         *testing.T
	brain     *brain
	game      *game
	shop      *shop
	mem       *memory
	releases  *releases
	now       time.Time
	incidents []doctor.Incident
	// connected y key son los ajustes y la clave con los que se conectó la última vez. Connect se
	// llama desde varias preguntas a la vez, así que se guardan con candado y se leen con lastConnect.
	connMu    sync.Mutex
	connected Settings
	key       string
}

// lastConnect devuelve los ajustes y la clave de la última conexión.
func (r *rig) lastConnect() (Settings, string) {
	r.connMu.Lock()
	defer r.connMu.Unlock()
	return r.connected, r.key
}

const lockFile = `{"schema":1,"minecraft":{"software":"paper","mc_version":"26.3","build":"1","java_major":25,"launch":{"jar":"server.jar"}}}`

// setup monta un asistente encendido con un modelo, una tienda y una instancia de mentira.
func setup(t *testing.T) *rig {
	t.Helper()
	catalog, err := template.LoadCatalog(templates.FS)
	if err != nil {
		t.Fatal(err)
	}
	tpl, _ := catalog.Get("minecraft-java")
	g := &game{dir: t.TempDir(), hub: console.NewHub(2000, "stopped"), tpl: tpl, parser: console.NewParser(tpl.Patterns()), state: instance.StateStopped}
	r := &rig{t: t, brain: &brain{}, game: g, shop: &shop{}, mem: &memory{data: map[string]string{}, docs: map[string]store.Doc{}}, now: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC),
		releases: &releases{list: map[string][]string{
			"paper": {"26.4?", "26.3", "26.2", "26.1"}, "fabric": {"26.4", "26.3", "26.2"}, "vanilla": {"26.4", "26.3"}, "neoforge": {"26.3"},
		}}}
	r.write(server.LockFile, lockFile)
	r.write("server.properties", "view-distance=10\nmax-players=20\nrcon.password=SuperClaveRcon\nonline-mode=true\n")
	r.Service = New(Options{
		Store: r.mem, Chats: r.mem, Sealer: seal{}, Content: content.New(nil, r.shop), Releases: r.releases,
		Get: func(id string) (Instance, error) {
			if id != "i1" {
				return nil, fault.NotFound("la instancia no existe")
			}
			return g, nil
		},
		Incidents: func(string) []doctor.Incident { return r.incidents },
		Connect: func(s Settings, key string) (Provider, error) {
			r.connMu.Lock()
			r.connected, r.key = s, key
			r.connMu.Unlock()
			return r.brain, nil
		},
		HostRAMMB: func() int { return 16384 }, Now: func() time.Time { return r.now },
	})
	r.on()
	return r
}

func (r *rig) on() {
	r.t.Helper()
	if _, err := r.SetSettings(ctx, Change{Enabled: true, Provider: Ollama, Model: "falso"}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) write(name, body string) {
	r.t.Helper()
	full := filepath.Join(r.game.dir, filepath.FromSlash(name))
	if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o750), os.WriteFile(full, []byte(body), 0o600)); err != nil {
		r.t.Fatal(err)
	}
}

// ask pregunta y devuelve la respuesta. Adelanta el reloj para no topar con los límites.
func (r *rig) ask(question string) Message {
	r.t.Helper()
	r.now = r.now.Add(limitWindow)
	list, err := r.Ask(ctx, Question{User: "admin", Instance: "i1", Text: question})
	if err != nil {
		r.t.Fatal(err)
	}
	return list[1]
}

func has(list []string, want string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.Contains(s, want) })
}
