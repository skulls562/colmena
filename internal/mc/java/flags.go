package java

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Perfiles de arranque.
const (
	// Recommended usa opciones conocidas y probadas según la memoria.
	Recommended = "recommended"
	// Advanced usa las que escribe la dueña del equipo.
	Advanced = "advanced"
)

const (
	// MinHeapMB es lo mínimo con lo que arranca un servidor.
	MinHeapMB = 512
	// tunedHeapMB es la memoria a partir de la que compensa afinar el recolector.
	tunedHeapMB = 4096
	// largeHeapMB cambia los valores, según la guía de Aikar.
	largeHeapMB = 12 << 10
)

// Flags devuelve las opciones de la máquina virtual para un servidor con heapMB de memoria.
// extra solo cuenta en el perfil avanzado.
func Flags(profile, extra string, major, heapMB int) ([]string, error) {
	size := strconv.Itoa(heapMB) + "M"
	// Pedir toda la memoria de una vez evita tirones mientras crece y falla enseguida si no la hay.
	flags := []string{"-Xms" + size, "-Xmx" + size}
	switch profile {
	case "", Recommended:
		flags = append(flags, garbage(major, heapMB)...)
	case Advanced:
		custom, err := ParseExtra(extra)
		if err != nil {
			return nil, err
		}
		flags = append(flags, custom...)
	default:
		return nil, fmt.Errorf("perfil de arranque desconocido: %q", profile)
	}
	return append(flags, encoding(major)...), nil
}

// encoding hace que la consola hable UTF-8 en cualquier sistema: Windows usa otra codificación
// y estropearía las tildes en los dos sentidos.
func encoding(major int) []string {
	flags := []string{"-Dfile.encoding=UTF-8"}
	if major >= 19 {
		return append(flags, "-Dstdin.encoding=UTF-8", "-Dstdout.encoding=UTF-8", "-Dstderr.encoding=UTF-8")
	}
	return append(flags, "-Dsun.stdout.encoding=UTF-8", "-Dsun.stderr.encoding=UTF-8")
}

// garbage son las opciones del recolector G1. Con poca memoria basta con pedir pausas cortas;
// desde 4 GB se usan los valores que popularizó Aikar y recomienda PaperMC
// (https://docs.papermc.io/paper/aikars-flags/).
func garbage(major, heapMB int) []string {
	flags := []string{"-XX:+UseG1GC", "-XX:+ParallelRefProcEnabled", "-XX:MaxGCPauseMillis=200", "-XX:+UnlockExperimentalVMOptions", "-XX:+DisableExplicitGC"}
	if major >= 25 {
		flags = append(flags, "-XX:+UseCompactObjectHeaders") // ahorra memoria en cada objeto
	}
	if heapMB < tunedHeapMB {
		return flags
	}
	newSize, maxNew, region, reserve, occupancy := 30, 40, 8, 20, 15
	if heapMB > largeHeapMB {
		newSize, maxNew, region, reserve, occupancy = 40, 50, 16, 15, 20
	}
	return append(flags,
		"-XX:+AlwaysPreTouch", "-XX:+PerfDisableSharedMem",
		fmt.Sprintf("-XX:G1NewSizePercent=%d", newSize), fmt.Sprintf("-XX:G1MaxNewSizePercent=%d", maxNew),
		fmt.Sprintf("-XX:G1HeapRegionSize=%dM", region), fmt.Sprintf("-XX:G1ReservePercent=%d", reserve),
		fmt.Sprintf("-XX:InitiatingHeapOccupancyPercent=%d", occupancy),
		"-XX:G1HeapWastePercent=5", "-XX:G1MixedGCCountTarget=4", "-XX:G1MixedGCLiveThresholdPercent=90",
		"-XX:G1RSetUpdatingPauseTimePercent=5", "-XX:SurvivorRatio=32", "-XX:MaxTenuringThreshold=1",
	)
}

