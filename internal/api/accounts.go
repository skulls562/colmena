package api

import (
	"context"
	"encoding/json"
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
	return userView{u.ID, u.Username, u.Role, u.CreatedAt, f, p, usageView{used.Servers, used.Running, used.RAMMB}}, err
}

// viewAccount es viewUser para la lista de cuentas de la dueña del equipo: su pantalla de inicio nombraría un servidor.
func (s *Server) viewAccount(ctx context.Context, u store.User) (userView, error) {
	v, err := s.viewUser(ctx, u)
	v.Profile.Home = ""
	return v, err
}

// writeSelf responde con la cuenta de quien pregunta; a la dueña del equipo le añade su aviso.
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
	// ReviewShares: al pasar a servidores con dueño quedó gente con acceso a los suyos y no lo ha mirado todavía.
	ReviewShares bool `json:"review_shares,omitempty"`
	// ReviewAccounts son las cuentas que antes de actualizar no podían crear servidores y ahora sí; solo para la dueña.
	ReviewAccounts []string `json:"review_accounts,omitempty"`
	// EmailVerified: el nombre es un correo comprobado con un código, y sirve para recuperar la contraseña.
	EmailVerified bool `json:"email_verified,omitempty"`
}

func (s *Server) selfView(ctx context.Context, u store.User) (selfBody, error) {
	v, err := s.viewUser(ctx, u)
	if err != nil {
		return selfBody{}, err
	}
	self := selfBody{userView: v}
	// Un servidor que dejó de ver, o que ya no existe, no sigue siendo su inicio.
	if !s.validHome(ctx, u, self.Profile.Home) {
		self.Profile.Home = ""
	}
	if u.Role == store.RoleOwner {
		self.Warning = s.warnings()
	}
	if self.EmailVerified, err = s.Store.EmailVerified(ctx, u.ID); err != nil {
		return selfBody{}, err
	}
	review, err := s.Store.Setting(ctx, settingReviewShares)
	if err != nil {
		return selfBody{}, err
	}
	self.ReviewShares = review == u.ID
	if u.Role == store.RoleOwner {
		self.ReviewAccounts, err = s.accountsToReview(ctx)
	}
	return self, err
}

