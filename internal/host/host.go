// Package host mide cuánto se usa el equipo entero: procesador, memoria y disco.
package host

import (
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/disk"
	"github.com/skulls562/colmena/internal/isolate"
)

// Usage es una lectura del equipo. Un total a 0 es «no se sabe».
type Usage struct {
	// CPU es el porcentaje del equipo entero; -1 si este sistema no lo dice.
	CPU        float64 `json:"cpu"`
	RAMUsedMB  int     `json:"ram_used_mb"`
	RAMTotalMB int     `json:"ram_total_mb"`
	DiskUsed   int64   `json:"disk_used"`
	DiskTotal  int64   `json:"disk_total"`
}

// firstSample es la espera entre las dos lecturas del procesador que hacen falta la primera vez.
const firstSample = 200 * time.Millisecond

// Sampler recuerda la lectura anterior del procesador. Su valor cero sirve.
type Sampler struct {
	mu          sync.Mutex
	idle, total uint64
}

// CPU devuelve el porcentaje usado desde la lectura anterior, o -1.
func (s *Sampler) CPU() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.total == 0 {
		idle, total, ok := cpuTimes()
		if !ok {
			return -1
		}
		s.idle, s.total = idle, total
		time.Sleep(firstSample)
	}
	idle, total, ok := cpuTimes()
	if !ok || total <= s.total {
		return -1
	}
	busy := 100 * (1 - float64(idle-s.idle)/float64(total-s.total))
	s.idle, s.total = idle, total
	return min(max(busy, 0), 100)
}

// Usage lee el equipo; el disco es el de dir. Lo que no se pueda leer queda a 0.
func (s *Sampler) Usage(dir string) Usage {
	u := Usage{CPU: s.CPU()}
	if total, free := isolate.TotalRAMMB(), isolate.FreeRAMMB(); total > 0 && free > 0 {
		u.RAMTotalMB, u.RAMUsedMB = total, max(total-free, 0)
	}
	if free, total, err := disk.Space(dir); err == nil {
		u.DiskTotal, u.DiskUsed = total, max(total-free, 0)
	}
	return u
}