var (
	// extraPattern son las formas admitidas. Sin barras ni comillas no hay rutas ni programas.
	extraPattern = regexp.MustCompile(`^-(XX:[+-][A-Za-z0-9]+|XX:[A-Za-z0-9]+=[A-Za-z0-9.%]+|Xss\d+[kKmM]|Xmn\d+[kKmMgG]|D[A-Za-z][A-Za-z0-9_.-]*(=[A-Za-z0-9_.,-]*)?|-enable-native-access=ALL-UNNAMED|-add-modules=[A-Za-z.]+)$`)
	// blocked son opciones con esa forma que ejecutan programas, leen otros archivos de
	// opciones, abren puertos de control o pisan la memoria que ya fija el ajuste de RAM.
	blocked = regexp.MustCompile(`(?i)^-(XX:(OnError|OnOutOfMemoryError|Flags|VMOptionsFile|.*Heap(Size|Dump).*|.*RAMPercentage|.*RAMFraction|MaxRAM|[+-]?EnableDynamicAgentLoading|[+-]?ShowMessageBoxOnError|.*File|.*Path)\b|Dcom\.sun\.management|Djava\.(rmi|security|class|library|home|system)|Djdk\.|Dlog4j\.|Dfile\.encoding|Dstd(in|out|err)\.)`)
	// argFileBlocked cubre opciones peligrosas que no necesita un @argfile de Forge/NeoForge
	// (agentes, depuración, memoria, registro a archivo o @argfile anidados).
	argFileBlocked = regexp.MustCompile(`(?i)^(@|-(Xm[sx]|javaagent|agentlib|agentpath|Xdebug|Xrunjdwp|Xbootclasspath|Xlog(gc)?(:|$)|XX:(StartFlightRecording|FlightRecorderOptions)\b))`)
)

// ParseExtra separa y comprueba las opciones escritas a mano. No pasan por un shell.
func ParseExtra(text string) ([]string, error) {
	flags := strings.Fields(text)
	for _, flag := range flags {
		if strings.HasPrefix(flag, "-Xmx") || strings.HasPrefix(flag, "-Xms") {
			return nil, errors.New("la memoria se cambia en el ajuste de RAM, no con -Xmx ni -Xms")
		}
		if !extraPattern.MatchString(flag) || blocked.MatchString(flag) {
			return nil, fmt.Errorf("la opción de Java %q no se admite", flag)
		}
	}
	return flags, nil
}

// CheckArgFile revisa un archivo @argfile (win_args.txt o unix_args.txt) antes de pasarlo a
// Java y rechaza banderas bloqueadas o archivos @ anidados.
func CheckArgFile(data []byte) error {
	if bytes.IndexByte(data, 0) >= 0 {
		return errors.New("el archivo de opciones de Java contiene caracteres nulos")
	}
	isSpace := func(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' }
	for i := 0; i < len(data); {
		for i < len(data) && isSpace(data[i]) {
			i++
		}
		if i >= len(data) {
			break
		}
		if data[i] == '#' {
			for i < len(data) && data[i] != '\n' {
				i++
			}
			continue
		}
		var tok strings.Builder
		for i < len(data) && !isSpace(data[i]) && data[i] != '#' {
			if c := data[i]; c == '"' || c == '\'' {
				i++
				closed := false
				for i < len(data) {
					if data[i] == '\\' {
						i++
						if i >= len(data) {
							break
						}
						switch data[i] {
						case 'n':
							tok.WriteByte('\n')
							i++
						case 'r':
							tok.WriteByte('\r')
							i++
						case 't':
							tok.WriteByte('\t')
							i++
						case 'f':
							tok.WriteByte('\f')
							i++
						case '\r', '\n':
							if data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' {
								i += 2
							} else {
								i++
							}
							for i < len(data) && (data[i] == ' ' || data[i] == '\t') {
								i++
							}
						default:
							tok.WriteByte(data[i])
							i++
						}
						continue
					}
					if data[i] == c {
						i++
						closed = true
						break
					}
					tok.WriteByte(data[i])
					i++
				}
				if !closed {
					return errors.New("el archivo de opciones de Java tiene una comilla sin cerrar")
				}
				continue
			}
			tok.WriteByte(data[i])
			i++
		}
		if t := tok.String(); argFileBlocked.MatchString(t) || blocked.MatchString(t) {
			return fmt.Errorf("el archivo de opciones de Java contiene una opción no permitida: %q", t)
		}
	}
	return nil
}

// Footprint calcula la memoria total que ocupará el proceso: Java usa bastante más que la que se
// da al juego (código, hilos, red).
func Footprint(heapMB int) int { return heapMB + max(512, heapMB/4) }

// HeapFor es la inversa de Footprint: cuánto se puede dar al juego sin pasar de limitMB.
func HeapFor(limitMB int) int { return min(limitMB-512, limitMB*4/5) }

// Suggest propone la memoria para el juego según el software y la del equipo, dejando sitio
// para el sistema.
func Suggest(mods bool, totalMB int) int {
	want := 3072
	if mods {
		want = 6144
	}
	if totalMB <= 0 {
		return want
	}
	room := HeapFor(totalMB*3/5) / 512 * 512
	return max(min(want, room), 1024)
}
