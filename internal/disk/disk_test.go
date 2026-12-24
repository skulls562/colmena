package disk

import (
	"math"
	"path/filepath"
	"testing"
)

func TestFree(t *testing.T) {
	dir := t.TempDir()
	if n, err := Free(dir); err != nil || n <= 0 {
		t.Errorf("%d, %v", n, err)
	}
	if _, err := Free(filepath.Join(dir, "no", "existe")); err == nil {
		t.Error("una ruta inexistente debe fallar")
	}
	if clamp(math.MaxUint64) != math.MaxInt64 {
		t.Error("no debe desbordar")
	}
}
