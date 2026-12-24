package perf

import (
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/safepath"
)

// Todo lo que se lee aquí lo escribe el juego en su consola: solo se sacan números, una ruta y un enlace con
// una forma muy concreta. Lo que no encaje se queda sin dato.

const (
	// head es el principio de las líneas del juego, y mark, la marca de spark, que según el idioma del equipo
	// llega como un rayo o como un signo raro.
	head = `^(?:\[[^\]]*\] ?){1,3}:`
	mark = `(?: \[[^\]]{1,12}\])?`
	// number admite coma decimal: spark usa la del idioma del equipo.
	number = `\*?(\d{1,9}(?:[.,]\d{1,6})?)`
)

func rx(pattern string) *regexp.Regexp { return regexp.MustCompile(pattern) }

var (
	framed = rx(head + mark + ` ?(.*)$`)

	tpsTitle    = rx(`^(?:> )?TPS from last 5s, 10s, 1m, 5m, 15m:$`)
	tickTitle   = rx(`^(?:> )?Tick durations \(min/med/95%ile/max ms\) from last 10s, 1m:$`)
	cpuTitle    = rx(`^(?:> )?CPU usage from last 10s, 1m, 15m:$`)
	memoryTitle = rx(`^(?:> )?Memory usage:$`)
	diskTitle   = rx(`^(?:> )?Disk usage:$`)
	gcTitle     = rx(`^(?:> )?Garbage Collector statistics$`)

	tpsValues    = rx(`^` + number + `, ` + number + `, ` + number + `, ` + number + `, ` + number + `$`)
	quad         = number + `/` + number + `/` + number + `/` + number
	tickValues   = rx(`^` + quad + `; +` + quad + `$`)
	cpuValues    = rx(`^` + number + `%, ` + number + `%, ` + number + `% +\((system|process)\)$`)
	memoryValues = rx(`^` + number + ` ([KMGT]?B) / ` + number + ` ([KMGT]?B) +\(` + number + `%\)$`)
	bar          = rx(`^\[[^\]]{20,80}\]$`)

	gcName  = rx(`^([\w .-]{2,40}) collector:$`)
	gcTimes = rx(`^` + number + ` ms avg, (\d{1,9}) total collections$`)
	gcEvery = rx(`^((?:\d{1,6}[dhms] ?){1,4}) avg frequency$`)

	profileRunning = rx(`^Profiler is now running!`)
	profileBusy    = rx(`^Profiler is already running!`)
	profileFile    = rx(`^Data has been written to: (?:\.[\\/])?([\w.\\/ -]{1,160}\.sparkprofile)$`)
	profileLink    = rx(`^https://spark\.lucko\.me/([A-Za-z0-9]{4,24})$`)
	unknown        = rx(`^Unknown (?:or incomplete )?command`)
)

// body quita el principio de una línea. ok es false si no lo tiene: es la continuación de otra.
func body(line string) (text string, ok bool) {
	if m := framed.FindStringSubmatch(line); m != nil {
		return strings.TrimSpace(m[1]), true
	}
	return strings.TrimSpace(line), false
}

func value(text string) float64 {
	n, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", "."), 64)
	if err != nil {
		return 0
	}
	return math.Round(n*100) / 100
}

// TPS son los ciclos por segundo; lo normal es 20.
type TPS struct {
	Last5s  float64 `json:"last_5s"`
	Last10s float64 `json:"last_10s"`
	Last1m  float64 `json:"last_1m"`
	Last5m  float64 `json:"last_5m"`
	Last15m float64 `json:"last_15m"`
}

// Ticks es lo que tardan los ciclos, en milisegundos. Pasar de 50 es ir con retraso.
type Ticks struct {
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	P95    float64 `json:"p95"`
	Max    float64 `json:"max"`
}

// CPU es el uso en porcentaje del equipo entero.
type CPU struct {
	Process10s float64 `json:"process_10s"`
	Process1m  float64 `json:"process_1m"`
	System10s  float64 `json:"system_10s"`
	System1m   float64 `json:"system_1m"`
}

// Memory es la memoria de Java.
type Memory struct {
	UsedMB  int     `json:"used_mb"`
	MaxMB   int     `json:"max_mb"`
	Percent float64 `json:"percent"`
}

