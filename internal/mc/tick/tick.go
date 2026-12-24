// Package tick mide cómo de fluido va un servidor de Minecraft (TPS y MSPT) preguntándoselo por su
// consola. Solo pregunta cuando alguien está mirando, como mucho una vez por minuto, y la respuesta no
// se enseña: nadie debe ver su consola llena de medidas.
package tick

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/instance"
)

const (
	every = time.Minute
	// retry es la espera tras varios intentos sin respuesta.
	retry    = 10 * time.Minute
	patience = 3
	// stale es cuándo una medida ya no dice nada de ahora.
	stale   = 3 * time.Minute
	timeout = 5 * time.Second
)

// Instance es lo que hace falta de una instancia. La cumple instance.Instance.
type Instance interface {
	ID() string
	View() instance.View
	Ask(ctx context.Context, command string, take func(line string) (mine, last bool)) error
}

// Sampler guarda la última medida de cada servidor.
type Sampler struct {
	log *slog.Logger
	now func() time.Time
	wg  sync.WaitGroup

	mu      sync.Mutex
	servers map[string]*server
}

type server struct {
	started time.Time // el encendido al que pertenece lo demás
	last    Reading
	at      time.Time // cuándo se midió
	next    time.Time // cuándo se puede volver a preguntar
	misses  int
	asking  bool
	// lacks son los comandos que ese servidor no tiene.
	lacks map[string]bool
}

// New crea un Sampler.
func New(log *slog.Logger) *Sampler {
	return &Sampler{log: log, now: time.Now, servers: map[string]*server{}}
}

// Read devuelve la última medida, vacía si no hay una reciente, y si ya toca pide otra sin esperarla.
func (s *Sampler) Read(inst Instance, software, mc string) Reading {
	view := inst.View()
	s.mu.Lock()
	defer s.mu.Unlock()
	if view.State != instance.StateRunning || view.StartedAt == nil {
		delete(s.servers, inst.ID())
		return Reading{}
	}
	x := s.servers[inst.ID()]
	if x == nil || !x.started.Equal(*view.StartedAt) {
		x = &server{started: *view.StartedAt, lacks: map[string]bool{}}
		s.servers[inst.ID()] = x
	}
	now := s.now()
	if probes := probesFor(software, mc); !x.asking && !now.Before(x.next) && len(probes) > 0 {
		x.asking, x.next = true, now.Add(every)
		s.wg.Go(func() { s.measure(inst, x, probes) })
	}
	if now.Sub(x.at) > stale {
		return Reading{}
	}
	return x.last
}

func (s *Sampler) measure(inst Instance, x *server, probes []probe) {
	var got Reading
	for _, p := range probes {
		s.mu.Lock()
		skip := x.lacks[p.command]
		s.mu.Unlock()
		if skip {
			continue
		}
		missing, err := ask(inst, p, &got)
		if err != nil {
			s.log.Debug("medir el servidor", "instance", inst.ID(), "command", p.command, "error", err)
		}
		if missing {
			s.mu.Lock()
			x.lacks[p.command] = true
			s.mu.Unlock()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x.asking = false
	if got.TPS != nil || got.MSPT != nil {
		x.last, x.at, x.misses = got, s.now(), 0
		return
	}
	if x.misses++; x.misses >= patience {
		x.next = s.now().Add(retry)
	}
}

// ask hace una pregunta. missing indica que el servidor no conoce el comando.
func ask(inst Instance, p probe, into *Reading) (missing bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var got Reading // aparte: si vence el plazo, la consola podría seguir escribiendo en ella
	var none bool
	err = inst.Ask(ctx, p.command, func(line string) (mine, last bool) {
		if mine, last = p.read(line, &got); mine {
			return mine, last
		}
		mine, last = rejected(line, p.command)
		none = none || mine
		return mine, last
	})
	if err != nil {
		return false, err
	}
	if got.TPS != nil {
		into.TPS = got.TPS
	}
	if got.MSPT != nil {
		into.MSPT = got.MSPT
	}
	return none, nil
}
