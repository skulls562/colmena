package isolate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Landlock deja que un proceso sin privilegios renuncie a casi todos los archivos del equipo, él y sus hijos,
// sin vuelta atrás. Lo tiene que hacer el propio proceso antes de convertirse en el juego: Colmena se ejecuta a
// sí misma como ayudante, el ayudante se encierra y luego hace exec. Así el PID, el grupo, el cgroup y las
// tuberías son los de siempre.

const (
	confineArg = "__colmena-confine"
	// reportFD es por donde el ayudante cuenta por qué no pudo lanzar el juego. Se cierra solo con el exec.
	reportFD = 3

	// La casa y el temporal del juego van dentro de su carpeta. «juego/» no choca con lo que Colmena guarda
	// en .colmena, y nada de eso entra en las copias ni en el explorador.
	gameHome = ".colmena/juego/casa"
	gameTemp = ".colmena/juego/tmp"

	// Versiones de Landlock que cambian algo aquí.
	abiRename   = 2 // mover archivos entre carpetas; sin ella no se puede guardar un mundo
	abiTruncate = 3 // impedir que vacíe archivos ajenos
	abiScopes   = 6 // impedir que mande señales fuera o use sus sockets abstractos

	maxLinkScan  = 4000
	maxLinkDepth = 3
	maxLinksSaid = 5
)

type access int

const (
	readOnly  access = iota // leer y ejecutar
	readWrite               // todo
	device                  // leer y escribir, sin crear
)

const (
	rightsRead = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR
	rightsFile = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE
	rightsDev  = unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE
	// Todos los de la versión 3, que son los que se controlan.
	rightsAll = unix.LANDLOCK_ACCESS_FS_TRUNCATE<<1 - 1
)

// systemPaths es lo que necesita cualquier programa: bibliotecas, configuración del sistema y /proc. Leer lo de
// otros procesos en /proc lo impide el núcleo al estar confinado. Lo que no exista se salta.
var systemPaths = []string{
	"/usr", "/lib", "/lib32", "/lib64", "/libx32", "/bin", "/sbin", "/etc", "/proc", "/sys", "/nix/store", "/gnu/store",
	"/var/cache/fontconfig", "/var/lib/ca-certificates",
}

var devices = []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom"}

type grant struct {
	Path   string
	Access access
	// Optional se salta si la ruta no existe.
	Optional bool
}

// plan es lo que Colmena manda a su ayudante.
type plan struct {
	ABI    int
	Parent int
	Grants []grant
}

// landlockABI pregunta al núcleo qué versión tiene.
func landlockABI() (int, error) {
	v, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0, errno
	}
	return int(v), nil
}

func confinement(o Options) (Confinement, int) {
	if !o.Confine {
		return Confinement{Level: LevelOff}, 0
	}
	abi, err := landlockABI()
	switch {
	case errors.Is(err, unix.EOPNOTSUPP):
		return Confinement{LevelMissing, "Landlock está apagado en este núcleo (falta «landlock» en la opción lsm= de arranque)"}, 0
	case err != nil:
		return Confinement{LevelMissing, "el núcleo no tiene Landlock, que llegó con Linux 5.13 y aquí hace falta el de 5.19: " + err.Error()}, 0
	case abi < abiRename:
		return Confinement{LevelMissing, fmt.Sprintf("el Landlock de este núcleo es la versión %d y hace falta la %d (Linux 5.19)", abi, abiRename)}, 0
	case abi < abiTruncate:
		return Confinement{Level: LevelPartial}, abi
	}
	return Confinement{Level: LevelFull}, abi
}

// confinementWarning es lo que se dice al encender cada juego si no queda confinado del todo.
func confinementWarning(c Confinement) string {
	switch c.Level {
	case LevelMissing:
		return "este juego no corre confinado: sus plugins y mods pueden leer los datos de Colmena y los de otras instancias. " + c.Detail
	case LevelPartial:
		return "este juego corre confinado, pero con este núcleo un plugin malicioso aún podría vaciar archivos de Colmena sin leerlos; se arregla con Linux 6.2 o posterior"
	case LevelOff:
		return "este juego no corre confinado porque Colmena se arrancó con --no-confine: sus plugins y mods pueden leer los datos de Colmena y los de otras instancias"
	}
	return ""
}

