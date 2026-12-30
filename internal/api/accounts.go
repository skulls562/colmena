package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	Profile   profileView `json:"profile"`
	// CanCreate, MaxServers y MaxRAMMB son sus límites; a quien administra el equipo no le cuentan.
	CanCreate  bool `json:"can_create"`
	MaxServers int  `json:"max_servers"`
	MaxRAMMB   int  `json:"max_ram_mb"`
	Suspended  bool `json:"suspended"`
	// Unreviewed se registró sola y ningún administrador la ha mirado.
	Unreviewed bool `json:"unreviewed"`
	// Usage dice cuántos servidores tiene y cuánto ocupan, nunca cuáles son.
	Usage usageView `json:"usage"`
}

type usageView struct {
	Servers int `json:"servers"`
	Running int `json:"running"`
	RAMMB   int `json:"ram_mb"`
}

func (s *Server) viewUser(ctx context.Context, u store.User) (userView, error) {
	f, err := s.Auth.Factor(ctx, u)
	if err != nil {
		return userView{}, err
	}
	p, err := s.profile(ctx, u.ID)
	used := s.Manager.UsageOf(u.ID)
	return userView{u.ID, u.Username, u.Role, u.CreatedAt, f, p, u.CanCreate, u.MaxServers, u.MaxRAMMB, u.Suspended, u.Unreviewed,
		usageView{used.Servers, used.Running, used.RAMMB}}, err
}

// viewAccount es viewUser para quien administra las cuentas: su pantalla de inicio nombraría un servidor.
func (s *Server) viewAccount(ctx context.Context, u store.User) (userView, error) {
	v, err := s.viewUser(ctx, u)
	v.Profile.Home = ""
	return v, err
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
	// Creates indica si puede crear servidores, con lo que diga su rol.
	Creates bool `json:"creates"`
	// ReviewShares: al pasar a servidores con dueño quedó gente con acceso a los suyos y no lo ha mirado todavía.
	ReviewShares bool `json:"review_shares,omitempty"`
}

