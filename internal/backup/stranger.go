package backup

import (
	"context"
	"os"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// Lo de este archivo es para prestar un servidor a otra persona (paquete loan): las mismas reglas de lo que sale y entra
// en un archivo descargado (transfer.go), y el mismo camino para colocar lo que llega que cualquier restauración.

// MaxRedacted es el archivo de ajustes más grande que mira Redact.
const MaxRedacted = maxRedacted

// Travels indica si un elemento puede ir a otra Colmena: ni el código del propio servidor, que cada una se descarga, ni lo
// que cambia qué se arranca.
func Travels(name string) bool { return travels(name) }

// SecretFile indica que un archivo es, entero, una clave.
func SecretFile(name string) bool { return secretFile(name) }

// Redact vacía las contraseñas que reconoce en un archivo de ajustes y los valores secretos que se le dan.
func Redact(name string, data []byte, secrets []string) ([]byte, bool) {
	return redact(name, data, secrets)
}

// Harmless apaga en un server.properties ajeno lo que abre puertos de control o saca el mundo de su sitio.
func Harmless(root *os.Root, data []byte) []byte { return harmless(root, data) }

// RestoreReturned coloca una copia que trajo ImportSync. Lo que había queda guardado como copia de «antes de restaurar».
func (s *Service) RestoreReturned(ctx context.Context, inst *instance.Instance, id, user string, p *task.Progress) (blocked bool, err error) {
	return s.restoreHeld(ctx, &restoration{s: s, inst: inst, user: user, name: "Antes de la devolución"}, id, p)
}