// confine prepara el lanzamiento a través del ayudante.
func (i *linuxIsolator) confine(spec Spec) (Spec, []string, error) {
	program, err := exec.LookPath(spec.Command)
	if err != nil {
		return spec, nil, err
	}
	if spec.Root == "" {
		return spec, nil, errors.New("falta la carpeta del juego")
	}
	root, err := filepath.EvalSymlinks(spec.Root)
	if err != nil {
		return spec, nil, err
	}
	if name := linkedSecret(root, i.opts.Secrets); name != "" {
		return spec, nil, fmt.Errorf("«%s», dentro de la carpeta del juego, es otro nombre de un archivo secreto de Colmena: bórralo antes de encenderlo", name)
	}
	if err := prepareGameDirs(root); err != nil {
		return spec, nil, fmt.Errorf("preparar la carpeta temporal del juego: %w", err)
	}
	grants, err := i.grants(program, root)
	if err != nil {
		return spec, nil, err
	}
	data, err := json.Marshal(plan{ABI: i.abi, Parent: os.Getpid(), Grants: grants})
	if err != nil {
		return spec, nil, err
	}
	home, temp := filepath.Join(root, filepath.FromSlash(gameHome)), filepath.Join(root, filepath.FromSlash(gameTemp))
	args := spec.Args
	if _, ok := javaHome(program); ok { // Java no mira TMPDIR, y busca la casa en /etc/passwd
		args = append([]string{"-Djava.io.tmpdir=" + temp, "-Duser.home=" + home}, args...)
	}
	spec.Command, spec.Args = "/proc/self/exe", append([]string{confineArg, string(data), program}, args...)
	spec.Env = append(slices.Clone(spec.Env), "HOME="+home, "TMPDIR="+temp)
	return spec, strayLinks(root, grants), nil
}

// grants son las rutas que verá el juego; todo lo demás queda cerrado.
func (i *linuxIsolator) grants(program, root string) ([]grant, error) {
	out := []grant{{Path: root, Access: readWrite}}
	for _, p := range devices {
		out = append(out, grant{p, device, true})
	}
	hidden := realPaths(i.opts.Hidden)
	for _, p := range hidden {
		if inside(root, p) {
			return nil, fmt.Errorf("«%s» está dentro de la carpeta del juego y no puede verla ningún juego", p)
		}
	}
	readable := slices.Clone(systemPaths)
	readable = append(readable, program)
	if home, ok := javaHome(program); ok {
		readable = append(readable, home)
	}
	if dns := resolverPath(); dns != "" {
		readable = append(readable, dns)
	}
	for _, p := range readable {
		for _, kept := range without(p, hidden) {
			out = append(out, grant{kept, readOnly, true})
		}
	}
	return out, nil
}

// javaLibraries distingue la carpeta de un Java de otra cualquiera con un bin/java, como la casa de alguien: esa
// no se puede abrir entera.
var javaLibraries = []string{"lib/modules", "lib/rt.jar", "jre/lib/rt.jar"}

// javaHome dice dónde está instalado Java si program es su lanzador: necesita sus bibliotecas.
func javaHome(program string) (string, bool) {
	real, err := filepath.EvalSymlinks(program)
	if err != nil || filepath.Base(real) != "java" || filepath.Base(filepath.Dir(real)) != "bin" {
		return "", false
	}
	home := filepath.Dir(filepath.Dir(real))
	return home, slices.ContainsFunc(javaLibraries, func(name string) bool {
		_, err := os.Stat(filepath.Join(home, name))
		return err == nil
	})
}

// resolverPath es dónde está de verdad /etc/resolv.conf si es un enlace: sin él no hay nombres de Internet. Se da
// la carpeta porque el sistema cambia ese archivo por otro nuevo al cambiar de red.
func resolverPath() string {
	real, err := filepath.EvalSymlinks("/etc/resolv.conf")
	if err != nil {
		return ""
	}
	if dir := filepath.Dir(real); strings.HasPrefix(dir, "/run/") {
		return dir
	}
	return real
}

// realPaths añade a cada ruta su destino si pasa por enlaces.
func realPaths(paths []string) []string {
	var out []string
	for _, p := range paths {
		if p == "" {
			continue
		}
		out = append(out, filepath.Clean(p))
		if real, err := filepath.EvalSymlinks(p); err == nil && real != filepath.Clean(p) {
			out = append(out, real)
		}
	}
	return out
}

// inside indica si child es parent o está dentro.
func inside(parent, child string) bool {
	return parent == child || parent == "/" || strings.HasPrefix(child, parent+"/")
}

// without devuelve lo que hay que permitir para ver path menos lo oculto. Landlock solo sabe sumar permisos: si
// algo oculto cae dentro, se permite lo demás una entrada a una.
func without(path string, hidden []string) []string {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil // no existe
	}
	touched := false
	for _, h := range hidden {
		if h == real {
			return nil
		}
		touched = touched || inside(real, h)
	}
	if !touched {
		return []string{real}
	}
	entries, err := os.ReadDir(real)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink == 0 { // a donde apunte un enlace ya se llega, o no, por su propia ruta
			out = append(out, without(filepath.Join(real, e.Name()), hidden)...)
		}
	}
	return out
}

// prepareGameDirs crea la casa del juego y vacía su temporal. Con os.Root, un enlace que pusiera el juego no
// lleva a borrar nada de fuera.
func prepareGameDirs(root string) error {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := dir.RemoveAll(gameTemp); err != nil {
		return err
	}
	return errors.Join(dir.MkdirAll(gameHome, 0o700), dir.MkdirAll(gameTemp, 0o700))
}

