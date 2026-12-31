// Package modrinth consulta la API pública de Modrinth (https://docs.modrinth.com/api). No pide
// clave, pero sí un User-Agent propio y no pasar de 300 peticiones por minuto.
package modrinth

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/versions"
)

const (
	// ID identifica la tienda.
	ID   = "modrinth"
	name = "Modrinth"
	// Host es de donde salen todas sus descargas.
	Host = "cdn.modrinth.com"

	api = "https://api.modrinth.com/v2/"

	searchTTL  = 5 * time.Minute
	projectTTL = 30 * time.Minute
	listTTL    = 10 * time.Minute
	// Una versión publicada no cambia.
	versionTTL = 24 * time.Hour
	// batch es cuántos elementos se piden de una vez.
	batch = 100
)

// Source es Modrinth como tienda de contenido.
type Source struct{ f *feed.Client }

// New crea la tienda. f debe usar un cliente de Limit.
func New(f *feed.Client) *Source { return &Source{f} }

// Info implementa content.Source.
func (s *Source) Info() content.Info {
	return content.Info{ID: ID, Name: name, Kinds: []content.Kind{content.Plugin, content.Mod, content.Modpack}}
}

// Hosts implementa content.Source.
func (s *Source) Hosts() []string { return []string{Host} }

// IconHosts implementa content.Illustrated.
func (s *Source) IconHosts() []string { return []string{Host} }

// loaderTags son las etiquetas de la tienda que son cargadores: en las búsquedas vienen mezcladas
// con los temas.
var loaderTags = []string{
	"paper", "purpur", "spigot", "bukkit", "folia", "fabric", "quilt", "forge", "neoforge", "velocity", "bungeecord", "waterfall", "sponge",
	"datapack", "geyser",
}

type project struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Type        string   `json:"project_type"`
	Downloads   int64    `json:"downloads"`
	Loaders     []string `json:"loaders"`
	GameVers    []string `json:"game_versions"`
	Client      string   `json:"client_side"`
	Server      string   `json:"server_side"`
	Environment []string `json:"environment"`
	Icon        string   `json:"icon_url"`
}

type hit struct {
	project
	ProjectID  string   `json:"project_id"`
	Author     string   `json:"author"`
	Categories []string `json:"categories"`
	Versions   []string `json:"versions"`
	Latest     string   `json:"latest_version"`
}

type file struct {
	Hashes struct {
		SHA512 string `json:"sha512"`
	} `json:"hashes"`
	URL     string `json:"url"`
	Name    string `json:"filename"`
	Primary bool   `json:"primary"`
	Size    int64  `json:"size"`
}

type version struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	Number       string    `json:"version_number"`
	Type         string    `json:"version_type"`
	Published    time.Time `json:"date_published"`
	Loaders      []string  `json:"loaders"`
	GameVers     []string  `json:"game_versions"`
	Environment  string    `json:"environment"`
	Files        []file    `json:"files"`
	Dependencies []struct {
		VersionID string `json:"version_id"`
		ProjectID string `json:"project_id"`
		FileName  string `json:"file_name"`
		Type      string `json:"dependency_type"`
	} `json:"dependencies"`
}

func support(s string) content.Support {
	switch x := content.Support(s); x {
	case content.SupportRequired, content.SupportOptional, content.SupportUnsupported:
		return x
	}
	return ""
}

// side traduce el campo environment, más preciso que client_side y server_side: distingue lo que
// solo funciona en un mundo de un jugador. Vacío si no lo aclara.
func side(environment string) content.Side {
	const required, optional, unsupported = content.SupportRequired, content.SupportOptional, content.SupportUnsupported
	switch environment {
	case "client_only", "singleplayer_only":
		return content.Side{Client: required, Server: unsupported}
	case "client_only_server_optional":
		return content.Side{Client: required, Server: optional}
	case "client_and_server":
		return content.Side{Client: required, Server: required}
	case "client_or_server", "client_or_server_prefers_both":
		return content.Side{Client: optional, Server: optional}
	case "server_only", "dedicated_server_only":
		return content.Side{Client: unsupported, Server: required}
	case "server_only_client_optional":
		return content.Side{Client: optional, Server: required}
	}
	return content.Side{}
}

func kindOf(t string, loaders []string) content.Kind {
	switch {
	case t == "modpack":
		return content.Modpack
	case t == "plugin" || slices.Contains(loaders, "paper") || slices.Contains(loaders, "spigot") || slices.Contains(loaders, "bukkit"):
		if !slices.Contains(loaders, "fabric") && !slices.Contains(loaders, "forge") && !slices.Contains(loaders, "neoforge") {
			return content.Plugin
		}
	}
	return content.Mod
}

