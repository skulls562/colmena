package tandem

import (
	"runtime"
	"testing"
)

// Dos nombres que solo cambian en las mayúsculas son el mismo archivo en Windows y en macOS: no se puede traer el punto.
func TestFitsNamesThatDifferOnlyInCase(t *testing.T) {
	err := fits(point{Dirs: []string{"Mundo", "mundo"}})
	if clash := runtime.GOOS == "windows" || runtime.GOOS == "darwin"; clash != (err != nil) {
		t.Errorf("%s: %v", runtime.GOOS, err)
	}
}
