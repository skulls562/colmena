package doctor

import (
	"bufio"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/template"
)

const (
	// reportWindow es lo viejo que puede ser un informe de fallo para enseñarse.
	reportWindow = 7 * 24 * time.Hour
	maxReports   = 20
	// maxDirEntries acota cuántas entradas de una carpeta se miran: el juego controla su contenido.
	maxDirEntries  = 5000
	maxReportBytes = 64 << 10
	maxLogTail     = 256 << 10
	maxHsErrBytes  = 4 << 10
	// maxExcerpt son las líneas de un informe que se le dan al asistente.
	maxExcerpt = 60
)

var (
	reportName = regexp.MustCompile(`^crash-[\w.-]{1,100}\.txt$`)
	hsErrName  = regexp.MustCompile(`^hs_err_pid\d{1,10}\.log$`)
)

// report es un archivo del que el juego dejó constancia de un fallo.
type report struct {
	file, description, exception string
	modified                     time.Time
	key                          string
}

// listFiles devuelve los archivos normales de una carpeta de la instancia con ese nombre, los más
// nuevos primero. dir "" es la propia carpeta de la instancia.
func listFiles(root *os.Root, dir string, name *regexp.Regexp, now time.Time) []report {
	// Se abre sin esperar y se comprueba que sea carpeta: si el juego puso en su lugar una tubería, falla
	// en vez de quedarse esperando.
	if dir == "" {
		dir = "."
	}
	d, err := archive.OpenDir(root, dir)
	if err != nil {
		return nil
	}
	defer d.Close()
	entries, _ := d.ReadDir(maxDirEntries)
	var out []report
	for _, e := range entries {
		if !e.Type().IsRegular() || !name.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		// Una fecha del futuro es de un reloj roto o de alguien que quiere salir el primero.
		if err != nil || now.Sub(info.ModTime()) > reportWindow || info.ModTime().After(now.Add(time.Hour)) {
			continue
		}
		out = append(out, report{file: e.Name(), modified: info.ModTime(), key: e.Name() + "|" + strconv.FormatInt(info.ModTime().UnixNano(), 10) + "|" + strconv.FormatInt(info.Size(), 10)})
	}
	slices.SortFunc(out, func(a, b report) int { return b.modified.Compare(a.modified) })
	return out[:min(len(out), maxReports)]
}

// readHead lee el principio de un archivo normal de la instancia.
func readHead(root *os.Root, name string, limit int64) ([]byte, error) {
	f, _, err := archive.OpenRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// readCrashReports lee los informes de crash-reports que todavía no se vieron.
func readCrashReports(root *os.Root, seen map[string]bool, now time.Time) []report {
	var out []report
	for _, r := range listFiles(root, "crash-reports", reportName, now) {
		if seen[r.key] {
			continue
		}
		seen[r.key] = true
		data, err := readHead(root, "crash-reports/"+r.file, maxReportBytes)
		if err != nil {
			continue
		}
		r.description, r.exception = parseCrashReport(string(data))
		out = append(out, r)
	}
	return out
}

// parseCrashReport saca del informe de Minecraft la descripción y la primera línea de la excepción.
// Todo lo demás (detalles del mundo, de jugadores, de mods) puede llevar texto de jugadores y no se usa.
func parseCrashReport(text string) (description, exception string) {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "Description: ")
		if !ok {
			continue
		}
		description = players.Sanitize(rest, 160)
		for _, next := range lines[i+1:] {
			next = strings.TrimRight(next, "\r")
			switch {
			case next == "":
				continue
			case strings.HasPrefix(next, "\t"), strings.HasPrefix(next, " "), strings.HasPrefix(next, "-- "), strings.HasPrefix(next, "---"):
			default:
				exception = players.Sanitize(next, 200)
			}
			break
		}
		break
	}
	return description, exception
}

// excerpt lee lo que un informe de fallo dice del fallo: la descripción y las trazas. Se para donde
// empieza a describir el mundo y los jugadores.
func (w *watcher) excerpt(file string) string {
	if !reportName.MatchString(file) {
		return ""
	}
	root, err := os.OpenRoot(w.inst.Dir())
	if err != nil {
		return ""
	}
	defer root.Close()
	data, err := readHead(root, "crash-reports/"+file, maxReportBytes)
	if err != nil {
		return "" // se borró: quedan los ejemplos
	}
	var out []string
	started := false
	for line := range strings.Lines(string(data)) {
		line = strings.TrimRight(line, "\r\n")
		started = started || strings.HasPrefix(line, "Description: ")
		if strings.HasPrefix(line, "A detailed walkthrough") || strings.HasPrefix(line, "-- ") || len(out) >= maxExcerpt {
			break
		}
		if started && strings.TrimSpace(line) != "" {
			out = append(out, evidence(line))
		}
	}
	return strings.Join(out, "\n")
}

// readHsErr busca informes de fallo propios de Java (hs_err_pid*.log) en la carpeta de la instancia.
func readHsErr(root *os.Root, seen map[string]bool, now time.Time) []report {
	var out []report
	for _, r := range listFiles(root, "", hsErrName, now) {
		if seen[r.key] {
			continue
		}
		seen[r.key] = true
		if data, err := readHead(root, r.file, maxHsErrBytes); err == nil && strings.Contains(string(data), "A fatal error has been detected by the Java Runtime Environment") {
			out = append(out, r)
		}
	}
	return out
}

// logLine es una línea leída de logs/latest.log.
type logLine struct {
	level, text string
}

// readLatestLog lee el final de logs/latest.log y le pone a cada línea el nivel que le da la plantilla.
// Devuelve también cuándo se modificó por última vez: las líneas del archivo no traen fecha.
func readLatestLog(root *os.Root, patterns template.Patterns) (lines []logLine, modified time.Time, err error) {
	f, info, err := archive.OpenRegular(root, "logs/latest.log")
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	partial := false
	if size := info.Size(); size > maxLogTail {
		if _, err := f.Seek(size-maxLogTail, io.SeekStart); err != nil {
			return nil, time.Time{}, err
		}
		partial = true // la primera línea puede venir cortada
	}
	parser := console.NewParser(patterns)
	err = console.ReadLines(bufio.NewReader(f), func(text string, whole bool) {
		if partial {
			partial = false
			return
		}
		facts := parser.Parse(text, whole)
		if whole {
			lines = append(lines, logLine{facts.Level, text})
		}
	})
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return lines, info.ModTime(), err
}
