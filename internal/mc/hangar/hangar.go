// Package hangar consulta Hangar, la tienda de plugins de PaperMC (https://hangar.papermc.io/api-docs).
// No pide clave. Solo tiene plugins para Paper, Velocity y Waterfall; aquí interesan los primeros.
package hangar

import (
	"cmp"
	"context"
	"errors"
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
	ID   = "hangar"
	name = "Hangar"
	host = "hangarcdn.papermc.io"

	api      = "https://hangar.papermc.io/api/v1/"
	platform = "PAPER"
	// foliaTag marca los plugins preparados para Folia.
	foliaTag = "SUPPORTS_FOLIA"

	searchTTL  = 5 * time.Minute
	projectTTL = 30 * time.Minute
	listTTL    = 10 * time.Minute
	// maxList es lo más que devuelve de una vez.
	maxList = 25
)

// Source es Hangar como tienda de contenido.
type Source struct{ f *feed.Client }

// New crea la tienda.
func New(f *feed.Client) *Source { return &Source{f} }

// Info implementa content.Source.
func (s *Source) Info() content.Info {
	return content.Info{ID: ID, Name: name, Kinds: []content.Kind{content.Plugin}}
}

// Hosts implementa content.Source.
func (s *Source) Hosts() []string { return []string{host} }

// IconHosts implementa content.Illustrated.
func (s *Source) IconHosts() []string { return []string{host} }

type project struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Namespace struct {
		Owner string `json:"owner"`
		Slug  string `json:"slug"`
	} `json:"namespace"`
	Stats struct {
		Downloads int64 `json:"downloads"`
	} `json:"stats"`
	Description string `json:"description"`
	Avatar      string `json:"avatarUrl"`
	Settings    struct {
		Tags []string `json:"tags"`
	} `json:"settings"`
	Platforms map[string][]string `json:"supportedPlatforms"`
}

type version struct {
	ID        int       `json:"id"`
	ProjectID int       `json:"projectId"`
	Name      string    `json:"name"`
	Created   time.Time `json:"createdAt"`
	Channel   struct {
		Name  string   `json:"name"`
		Flags []string `json:"flags"`
	} `json:"channel"`
	Downloads map[string]struct {
		File *struct {
			Name   string `json:"name"`
			Size   int64  `json:"sizeBytes"`
			SHA256 string `json:"sha256Hash"`
		} `json:"fileInfo"`
		External string `json:"externalUrl"`
		URL      string `json:"downloadUrl"`
	} `json:"downloads"`
	Dependencies map[string][]struct {
		Name      string `json:"name"`
		ProjectID int    `json:"projectId"`
		Required  bool   `json:"required"`
	} `json:"pluginDependencies"`
	Platforms map[string][]string `json:"platformDependencies"`
}

type page[T any] struct {
	Pagination struct {
		Count int `json:"count"`
	} `json:"pagination"`
	Result []T `json:"result"`
}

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

func (p project) loaders() []string {
	if slices.Contains(p.Settings.Tags, foliaTag) {
		return []string{"paper", "folia"}
	}
	return []string{"paper"}
}

func (p project) view() content.Project {
	return content.Project{
		ID: strconv.Itoa(p.ID), Slug: p.Namespace.Slug, Name: p.Name, Summary: p.Description, Author: p.Namespace.Owner,
		URL:       "https://hangar.papermc.io/" + url.PathEscape(p.Namespace.Owner) + "/" + url.PathEscape(p.Namespace.Slug),
		Downloads: p.Stats.Downloads, Kind: content.Plugin, Loaders: p.loaders(), MCVersions: releases(p.Platforms[platform]),
		Side: content.Side{Client: content.SupportUnsupported, Server: content.SupportRequired}, Icon: p.Avatar,
	}
}

// channel interpreta los canales, que cada autor nombra a su gusto.
func (v version) channel() content.Channel {
	label := strings.ToLower(v.Channel.Name)
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(label, w) })
	}
	switch {
	case has("alpha", "nightly"):
		return content.Alpha
	case has("beta", "snapshot", "dev", "pre", "canary", "experimental", "test") || slices.Contains(v.Channel.Flags, "UNSTABLE"):
		return content.Beta
	}
	return content.Release
}

func (v version) view(loaders []string) content.Version {
	d := v.Downloads[platform]
	out := content.Version{
		ID: strconv.Itoa(v.ID), ProjectID: strconv.Itoa(v.ProjectID), Number: v.Name, Channel: v.channel(), Published: v.Created,
		Loaders: loaders, MCVersions: releases(v.Platforms[platform]),
	}
	if d.File != nil {
		out.File = content.File{Name: d.File.Name, URL: d.URL, Algorithm: "sha256", Sum: d.File.SHA256, Size: d.File.Size}
	} else {
		out.Manual = "su página en Hangar" // alojado fuera, sin huella
		if u, err := url.Parse(d.External); err == nil && u.Scheme == "https" && u.Host != "" && len(d.External) < 300 {
			out.Manual = u.String()
		}
	}
	for _, x := range v.Dependencies[platform] {
		dep := content.Dependency{Name: x.Name, Kind: content.Optional}
		if x.Required {
			dep.Kind = content.Required
		}
		if x.ProjectID > 0 { // sin él, el plugin no está en Hangar
			dep.ID = strconv.Itoa(x.ProjectID)
		}
		out.Dependencies = append(out.Dependencies, dep)
	}
	return out
}

