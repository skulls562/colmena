//go:build net

package java

import (
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/netguard"
)

// TestRealDownload descarga cada Java que piden las versiones de Minecraft y lo ejecuta.
func TestRealDownload(t *testing.T) {
	const agent = "Colmena/0.0.0-prueba (+https://github.com/skulls562/colmena)"
	m := New(Options{
		Dir: t.TempDir(), Homes: func() []string { return nil },
		Feed:      feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: agent}),
		Installer: install.New(netguard.Policy{HTTPSOnly: true}.Client(0), agent),
	})
	for _, major := range []int{8, 16, 17, 21, 25} {
		r, err := m.Ensure(ctx, major, func(s string) { t.Log(s) })
		if err != nil {
			t.Errorf("Java %d: %v", major, err)
			continue
		}
		out, err := exec.Command(r.Path, "-version").CombinedOutput()
		first, _, _ := strings.Cut(string(out), "\n")
		if t.Logf("%s: %s", r.Version, strings.TrimSpace(first)); err != nil {
			t.Errorf("Java %d: %v", major, err)
		}
	}
}

func TestRealDetection(t *testing.T) {
	for _, home := range systemHomes() {
		if r, ok := inspect(home); ok {
			t.Logf("Java %d (%s) en %s", r.Major, r.Version, r.Home)
		}
	}
}

type blockAdoptium struct{ base http.RoundTripper }

func (b blockAdoptium) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.EqualFold(req.URL.Hostname(), adoptiumHost) {
		return &http.Response{
			StatusCode: http.StatusForbidden,
			Status:     "403 Forbidden",
			Body:       io.NopCloser(strings.NewReader("blocked")),
			Request:    req,
		}, nil
	}
	return b.base.RoundTrip(req)
}

// TestRealGitHubFallback comprueba la descarga real desde los lanzamientos de GitHub cuando
// Adoptium devuelve 403.
func TestRealGitHubFallback(t *testing.T) {
	const agent = "Colmena/0.0.0-prueba (+https://github.com/skulls562/colmena)"
	netClient := netguard.Policy{HTTPSOnly: true}.Client(0)
	feedClient := *netClient
	feedClient.Transport = blockAdoptium{base: netClient.Transport}
	m := New(Options{
		Dir: t.TempDir(), Homes: func() []string { return nil },
		Feed:      feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: agent, HTTP: &feedClient}),
		Installer: install.New(netClient, agent),
	})
	r, err := m.Ensure(ctx, 21, func(s string) { t.Log(s) })
	if err != nil {
		t.Fatalf("Java 21 por GitHub: %v", err)
	}
	out, err := exec.Command(r.Path, "-version").CombinedOutput()
	first, _, _ := strings.Cut(string(out), "\n")
	if t.Logf("%s: %s", r.Version, strings.TrimSpace(first)); err != nil {
		t.Fatalf("Java 21: %v", err)
	}
}
