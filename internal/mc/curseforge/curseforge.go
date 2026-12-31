// Package curseforge consulta la API de CurseForge (https://docs.curseforge.com) con la clave
// personal del usuario. Colmena no trae ninguna: sus condiciones la hacen personal e
// intransferible.
//
// Respeta a los autores que no dejan que otros programas descarguen sus archivos: esos se marcan
// para bajarlos a mano.
package curseforge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/versions"
)

const (
	// ID identifica la tienda.
	ID      = "curseforge"
	name    = "CurseForge"
	apiHost = "api.curseforge.com"
	api     = "https://" + apiHost + "/v1/"
	header  = "x-api-key"
	game    = "432" // Minecraft

	searchTTL  = 5 * time.Minute
	projectTTL = 30 * time.Minute
	listTTL    = 10 * time.Minute
	maxList    = 50
	batch      = 200

	// MaxKey es lo que puede medir una clave.
	MaxKey = 200
)

// Clases de proyecto.
const (
	classPlugin  = 5
	classMod     = 6
	classModpack = 4471
)

var classes = map[content.Kind]int{content.Plugin: classPlugin, content.Mod: classMod, content.Modpack: classModpack}

// loaders son los números con que la API llama a cada cargador.
var loaders = map[string]int{versions.Forge: 1, versions.Fabric: 4, versions.Quilt: 5, versions.NeoForge: 6}

// status recoge el código que devolvió la API, para distinguir una clave rechazada.
type status struct{}

// keyed pone la clave solo en las peticiones a la API. Va aquí, y no en una cabecera normal, para
// que una redirección a otro sitio no se la lleve.
type keyed struct {
	next http.RoundTripper
	key  func() string
}

func (k keyed) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" && r.URL.Host == apiHost {
		r = r.Clone(r.Context())
		r.Header.Set(header, k.key())
	}
	resp, err := k.next.RoundTrip(r)
	if code, ok := r.Context().Value(status{}).(*int); ok && resp != nil {
		*code = resp.StatusCode
	}
	return resp, err
}

// WithKey devuelve un cliente igual que c que se identifica con esa clave.
func WithKey(c *http.Client, key func() string) *http.Client {
	next := c.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	out := *c
	out.Transport = keyed{next, key}
	return &out
}

// CheckKey prueba una clave. Da un error de campo si CurseForge la rechaza y Unavailable si no se
// pudo preguntar. c no debe llevar ya otra.
func CheckKey(ctx context.Context, c *http.Client, agent, key string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"games/"+game, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", agent)
	resp, err := WithKey(c, func() string { return key }).Do(req)
	if err != nil {
		return fault.Unavailable("no se pudo preguntar a %s", name)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case rejected(resp.StatusCode):
		return fault.Invalid("key", "%s no acepta esa clave; cópiala entera de console.curseforge.com", name)
	}
	return fault.Unavailable("%s respondió %d", name, resp.StatusCode)
}

func rejected(code int) bool { return code == http.StatusUnauthorized || code == http.StatusForbidden }

// ValidKey indica si un texto puede ser una clave.
func ValidKey(key string) bool {
	return len(key) >= 20 && len(key) <= MaxKey && !strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' })
}

// Source es CurseForge como tienda de contenido.
type Source struct {
	f   *feed.Client
	key func() string
}

// New crea la tienda. f debe usar un cliente de WithKey con la misma clave.
func New(f *feed.Client, key func() string) *Source { return &Source{f, key} }

// Info implementa content.Source.
func (s *Source) Info() content.Info {
	return content.Info{ID: ID, Name: name, NeedsKey: true, KeySet: s.key() != "", Kinds: []content.Kind{content.Plugin, content.Mod, content.Modpack}}
}

// Hosts implementa content.Source.
func (s *Source) Hosts() []string { return []string{"edge.forgecdn.net", "mediafilez.forgecdn.net"} }

// IconHosts implementa content.Illustrated.
func (s *Source) IconHosts() []string { return []string{"media.forgecdn.net"} }