// accountsToReview da los nombres de las cuentas heredadas que siguen y que la dueña del equipo no ha revisado.
func (s *Server) accountsToReview(ctx context.Context) ([]string, error) {
	text, err := s.Store.Setting(ctx, settingReviewAccounts)
	if err != nil || text == "" {
		return nil, err
	}
	var ids, names []string
	if err := json.Unmarshal([]byte(text), &ids); err != nil {
		return nil, err
	}
	for _, id := range ids {
		switch u, err := s.Store.UserByID(ctx, id); {
		case err == nil:
			names = append(names, u.Username)
		case !errors.Is(err, store.ErrNotFound): // ya se quitó
			return nil, err
		}
	}
	return names, nil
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
	picker := false
	if s.loopbackRedirect(r) != "" {
		if picker, err = s.Auth.GooglePicker(r.Context()); err != nil {
			return err
		}
	}
	_, email, err := s.Auth.SMTP(r.Context())
	if err != nil {
		return err
	}
	signup, err := s.signupAllowed(r)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "version": s.Version, "setup_required": !has, "signup": signup,
		"google": google || picker, "google_picker": picker, "email": email})
	return nil
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) error {
	if has, err := s.Store.HasUsers(r.Context()); err != nil {
		return err
	} else if has {
		return store.ErrAlreadySetup
	}
	if !s.atHome(r) {
		return errSetupLocal
	}
	// Sin usuarios, la primera cuenta solo se crea desde este equipo (o en la terminal con «colmena init»).
	// Host y Origin (secure) impiden además que otra web abierta en el navegador la cree por nadie.
	var in credentials
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	// La primera cuenta no puede comprobar un correo: todavía no hay quien configure el envío. «colmena init» sí admite
	// cualquiera, porque lo escribe quien tiene el equipo.
	if strings.Contains(in.Username, "@") {
		return &auth.InputError{Field: "username", Message: "en el primer arranque no se puede comprobar un correo: usa un nombre de usuario o Google"}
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

// deleteAccountTimeout da tiempo a que se apaguen en orden los servidores de la cuenta.
const deleteAccountTimeout = 5 * time.Minute

func userServersConflict(n int) error {
	count := strconv.Itoa(n)
	return &apiError{Status: http.StatusConflict, Code: "conflict", Field: "servers", MessageCode: "api.user_servers",
		Message: "esa cuenta tiene " + count + " servidores, que se borran con ella: confírmalo", MessageParams: map[string]string{"count": count}}
}

// deleteUser quita una cuenta. Si tiene servidores hay que decir cuántos: se apagan y van a la papelera del equipo.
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
	if err := s.removeAccount(w, r, u, in.Servers); err != nil {
		return err
	}
	if err := s.removeAvatar(u.ID); err != nil {
		s.Log.Warn("borrar la foto de la cuenta", "error", err)
	}
	s.unlinkDiscord(r.Context(), u.ID)
	s.recheckAccounts()
	detail := ""
	if in.Servers > 0 {
		detail = fmt.Sprintf("con %d servidores", in.Servers)
	}
	s.audited(r, "user.delete", u.Username, detail, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// removeAccount borra los servidores de una cuenta y después la cuenta. Antes la marca: sin sesiones y sin poder crear
// ni encender mientras tanto. Si algo falla, la desmarca.
func (s *Server) removeAccount(w http.ResponseWriter, r *http.Request, u store.User, servers int) (err error) {
	if err := s.Store.SetRemoving(r.Context(), u.ID, true); err != nil {
		return err // a la dueña del equipo no se la quita: no se toca nada suyo
	}
	s.unlinkDiscord(r.Context(), u.ID)
	s.recheckAccounts()
	defer func() {
		if err != nil {
			err = errors.Join(err, s.Store.SetRemoving(context.WithoutCancel(r.Context()), u.ID, false))
			s.recheckAccounts()
		}
	}()
	if err := s.deleteServersOf(w, r, u, servers); err != nil {
		return err
	}
	if err := s.Store.DeleteUser(r.Context(), u.ID); err != nil {
		return err
	}
	// Lo guardado ya se borró con ella; falta lo que hay en memoria: intentos de vincular, permisos de la nube y sincronización.
	if _, err := s.Auth.UnlinkGoogle(context.WithoutCancel(r.Context()), u.ID); err != nil {
		s.Log.Warn("olvidar el Google de una cuenta quitada", "user", u.ID, "error", err)
	}
	if err := s.Cloud.Disconnect(context.WithoutCancel(r.Context()), u.ID); err != nil {
		s.Log.Warn("olvidar la nube de una cuenta quitada", "user", u.ID, "error", err)
	}
	s.Sync.ForgetAccount(u.ID)
	return nil
}

// deleteServersOf apaga y borra los servidores de una cuenta que se va a quitar.
func (s *Server) deleteServersOf(w http.ResponseWriter, r *http.Request, u store.User, expected int) error {
	if expected == 0 {
		return nil
	}
	owned := s.Manager.OwnedBy(u.ID)
	if len(owned) != expected {
		return userServersConflict(len(owned))
	}
	patient(w, deleteAccountTimeout+time.Minute)
	// Si se corta la conexión, sigue: a medias dejaría la cuenta con parte de sus servidores.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), deleteAccountTimeout)
	defer cancel()
	if s.Context != nil { // al apagar Colmena sí se deja: lo que falte se queda como estaba
		defer context.AfterFunc(s.Context, cancel)()
	}
	err := s.Manager.DeleteOwned(ctx, u.ID)
	for _, inst := range owned {
		if _, gone := s.Manager.Get(inst.ID()); gone != nil {
			s.forgetInstance(ctx, inst.ID())
		}
	}
	return err
}

// machineActions es lo que ve en la auditoría la dueña del equipo: cuentas, ajustes y accesos. Lo que pasa en un
// servidor lo ve su dueño. Es una lista cerrada: una acción nueva no se enseña hasta añadirla aquí. Las que ya no se
// hacen (cambiar o invitar cuentas) siguen para que se vea lo que quedó anotado.
var machineActions = []string{
	"setup", "register", "login", "logout", "password.change", "totp.begin", "totp.enable", "totp.disable", "totp.codes", "totp.reset",
	"google.link", "google.link.begin", "google.unlink", "user.create", "user.update", "user.delete", "invite.create", "invite.revoke",
	"invite.use", "settings.curseforge", "settings.folders", "settings.google", "settings.loans", "settings.player_heads", "settings.security", "settings.textures",
	"settings.updates", "update.apply", "firewall.allow", "tunnel.pair", "tunnel.pause", "tunnel.unpair", "cloud.disconnect",
	"cloud.connect.begin", "cloud.connect", "settings.cloud", "cloud.key.create", "cloud.key.import", "cloud.key.show", "push.enable", "push.disable", "password.recover", "settings.smtp",
	"settings.discord", "discord.code", "discord.unlink", "friend.add", "friend.remove",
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
