package isolate

import (
	"errors"
	"sync/atomic"
)

// Options decide cómo se aíslan los juegos.
type Options struct {
	// Confine cierra a cada juego el resto del equipo, donde el sistema lo permita (Landlock, en Linux).
	Confine bool
	// Hidden son rutas que ningún juego puede leer aunque caigan dentro de algo permitido, como /etc.
	Hidden []string
	// Secrets son archivos que no pueden tener otro nombre dentro de la carpeta de un juego.
	Secrets []string
	// Require, si está puesto a true, impide arrancar un juego sin confinar. Puede ser nil.
	Require *atomic.Bool
}

// Level es hasta dónde se confina a los juegos.
type Level string

// Niveles de confinamiento.
const (
	// LevelFull: cada juego solo lee y escribe en su carpeta, y lee los programas del sistema.
	LevelFull Level = "full"
	// LevelPartial: igual, pero el núcleo no sabe impedir que vacíe un archivo ajeno sin leerlo.
	LevelPartial Level = "partial"
	// LevelMissing: el núcleo no lo permite.
	LevelMissing Level = "missing"
	// LevelOff: se apagó al arrancar Colmena.
	LevelOff Level = "off"
	// LevelUnsupported: este sistema operativo no lo tiene.
	LevelUnsupported Level = "unsupported"
)

// Confinement es lo que se consigue en este equipo.
type Confinement struct {
	Level Level `json:"level"`
	// Detail es el motivo técnico, si hay alguno.
	Detail string `json:"detail,omitempty"`
}

// Active indica si los juegos corren confinados.
func (c Confinement) Active() bool { return c.Level == LevelFull || c.Level == LevelPartial }

var errUnconfined = errors.New("los ajustes de seguridad exigen que cada juego corra confinado, y en este equipo no se puede; " +
	"la cuenta dueña del equipo puede quitar esa exigencia en «Seguridad»")

// admit se niega a lanzar un juego sin confinar si así se pidió.
func (o Options) admit(c Confinement) error {
	if o.Require != nil && o.Require.Load() && !c.Active() {
		return errUnconfined
	}
	return nil
}
