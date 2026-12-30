package app

import (
	"fmt"
	"os"
	"path/filepath"
)

// lockDir impide que dos Colmena usen la misma carpeta: ambos encenderían las mismas
// instancias. El sistema suelta el candado aunque el programa muera de golpe.
func lockDir(dir string) (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(dir, "colmena.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("crear el candado de datos: %w", err)
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("otro Colmena ya está usando %s; ciérralo antes (con el servicio de Linux, «sudo systemctl stop colmena»): %w", dir, err)
	}
	return func() { f.Close() }, nil
}
