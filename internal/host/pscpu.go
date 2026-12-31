package host

import (
	"strconv"
	"strings"
)

// sumCPU suma las líneas de «ps -A -o %cpu=». Solo lo usa macOS; sin etiqueta de sistema para poder probarlo.
func sumCPU(out string) (float64, bool) {
	var sum float64
	var read bool
	for line := range strings.Lines(out) {
		v, err := strconv.ParseFloat(strings.TrimSpace(line), 64)
		if err != nil || !(v >= 0) {
			continue
		}
		sum, read = sum+v, true
	}
	return sum, read
}
