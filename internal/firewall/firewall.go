// Package firewall deja que los jugadores de la red local lleguen a los servidores: en Windows, sin una regla
// del Firewall, otro equipo de la wifi solo ve «connection timed out».
package firewall

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	winfiles "github.com/skulls562/colmena/packaging/windows"
)

// Puertos de juego que se abren de una vez: el habitual y los siguientes, que son los que se reparten.
const (
	firstPort = 25565
	lastPort  = 25600
)

// runner ejecuta PowerShell con el script; elevated pide permiso de administrador y no espera el resultado.
type runner func(ctx context.Context, encoded string, elevated bool) (output string, err error)

// Service consulta y crea la regla.
type Service struct {
	exe, runtimes string
	run           runner
}

// Ports son los puertos que debe cubrir la regla: el bloque habitual más los de juego que queden fuera.
func Ports(games []int) []string {
	out := []string{strconv.Itoa(firstPort) + "-" + strconv.Itoa(lastPort)}
	games = slices.Clone(games)
	slices.Sort(games)
	for _, p := range slices.Compact(games) {
		if p < firstPort || p > lastPort {
			out = append(out, strconv.Itoa(p))
		}
	}
	return out
}

// programs son los que abren un puerto de juego: Colmena y los Java que ha descargado (sin portería escucha
// el propio juego).
func (s *Service) programs() []string {
	out := []string{s.exe}
	_ = filepath.WalkDir(s.runtimes, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.EqualFold(d.Name(), "java.exe") {
			out = append(out, path)
		}
		return nil // sin carpeta todavía no hay ninguno
	})
	return out
}

// Allowed dice si ya pueden entrar desde la red local a esos puertos.
func (s *Service) Allowed(ctx context.Context, games []int) (bool, error) {
	out, err := s.run(ctx, encode(command("EstadoJuego", s.programs(), Ports(games))), false)
	return strings.TrimSpace(out) == "si", err
}

// Allow pide permiso de administrador y crea la regla. Vuelve sin esperar la respuesta del aviso de Windows.
func (s *Service) Allow(ctx context.Context, games []int) error {
	_, err := s.run(ctx, encode(command("CrearReglaJuego", s.programs(), Ports(games))), true)
	return err
}

// quote escribe un texto literal de PowerShell, que también toma como comillas las tipográficas.
func quote(s string) string {
	for _, q := range []string{"'", "\u2018", "\u2019", "\u201a", "\u201b"} {
		s = strings.ReplaceAll(s, q, q+q)
	}
	return "'" + s + "'"
}

// command es integracion.ps1 entero con sus argumentos: sin archivo de por medio, nadie puede cambiarlo antes
// de que se ejecute como administrador. Va sin comentarios para caber en la línea de órdenes.
func command(action string, programs, ports []string) string {
	var body strings.Builder
	for line := range strings.Lines(strings.TrimPrefix(winfiles.Integracion, "\ufeff")) {
		if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
			body.WriteString(strings.TrimRight(line, "\r\n") + "\n")
		}
	}
	return "$ProgressPreference = 'SilentlyContinue'\n& {\n" + body.String() + "} -Accion " + action +
		" -Programas " + quote(strings.Join(programs, "|")) + " -Puertos " + quote(strings.Join(ports, ","))
}

// encode es lo que espera «powershell -EncodedCommand».
func encode(script string) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(script)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return base64.StdEncoding.EncodeToString(b)
}
