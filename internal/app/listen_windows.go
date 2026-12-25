package app

import (
	"context"
	"net"
	"syscall"

	"golang.org/x/sys/windows"
)

const soExclusiveAddrUse = ^windows.SO_REUSEADDR // (~SO_REUSEADDR) en winsock2.h

// listenTCP abre el puerto en exclusiva: sin esto, con 0.0.0.0 otra cuenta de Windows puede
// enlazar 127.0.0.1 en el mismo puerto y quedarse las peticiones locales.
func listenTCP(ctx context.Context, addr string) (net.Listener, error) {
	lc := net.ListenConfig{
		Control: func(_, _ string, raw syscall.RawConn) error {
			var sockErr error
			if err := raw.Control(func(fd uintptr) {
				sockErr = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, soExclusiveAddrUse, 1)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	return lc.Listen(ctx, "tcp", addr)
}
