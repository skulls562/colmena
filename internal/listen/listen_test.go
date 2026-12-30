package listen

import (
	"os"
	"testing"
)

func TestTestsOnlyListenOnThisComputer(t *testing.T) {
	if os.Getenv("CI") != "" {
		t.Skip("en la integración continua se escucha como en producción")
	}
	for _, host := range []string{"", "0.0.0.0", "::"} {
		if got := Host(host); got != "127.0.0.1" {
			t.Errorf("Host(%q) = %q", host, got)
		}
	}
	for in, want := range map[string]string{":0": "127.0.0.1:0", "0.0.0.0:80": "127.0.0.1:80", "[::]:80": "127.0.0.1:80",
		"192.0.2.1:80": "192.0.2.1:80", "sin-puerto": "sin-puerto"} {
		if got := Addr(in); got != want {
			t.Errorf("Addr(%q) = %q", in, got)
		}
	}
}