// linkedSecret busca otro nombre (un enlace duro) de un secreto dentro de root. Un juego confinado no los puede
// crear, pero uno de antes de confinar sí pudo dejarlos.
func linkedSecret(root string, secrets []string) string {
	type file struct{ dev, ino uint64 }
	wanted := map[file]bool{}
	for _, path := range realPaths(secrets) {
		var st unix.Stat_t
		if err := unix.Stat(path, &st); err == nil && st.Nlink > 1 {
			wanted[file{uint64(st.Dev), st.Ino}] = true //nolint:unconvert // el tipo cambia con la arquitectura
		}
	}
	if len(wanted) == 0 {
		return ""
	}
	found := ""
	_ = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return nil
		}
		var st unix.Stat_t
		if unix.Lstat(path, &st) == nil && wanted[file{uint64(st.Dev), st.Ino}] { //nolint:unconvert // igual
			found, _ = filepath.Rel(root, path)
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// strayLinks avisa de los enlaces de la carpeta del juego que llevan a sitios que ya no podrá abrir, como un mundo
// en otro disco. Mira poco: es una ayuda, no un control.
func strayLinks(root string, grants []grant) []string {
	var out []string
	seen := 0
	_ = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if seen++; seen > maxLinkScan || len(out) >= maxLinksSaid {
			return fs.SkipAll
		}
		rel, _ := filepath.Rel(root, path)
		if e.IsDir() && strings.Count(rel, "/") >= maxLinkDepth {
			return fs.SkipDir
		}
		if e.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		target, err := filepath.EvalSymlinks(path)
		if err == nil && !slices.ContainsFunc(grants, func(g grant) bool { return inside(g.Path, target) }) {
			out = append(out, fmt.Sprintf("«%s» es un enlace a %s y el juego, confinado a su carpeta, no puede abrirlo: "+
				"mueve ahí los archivos o monta esa carpeta con «mount --bind» (docs/SEGURIDAD.md)", rel, target))
		}
		return nil
	})
	return out
}

// MaybeRunHelper atiende el modo ayudante, que encierra este proceso y lo convierte en el juego. Debe llamarse al
// principio de main (y de TestMain en las pruebas).
func MaybeRunHelper() {
	if len(os.Args) < 4 || os.Args[1] != confineArg {
		return
	}
	// Landlock y la señal de muerte del padre son de cada hilo: todo tiene que pasar en el que hace exec.
	runtime.LockOSThread()
	syscall.CloseOnExec(reportFD)
	err := becomeGame(os.Args[2], os.Args[3:])
	fmt.Fprint(os.NewFile(reportFD, "informe"), err) // solo se llega aquí si algo falló
	os.Exit(1)
}

func becomeGame(encoded string, argv []string) error {
	var p plan
	if err := json.Unmarshal([]byte(encoded), &p); err != nil {
		return err
	}
	if err := restrict(p.ABI, p.Grants); err != nil {
		return fmt.Errorf("confinar el juego: %w", err)
	}
	// La que puso Colmena era del primer hilo y no sobrevive a un exec desde otro.
	if err := unix.Prctl(unix.PR_SET_PDEATHSIG, uintptr(unix.SIGKILL), 0, 0, 0); err != nil {
		return fmt.Errorf("atar el juego a Colmena: %w", err)
	}
	if os.Getppid() != p.Parent {
		return errors.New("Colmena se cerró")
	}
	return syscall.Exec(argv[0], argv, os.Environ())
}

// restrict encierra a este hilo, y a lo que ejecute, en las rutas permitidas.
func restrict(abi int, grants []grant) error {
	handled := uint64(rightsAll)
	if abi < abiTruncate {
		handled &^= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	attr := unix.LandlockRulesetAttr{Handled_access_fs: handled}
	if abi >= abiScopes {
		attr.Scoped = unix.LANDLOCK_SCOPE_SIGNAL | unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
	}
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if errno != 0 {
		return errno
	}
	ruleset := int(fd)
	defer unix.Close(ruleset)
	for _, g := range grants {
		if err := allow(ruleset, handled, g); err != nil {
			return fmt.Errorf("%s: %w", g.Path, err)
		}
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(ruleset), 0, 0); errno != 0 {
		return errno
	}
	return nil
}

func allow(ruleset int, handled uint64, g grant) error {
	fd, err := unix.Open(g.Path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		if g.Optional {
			return nil
		}
		return err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	rights := map[access]uint64{readOnly: rightsRead, readWrite: rightsAll, device: rightsDev}[g.Access] & handled
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		rights &= rightsFile // el núcleo rechaza permisos de carpeta sobre un archivo
	}
	rule := unix.LandlockPathBeneathAttr{Allowed_access: rights, Parent_fd: int32(fd)}
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(ruleset), unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
		return errno
	}
	return nil
}

// helperFailure espera a que el ayudante se convierta en el juego. Devuelve lo que contó si no pudo.
func helperFailure(report *os.File) error {
	defer report.Close()
	text, err := io.ReadAll(io.LimitReader(report, 4096))
	if err != nil {
		return err
	}
	if len(text) > 0 {
		return errors.New(string(text))
	}
	return nil
}