func (s *Server) selfView(ctx context.Context, u store.User) (selfBody, error) {
	v, err := s.viewUser(ctx, u)
	if err != nil {
		return selfBody{}, err
	}
	self := selfBody{userView: v, Creates: u.Creates()}
	// Un servidor que dejó de ver, o que ya no existe, no sigue siendo su inicio.
	if !s.validHome(ctx, u, self.Profile.Home) {
		self.Profile.Home = ""
	}
	if u.Role == store.RoleAdmin {
		self.Warning = s.warnings()
	}
	review, err := s.Store.Setting(ctx, settingReviewShares)
	self.ReviewShares = review == u.ID
	return self, err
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
	entry := store.AuditEntry{TS: time.Now().UnixMilli(), User: user, IP: ip, Action: action, Target: target, Detail: detail, OK: err == nil,
		Machine: slices.Contains(machineActions, action)}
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
	// Sin usuarios, quien llegue primero crea el administrador. Lo que protege la ruta es el Host y el Origin
	// (secure): otra web abierta en el navegador no puede hacerlo por nadie.
	var in credentials
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	u, err := s.Auth.Setup(r.Context(), in.Username, in.Password)
	if err != nil {
		return err
	}
	s.Manager.AdoptOwnerless(u.ID)
	s.record(r, u.Username, "setup", u.Username, "", nil)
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
		v, err := s.viewAccount(r.Context(), u)
		if err != nil {
			return err
		}
		views = append(views, v)
	}
	s.writeJSON(w, http.StatusOK, views)
	return nil
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Role       *store.Role `json:"role"`
		CanCreate  *bool       `json:"can_create"`
		MaxServers *int        `json:"max_servers"`
		MaxRAMMB   *int        `json:"max_ram_mb"`
		Suspended  *bool       `json:"suspended"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	target, err := s.Store.UserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if in.Suspended != nil && target.ID == currentUser(r).ID {
		return errOwnAccount
	}
	if err := s.confirmActor(r, in.adminProof, "user.update", target.Username); err != nil {
		return err
	}
	u, err := s.Auth.UpdateUser(r.Context(), target.ID, auth.Change{Role: in.Role, CanCreate: in.CanCreate, MaxServers: in.MaxServers,
		MaxRAMMB: in.MaxRAMMB, Suspended: in.Suspended, Reviewed: true})
	if err != nil {
		return err
	}
	if u.Suspended { // ya no se pueden encender: solo falta apagar los que lo estén
		s.Manager.StopOwned(u.ID)
	}
	changes := []string{}
	if in.Role != nil {
		changes = append(changes, "rol "+string(*in.Role))
	}
	if in.CanCreate != nil {
		changes = append(changes, map[bool]string{true: "puede crear servidores", false: "no puede crear servidores"}[*in.CanCreate])
	}
	if in.MaxServers != nil {
		changes = append(changes, fmt.Sprintf("hasta %d servidores", *in.MaxServers))
	}
	if in.MaxRAMMB != nil {
		changes = append(changes, fmt.Sprintf("hasta %d MB de memoria", *in.MaxRAMMB))
	}
	if in.Suspended != nil {
		changes = append(changes, map[bool]string{true: "suspendida", false: "sin suspender"}[*in.Suspended])
	}
	s.recheckAccounts()
	s.audited(r, "user.update", u.Username, shorten(strings.Join(changes, ", ")), nil)
	v, err := s.viewAccount(r.Context(), u)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

// deleteAccountTimeout da tiempo a que se apaguen en orden los servidores de la cuenta.
const deleteAccountTimeout = 5 * time.Minute

func userServersConflict(n int) error {
	count := strconv.Itoa(n)
	return &apiError{Status: http.StatusConflict, Code: "conflict", Field: "servers", MessageCode: "api.user_servers",
		Message: "esa cuenta tiene " + count + " servidores, que se borran con ella: confírmalo", MessageParams: map[string]string{"count": count}}
}

// deleteUser borra una cuenta. Si tiene servidores hay que decir cuántos: se apagan y van a la papelera del equipo.
func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		// Servers es cuántos servidores suyos se borran con ella.
		Servers int `json:"servers"`
		adminProof
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	u, err := s.Store.UserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := s.confirmActor(r, in.adminProof, "user.delete", u.Username); err != nil {
		return err
	}
	// Se relee tras comprobar la contraseña: pudo crear o borrar servidores mientras tanto.
	u, err = s.Store.UserByID(r.Context(), u.ID)
	if err != nil {
		return err
	}
	if n := len(u.Owned); n != in.Servers {
		return userServersConflict(n)
	}
	if err := s.deleteServersOf(w, r, u, in.Servers); err != nil {
		return err
	}
	if err := s.Store.DeleteUser(r.Context(), u.ID); err != nil {
		return err
	}
	if err := s.removeAvatar(u.ID); err != nil {
		s.Log.Warn("borrar la foto de la cuenta", "error", err)
	}
	s.recheckAccounts()
	detail := ""
	if in.Servers > 0 {
		detail = fmt.Sprintf("con %d servidores", in.Servers)
	}
	s.audited(r, "user.delete", u.Username, detail, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// deleteServersOf apaga y borra los servidores de una cuenta que se va a borrar.
func (s *Server) deleteServersOf(w http.ResponseWriter, r *http.Request, u store.User, expected int) error {
	if expected == 0 {
		return nil
	}
	wasSuspended := u.Suspended
	if u.Role == store.RoleAdmin {
		// Antes de borrar nada: al único administrador no se le puede quitar la cuenta.
		users, err := s.Store.Users(r.Context())
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(users, func(x store.User) bool { return x.Role == store.RoleAdmin && x.ID != u.ID }) {
			return store.ErrLastAdmin
		}
	} else if !wasSuspended {
		// Suspendida no puede encender ni crear otro mientras tanto.
		yes := true
		if _, err := s.Auth.UpdateUser(r.Context(), u.ID, auth.Change{Suspended: &yes}); err != nil {
			return err
		}
		s.recheckAccounts()
	}
	owned := s.Manager.OwnedBy(u.ID)
	if len(owned) != expected {
		if u.Role != store.RoleAdmin && !wasSuspended {
			no := false
			_, _ = s.Auth.UpdateUser(r.Context(), u.ID, auth.Change{Suspended: &no})
			s.recheckAccounts()
		}
		return userServersConflict(len(owned))
	}
	patient(w, deleteAccountTimeout+time.Minute)
	// Si se corta la conexión, sigue: a medias dejaría la cuenta con parte de sus servidores.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), deleteAccountTimeout)
	defer cancel()
	err := s.Manager.DeleteOwned(ctx, u.ID)
	for _, inst := range owned {
		if _, gone := s.Manager.Get(inst.ID()); gone != nil {
			s.forgetInstance(ctx, inst.ID())
		}
	}
	return err
}

// machineActions es lo que ve en la auditoría quien administra el equipo: cuentas, ajustes y accesos. Lo que pasa en
// un servidor lo ve su dueño. Es una lista cerrada: una acción nueva no se enseña hasta añadirla aquí.
var machineActions = []string{
	"setup", "register", "login", "logout", "password.change", "totp.begin", "totp.enable", "totp.disable", "totp.codes", "totp.reset",
	"google.link", "google.link.begin", "google.unlink", "user.create", "user.update", "user.delete", "invite.create", "invite.revoke",
	"invite.use", "settings.curseforge", "settings.folders", "settings.google", "settings.security", "settings.textures",
	"settings.updates", "update.apply", "firewall.allow", "tunnel.pair", "tunnel.pause", "tunnel.unpair", "cloud.disconnect",
	"cloud.key.create", "cloud.key.import", "cloud.key.show", "push.enable", "push.disable",
}

// auditLimit lee cuántas entradas se piden.
func auditLimit(r *http.Request) (int, error) {
	text := r.URL.Query().Get("limit")
	if text == "" {
		return defaultAuditLimit, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 1 || n > maxAuditLimit {
		return 0, badRequest("limit", "limit debe estar entre 1 y "+strconv.Itoa(maxAuditLimit))
	}
	return n, nil
}

func (s *Server) audit(w http.ResponseWriter, r *http.Request) error {
	limit, err := auditLimit(r)
	if err != nil {
		return err
	}
	entries, err := s.Store.Audit(r.Context(), machineActions, limit)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, entries)
	return nil
}
