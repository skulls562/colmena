package versions

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"

	"github.com/skulls562/colmena/internal/mc/feed"
)

const (
	fillURL    = "https://fill.papermc.io/v3/projects/"
	fillGraph  = "https://fill.papermc.io/graphql"
	purpurURL  = "https://api.purpurmc.org/v2/purpur"
	paperAsset = "server:default"
)

// stableChannels son los canales que se instalan. Velocity llama RECOMMENDED al mejor.
var stableChannels = []string{"STABLE", "RECOMMENDED"}

// velocityJava es el Java de cada versión de Velocity, que lleva su propia numeración.
func velocityJava(version string) int {
	switch {
	case Compare(version, "4") >= 0:
		return 25
	case Compare(version, "3.5") >= 0:
		return 21
	}
	return 17
}

type fillBuild struct {
	ID        int    `json:"id"`
	Channel   string `json:"channel"`
	Downloads map[string]struct {
		Checksums struct {
			SHA256 string `json:"sha256"`
		} `json:"checksums"`
		Size int64  `json:"size"`
		URL  string `json:"url"`
	} `json:"downloads"`
}

type fillVersions struct {
	Data struct {
		Project struct {
			Versions struct {
				Nodes []struct {
					Key    string `json:"key"`
					Builds struct {
						Nodes []struct {
							Channel string `json:"channel"`
						} `json:"nodes"`
					} `json:"builds"`
				} `json:"nodes"`
			} `json:"versions"`
		} `json:"project"`
	} `json:"data"`
	Errors []json.RawMessage `json:"errors"`
}

// paperList pregunta en una sola consulta el canal de la última compilación de cada versión;
// con la API REST harían falta tantas consultas como versiones.
func paperList(project string) func(*Service, context.Context) ([]candidate, feed.Origin, error) {
	query := `{project(key:"` + project + `"){versions(last:100){nodes{key builds(last:1){nodes{channel}}}}}}`
	return func(s *Service, ctx context.Context) ([]candidate, feed.Origin, error) {
		body, err := json.Marshal(map[string]string{"query": query})
		if err != nil {
			return nil, feed.Origin{}, err
		}
		var out []candidate
		o, err := s.f.Get(ctx, feed.Request{URL: fillGraph, Body: body, TTL: listTTL}, func(data []byte) error {
			var r fillVersions
			if err := json.Unmarshal(data, &r); err != nil {
				return err
			}
			// GraphQL responde 200 también a los errores.
			if len(r.Errors) > 0 || len(r.Data.Project.Versions.Nodes) == 0 {
				return errEmpty
			}
			out = nil
			for _, v := range r.Data.Project.Versions.Nodes {
				if builds := v.Builds.Nodes; len(builds) > 0 {
					out = append(out, candidate{v.Key, slices.Contains(stableChannels, builds[0].Channel)})
				}
			}
			return nil
		})
		return out, o, err
	}
}

func paperResolve(project string) func(*Service, context.Context, string) (Release, error) {
	return func(s *Service, ctx context.Context, version string) (Release, error) {
		builds, _, err := feed.JSON[[]fillBuild](ctx, s.f, feed.Request{
			URL: fillURL + project + "/versions/" + url.PathEscape(version) + "/builds", TTL: listTTL / 4,
		})
		if err != nil {
			return Release{}, err
		}
		best := fillBuild{}
		for _, b := range builds {
			if slices.Contains(stableChannels, b.Channel) && b.ID > best.ID {
				best = b
			}
		}
		file, ok := best.Downloads[paperAsset]
		if !ok {
			return Release{}, errUnstable
		}
		r := Release{
			Build: strconv.Itoa(best.ID), JavaMajor: velocityJava(version),
			File: File{URL: file.URL, Algorithm: SHA256, Sum: file.Checksums.SHA256, Size: file.Size},
		}
		if project != Velocity {
			r.JavaMajor = s.java(ctx, version)
		}
		return r, nil
	}
}

type purpurProject struct {
	Metadata struct {
		Current string `json:"current"`
	} `json:"metadata"`
	Versions []string `json:"versions"`
}

type purpurVersion struct {
	Builds struct {
		Latest string `json:"latest"`
	} `json:"builds"`
}

type purpurBuild struct {
	Build  string `json:"build"`
	Result string `json:"result"`
	MD5    string `json:"md5"`
}

// Purpur no tiene canales: anuncia como actual su última versión probada y publica las
// siguientes antes de tiempo.
func (s *Service) listPurpur(ctx context.Context) ([]candidate, feed.Origin, error) {
	p, o, err := feed.JSON[purpurProject](ctx, s.f, feed.Request{URL: purpurURL, TTL: listTTL})
	var out []candidate
	for _, v := range p.Versions {
		out = append(out, candidate{v, Compare(v, p.Metadata.Current) <= 0})
	}
	return out, o, err
}

func (s *Service) resolvePurpur(ctx context.Context, mc string) (Release, error) {
	list, _, err := s.listPurpur(ctx)
	if err != nil {
		return Release{}, err
	}
	if err := mustBeStable(list, mc); err != nil {
		return Release{}, err
	}
	base := purpurURL + "/" + url.PathEscape(mc)
	v, _, err := feed.JSON[purpurVersion](ctx, s.f, feed.Request{URL: base, TTL: listTTL / 4})
	if err != nil {
		return Release{}, err
	}
	if !idPattern.MatchString(v.Builds.Latest) {
		return Release{}, errUnstable
	}
	b, _, err := feed.JSON[purpurBuild](ctx, s.f, feed.Request{URL: base + "/" + v.Builds.Latest, TTL: fixedTTL})
	if err != nil {
		return Release{}, err
	}
	if b.Result != "SUCCESS" {
		return Release{}, errUnstable
	}
	// Purpur solo publica MD5: detecta una descarga dañada, no una manipulada. De eso protege HTTPS.
	return Release{
		Build: b.Build, JavaMajor: s.java(ctx, mc),
		File: File{URL: base + "/" + b.Build + "/download", Algorithm: MD5, Sum: b.MD5},
	}, nil
}

// mustBeStable comprueba que una versión esté en la lista y tenga compilación estable.
func mustBeStable(list []candidate, mc string) error {
	i := slices.IndexFunc(list, func(c candidate) bool { return c.id == mc })
	switch {
	case i < 0:
		return feed.ErrMissing
	case !list[i].stable:
		return errUnstable
	}
	return nil
}
