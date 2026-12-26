//go:build !windows

package firewall

// New no hace nada fuera de Windows: en Linux cada distribución lleva su cortafuegos.
func New(string) *Service { return nil }
