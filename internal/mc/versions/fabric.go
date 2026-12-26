package versions

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/mc/feed"
)

const (
	fabricMeta  = "https://meta.fabricmc.net/v2/versions/"
	fabricMaven = "https://maven.fabricmc.net/net/fabricmc/"
	quiltMeta   = "https://meta.quiltmc.org/v3/versions/"
)

var errEmpty = errors.New("la respuesta no trae lo esperado")

// metaVersion es la forma común de las listas de Fabric y Quilt. Quilt no marca sus
// cargadores estables, pero publica la huella de cada archivo.
type metaVersion struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
	URL     string `json:"url"`
	Size    int64  `json:"file_size"`
	Hashes  struct {
		SHA256 string `json:"sha256"`
	} `json:"hashes"`
}

func (s *Service) meta(ctx context.Context, url string) ([]metaVersion, feed.Origin, error) {
	return feed.JSON[[]metaVersion](ctx, s.f, feed.Request{URL: url, TTL: listTTL})
}

func (s *Service) games(ctx context.Context, base string) ([]candidate, feed.Origin, error) {
	list, o, err := s.meta(ctx, base+"game")
	var out []candidate
	for _, v := range list {
		out = append(out, candidate{v.Version, v.Stable})
	}
	return out, o, err
}

func (s *Service) listFabric(ctx context.Context) ([]candidate, feed.Origin, error) {
	return s.games(ctx, fabricMeta)
}

func (s *Service) listQuilt(ctx context.Context) ([]candidate, feed.Origin, error) {
	return s.games(ctx, quiltMeta)
}

// loaderRelease une el servidor oficial con el cargador y el instalador elegidos.
func (s *Service) loaderRelease(ctx context.Context, base, mc string, loader, installer func([]metaVersion) int) (Release, metaVersion, error) {
	games, _, err := s.games(ctx, base)
	if err != nil {
		return Release{}, metaVersion{}, err
	}
	if err := mustBeStable(games, mc); err != nil {
		return Release{}, metaVersion{}, err
	}
	loaders, _, err := s.meta(ctx, base+"loader")
	if err != nil {
		return Release{}, metaVersion{}, err
	}
	installers, _, err := s.meta(ctx, base+"installer")
	if err != nil {
		return Release{}, metaVersion{}, err
	}
	l, i := loader(loaders), installer(installers)
	if l < 0 || i < 0 || !idPattern.MatchString(loaders[l].Version) {
		return Release{}, metaVersion{}, errUnstable
	}
	r, err := s.resolveVanilla(ctx, mc)
	if err != nil {
		return Release{}, metaVersion{}, err
	}
	official := r.File
	r.Vanilla, r.Build = &official, loaders[l].Version
	return r, installers[i], nil
}

// exactly elige la versión pedida, o la de fallback si no se pide ninguna.
func exactly(build string, fallback func([]metaVersion) int) func([]metaVersion) int {
	if build == "" {
		return fallback
	}
	return func(list []metaVersion) int {
		return slices.IndexFunc(list, func(v metaVersion) bool { return v.Version == build })
	}
}

func firstStable(list []metaVersion) int {
	return slices.IndexFunc(list, func(v metaVersion) bool { return v.Stable })
}

// newestRelease elige la versión más alta que no sea de prueba. Quilt no ordena sus listas.
func newestRelease(list []metaVersion) int {
	best := -1
	for i, v := range list {
		if !strings.ContainsAny(v.Version, "-+") && (best < 0 || Compare(v.Version, list[best].Version) > 0) {
			best = i
		}
	}
	return best
}

func (s *Service) resolveFabric(ctx context.Context, mc, build string) (Release, error) {
	r, installer, err := s.loaderRelease(ctx, fabricMeta, mc, exactly(build, firstStable), firstStable)
	if err != nil {
		return Release{}, err
	}
	if !strings.HasPrefix(installer.URL, fabricMaven) || !trustedURL(installer.URL) {
		return Release{}, errUntrusted
	}
	sum, err := s.mavenSum(ctx, installer.URL)
	r.File = File{URL: installer.URL, Algorithm: SHA256, Sum: sum}
	return r, err
}

func (s *Service) resolveQuilt(ctx context.Context, mc, build string) (Release, error) {
	r, installer, err := s.loaderRelease(ctx, quiltMeta, mc, exactly(build, newestRelease), newestRelease)
	r.File = File{URL: installer.URL, Algorithm: SHA256, Sum: installer.Hashes.SHA256, Size: installer.Size}
	return r, err
}

// mavenSum lee la huella que un repositorio Maven publica junto a cada archivo.
func (s *Service) mavenSum(ctx context.Context, rawURL string) (string, error) {
	if !trustedURL(rawURL) {
		return "", errUntrusted
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", errUntrusted
	}
	var sum string
	_, err = s.f.Get(ctx, feed.Request{URL: rawURL + ".sha256", TTL: fixedTTL, AllowedHosts: []string{u.Hostname()}}, func(body []byte) error {
		sum, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(string(body))), " ")
		if !isHex(sum, sumLength[SHA256]) {
			return errEmpty
		}
		return nil
	})
	return sum, err
}