// Collector es un recolector de basura de Java. Cada pasada para el juego un momento.
type Collector struct {
	Name        string  `json:"name"`
	Collections int     `json:"collections"`
	AvgMS       float64 `json:"avg_ms"`
	// EveryS es cada cuántos segundos pasa, 0 si no se sabe.
	EveryS int `json:"every_s"`
}

// Numbers son las medidas de un informe. Nil es que no se sabe.
type Numbers struct {
	TPS       *TPS        `json:"tps"`
	Ticks10s  *Ticks      `json:"mspt_10s"`
	Ticks1m   *Ticks      `json:"mspt_1m"`
	CPU       *CPU        `json:"cpu"`
	Memory    *Memory     `json:"memory"`
	Collector []Collector `json:"gc"`
}

func megabytes(n, unit string) int {
	scale := map[string]float64{"B": 1.0 / (1 << 20), "KB": 1.0 / (1 << 10), "MB": 1, "GB": 1 << 10, "TB": 1 << 20}[unit]
	return int(math.Round(value(n) * scale))
}

// parseNumbers lee las respuestas de «spark health», «spark tps» y «spark gc» juntas.
func parseNumbers(lines []string) Numbers {
	out := Numbers{Collector: []Collector{}}
	var title *regexp.Regexp
	for _, line := range lines {
		text, _ := body(line)
		started := false
		for _, t := range []*regexp.Regexp{tpsTitle, tickTitle, cpuTitle, memoryTitle, diskTitle, gcTitle} {
			if t.MatchString(text) {
				title, started = t, true
			}
		}
		if started || text == "" {
			continue
		}
		out.read(title, text)
	}
	return out
}

func (n *Numbers) read(title *regexp.Regexp, text string) {
	switch title {
	case tpsTitle:
		if m := tpsValues.FindStringSubmatch(text); m != nil {
			n.TPS = &TPS{value(m[1]), value(m[2]), value(m[3]), value(m[4]), value(m[5])}
		}
	case tickTitle:
		if m := tickValues.FindStringSubmatch(text); m != nil {
			n.Ticks10s = &Ticks{value(m[1]), value(m[2]), value(m[3]), value(m[4])}
			n.Ticks1m = &Ticks{value(m[5]), value(m[6]), value(m[7]), value(m[8])}
		}
	case cpuTitle:
		m := cpuValues.FindStringSubmatch(text)
		if m == nil {
			return
		}
		if n.CPU == nil {
			n.CPU = &CPU{}
		}
		if m[4] == "process" {
			n.CPU.Process10s, n.CPU.Process1m = value(m[1]), value(m[2])
		} else {
			n.CPU.System10s, n.CPU.System1m = value(m[1]), value(m[2])
		}
	case memoryTitle:
		if m := memoryValues.FindStringSubmatch(text); m != nil {
			n.Memory = &Memory{megabytes(m[1], m[2]), megabytes(m[3], m[4]), value(m[5])}
		}
	case gcTitle:
		n.collector(text)
	}
}

func (n *Numbers) collector(text string) {
	if m := gcName.FindStringSubmatch(text); m != nil {
		n.Collector = append(n.Collector, Collector{Name: m[1]})
		return
	}
	if len(n.Collector) == 0 {
		return
	}
	last := &n.Collector[len(n.Collector)-1]
	if m := gcTimes.FindStringSubmatch(text); m != nil {
		last.AvgMS = value(m[1])
		last.Collections, _ = strconv.Atoi(m[2])
	}
	if m := gcEvery.FindStringSubmatch(text); m != nil {
		last.EveryS = seconds(m[1])
	}
}

// seconds entiende «1h 2m 3s».
func seconds(text string) int {
	total := 0
	for _, part := range strings.Fields(text) {
		n, _ := strconv.Atoi(part[:len(part)-1])
		total += n * map[byte]int{'s': 1, 'm': 60, 'h': 3600, 'd': int(24 * time.Hour / time.Second)}[part[len(part)-1]]
	}
	return total
}

// cleanProfile comprueba la ruta que dice spark: solo vale un archivo suyo dentro de su propia carpeta.
func cleanProfile(name string) (string, bool) {
	name = strings.TrimPrefix(strings.ReplaceAll(name, `\`, "/"), "./")
	clean, err := safepath.Clean(name)
	if err != nil || clean != name || !profileName.MatchString(path.Base(name)) {
		return "", false
	}
	dir := path.Dir(name)
	return name, dir == "plugins/spark" || dir == "config/spark"
}

var profileName = rx(`^profile-[\w.-]{1,60}\.sparkprofile$`)
