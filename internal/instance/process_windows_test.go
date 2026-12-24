package instance

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func itoa(n int) string { return strconv.Itoa(n) }

// processExists pregunta al sistema, sin depender del código que se está probando.
func processExists(t *testing.T, pid string) bool {
	t.Helper()
	out, err := exec.Command("tasklist", "/NH", "/FO", "CSV", "/FI", "PID eq "+pid).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(out), `"`+pid+`"`)
}
