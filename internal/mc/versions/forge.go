package versions

import (
	"context"
	"strings"

	"github.com/skulls562/colmena/internal/mc/feed"
)

const (
	neoVersions = "https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/neoforge"
	neoMaven    = "https://maven.neoforged.net/releases/net/neoforged/neoforge/"
	forgePromos = "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json"
	forgeMaven  = "https://maven.minecraftforge.net/net/minecraftforge/forge/"

	// recommended es la compilación que Forge aconseja; «latest» es la última, a menudo de prueba.
	recommended = "-recommended"
	newest      = "-latest"
)

// neoMinecraft deduce la versión de Minecraft de una de NeoForge: 21.1.200 es de 1.21.1, 21.0.5
// de 1.21, 26.3.0.119 de 26.3 y 26.4.1.5 de 26.4.1.
func neoMinecraft(version string) (mc string, stable, ok bool) {
	number, suffix, tagged := strings.Cut(version, "-")
	parts := strings.Split(number, ".")
	switch {
	case len(parts) == 3 && Compare(number, "26") < 0:
		mc = "1." + parts[0]
		if parts[1] != "0" {
			mc += "." + parts[1]
		}
	case len(parts) == 4 && Compare(number, "26") >= 0:
		mc = parts[0] + "." + parts[1]
		if parts[2] != "0" {
			mc += "." + parts[2]
		}
	}
	// Las que van para una versión de prueba de Minecraft lo dicen detrás de un «+».
	return mc, !tagged, IsRelease(mc) && !strings.Contains(suffix, "+")
}

// NeoForgeMinecraft es la versión de Minecraft de una de NeoForge, vacía si no se reconoce.
func NeoForgeMinecraft(version string) string {
	if mc, _, ok := neoMinecraft(version); ok {
		return mc
	}
	return ""
}

func (s *Service) neoForge(ctx context.Context) ([]string, feed.Origin, error) {
	list, o, err := feed.JSON[struct {
		Versions []string `json:"versions"`
	}](ctx, s.f, feed.Request{URL: neoVersions, TTL: listTTL})
	return list.Versions, o, err
}

func (s *Service) listNeoForge(ctx context.Context) ([]candidate, feed.Origin, error) {
	list, o, err := s.neoForge(ctx)
	stable := map[string]bool{}
	for _, v := range list {
		if mc, good, ok := neoMinecraft(v); ok {
			stable[mc] = stable[mc] || good
		}
	}
	return candidates(stable), o, err
}

func candidates(stable map[string]bool) []candidate {
	out := make([]candidate, 0, len(stable))
	for mc, good := range stable {
		out = append(out, candidate{mc, good})
	}
	return out
}

// resolveNeoForge usa la compilación build si se pide, aunque sea de prueba.
func (s *Service) resolveNeoForge(ctx context.Context, mc, build string) (Release, error) {
	list, _, err := s.neoForge(ctx)
	if err != nil {
		return Release{}, err
	}
	best, known := "", false
	for _, v := range list {
		target, stable, ok := neoMinecraft(v)
		if !ok || target != mc {
			continue
		}
		known = true
		if build == "" && stable && (best == "" || Compare(v, best) > 0) || build != "" && v == build {
			best = v
		}
	}
	switch {
	case !known:
		return Release{}, feed.ErrMissing
	case best == "":
		return Release{}, errUnstable
	}
	return s.mavenInstaller(ctx, mc, best, neoMaven+best+"/neoforge-"+best+"-installer.jar")
}

func (s *Service) mavenInstaller(ctx context.Context, mc, build, url string) (Release, error) {
	sum, err := s.mavenSum(ctx, url)
	if err != nil {
		return Release{}, err
	}
	return Release{Build: build, JavaMajor: s.java(ctx, mc), File: File{URL: url, Algorithm: SHA256, Sum: sum}}, nil
}

func (s *Service) promos(ctx context.Context) (map[string]string, feed.Origin, error) {
	p, o, err := feed.JSON[struct {
		Promos map[string]string `json:"promos"`
	}](ctx, s.f, feed.Request{URL: forgePromos, TTL: listTTL})
	return p.Promos, o, err
}

func (s *Service) listForge(ctx context.Context) ([]candidate, feed.Origin, error) {
	promos, o, err := s.promos(ctx)
	stable := map[string]bool{}
	for key := range promos {
		if mc, ok := strings.CutSuffix(key, recommended); ok {
			stable[mc] = true
		} else if mc, ok := strings.CutSuffix(key, newest); ok {
			stable[mc] = stable[mc] || false
		}
	}
	return candidates(stable), o, err
}

func (s *Service) resolveForge(ctx context.Context, mc, build string) (Release, error) {
	if build != "" { // la lista solo trae las aconsejadas: si no existe, falta su huella
		return s.forgeInstaller(ctx, mc, build)
	}
	promos, _, err := s.promos(ctx)
	if err != nil {
		return Release{}, err
	}
	build, ok := promos[mc+recommended]
	if !ok {
		if _, exists := promos[mc+newest]; exists {
			return Release{}, errUnstable
		}
		return Release{}, feed.ErrMissing
	}
	if !idPattern.MatchString(build) {
		return Release{}, errUnstable
	}
	return s.forgeInstaller(ctx, mc, build)
}

func (s *Service) forgeInstaller(ctx context.Context, mc, build string) (Release, error) {
	full := mc + "-" + build
	return s.mavenInstaller(ctx, mc, build, forgeMaven+full+"/forge-"+full+"-installer.jar")
}
