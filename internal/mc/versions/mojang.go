package versions

import (
	"context"
	"slices"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/feed"
)

const manifestURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"

var mojangMetaHosts = []string{"piston-meta.mojang.com", "launchermeta.mojang.com"}

type manifest struct {
	Versions []manifestEntry `json:"versions"`
}

type manifestEntry struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	URL         string    `json:"url"`
	SHA1        string    `json:"sha1"`
	ReleaseTime time.Time `json:"releaseTime"`
}

type download struct {
	SHA1 string `json:"sha1"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
}

type mojangVersion struct {
	Downloads struct {
		Client *download `json:"client"`
		Server *struct {
			SHA1 string `json:"sha1"`
			Size int64  `json:"size"`
			URL  string `json:"url"`
		} `json:"server"`
	} `json:"downloads"`
	AssetIndex  *download `json:"assetIndex"`
	JavaVersion struct {
		MajorVersion int `json:"majorVersion"`
	} `json:"javaVersion"`
}

// Configuraciones de registro que publicó Mojang contra Log4Shell (CVE-2021-44228). Su
// dirección lleva la huella. Desde 1.18.1 el servidor ya viene arreglado, y 1.17 se protege con
// una opción de arranque (ver internal/mc/server).
// https://www.minecraft.net/en-us/article/important-message--security-vulnerability-java-edition
var logConfigs = []struct {
	from, to string
	sha1     string
	name     string
}{
	{"1.7", "1.11.2", "4bb89a97a66f350bc9f73b3ca8509632682aea2e", "log4j2_17-111.xml"},
	{"1.12", "1.16.5", "02937d122c86ce73319ef9975b58896fc1b491d1", "log4j2_112-116.xml"},
}

func logConfig(mc string) *File {
	for _, c := range logConfigs {
		if Compare(mc, c.from) >= 0 && Compare(mc, c.to) <= 0 {
			return &File{URL: "https://launcher.mojang.com/v1/objects/" + c.sha1 + "/" + c.name, Algorithm: SHA1, Sum: c.sha1}
		}
	}
	return nil
}

func (s *Service) manifest(ctx context.Context) (manifest, feed.Origin, error) {
	return feed.JSON[manifest](ctx, s.f, feed.Request{URL: manifestURL, TTL: listTTL, AllowedHosts: mojangMetaHosts})
}

func (s *Service) listVanilla(ctx context.Context) ([]candidate, feed.Origin, error) {
	m, o, err := s.manifest(ctx)
	var out []candidate
	for _, v := range m.Versions {
		if v.Type == "release" {
			out = append(out, candidate{v.ID, true})
		}
	}
	return out, o, err
}

// version lee la ficha oficial de una versión.
func (s *Service) version(ctx context.Context, mc string) (mojangVersion, error) {
	m, _, err := s.manifest(ctx)
	if err != nil {
		return mojangVersion{}, err
	}
	i := slices.IndexFunc(m.Versions, func(v manifestEntry) bool { return v.ID == mc })
	if i < 0 {
		return mojangVersion{}, feed.ErrMissing
	}
	entry := m.Versions[i]
	if !isHex(entry.SHA1, sumLength[SHA1]) {
		return mojangVersion{}, fault.Unavailable("la respuesta de Mojang no trae la huella de la versión %s", mc)
	}
	v, _, err := feed.JSON[mojangVersion](ctx, s.f, feed.Request{URL: entry.URL, TTL: fixedTTL, SHA1: entry.SHA1, AllowedHosts: mojangMetaHosts})
	return v, err
}

// Client es el client.jar oficial de la última versión publicada, y cuál es.
func (s *Service) Client(ctx context.Context) (File, string, error) {
	m, _, err := s.manifest(ctx)
	if err != nil {
		return File{}, "", err
	}
	i := slices.IndexFunc(m.Versions, func(v manifestEntry) bool { return v.Type == "release" })
	if i < 0 {
		return File{}, "", feed.ErrMissing
	}
	v, err := s.version(ctx, m.Versions[i].ID)
	if err != nil {
		return File{}, "", err
	}
	c := v.Downloads.Client
	if c == nil {
		return File{}, "", feed.ErrMissing
	}
	f := File{URL: c.URL, Algorithm: SHA1, Sum: c.SHA1, Size: c.Size}
	if !trusted(f) {
		return File{}, "", feed.ErrMissing
	}
	return f, m.Versions[i].ID, nil
}

// LangFiles son el client.jar oficial de una versión y el índice de sus demás archivos (los idiomas).
func (s *Service) LangFiles(ctx context.Context, mc string) (client, index File, err error) {
	v, err := s.version(ctx, mc)
	if err != nil {
		return File{}, File{}, err
	}
	if v.Downloads.Client == nil || v.AssetIndex == nil {
		return File{}, File{}, feed.ErrMissing
	}
	file := func(d *download) File { return File{URL: d.URL, Algorithm: SHA1, Sum: d.SHA1, Size: d.Size} }
	client, index = file(v.Downloads.Client), file(v.AssetIndex)
	if !trusted(client) || !trusted(index) {
		return File{}, File{}, feed.ErrMissing
	}
	return client, index, nil
}

func (s *Service) resolveVanilla(ctx context.Context, mc string) (Release, error) {
	v, err := s.version(ctx, mc)
	if err != nil {
		return Release{}, err
	}
	server := v.Downloads.Server
	if server == nil {
		return Release{}, feed.ErrMissing
	}
	java := v.JavaVersion.MajorVersion
	if java == 0 {
		java = JavaFor(mc)
	}
	return Release{
		Build: mc, JavaMajor: java, LogConfig: logConfig(mc),
		File: File{URL: server.URL, Algorithm: SHA1, Sum: server.SHA1, Size: server.Size},
	}, nil
}
