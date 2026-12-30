package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/windows"

	"github.com/skulls562/colmena/internal/api"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/safepath"
)

const (
	// maxPlace deja sitio a las rutas de dentro: Java y muchos plugins no pasan de 260 caracteres.
	maxPlace   = 120
	maxFolders = 1000
)

// places son las carpetas de este Windows que la dueña del equipo puede elegir para los servidores.
type places struct{}

func newPlaces() instance.Places { return places{} }

func newFolders() api.Folders { return places{} }

func badDir(format string, args ...any) error { return fault.Invalid("dir", format, args...) }

var localPath = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// local valida la forma de la ruta y que su disco sea de este equipo, sin tocarla: abrir una ruta de red mandaría las
// credenciales del usuario a ese servidor.
func local(dir string) (string, error) {
	if !localPath.MatchString(dir) || strings.ContainsFunc(dir, unicode.IsControl) {
		return "", badDir("escribe una ruta completa de este equipo, como D:\\Servidores")
	}
	root := strings.ToUpper(dir[:1]) + `:\`
	if len(dir) > len(root) {
		if _, err := safepath.Clean(strings.TrimLeft(dir[len(root):], `\/`)); err != nil && strings.Trim(dir[len(root):], `\/`) != "" {
			return "", badDir("%v", err)
		}
	}
	name, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return "", err
	}
	switch windows.GetDriveType(name) {
	case windows.DRIVE_FIXED:
	case windows.DRIVE_REMOTE:
		return "", badDir("está en una unidad de red; elige un disco de este equipo")
	case windows.DRIVE_REMOVABLE, windows.DRIVE_CDROM:
		return "", badDir("está en un disco extraíble; elige uno fijo")
	default:
		return "", badDir("ese disco no existe o no se puede usar")
	}
	return filepath.Clean(root + dir[len(root):]), nil
}

// real resuelve uniones, unidades de «subst» y nombres cortos de lo que ya existe de una ruta, y le añade lo que falta.
func real(dir string) (string, error) {
	var rest []string
	for at := dir; ; at = filepath.Dir(at) {
		info, err := os.Stat(at)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) || filepath.Dir(at) == at {
				return "", badDir("no se puede entrar en esa carpeta")
			}
			rest = append(rest, filepath.Base(at))
			continue
		}
		if !info.IsDir() {
			return "", badDir("«%s» no es una carpeta", filepath.Base(at))
		}
		final, err := finalPath(at)
		if err != nil {
			return "", badDir("no se puede entrar en esa carpeta")
		}
		if err := permanentVolume(final); err != nil {
			return "", badDir("%v", err)
		}
		final = strings.TrimPrefix(final, `\\?\`)
		if !localPath.MatchString(final) {
			return "", badDir("la carpeta apunta fuera de los discos de este equipo")
		}
		for _, name := range slices.Backward(rest) {
			final = filepath.Join(final, name)
		}
		return final, nil
	}
}

func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

func (places) Check(dir string) (string, error) {
	dir, err := local(dir)
	if err != nil {
		return "", err
	}
	if dir, err = real(dir); err != nil {
		return "", err
	}
	if filepath.Dir(dir) == dir {
		return "", badDir("es la raíz del disco; elige una carpeta dentro")
	}
	if utf8.RuneCountInString(dir) > maxPlace {
		return "", badDir("la ruta es demasiado larga (máximo %d caracteres): los juegos necesitan sitio para las suyas", maxPlace)
	}
	for part := range strings.SplitSeq(dir[3:], `\`) {
		if low := strings.ToLower(part); strings.HasPrefix(low, "$") || strings.HasPrefix(low, ".colmena") || low == "system volume information" {
			return "", badDir("«%s» es una carpeta reservada", part)
		}
	}
	return dir, checkSystem(dir)
}

// checkSystem rechaza lo que es de Windows, de los programas o de otras personas.
func checkSystem(dir string) error {
	known := func(ids ...*windows.KNOWNFOLDERID) (out []string) {
		for _, id := range ids {
			if path, err := windows.KnownFolderPath(id, windows.KF_FLAG_DONT_VERIFY); err == nil && path != "" {
				out = append(out, path)
			}
		}
		return out
	}
	for _, d := range known(windows.FOLDERID_Windows, windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86, windows.FOLDERID_ProgramData) {
		if inside(d, dir) || inside(dir, d) {
			return badDir("es una carpeta de Windows o de los programas; elige otra")
		}
	}
	for _, d := range known(windows.FOLDERID_LocalAppData, windows.FOLDERID_RoamingAppData, windows.FOLDERID_LocalAppDataLow) {
		if inside(filepath.Dir(d), dir) {
			return badDir("AppData es la carpeta interna de los programas; elige otra")
		}
	}
	for _, name := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
		if d := os.Getenv(name); d != "" && inside(d, dir) {
			return badDir("está en OneDrive, que bloquea y sube los archivos del mundo mientras se juega; elige otra")
		}
	}
	profile := known(windows.FOLDERID_Profile)
	if len(profile) == 0 {
		return errors.New("no se pudo averiguar la carpeta del usuario")
	}
	if inside(dir, profile[0]) {
		return badDir("es tu carpeta de usuario entera; elige una carpeta dentro")
	}
	if inside(filepath.Dir(profile[0]), dir) && !inside(profile[0], dir) {
		return badDir("es de otro usuario de este equipo; elige otra")
	}
	for _, d := range known(windows.FOLDERID_Desktop, windows.FOLDERID_Documents, windows.FOLDERID_Downloads, windows.FOLDERID_Music,
		windows.FOLDERID_Pictures, windows.FOLDERID_Videos, windows.FOLDERID_SavedGames) {
		if inside(dir, d) {
			return badDir("es una de tus carpetas personales; elige una carpeta dentro")
		}
	}
	return nil
}

func (places) Prepare(dir string) error {
	dir, err := local(dir)
	if err != nil {
		return err
	}
	if err := noReparse(dir); err != nil {
		return err
	}
	_, err = os.Lstat(dir)
	fresh := errors.Is(err, os.ErrNotExist)
	if err := os.MkdirAll(dir, dataDirPerm); err != nil {
		return errors.New("no se puede crear: revisa que puedas escribir ahí")
	}
	// Quien llama ya comprobó que está vacía o que lo de dentro es de Colmena.
	err = closeDirNoFollow(dir)
	if err != nil && fresh {
		err = errors.Join(err, os.Remove(dir))
	}
	return err
}

func noReparse(dir string) error {
	for at := dir; ; at = filepath.Dir(at) {
		ptr, err := windows.UTF16PtrFromString(at)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(ptr)
		if err == nil {
			if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				return errors.New("es un enlace y no se puede usar")
			}
			if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
				return errors.New("no es una carpeta")
			}
		} else if !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && !errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return errors.New("no se puede comprobar la carpeta")
		}
		if filepath.Dir(at) == at {
			return nil
		}
	}
}

// Browse enseña las carpetas de una ruta; vacía, los discos fijos.
func (places) Browse(dir string) (api.FolderList, error) {
	out := api.FolderList{Folders: []api.FolderEntry{}}
	if dir == "" {
		drives, err := windows.GetLogicalDrives()
		if err != nil {
			return out, err
		}
		for n := range 26 {
			root := string(rune('A'+n)) + `:\`
			if drives&(1<<n) == 0 {
				continue
			}
			if _, err := local(root); err == nil {
				out.Folders = append(out.Folders, api.FolderEntry{Name: root, Path: root})
			}
		}
		return out, nil
	}
	dir, err := local(dir)
	if err != nil {
		return out, err
	}
	if dir, err = real(dir); err != nil {
		return out, err
	}
	if instance.InPlace(dir) { // puede ser el servidor de otra persona
		return out, badDir("esa carpeta es de un servidor de Colmena")
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		return out, badDir("no se puede entrar en esa carpeta")
	}
	out.Path = dir
	if up := filepath.Dir(dir); up != dir {
		out.Parent = up
	}
	const skip = windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_SYSTEM | windows.FILE_ATTRIBUTE_REPARSE_POINT
	for _, item := range items {
		full := filepath.Join(dir, item.Name())
		if !item.IsDir() || strings.HasPrefix(item.Name(), ".") {
			continue
		}
		name, err := windows.UTF16PtrFromString(full)
		if err != nil {
			continue
		}
		if attrs, err := windows.GetFileAttributes(name); err != nil || attrs&skip != 0 || instance.InPlace(full) {
			continue
		}
		if out.Folders = append(out.Folders, api.FolderEntry{Name: item.Name(), Path: full}); len(out.Folders) == maxFolders {
			break
		}
	}
	return out, nil
}

// CanOpen indica si lo que se abra se ve: como servicio, Colmena no tiene escritorio.
func (places) CanOpen() bool {
	var session uint32
	return windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) == nil && session != 0
}

// Open enseña una carpeta en el Explorador de Windows.
func (places) Open(dir string) error {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fault.Conflict("no se encuentra la carpeta; conecta su disco o revisa que siga donde estaba")
	}
	verb, err := windows.UTF16PtrFromString("explore") // solo abre carpetas: nunca ejecuta
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, name, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("abrir el Explorador: %w", err)
	}
	return nil
}
