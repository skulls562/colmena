//go:build !windows

package instance

import (
	"os"
	"strings"
)

// zoneCandidates mira donde Linux y macOS dicen su zona.
func zoneCandidates() []string {
	names := []string{strings.TrimPrefix(os.Getenv("TZ"), ":")}
	if link, err := os.Readlink("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(link, "zoneinfo/"); ok {
			names = append(names, name)
		}
	}
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		names = append(names, strings.TrimSpace(string(b)))
	}
	return names
}
