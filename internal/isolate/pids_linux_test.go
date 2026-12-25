package isolate

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestTasksAreCapped: el tope de procesos va siempre, también sin límites de RAM ni de CPU.
func TestTasksAreCapped(t *testing.T) {
	dir, warnings, err := createCgroup(filepath.Join(t.TempDir(), "colmena-prueba"), Limits{})
	if err != nil || len(warnings) > 0 {
		t.Fatalf("%v %v", warnings, err)
	}
	limit := filepath.Join(dir, "pids.max")
	// En cgroupfs el archivo lo pone el núcleo; en esta carpeta corriente nace con el modo 0 que se le da.
	if err := os.Chmod(limit, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readTrim(t, limit); got != strconv.Itoa(maxTasks) {
		t.Errorf("pids.max = %q", got)
	}
}

// TestRunningInstanceIsCapped lo mira en el núcleo, donde haya cgroups delegados.
func TestRunningInstanceIsCapped(t *testing.T) {
	r := start(t, Limits{})
	r.expect("Servidor listo")
	p, ok := r.Process.(*linuxProcess)
	if !ok || p.cgroup == "" {
		t.Skipf("sin cgroups delegados aquí: %v", r.Warnings())
	}
	if len(r.Warnings()) > 0 {
		t.Errorf("%v", r.Warnings())
	}
	if got := readTrim(t, filepath.Join(p.cgroup, "pids.max")); got != strconv.Itoa(maxTasks) {
		t.Errorf("pids.max = %q", got)
	}
}

func readTrim(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}