func (p project) view() content.Project {
	s := content.Side{Client: support(p.Client), Server: support(p.Server)}
	if len(p.Environment) == 1 {
		if exact := side(p.Environment[0]); exact.Server != "" {
			s = exact
		}
	}
	return content.Project{
		ID: p.ID, Slug: p.Slug, Name: p.Title, Summary: p.Description, URL: "https://modrinth.com/project/" + url.PathEscape(p.ID),
		Downloads: p.Downloads, Kind: kindOf(p.Type, p.Loaders), Loaders: append([]string{}, p.Loaders...),
		MCVersions: releases(p.GameVers), Side: s, Icon: p.Icon,
	}
}

// releases quita las versiones de prueba de Minecraft y ordena de vieja a nueva.
func releases(list []string) []string {
	out := []string{}
	for _, v := range list {
		if versions.IsRelease(v) {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, versions.Compare)
	return out
}

func (v version) view() content.Version {
	out := content.Version{
		ID: v.ID, ProjectID: v.ProjectID, Number: v.Number, Channel: content.Channel(v.Type), Published: v.Published,
		Loaders: append([]string{}, v.Loaders...), MCVersions: releases(v.GameVers), Side: side(v.Environment),
	}
	if len(v.Files) > 0 {
		f := v.Files[max(0, slices.IndexFunc(v.Files, func(f file) bool { return f.Primary }))]
		out.File = content.File{Name: f.Name, URL: f.URL, Algorithm: "sha512", Sum: f.Hashes.SHA512, Size: f.Size}
	}
	for _, d := range v.Dependencies {
		kind := content.DepKind(d.Type)
		if kind != content.Required && kind != content.Optional && kind != content.Incompatible {
			out.Embedded++ // ya va dentro
			continue
		}
		out.Dependencies = append(out.Dependencies, content.Dependency{ID: d.ProjectID, VersionID: d.VersionID, Name: d.FileName, Kind: kind})
	}
	return out
}

// quoted escribe una lista como la piden sus parámetros: ["a","b"].
func quoted(list []string) string {
	data, err := json.Marshal(list)
	if err != nil {
		return "[]" // una lista de textos siempre se puede escribir
	}
	return string(data)
}

func ask[T any](ctx context.Context, s *Source, path string, q url.Values, ttl time.Duration) (T, feed.Origin, error) {
	address := api + path
	if len(q) > 0 {
		address += "?" + q.Encode()
	}
	out, o, err := feed.JSON[T](ctx, s.f, feed.Request{URL: address, TTL: ttl})
	if errors.Is(err, feed.ErrMissing) {
		err = fault.NotFound("eso no existe en %s", name)
	}
	return out, o, err
}

func post[T any](ctx context.Context, s *Source, path string, body any, ttl time.Duration) (T, error) {
	data, err := json.Marshal(body)
	if err != nil {
		var zero T
		return zero, err
	}
	out, _, err := feed.JSON[T](ctx, s.f, feed.Request{URL: api + path, Body: data, TTL: ttl})
	return out, err
}

// Search implementa content.Source.
func (s *Source) Search(ctx context.Context, q content.Query) (content.Results, error) {
	facets := [][]string{{"project_type:" + string(q.Kind)}}
	if len(q.Loaders) > 0 {
		var any []string
		for _, l := range q.Loaders {
			any = append(any, "categories:"+l)
		}
		facets = append(facets, any)
	}
	if q.MCVersion != "" {
		facets = append(facets, []string{"versions:" + q.MCVersion})
	}
	if q.Kind != content.Plugin { // solo lo que sirve en un servidor
		facets = append(facets, []string{"server_side:required", "server_side:optional"})
	}
	data, err := json.Marshal(facets)
	if err != nil {
		return content.Results{}, err
	}
	params := url.Values{"query": {q.Text}, "facets": {string(data)}, "limit": {strconv.Itoa(content.PageSize)},
		"offset": {strconv.Itoa((max(q.Page, 1) - 1) * content.PageSize)}, "index": {"relevance"}}
	if q.Text == "" {
		params.Set("index", "downloads")
	}
	found, o, err := ask[struct {
		Hits  []hit `json:"hits"`
		Total int   `json:"total_hits"`
	}](ctx, s, "search", params, searchTTL)
	if err != nil {
		return content.Results{}, err
	}
	out := content.Results{Hits: []content.Hit{}, Total: found.Total, Offline: o.Offline}
	var latest []string
	for _, h := range found.Hits {
		h.ID, h.GameVers = h.ProjectID, h.Versions
		h.Loaders = slices.DeleteFunc(h.Categories, func(c string) bool { return !slices.Contains(loaderTags, c) })
		p := h.view()
		p.Author = h.Author
		if q.Kind == content.Plugin {
			p.Kind = content.Plugin // muchos proyectos son a la vez plugin y mod
		} else if q.Kind == content.Mod {
			p.Kind = content.Mod
		}
		out.Hits = append(out.Hits, content.Hit{Project: p, Latest: content.Version{ID: h.Latest}})
		latest = append(latest, h.Latest)
	}
	s.addLatest(ctx, out.Hits, latest)
	return out, nil
}

// addLatest completa cada resultado con su última versión. Si falla, la búsqueda vale igual.
func (s *Source) addLatest(ctx context.Context, hits []content.Hit, ids []string) {
	ids = slices.DeleteFunc(ids, func(id string) bool { return !content.ValidID(id) })
	if len(ids) == 0 {
		return
	}
	list, _, err := ask[[]version](ctx, s, "versions", url.Values{"ids": {quoted(ids)}}, listTTL)
	if err != nil {
		return
	}
	names := map[string]string{}
	var needed []string
	for _, v := range list {
		for _, d := range v.Dependencies {
			if d.ProjectID != "" && len(v.Dependencies) <= content.PageSize && !slices.Contains(needed, d.ProjectID) {
				needed = append(needed, d.ProjectID)
			}
		}
	}
	slices.Sort(needed)
	if found, err := s.Projects(ctx, needed); err == nil {
		for _, p := range found {
			names[p.ID] = p.Name
		}
	}
	for i := range hits {
		n := slices.IndexFunc(list, func(v version) bool { return v.ID == hits[i].Latest.ID })
		if n < 0 {
			continue
		}
		hits[i].Latest = list[n].view()
		for d := range hits[i].Latest.Dependencies {
			dep := &hits[i].Latest.Dependencies[d]
			dep.Name = cmp.Or(names[dep.ID], dep.Name, dep.ID)
		}
	}
}

// Projects implementa content.Source.
func (s *Source) Projects(ctx context.Context, ids []string) ([]content.Project, error) {
	var out []content.Project
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !content.ValidID(id) })
	for group := range slices.Chunk(ids, batch) {
		list, _, err := ask[[]project](ctx, s, "projects", url.Values{"ids": {quoted(group)}}, projectTTL)
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			out = append(out, p.view())
		}
	}
	return out, nil
}

