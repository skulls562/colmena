package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/task"
)

// Carpetas de los servidores: solo la dueña del equipo, y solo donde el sistema lo permite (Windows).

// Folders enseña y abre carpetas de este equipo.
type Folders interface {
	Browse(dir string) (FolderList, error)
	CanOpen() bool
	Open(dir string) error
}

// FolderList son las carpetas que hay dentro de otra. Path vacía son los discos.
type FolderList struct {
	Path    string        `json:"path"`
	Parent  string        `json:"parent"`
	Folders []FolderEntry `json:"folders"`
}

// FolderEntry es una carpeta.
type FolderEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

const taskMove = "instance.move"

var errNoFolders = fault.Conflict("en este sistema los servidores van en la carpeta de datos de Colmena")

type folderSettings struct {
	// Supported indica si se pueden elegir carpetas, y CanOpen, si abrir una se vería en la pantalla de quien pregunta.
	Supported bool   `json:"supported"`
	CanOpen   bool   `json:"can_open"`
	Dir       string `json:"dir"`
	Custom    bool   `json:"custom"`
}

func (s *Server) canPlace() bool { return s.Folders != nil && s.Manager.CanPlace() }

func (s *Server) getFolders(w http.ResponseWriter, r *http.Request) error {
	v := folderSettings{Supported: s.canPlace(), CanOpen: s.Folders != nil && s.Folders.CanOpen() && sameDesk(r)}
	v.Dir, v.Custom = s.Manager.ServersDir()
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) putFolders(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Dir *string `json:"dir"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Dir == nil {
		return badRequest("dir", "es obligatorio; vacío vuelve a la de siempre")
	}
	if !s.canPlace() {
		return errNoFolders
	}
	dir := strings.TrimSpace(*in.Dir)
	err := s.Manager.SetServersDir(r.Context(), dir)
	s.audited(r, "settings.folders", "", shorten(dir), err)
	if err != nil {
		return err
	}
	return s.getFolders(w, r)
}

func (s *Server) browseFolders(w http.ResponseWriter, r *http.Request) error {
	if !s.canPlace() {
		return errNoFolders
	}
	list, err := s.Folders.Browse(r.URL.Query().Get("path"))
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *Server) moveInstance(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if _, err := s.Manager.Get(id); err != nil {
		return err
	}
	var in struct {
		Dir string `json:"dir"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	mover, err := s.Manager.PlanMove(r.Context(), id, in.Dir)
	if err != nil {
		return err
	}
	user := currentUser(r).Username
	t, err := s.Tasks.Start(task.Spec{Instance: id, Kind: taskMove, User: user, Run: func(ctx context.Context, p *task.Progress) error {
		return mover.Run(ctx, p)
	}, After: func(err error) {
		mover.Close()
		s.recordAsync(user, taskMove, id, "", err)
	}})
	if err != nil {
		mover.Close()
		return err
	}
	s.writeJSON(w, http.StatusAccepted, t)
	return nil
}

func (s *Server) openFolder(w http.ResponseWriter, r *http.Request) error {
	i, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	if s.Folders == nil || !s.Folders.CanOpen() || !sameDesk(r) {
		return fault.Conflict("la carpeta solo se puede abrir desde el mismo equipo donde está Colmena")
	}
	if err := s.Folders.Open(i.Dir()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// proxyHeaders delatan un proxy inverso o túnel delante: nunca conceden «mismo equipo», solo lo niegan.
var proxyHeaders = []string{
	"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Port",
	"X-Forwarded-Scheme", "X-Forwarded-Server", "X-Original-Forwarded-For", "X-Real-IP", "X-Client-IP",
	"Via", "Tailscale-User-Login", "CF-Connecting-IP", "CF-Ray", "CF-Visitor", "True-Client-IP",
	"Fly-Client-IP", "Fastly-Client-IP",
}

// hasProxyHeader mira si está, no lo que dice: quien llama puede mandarla vacía, y el proxy añade la suya detrás.
func hasProxyHeader(r *http.Request) bool {
	for _, h := range proxyHeaders {
		if len(r.Header.Values(h)) > 0 {
			return true
		}
	}
	return false
}

// sameDesk indica que quien pide está en este equipo: por aquí y sin un proxy en medio, que también llega desde aquí.
func sameDesk(r *http.Request) bool {
	if hasProxyHeader(r) || !loopback(remoteIP(r)) {
		return false
	}
	host := r.Host
	if h, port, err := net.SplitHostPort(host); err == nil {
		p, ok := validPort(port)
		if !ok || !matchesLocalPort(r, p) {
			return false
		}
		host = h
	} else if !matchesLocalPort(r, 80) && !matchesLocalPort(r, 443) {
		return false // un navegador diría el puerto: esto lo cambió alguien por el camino
	}
	return strings.EqualFold(host, "localhost") || loopback(strings.Trim(host, "[]"))
}

func loopback(ip string) bool {
	addr, err := netip.ParseAddr(ip)
	return err == nil && addr.Unmap().IsLoopback()
}

func matchesLocalPort(r *http.Request, port int) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	return !ok || local.Port == 0 || local.Port == port
}