type mod struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Slug    string `json:"slug"`
	Summary string `json:"summary"`
	Links   struct {
		Website string `json:"websiteUrl"`
	} `json:"links"`
	Logo struct {
		Thumbnail string `json:"thumbnailUrl"`
	} `json:"logo"`
	Downloads float64 `json:"downloadCount"`
	ClassID   int     `json:"classId"`
	Authors   []struct {
		Name string `json:"name"`
	} `json:"authors"`
	LatestFiles []modFile `json:"latestFiles"`
	Indexes     []struct {
		GameVersion string `json:"gameVersion"`
		ModLoader   *int   `json:"modLoader"`
	} `json:"latestFilesIndexes"`
	// AllowDistribution es null si el autor no ha dicho nada, que vale por sí.
	AllowDistribution *bool `json:"allowModDistribution"`
}

type modFile struct {
	ID          int       `json:"id"`
	ModID       int       `json:"modId"`
	Available   bool      `json:"isAvailable"`
	DisplayName string    `json:"displayName"`
	FileName    string    `json:"fileName"`
	ReleaseType int       `json:"releaseType"`
	Date        time.Time `json:"fileDate"`
	Length      int64     `json:"fileLength"`
	URL         string    `json:"downloadUrl"`
	Hashes      []struct {
		Value string `json:"value"`
		Algo  int    `json:"algo"`
	} `json:"hashes"`
	// GameVersions mezcla versiones de Minecraft, cargadores y «Client»/«Server».
	GameVersions []string `json:"gameVersions"`
	Dependencies []struct {
		ModID    int `json:"modId"`
		Relation int `json:"relationType"`
	} `json:"dependencies"`
	ServerPack   bool `json:"isServerPack"`
	ServerPackID int  `json:"serverPackFileId"`
}

type page[T any] struct {
	Data       T `json:"data"`
	Pagination struct {
		Total int `json:"totalCount"`
	} `json:"pagination"`
}

func loaderName(id int) string {
	for name, n := range loaders {
		if n == id {
			return name
		}
	}
	return ""
}

func add(list []string, x string) []string {
	if x == "" || slices.Contains(list, x) {
		return list
	}
	return append(list, x)
}

func (m mod) kind() content.Kind {
	for kind, class := range classes {
		if class == m.ClassID {
			return kind
		}
	}
	return ""
}

func (m mod) view() content.Project {
	p := content.Project{
		ID: strconv.Itoa(m.ID), Slug: m.Slug, Name: m.Name, Summary: m.Summary, Downloads: int64(m.Downloads), Kind: m.kind(),
		Loaders: []string{}, MCVersions: []string{}, Icon: m.Logo.Thumbnail,
	}
	if u, err := url.Parse(m.Links.Website); err == nil && u.Scheme == "https" && strings.HasSuffix("."+u.Host, ".curseforge.com") {
		p.URL = u.String()
	}
	if len(m.Authors) > 0 {
		p.Author = m.Authors[0].Name
	}
	if p.Kind == content.Plugin {
		p.Loaders = []string{"bukkit"}
	}
	for _, x := range m.Indexes {
		if versions.IsRelease(x.GameVersion) {
			p.MCVersions = add(p.MCVersions, x.GameVersion)
		}
		if x.ModLoader != nil {
			p.Loaders = add(p.Loaders, loaderName(*x.ModLoader))
		}
	}
	slices.SortFunc(p.MCVersions, versions.Compare)
	return p
}

