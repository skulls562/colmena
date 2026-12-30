package app

import (
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// Al apagar no se sigue mientras una petición cortada todavía trabaja: usaría una base de datos ya cerrada. Pero tampoco
// se la espera sin fin.
func TestCloseWebWaitsForHandlers(t *testing.T) {
	for _, c := range []struct {
		name     string
		work     time.Duration
		finished bool
	}{{"termina", 300 * time.Millisecond, true}, {"no termina", 5 * time.Second, false}} {
		entered := make(chan struct{})
		var done atomic.Bool
		inside := &counted{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			close(entered)
			time.Sleep(c.work) // no mira si cortaron
			done.Store(true)
		})}
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: inside, ReadHeaderTimeout: time.Second}
		go server.Serve(listener) //nolint:errcheck // termina al cerrarlo
		go func() {
			if resp, err := http.Get("http://" + listener.Addr().String()); err == nil {
				resp.Body.Close()
			}
		}()
		<-entered
		began := time.Now()
		if err := closeWeb(server, inside, 20*time.Millisecond, time.Second); err != nil {
			t.Error(c.name, err)
		}
		if done.Load() != c.finished || time.Since(began) > 3*time.Second {
			t.Errorf("%s: terminó %v en %s", c.name, done.Load(), time.Since(began))
		}
	}
}
