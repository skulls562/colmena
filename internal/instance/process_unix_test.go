//go:build !linux && !windows

package instance

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func itoa(n int) string { return strconv.Itoa(n) }

// processExists pregunta a ps, sin depender del código que se está probando. Un zombi
// no cuenta: solo espera a que su padre lo recoja.
func processExists(t *testing.T, pid string) bool {
	t.Helper()
	out, err := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
	state := strings.TrimSpace(string(out))
	return err == nil && state != "" && !strings.HasPrefix(state, "Z")
}