// view describe un archivo de m.
func (f modFile) view(m mod) content.Version {
	v := content.Version{
		ID: strconv.Itoa(f.ID), ProjectID: strconv.Itoa(f.ModID), Number: f.DisplayName, Published: f.Date,
		Channel: map[int]content.Channel{1: content.Release, 2: content.Beta}[f.ReleaseType], Loaders: []string{}, MCVersions: []string{},
	}
	if v.Channel == "" {
		v.Channel = content.Alpha
	}
	if m.kind() == content.Plugin {
		v.Loaders = []string{"bukkit"}
	}
	client, server := false, false
	for _, x := range f.GameVersions {
		switch lower := strings.ToLower(x); {
		case versions.IsRelease(x):
			v.MCVersions = add(v.MCVersions, x)
		case lower == "client":
			client = true
		case lower == "server":
			server = true
		case loaders[lower] != 0:
			v.Loaders = add(v.Loaders, lower)
		}
	}
	if m.kind() == content.Mod && len(v.Loaders) == 0 {
		v.Loaders = []string{versions.Forge} // los antiguos no lo dicen: solo había uno
	}
	switch {
	case client && server:
		v.Side = content.Side{Client: content.SupportOptional, Server: content.SupportOptional}
	case client:
		v.Side = content.Side{Client: content.SupportRequired, Server: content.SupportUnsupported}
	case server:
		v.Side = content.Side{Client: content.SupportUnsupported, Server: content.SupportRequired}
	}
	if f.ServerPackID > 0 && !f.ServerPack {
		v.ServerPack = strconv.Itoa(f.ServerPackID)
	}
	slices.SortFunc(v.MCVersions, versions.Compare)
	v.File = content.File{Name: f.FileName, URL: f.URL, Size: f.Length}
	for _, h := range f.Hashes {
		if h.Algo == 1 {
			v.File.Algorithm, v.File.Sum = "sha1", strings.ToLower(h.Value)
		}
	}
	if f.URL == "" || v.File.Sum == "" || m.AllowDistribution != nil && !*m.AllowDistribution {
		v.File.URL = ""
		v.Manual = "https://www.curseforge.com/projects/" + v.ProjectID
		if p := m.view(); p.URL != "" {
			v.Manual = p.URL + "/files/" + v.ID
		}
	}
	for _, d := range f.Dependencies {
		// 1 y 6 van dentro del propio archivo; 4 es una herramienta.
		if kind := (map[int]content.DepKind{2: content.Optional, 3: content.Required, 5: content.Incompatible})[d.Relation]; kind != "" {
			v.Dependencies = append(v.Dependencies, content.Dependency{ID: strconv.Itoa(d.ModID), Kind: kind})
		}
	}
	return v
}

func ask[T any](ctx context.Context, s *Source, path string, q url.Values, body any, ttl time.Duration) (page[T], feed.Origin, error) {
	if s.key() == "" {
		return page[T]{}, feed.Origin{}, content.KeyMissing(name)
	}
	r := feed.Request{URL: api + path, TTL: ttl}
	if len(q) > 0 {
		r.URL += "?" + q.Encode()
	}
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return page[T]{}, feed.Origin{}, err
		}
		r.Body = bytes.TrimSpace(data)
	}
	var code int
	out, o, err := feed.JSON[page[T]](context.WithValue(ctx, status{}, &code), s.f, r)
	switch {
	case errors.Is(err, feed.ErrMissing):
		err = fault.NotFound("eso no existe en %s", name)
	case err != nil && rejected(code):
		err = fault.Conflict("%s rechazó la clave guardada; la cuenta dueña del equipo puede cambiarla en Ajustes", name)
	}
	return out, o, err
}

func number(id string) (int, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 {
		return 0, fault.NotFound("eso no existe en %s", name)
	}
	return n, nil
}

// Search implementa content.Source.
func (s *Source) Search(ctx context.Context, q content.Query) (content.Results, error) {
	params := url.Values{
		"gameId": {game}, "classId": {strconv.Itoa(classes[q.Kind])}, "searchFilter": {q.Text}, "sortField": {"2"}, "sortOrder": {"desc"},
		"pageSize": {strconv.Itoa(content.PageSize)}, "index": {strconv.Itoa((max(q.Page, 1) - 1) * content.PageSize)},
	}
	if q.MCVersion != "" {
		params.Set("gameVersion", q.MCVersion)
		if len(q.Loaders) > 0 && loaders[q.Loaders[0]] != 0 {
			params.Set("modLoaderType", strconv.Itoa(loaders[q.Loaders[0]])) // solo se admite junto a la versión
		}
	}
	found, o, err := ask[[]mod](ctx, s, "mods/search", params, nil, searchTTL)
	if err != nil {
		return content.Results{}, err
	}
	out := content.Results{Hits: []content.Hit{}, Total: found.Pagination.Total, Offline: o.Offline}
	for _, m := range found.Data {
		h := content.Hit{Project: m.view()}
		if len(m.LatestFiles) > 0 {
			h.Latest = slices.MaxFunc(m.LatestFiles, func(a, b modFile) int { return a.Date.Compare(b.Date) }).view(m)
		}
		out.Hits = append(out.Hits, h)
	}
	return out, nil
}

