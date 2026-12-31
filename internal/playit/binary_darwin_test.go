package playit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/netguard"
)

// Baja el agente oficial de verdad: solo en CI, que lo pide con COLMENA_PRUEBA_PLAYIT. Comprueba que el paquete de
// macOS se abre y que su agente conoce las opciones con las que lo arranca Colmena.
func TestDownloadRealMacAgent(t *testing.T) {
	if os.Getenv("COLMENA_PRUEBA_PLAYIT") == "" {
		t.Skip("sin COLMENA_PRUEBA_PLAYIT")
	}
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	fetch := install.New(netguard.Policy{HTTPSOnly: true}.Client(0), "Colmena/prueba")
	name, err := download(t.Context(), fetch, root)
	if err != nil {
		t.Fatal(err)
	}
	help, err := exec.Command(filepath.Join(dir, name), "--help").CombinedOutput()
	if err != nil || !strings.Contains(string(help), "--secret-path") || !strings.Contains(string(help), "--ipc") {
		t.Fatalf("%v: %s", err, help)
	}
}
