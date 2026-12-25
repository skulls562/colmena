package main

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	startWait = 20 * time.Second
	stopWait  = 75 * time.Second // Colmena da 60 s a los servidores para guardar
	probeWait = 2 * time.Second
	pollEvery = 300 * time.Millisecond
)

// server es el Colmena de este equipo: quién escucha en su puerto, cómo se arranca y cómo se apaga.
type server struct {
	exe, data, listen string
	port              int
	https             bool
	say               texts
}

// ensure deja Colmena en marcha y devuelve la dirección del panel, solo si quien contesta es de esta misma cuenta.
func (s *server) ensure() (string, error) {
	if _, err := s.owner(); err != nil {
		return "", err
	}
	at, ok := s.answers()
	if !ok {
		if err := s.start(); err != nil {
			return "", err
		}
		for deadline := time.Now().Add(startWait); !ok; at, ok = s.answers() {
			if time.Now().After(deadline) {
				return "", fmt.Errorf(s.say.noAnswer, at)
			}
			time.Sleep(pollEvery)
		}
	}
	pid, err := s.owner() // otra vez: pudo ocuparlo otro mientras arrancaba
	if err == nil && pid == 0 {
		err = fmt.Errorf(s.say.foreign, s.port, "?", at)
	}
	return at, err
}

// answers dice si hay un Colmena en el puerto y en qué dirección. Cuando cifra, contesta 400 a una petición sin cifrar:
// así se sabe sin fiarse aquí de su certificado. De quién es el puerto lo mira owner.
func (s *server) answers() (string, bool) {
	at := fmt.Sprintf("http://127.0.0.1:%d", s.port)
	client := http.Client{Timeout: probeWait, Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}}
	resp, err := client.Get(at + "/api/health")
	if err != nil {
		return at, false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	resp.Body.Close()
	if resp.StatusCode == http.StatusBadRequest && strings.Contains(string(body), "HTTP request to an HTTPS server") {
		return fmt.Sprintf("https://127.0.0.1:%d", s.port), true
	}
	return at, resp.StatusCode == http.StatusOK
}

