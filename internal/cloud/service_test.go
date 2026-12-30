package cloud

import (
	"testing"
	"time"
)

// El nombre de una copia traída dice en qué zona va su hora, sea cual sea la de este equipo.
func TestCopyNameSaysItsZone(t *testing.T) {
	at := time.Date(2026, 12, 30, 11, 48, 0, 0, time.FixedZone("", -5*3600))
	if got := copyName(Copy{CreatedAt: at}); got != "Google Drive 2026-12-30 16:48 UTC" {
		t.Error(got)
	}
}
