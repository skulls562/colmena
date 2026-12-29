package api

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/store"
)

const (
	defaultAuditLimit = 100
	maxAuditLimit     = 500
	auditTimeout      = 5 * time.Second
	unknownUser       = "(desconocido)"
)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type userView struct {
	ID        string      `json:"id"`
	Username  string      `json:"username"`
	Role      store.Role  `json:"role"`
	CreatedAt time.Time   `json:"created_at"`
	TOTP      auth.Factor `json:"totp"`
	// CanModify es si puede instalar contenido y cambiar archivos; ModifyInherited, si lo conserva de una
	// versión anterior y ningún administrador lo ha revisado.
	CanModify       bool `json:"can_modify"`
	ModifyInherited bool `json:"can_modify_inherited"`
	// Permissions son sus áreas; no salen al hablar de la cuenta propia, que nombraría servidores escondidos.
	Permissions *permissionsBody `json:"permissions,omitempty"`
	Profile     profileView      `json:"profile"`
}

// permissionsBody son las áreas de una cuenta en la API.
type permissionsBody struct {
	Default []string            `json:"default"`
	Servers map[string][]string `json:"servers"`
}

func viewPermissions(u store.User) *permissionsBody {
	def, rows := u.DefaultCaps, u.Grants
	if u.Role == store.RoleAdmin {
		def, rows = store.CapsAll, nil
	}
	p := &permissionsBody{Default: def.Names(), Servers: map[string][]string{}}
	for id, c := range rows {
		p.Servers[id] = c.Names()
	}
	return p
}