func ask[T any](ctx context.Context, s *Source, path string, q url.Values, ttl time.Duration) (T, feed.Origin, error) {
	address := api + path
	if len(q) > 0 {
		address += "?" + q.Encode()
	}
	return feed.JSON[T](ctx, s.f, feed.Request{URL: address, TTL: ttl})
}

var errMissing = fault.NotFound("eso no existe en %s", name)

// Search implementa content.Source.
func (s *Source) Search(ctx context.Context, q content.Query) (content.Results, error) {
	params := url.Values{"platform": {platform}, "limit": {strconv.Itoa(content.PageSize)}, "offset": {strconv.Itoa((max(q.Page, 1) - 1) * content.PageSize)}}
	if q.Text == "" {
		params.Set("sort", "-downloads")
	} else {
		params.Set("query", q.Text)
	}
	if q.MCVersion != "" {
		params.Set("version", q.MCVersion)
	}
	if len(q.Loaders) > 0 && q.Loaders[0] == versions.Folia {
		params.Set("tag", foliaTag)
	}
	found, o, err := ask[page[project]](ctx, s, "projects", params, searchTTL)
	if err != nil {
		return content.Results{}, err
	}
	out := content.Results{Hits: []content.Hit{}, Total: found.Pagination.Count, Offline: o.Offline}
	for _, p := range found.Result {
		out.Hits = append(out.Hits, content.Hit{Project: p.view()})
	}
	return out, nil
}

func (s *Source) project(ctx context.Context, id string) (project, error) {
	if !content.ValidID(id) {
		return project{}, errMissing
	}
	p, _, err := ask[project](ctx, s, "projects/"+url.PathEscape(id), nil, projectTTL)
	if errors.Is(err, feed.ErrMissing) || err == nil && p.ID == 0 {
		return project{}, errMissing
	}
	return p, err
}

// Projects implementa content.Source. Hangar no deja pedir varias a la vez.
func (s *Source) Projects(ctx context.Context, ids []string) ([]content.Project, error) {
	found := make([]*content.Project, len(ids))
	err := content.Each(ctx, len(ids), func(ctx context.Context, i int) error {
		p, err := s.project(ctx, ids[i])
		if fault.Is(err, fault.KindNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		view := p.view()
		found[i] = &view
		return nil
	})
	var out []content.Project
	for _, p := range found {
		if p != nil {
			out = append(out, *p)
		}
	}
	return out, err
}

// Versions implementa content.Source. Devuelve las más nuevas.
func (s *Source) Versions(ctx context.Context, id string, t content.Target) ([]content.Version, error) {
	p, err := s.project(ctx, id)
	if err != nil {
		return nil, err
	}
	params := url.Values{"platform": {platform}, "limit": {strconv.Itoa(maxList)}}
	if t.Software != "" {
		if !t.Accepts(p.loaders()) {
			return nil, nil
		}
		params.Set("platformVersion", t.MCVersion)
	}
	path := "projects/" + strconv.Itoa(p.ID) + "/versions"
	found, _, err := ask[page[version]](ctx, s, path, params, listTTL)
	if err != nil {
		return nil, err
	}
	list := found.Result
	stable := func(v version) bool { return v.channel() == content.Release }
	if found.Pagination.Count > len(list) && !slices.ContainsFunc(list, stable) {
		// Muchas compilaciones de prueba seguidas tapan la última estable.
		params.Set("channel", "Release")
		if more, _, err := ask[page[version]](ctx, s, path, params, listTTL); err == nil {
			list = append(slices.Clone(list), more.Result...)
		}
	}
	out := []content.Version{}
	for _, v := range list {
		v.ProjectID = cmp.Or(v.ProjectID, p.ID)
		out = append(out, v.view(p.loaders()))
	}
	return out, nil
}

// Version implementa content.Source.
func (s *Source) Version(ctx context.Context, _, id string) (content.Version, error) {
	if !content.ValidID(id) {
		return content.Version{}, errMissing
	}
	v, _, err := ask[version](ctx, s, "versions/"+url.PathEscape(id), nil, listTTL)
	if errors.Is(err, feed.ErrMissing) || err == nil && v.ID == 0 {
		return content.Version{}, errMissing
	}
	if err != nil {
		return content.Version{}, err
	}
	p, err := s.project(ctx, strconv.Itoa(v.ProjectID))
	return v.view(p.loaders()), err
}
