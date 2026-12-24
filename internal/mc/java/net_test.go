//go:build net

package java

import (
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
