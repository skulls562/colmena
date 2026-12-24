//go:build !windows

package archive

import "syscall"

// Sin O_NONBLOCK, abrir una tubería que dejó el juego esperaría para siempre.
const openFlags = syscall.O_NONBLOCK
