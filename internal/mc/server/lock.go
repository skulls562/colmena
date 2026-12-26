package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/safepath"
)

const (
	// LockFile anota qué se instaló. Va en la carpeta de la instancia para que las copias de
	// seguridad lo lleven: al restaurar, vuelve la versión que había.
	LockFile   = "colmena.lock.json"
	lockSchema = 1
	// maxFile es lo más que se lee de un archivo de la instancia y maxLock, de LockFile, que con
	// un modpack anota cientos de mods.
	maxFile  = 1 << 20
	maxLock  = 8 << 20
	filePerm = 0o640
)

// Installed es el servidor instalado en una instancia.
type Installed struct {
	Software  string `json:"software"`
	MCVersion string `json:"mc_version"`
	Build     string `json:"build"`
	JavaMajor int    `json:"java_major"`
	Launch    Launch `json:"launch"`
	// Applied son los ajustes de la plantilla ya escritos en server.properties. Solo se vuelven
	// a escribir si cambian; así no pisan lo que se edite en el archivo.
	Applied     map[string]string `json:"applied"`
	InstalledAt time.Time         `json:"installed_at"`
	// RealIP indica que Colmena encendió la opción de Paper para recibir la dirección real (ver realip.go).
	RealIP bool `json:"real_ip,omitempty"`
}

// Launch dice qué se arranca: un jar o, en Forge y NeoForge modernos, un archivo de opciones por
// sistema operativo que dejó su instalador.
type Launch struct {
	Jar       string `json:"jar,omitempty"`
	ArgsDir   string `json:"args_dir,omitempty"`
	LogConfig string `json:"log_config,omitempty"`
}

// Secciones de LockFile. Cada una es de un módulo; las demás se conservan al escribir.
const (
	keySchema    = "schema"
	keyMinecraft = "minecraft"
)

// lockMu evita que dos escrituras a la vez se pisen las secciones. Son archivos pequeños: basta
// uno para todas las instancias.
var lockMu sync.Mutex

// ErrNotInstalled indica que la instancia no tiene un servidor instalado.
var ErrNotInstalled = errors.New("el servidor no está instalado; vuelve a instalarlo")

// ReadLock lee lo instalado. El archivo está al alcance de quien edita los de la instancia, así
// que se comprueba todo antes de usarlo.
func ReadLock(root *os.Root) (Installed, error) {
	var i Installed
	switch found, err := ReadSection(root, keyMinecraft, &i); {
	case err != nil:
		return Installed{}, err
	case !found || i.check() != nil:
		return Installed{}, errLock
	}
	return i, nil
}

func readSections(root *os.Root) (map[string]json.RawMessage, error) {
	data, err := readLimited(root, LockFile, maxLock)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotInstalled
	}
	if err != nil {
		return nil, errLock
	}
	var all map[string]json.RawMessage
	var schema int
	if json.Unmarshal(data, &all) != nil || json.Unmarshal(all[keySchema], &schema) != nil || schema != lockSchema {
		return nil, errLock
	}
	return all, nil
}

// ReadSection lee en into la sección name de LockFile. found es false si no está. Lo que trae lo
// pudo escribir el juego: quien llama tiene que comprobarlo.
func ReadSection(root *os.Root, name string, into any) (found bool, err error) {
	all, err := readSections(root)
	if err != nil {
		return false, err
	}
	raw, ok := all[name]
	if !ok {
		return false, nil
	}
	if json.Unmarshal(raw, into) != nil {
		return false, errLock
	}
	return true, nil
}

// WriteSections cambia algunas secciones de LockFile y conserva las demás; nil quita la suya. El
// servidor tiene que estar instalado.
func WriteSections(root *os.Root, sections map[string]any) error {
	lockMu.Lock()
	defer lockMu.Unlock()
	all, err := readSections(root)
	if err != nil {
		return err
	}
	return writeSections(root, all, sections)
}

func writeSections(root *os.Root, all map[string]json.RawMessage, changes map[string]any) error {
	for name, value := range changes {
		if value == nil {
			delete(all, name)
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		all[name] = raw
	}
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	if len(data) >= maxLock { // después no se podría leer
		return fault.TooLarge("hay demasiado contenido instalado para anotarlo en %s", LockFile)
	}
	return replace(root, LockFile, append(data, '\n'))
}

var errLock = fmt.Errorf("%s está dañado; vuelve a instalar el servidor", LockFile)

func expectedArgsDir(software, mc, build string) string {
	if build == "" || strings.Contains(build, "..") || strings.ContainsAny(build, `/\`) {
		return ""
	}
	switch software {
	case versions.NeoForge:
		return "libraries/net/neoforged/neoforge/" + build
	case versions.Forge:
		return "libraries/net/minecraftforge/forge/" + mc + "-" + build
	}
	return ""
}

func (i Installed) check() error {
	if _, ok := versions.Find(i.Software); !ok || !versions.IsRelease(i.MCVersion) || i.JavaMajor < 8 {
		return errLock
	}
	if (i.Launch.Jar == "") == (i.Launch.ArgsDir == "") {
		return errLock
	}
	for _, p := range []string{i.Launch.Jar, i.Launch.ArgsDir, i.Launch.LogConfig} {
		if p == "" {
			continue
		}
		if clean, err := safepath.Clean(p); err != nil || clean != p || p == "." {
			return errLock
		}
	}
	if i.Launch.ArgsDir != "" {
		want := expectedArgsDir(i.Software, i.MCVersion, i.Build)
		if want == "" || i.Launch.ArgsDir != want {
			return errLock
		}
	}
	if i.Launch.LogConfig != "" && i.Launch.LogConfig != logConfig {
		return errLock
	}
	if i.Launch.Jar != "" && (strings.HasPrefix(i.Launch.Jar, "-") || strings.HasPrefix(i.Launch.Jar, "@")) {
		return errLock
	}
	return nil
}

func writeLock(root *os.Root, i Installed) error {
	lockMu.Lock()
	defer lockMu.Unlock()
	all, err := readSections(root)
	if err != nil { // no hay, o está dañado y se está reinstalando
		all = map[string]json.RawMessage{}
	}
	return writeSections(root, all, map[string]any{keySchema: lockSchema, keyMinecraft: i})
}

// readFile lee un archivo pequeño de la instancia. El juego puede haber puesto ahí cualquier
// cosa: una tubería colgaría a quien la abra y un archivo enorme agotaría la memoria.
func readFile(root *os.Root, name string) ([]byte, error) { return readLimited(root, name, maxFile) }

func readLimited(root *os.Root, name string, limit int64) ([]byte, error) {
	f, _, err := archive.OpenRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, fault.TooLarge("%s es demasiado grande", name)
	}
	return data, err
}

// replace escribe un archivo de una vez: un corte deja el anterior entero.
func replace(root *os.Root, name string, data []byte) error {
	tmp := name + ".nuevo"
	if err := root.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return err
	}
	defer root.Remove(tmp) //nolint:errcheck // tras renombrar ya no existe
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

// with devuelve una copia con otros ajustes aplicados.
func (i Installed) with(applied map[string]string) Installed {
	i.Applied = maps.Clone(applied)
	return i
}

// ReplaceFile escribe un archivo de la instancia de una vez: un corte deja el anterior entero.
func ReplaceFile(root *os.Root, name string, data []byte) error { return replace(root, name, data) }
