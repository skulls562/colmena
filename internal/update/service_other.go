//go:build !linux

package update

import (
	"context"
	"errors"
)

// RunService solo existe en Linux con systemd.
func (u *Updater) RunService(context.Context, string) error {
	return errors.New("esto solo funciona en Linux, con el servicio de Colmena")
}
