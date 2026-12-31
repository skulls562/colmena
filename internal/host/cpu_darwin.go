package host

import (
	"os"
	"os/exec"
	"runtime"
	"sync"
)

var ps struct {
	sync.Mutex
	idle, total uint64
}

// cpuTimes: macOS no da contadores acumulados sin cgo, así que se forman sumando el porcentaje que «ps» atribuye
// a cada proceso (una media reciente). Sale aproximado.
func cpuTimes() (idle, total uint64, ok bool) {
	cmd := exec.Command("/bin/ps", "-A", "-o", "%cpu=")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return 0, 0, false
	}
	busy, ok := sumCPU(string(out))
	if !ok {
		return 0, 0, false
	}
	ps.Lock()
	defer ps.Unlock()
	// Cada lectura suma un «100 %» de cada núcleo, en décimas, y de él lo que no está ocupado.
	step := uint64(runtime.NumCPU()) * 1000
	ps.total += step
	ps.idle += step - min(uint64(busy*10), step)
	return ps.idle, ps.total, true
}