func views(list []version) []content.Version {
	out := []content.Version{}
	for _, v := range list {
		out = append(out, v.view())
	}
	return out
}

// Versions implementa content.Source.
func (s *Source) Versions(ctx context.Context, id string, t content.Target) ([]content.Version, error) {
	if !content.ValidID(id) {
		return nil, fault.NotFound("eso no existe en %s", name)
	}
	q := url.Values{"include_changelog": {"false"}} // pesa diez veces más que el resto
	if t.Software != "" {
		q.Set("loaders", quoted(t.Loaders))
		q.Set("game_versions", quoted([]string{t.MCVersion}))
	}
	list, _, err := ask[[]version](ctx, s, "project/"+url.PathEscape(id)+"/version", q, listTTL)
	return views(list), err
}

// Version implementa content.Source.
func (s *Source) Version(ctx context.Context, _, id string) (content.Version, error) {
	if !content.ValidID(id) {
		return content.Version{}, fault.NotFound("eso no existe en %s", name)
	}
	v, _, err := ask[version](ctx, s, "version/"+url.PathEscape(id), nil, versionTTL)
	return v.view(), err
}

// VersionsByID implementa content.Bulk.
func (s *Source) VersionsByID(ctx context.Context, ids []string) ([]content.Version, error) {
	var out []content.Version
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !content.ValidID(id) })
	slices.Sort(ids) // así la consulta es siempre la misma y vale la guardada
	for group := range slices.Chunk(ids, batch) {
		list, _, err := ask[[]version](ctx, s, "versions", url.Values{"ids": {quoted(group)}}, versionTTL)
		if err != nil {
			return nil, err
		}
		out = append(out, views(list)...)
	}
	return out, nil
}

// Latest implementa content.Updater.
func (s *Source) Latest(ctx context.Context, sums []string, t content.Target, channels []content.Channel) (map[string]content.Version, error) {
	return s.byHash(ctx, "version_files/update", sums, listTTL, map[string]any{
		"loaders": t.Loaders, "game_versions": []string{t.MCVersion}, "version_types": channels,
	})
}

// Identify implementa content.Identifier.
func (s *Source) Identify(ctx context.Context, sums []string) (map[string]content.Version, error) {
	return s.byHash(ctx, "version_files", sums, versionTTL, map[string]any{})
}

// sha1Length es lo que mide una huella SHA-1 escrita en hexadecimal.
const sha1Length = 40

func (s *Source) byHash(ctx context.Context, path string, sums []string, ttl time.Duration, body map[string]any) (map[string]content.Version, error) {
	out := map[string]content.Version{}
	sums = slices.Sorted(slices.Values(sums)) // así la consulta es siempre la misma y vale la guardada
	for group := range slices.Chunk(sums, batch) {
		body["hashes"], body["algorithm"] = group, "sha512"
		if len(group[0]) == sha1Length {
			body["algorithm"] = "sha1"
		}
		found, err := post[map[string]version](ctx, s, path, body, ttl)
		if err != nil {
			return nil, err
		}
		for sum, v := range found {
			out[sum] = v.view()
		}
	}
	return out, nil
}