// readPermissions comprueba las áreas pedidas; nil es que no se dijo nada.
func (s *Server) readPermissions(in *permissionsBody) (*store.Permissions, error) {
	if in == nil {
		return nil, nil
	}
	parse := func(names []string) (store.Caps, error) {
		c, err := store.ParseCaps(names)
		if err != nil {
			return 0, badRequest("permissions", err.Error())
		}
		return c, nil
	}
	def, err := parse(in.Default)
	if err != nil {
		return nil, err
	}
	out := &store.Permissions{Default: def, Servers: map[string]store.Caps{}}
	for id, names := range in.Servers {
		if _, err := s.Manager.Get(id); err != nil {
			return nil, badRequest("permissions", "uno de los servidores no existe")
		}
		if out.Servers[id], err = parse(names); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// permissionsDetail nombra para la auditoría las áreas y los servidores.
func (s *Server) permissionsDetail(p *store.Permissions) string {
	list := func(c store.Caps) string {
		if c == 0 {
			return "ninguna"
		}
		return strings.Join(c.Names(), "+")
	}
	parts := []string{"áreas por defecto: " + list(p.Default)}
	for _, id := range slices.Sorted(maps.Keys(p.Servers)) {
		name, err := s.Manager.Name(id)
		if err != nil {
			name = id
		}
		parts = append(parts, "«"+name+"»: "+list(p.Servers[id]))
	}
	return strings.Join(parts, ", ")
}

func (s *Server) viewUser(ctx context.Context, u store.User) (userView, error) {
	f, err := s.Auth.Factor(ctx, u)
	if err != nil {
		return userView{}, err
	}
	p, err := s.profile(ctx, u.ID)
	return userView{u.ID, u.Username, u.Role, u.CreatedAt, f, u.CanModify(), u.ModifyInherited, viewPermissions(u), p}, err
}

func (s *Server) writeUser(w http.ResponseWriter, r *http.Request, status int, u store.User) error {
	v, err := s.viewUser(r.Context(), u)
	if err != nil {
		return err
	}
	s.writeJSON(w, status, v)
	return nil
}

// writeSelf responde con la cuenta de quien pregunta; a un administrador le añade el aviso del equipo.
func (s *Server) writeSelf(w http.ResponseWriter, r *http.Request, status int, u store.User) error {
	self, err := s.selfView(r.Context(), u)
	if err != nil {
		return err
	}
	s.writeJSON(w, status, self)
	return nil
}

// selfBody es la cuenta propia en la API.
type selfBody struct {
	userView
	Warning string `json:"warning,omitempty"`
	// Inherited son los operadores con el permiso de archivos sin revisar.
	Inherited []string `json:"modify_inherited_users,omitempty"`
}

func (s *Server) selfView(ctx context.Context, u store.User) (selfBody, error) {
	v, err := s.viewUser(ctx, u)
	if err != nil {
		return selfBody{}, err
	}
	self := selfBody{userView: v}
	self.Permissions = nil
	// Un servidor que dejó de ver, o que ya no existe, no sigue siendo su inicio.
	if !s.validHome(ctx, u, self.Profile.Home) {
		self.Profile.Home = ""
	}
	if u.Role == store.RoleAdmin {
		self.Warning = s.warnings()
		users, err := s.Store.Users(ctx)
		if err != nil {
			return selfBody{}, err
		}
		for _, other := range users {
			if other.ModifyInherited {
				self.Inherited = append(self.Inherited, other.Username)
			}
		}
	}
	return self, nil
}

// record añade una entrada a la auditoría. detail no debe llevar secretos. Se guarda
// aunque el cliente corte la conexión.
func (s *Server) record(r *http.Request, user, action, target, detail string, err error) {
	Audit(s.Store, s.Log, s.clientIP(r), user, action, target, detail, err)
}

// audited anota una acción del usuario de la petición.
func (s *Server) audited(r *http.Request, action, target, detail string, err error) {
	s.record(r, currentUser(r).Username, action, target, detail, err)
}

// recordAsync anota el final de algo que siguió después de responder.
func (s *Server) recordAsync(user, action, target, detail string, err error) {
	Audit(s.Store, s.Log, "", user, action, target, detail, err)
}

// Audit guarda una entrada en la auditoría. ip va vacía si no hay una petición delante.
func Audit(db *store.Store, log *slog.Logger, ip, user, action, target, detail string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), auditTimeout)
	defer cancel()
	entry := store.AuditEntry{TS: time.Now().UnixMilli(), User: user, IP: ip, Action: action, Target: target, Detail: detail, OK: err == nil}
	if err := db.AddAudit(ctx, entry); err != nil {
		log.Error("guardar la auditoría", "action", action, "error", err)
	}
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) error {
	has, err := s.Store.HasUsers(r.Context())
	if err != nil {
		return err
	}
	google, err := s.Auth.GoogleReady(r.Context())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "version": s.Version, "setup_required": !has, "google": google})
	return nil
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) error {
	if has, err := s.Store.HasUsers(r.Context()); err != nil {
		return err
	} else if has {
		return store.ErrAlreadySetup
	}
	var in struct {
		credentials
		SetupCode string `json:"setup_code"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	u, err := s.Auth.SetupWithCode(r.Context(), s.clientIP(r), in.SetupCode, in.Username, in.Password)
	if errors.Is(err, auth.ErrSetupCode) {
		s.record(r, unknownUser, "setup", "", "código de configuración incorrecto", err)
	}
	if err != nil {
		return err
	}
	s.record(r, u.Username, "setup", u.Username, "", nil)
	if s.OnSetup != nil {
		s.OnSetup()
	}
	cookie, err := s.Auth.OpenSession(r.Context(), u)
	if err != nil {
		return err
	}
	s.setSession(w, r, cookie)
	s.rememberBrowser(w, r, u)
	return s.writeSelf(w, r, http.StatusCreated, u)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		credentials
		Code string `json:"code"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	e, err := s.Auth.Login(r.Context(), s.clientIP(r), in.Username, in.Password, in.Code)
	name := e.User.Username
	if !e.Known {
		// No se anota lo escrito: a veces alguien pone su contraseña en este campo.
		name = unknownUser
	} else if name == "" {
		name = strings.ToLower(strings.TrimSpace(in.Username))
	}
	// Los intentos ya bloqueados no se anotan: llenarían la auditoría sin límite.
	if detail, worth := loginDetail(e, err); worth {
		s.record(r, name, "login", name, detail, err)
	}
	if err != nil {
		return err
	}
	s.setSession(w, r, e.Cookie)
	s.rememberBrowser(w, r, e.User)
	return s.writeSelf(w, r, http.StatusOK, e.User)
}

// loginDetail dice si un intento de entrada merece quedar en la auditoría y con qué texto.
func loginDetail(e auth.Entry, err error) (detail string, worth bool) {
	switch {
	case err == nil && e.Recovery:
		return "con un código de recuperación", true
	case errors.Is(err, auth.ErrBadCode):
		return "contraseña correcta, código de verificación incorrecto", true
	}
	return "", err == nil || errors.Is(err, auth.ErrCredentials)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	cookie, err := r.Cookie(s.sessionCookieName(r))
	if err != nil {
		return auth.ErrNoSession
	}
	if err := s.Auth.Logout(r.Context(), cookie.Value); err != nil {
		return err
	}
	s.recheckAccounts()
	name := currentUser(r).Username
	s.record(r, name, "logout", name, "", nil)
	http.SetCookie(w, s.sessionCookie(r, "", -1))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	return s.writeSelf(w, r, http.StatusOK, currentUser(r))
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) error {
	users, err := s.Store.Users(r.Context())
	if err != nil {
		return err
	}
	views := make([]userView, 0, len(users))
	for _, u := range users {
		v, err := s.viewUser(r.Context(), u)
		if err != nil {
			return err
		}
		views = append(views, v)
	}
	s.writeJSON(w, http.StatusOK, views)
	return nil
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		credentials
		Role      store.Role `json:"role"`
		CanModify bool       `json:"can_modify"`
		// Permissions, si falta, son todas las áreas de todos los servidores.
		Permissions *permissionsBody `json:"permissions"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	// Un administrador nuevo da el mismo poder que quien lo crea; un operador maneja los servidores y,
	// con el permiso de archivos, ejecuta programas en el equipo (ver docs/SEGURIDAD.md).
	if in.Role.AtLeast(store.RoleOperator) || in.Permissions != nil {
		if err := s.confirmActor(r, in.adminProof, "user.create", strings.ToLower(strings.TrimSpace(in.Username))); err != nil {
			return err
		}
	}
	areas, err := s.readPermissions(in.Permissions)
	if err != nil {
		return err
	}
	u, err := s.Auth.CreateUser(r.Context(), in.Username, in.Password, in.Role, in.CanModify, areas)
	if err != nil {
		return err
	}
	detail := "rol " + string(u.Role)
	if u.Role == store.RoleOperator {
		detail += ", " + modifyDetail(u.Modify)
	}
	if areas != nil {
		detail += ", " + s.permissionsDetail(areas)
	}
	s.record(r, currentUser(r).Username, "user.create", u.Username, shorten(detail), nil)
	return s.writeUser(w, r, http.StatusCreated, u)
}

func modifyDetail(modify bool) string {
	if modify {
		return "con permiso para instalar y cambiar archivos"
	}
	return "sin permiso para instalar y cambiar archivos"
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Role      *store.Role `json:"role"`
		Password  *string     `json:"password"`
		CanModify *bool       `json:"can_modify"`
		// Permissions reemplaza todas las áreas; si falta, se conservan.
		Permissions *permissionsBody `json:"permissions"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Password != nil && r.PathValue("id") == currentUser(r).ID {
		return errOwnAccount
	}
	if in.Role != nil || in.Password != nil || in.CanModify != nil || in.Permissions != nil { // con otra contraseña se entra en esa cuenta
		target, err := s.Store.UserByID(r.Context(), r.PathValue("id"))
		if err != nil {
			return err
		}
		if err := s.confirmActor(r, in.adminProof, "user.update", target.Username); err != nil {
			return err
		}
	}
	areas, err := s.readPermissions(in.Permissions)
	if err != nil {
		return err
	}
	u, err := s.Auth.UpdateUser(r.Context(), r.PathValue("id"), auth.Change{Role: in.Role, Password: in.Password, Modify: in.CanModify, Permissions: areas})
	if err != nil {
		return err
	}
	var changes []string
	if in.Role != nil {
		changes = append(changes, "rol "+string(*in.Role))
	}
	if in.Password != nil {
		changes = append(changes, "contraseña")
	}
	if in.CanModify != nil {
		changes = append(changes, modifyDetail(*in.CanModify))
	}
	if areas != nil {
		changes = append(changes, s.permissionsDetail(areas))
	}
	s.recheckAccounts()
	s.record(r, currentUser(r).Username, "user.update", u.Username, shorten(strings.Join(changes, ", ")), nil)
	return s.writeUser(w, r, http.StatusOK, u)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) error {
	var in adminProof
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	id := r.PathValue("id")
	u, err := s.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	if err := s.confirmActor(r, in, "user.delete", u.Username); err != nil {
		return err
	}
	if err := s.Store.DeleteUser(r.Context(), id); err != nil {
		return err
	}
	if err := s.removeAvatar(u.ID); err != nil {
		s.Log.Warn("borrar la foto de la cuenta", "error", err)
	}
	s.recheckAccounts()
	s.record(r, currentUser(r).Username, "user.delete", u.Username, "", nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) audit(w http.ResponseWriter, r *http.Request) error {
	limit := defaultAuditLimit
	if text := r.URL.Query().Get("limit"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 || n > maxAuditLimit {
			return badRequest("limit", "limit debe estar entre 1 y "+strconv.Itoa(maxAuditLimit))
		}
		limit = n
	}
	entries, err := s.Store.Audit(r.Context(), limit)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, entries)
	return nil
}