func (s *Source) mods(ctx context.Context, ids []string) ([]mod, error) {
	var out []mod
	var numbers []int
	for _, id := range ids {
		if n, err := number(id); err == nil {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers) // así la consulta es siempre la misma y vale la guardada
	for group := range slices.Chunk(slices.Compact(numbers), batch) {
		found, _, err := ask[[]mod](ctx, s, "mods", nil, map[string]any{"modIds": group}, projectTTL)
		if err != nil {
			return nil, err
		}
		out = append(out, found.Data...)
	}
	return out, nil
}

// Projects implementa content.Source.
func (s *Source) Projects(ctx context.Context, ids []string) ([]content.Project, error) {
	list, err := s.mods(ctx, ids)
	var out []content.Project
	for _, m := range list {
		out = append(out, m.view())
	}
	return out, err
}

func (s *Source) mod(ctx context.Context, id string) (mod, error) {
	list, err := s.mods(ctx, []string{id})
	if err != nil {
		return mod{}, err
	}
	if len(list) == 0 {
		return mod{}, fault.NotFound("eso no existe en %s", name)
	}
	return list[0], nil
}

// Versions implementa content.Source.
func (s *Source) Versions(ctx context.Context, id string, t content.Target) ([]content.Version, error) {
	m, err := s.mod(ctx, id)
	if err != nil {
		return nil, err
	}
	params := url.Values{"pageSize": {strconv.Itoa(maxList)}}
	if t.Software != "" {
		params.Set("gameVersion", t.MCVersion)
	}
	found, _, err := ask[[]modFile](ctx, s, "mods/"+strconv.Itoa(m.ID)+"/files", params, nil, listTTL)
	if err != nil {
		return nil, err
	}
	out := []content.Version{}
	for _, f := range found.Data {
		if f.Available && !f.ServerPack {
			out = append(out, f.view(m))
		}
	}
	return out, nil
}

// Version implementa content.Source. La API pide también el proyecto.
func (s *Source) Version(ctx context.Context, projectID, id string) (content.Version, error) {
	n, err := number(id)
	if err != nil {
		return content.Version{}, err
	}
	m, err := s.mod(ctx, projectID)
	if err != nil {
		return content.Version{}, err
	}
	found, _, err := ask[modFile](ctx, s, "mods/"+strconv.Itoa(m.ID)+"/files/"+strconv.Itoa(n), nil, nil, projectTTL)
	return found.Data.view(m), err
}

// PackFile es un archivo de un modpack con el proyecto del que es.
type PackFile struct {
	Project content.Project
	Version content.Version
}

// Files busca los archivos de un modpack. Los que ya no existan no vienen.
func (s *Source) Files(ctx context.Context, ids []int) ([]PackFile, error) {
	var list []modFile
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	for group := range slices.Chunk(ids, batch) {
		found, _, err := ask[[]modFile](ctx, s, "mods/files", nil, map[string]any{"fileIds": group}, projectTTL)
		if err != nil {
			return nil, err
		}
		list = append(list, found.Data...)
	}
	var owners []string
	for _, f := range list {
		owners = append(owners, strconv.Itoa(f.ModID))
	}
	mods, err := s.mods(ctx, owners)
	if err != nil {
		return nil, err
	}
	var out []PackFile
	for _, f := range list {
		i := slices.IndexFunc(mods, func(m mod) bool { return m.ID == f.ModID })
		if i >= 0 {
			out = append(out, PackFile{mods[i].view(), f.view(mods[i])})
		}
	}
	return out, nil
}
