//go:build !linux && !windows

package isolate

import (
	"os/exec"
	"strconv"
	"strings"
)

// alive pregunta a ps, sin depender del código que se está probando. Un zombi no cuenta.
func alive(pid int) bool {
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	state := strings.TrimSpace(string(out))
	return err == nil && state != "" && !strings.HasPrefix(state, "Z")
}