func (s *server) start() error {
	if info, err := os.Stat(s.exe); err != nil || info.IsDir() {
		return fmt.Errorf(s.say.noExe, s.exe)
	}
	args := []string{"serve", "--listen", s.listen}
	if s.https {
		args = append(args, "--https")
	}
	if s.data != "" {
		args = append(args, "--data", s.data)
	}
	cmd := exec.Command(s.exe, args...)
	cmd.Dir = filepath.Dir(s.exe)
	// Con su propia consola invisible y grupo de procesos: sobrevive a esta ventana y solo él recibe la señal de cierre.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// owner es el proceso que escucha donde llega el panel; 0 si no hay. Da error si no es el colmena.exe de esta
// aplicación en esta cuenta: otro programa podría ocupar el puerto e imitar la entrada para quedarse la contraseña.
func (s *server) owner() (uint32, error) {
	pids, err := listeners(uint16(s.port))
	if err != nil {
		return 0, err
	}
	var found uint32
	for _, pid := range pids {
		if path, ok := sameProgram(pid, s.exe); !ok {
			return 0, fmt.Errorf(s.say.foreign, s.port, fmt.Sprintf("%s %d", filepath.Base(path), pid), fmt.Sprintf("http://127.0.0.1:%d", s.port))
		}
		found = pid
	}
	return found, nil
}

// canonicalPath resuelve enlaces, uniones y nombres cortos 8.3 para comparar rutas de ejecutables.
func canonicalPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	p, err := windows.UTF16PtrFromString(abs)
	if err != nil {
		return abs
	}
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			return real
		}
		return abs
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || n == 0 || n >= uint32(len(buf)) {
		return abs
	}
	return strings.TrimPrefix(windows.UTF16ToString(buf[:n]), `\\?\`)
}

// sameProgram dice la ruta del programa de un proceso y si es exactamente wantExe de esta misma cuenta. De uno ajeno,
// Windows no da el dueño: sin respuesta, no es de fiar.
func sameProgram(pid uint32, wantExe string) (string, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "?", false
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "?", false
	}
	path := windows.UTF16ToString(buf[:size])
	var token windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token); err != nil {
		return path, false
	}
	defer token.Close()
	theirs, err := token.GetTokenUser()
	if err != nil {
		return path, false
	}
	mine, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return path, false
	}
	return path, windows.EqualSid(theirs.User.Sid, mine.User.Sid) && strings.EqualFold(canonicalPath(path), canonicalPath(wantExe))
}

var tcpTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

var loopbackV4 = netip.AddrFrom4([4]byte{127, 0, 0, 1})

func reachesLoopbackV4(addr []byte) bool {
	ip, ok := netip.AddrFromSlice(addr)
	if !ok {
		return false
	}
	ip = ip.Unmap()
	return ip.IsUnspecified() || ip == loopbackV4
}

// listeners son los procesos que escuchan en un puerto donde llega 127.0.0.1.
func listeners(port uint16) ([]uint32, error) {
	var out []uint32
	for _, t := range []struct{ family, row, addr, addrLen, port, pid int }{
		{windows.AF_INET, 24, 4, 4, 8, 20},
		{windows.AF_INET6, 56, 0, 16, 20, 52},
	} {
		table, err := readTable(t.family)
		if err != nil {
			return nil, err
		}
		for n := range int(binary.LittleEndian.Uint32(table)) {
			row := table[4+n*t.row:][:t.row]
			if binary.BigEndian.Uint16(row[t.port:]) != port {
				continue
			}
			addr := row[t.addr:][:t.addrLen]
			if reachesLoopbackV4(addr) {
				out = append(out, binary.LittleEndian.Uint32(row[t.pid:]))
			}
		}
	}
	return out, nil
}

func readTable(family int) ([]byte, error) {
	const listenersOnly = 3 // TCP_TABLE_OWNER_PID_LISTENER
	size := uint32(16 << 10)
	for range 5 { // puede crecer entre una llamada y la siguiente
		buf := make([]byte, size)
		code, _, _ := tcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), listenersOnly, 0)
		if code == 0 {
			return buf, nil
		}
		if err := syscall.Errno(code); err != windows.ERROR_INSUFFICIENT_BUFFER {
			return nil, err
		}
	}
	return nil, windows.ERROR_INSUFFICIENT_BUFFER
}

var (
	attachConsole = kernel32.NewProc("AttachConsole")
	freeConsole   = kernel32.NewProc("FreeConsole")
)

var errNotStopped = errors.New("sigue apagando")

// installed dice si lo que hay en marcha es el colmena.exe de esta aplicación, y no otro que tenga la persona.
func (s *server) installed() bool {
	pid, err := s.owner()
	return err == nil && pid != 0
}

// stop pide a Colmena que se apague, enviando CTRL_BREAK solo a su grupo de procesos: guarda los mundos y apaga los
// servidores. Nunca lo mata ni manda Ctrl+C al grupo 0.
func (s *server) stop(ctx context.Context) error {
	pid, err := s.owner()
	if err != nil || pid == 0 {
		return err
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	freeConsole.Call()
	if ok, _, err := attachConsole.Call(uintptr(pid)); ok == 0 {
		return fmt.Errorf("AttachConsole: %w", err)
	}
	err = windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, pid)
	freeConsole.Call()
	if err != nil {
		return err
	}
	for deadline := time.Now().Add(stopWait); time.Now().Before(deadline) && ctx.Err() == nil; {
		if event, _ := windows.WaitForSingleObject(h, uint32(pollEvery.Milliseconds())); event == windows.WAIT_OBJECT_0 {
			return nil
		}
	}
	return errNotStopped
}
