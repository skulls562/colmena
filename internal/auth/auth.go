package auth

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/google"
	"github.com/skulls562/colmena/internal/store"
)

const (
	// SessionLifetime es la duración máxima de una sesión.
	SessionLifetime = 7 * 24 * time.Hour
	// SessionIdle cierra una sesión sin uso.
	SessionIdle = 48 * time.Hour

	touchEvery  = time.Minute
	keyBytes    = 32
	tokenBytes  = 32
	minPassword = 10
	maxPassword = 128
	// maxHashing limita las comprobaciones simultáneas: cada una usa 32 MB.
	maxHashing = 2
	idLength   = 10
)

var (
	usernamePattern = regexp.MustCompile(`^[a-z0-9._-]{3,32}$`)
	emailPattern    = regexp.MustCompile(`^[a-z0-9._%+-]{1,64}@([a-z0-9-]+\.)+[a-z]{2,}$`)
)

// validName: un nombre de usuario o un correo, ya en minúsculas.
func validName(name string) bool {
	return usernamePattern.MatchString(name) || (len(name) <= maxEmail && emailPattern.MatchString(name))
}

// errName explica qué nombres se admiten.
var errName = &InputError{"username", "el usuario debe tener de 3 a 32 letras sin tilde, números, puntos o guiones, o ser un correo"}

// checkNewAccount es lo que se puede rechazar de una cuenta nueva sin mirar las que hay.
func checkNewAccount(username, password string) error {
	if !validName(username) {
		return errName
	}
	return checkPassword(username, password)
}

var (
	// ErrCredentials no aclara si falló el usuario o la contraseña.
	ErrCredentials = errors.New("usuario o contraseña incorrectos")
	// ErrNoSession indica que la cookie no vale.
	ErrNoSession = errors.New("inicia sesión para continuar")
)

// ThrottledError indica demasiados intentos.
type ThrottledError struct{ RetryAfter time.Duration }

func (e *ThrottledError) Error() string {
	return fmt.Sprintf("demasiados intentos; espera %d minutos", int(e.RetryAfter.Minutes())+1)
}

// InputError es un dato de cuenta no válido.
type InputError struct{ Field, Message string }

func (e *InputError) Error() string { return e.Message }

// Service es la autenticación de Colmena.
type Service struct {
	store   *store.Store
	key     []byte
	params  Params
	dummy   string
	limiter limiter
	hashing chan struct{}
	now     func() time.Time

	required atomic.Pointer[[]store.Role]

	// Google habla con Google. Solo se cambia antes de atender peticiones (pruebas con uno simulado).
	Google  *google.Client
	pending googleAttempts
	// drive guarda el último token de acceso a Drive, solo en memoria.
	driveMu sync.Mutex
	drive   cachedDrive
}

// New crea el servicio. key firma las cookies (ver LoadKey).
func New(s *store.Store, key []byte, params Params) (*Service, error) {
	defer debug.FreeOSMemory()
	out := &Service{
		store: s, key: key, params: params, dummy: Hash("contraseña que nadie usa", params),
		hashing: make(chan struct{}, maxHashing), now: time.Now, Google: google.New(),
	}
	if err := out.loadRequiredRoles(context.Background()); err != nil {
		return nil, fmt.Errorf("leer los ajustes de seguridad: %w", err)
	}
	return out, nil
}

// LoadKey lee la clave de firma o la crea la primera vez, legible solo por su dueño.
func LoadKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if err == nil {
		if len(key) != keyBytes {
			return nil, fmt.Errorf("la clave de sesiones %s está dañada; bórrala para crear otra", path)
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("leer la clave de sesiones: %w", err)
	}
	key = make([]byte, keyBytes)
	_, _ = rand.Read(key)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("crear la clave de sesiones: %w", err)
	}
	_, err = f.Write(key)
	if err = errors.Join(err, f.Close()); err != nil {
		return nil, fmt.Errorf("guardar la clave de sesiones: %w", err)
	}
	return key, nil
}

func normalize(username string) string { return strings.ToLower(strings.TrimSpace(username)) }

func checkPassword(username, password string) error {
	n := utf8.RuneCountInString(password)
	if !utf8.ValidString(password) || n < minPassword || n > maxPassword {
		return &InputError{"password", fmt.Sprintf("la contraseña debe tener entre %d y %d caracteres", minPassword, maxPassword)}
	}
	if strings.EqualFold(password, username) {
		return &InputError{"password", "la contraseña no puede ser igual al usuario"}
	}
	return nil
}

func (s *Service) hash(ctx context.Context, password string) (string, error) {
	if err := s.acquire(ctx); err != nil {
		return "", err
	}
	defer s.release()
	return Hash(password, s.params), nil
}

func (s *Service) acquire(ctx context.Context) error {
	select {
	case s.hashing <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// release devuelve al sistema la memoria de la huella: Go la retendría varios minutos y
// Colmena debe pesar poco en un PC de escritorio.
func (s *Service) release() {
	debug.FreeOSMemory()
	<-s.hashing
}

func (s *Service) newUser(ctx context.Context, username, password string, role store.Role) (store.User, error) {
	username = normalize(username)
	if !validName(username) {
		return store.User{}, errName
	}
	if !role.Valid() {
		return store.User{}, &InputError{"role", "el rol debe ser admin, operator o viewer"}
	}
	if err := checkPassword(username, password); err != nil {
		return store.User{}, err
	}
	hash, err := s.hash(ctx, password)
	if err != nil {
		return store.User{}, err
	}
	return store.User{
		ID: strings.ToLower(rand.Text()[:idLength]), Username: username, PasswordHash: hash, Role: role,
		CreatedAt: s.now().UTC().Truncate(time.Millisecond),
		// Sin decir áreas, todas las que dé el rol, como antes de que existieran.
		DefaultCaps: store.CapsAll,
	}, nil
}

// Setup crea el primer administrador. Falla si ya hay usuarios.
func (s *Service) Setup(ctx context.Context, username, password string) (store.User, error) {
	// Se mira antes de calcular la huella para que no sea un gasto de CPU abierto a todos.
	if has, err := s.store.HasUsers(ctx); err != nil {
		return store.User{}, err
	} else if has {
		return store.User{}, store.ErrAlreadySetup
	}
	u, err := s.newUser(ctx, username, password, store.RoleAdmin)
	if err != nil {
		return store.User{}, err
	}
	return u, s.store.CreateFirstUser(ctx, u)
}

// errModifyRole: un administrador siempre puede y un lector nunca; dejar elegirlo haría creer otra cosa.
var errModifyRole = &InputError{"can_modify", "el permiso de instalar y cambiar archivos solo se elige para un operador"}

// errAdminAreas: un administrador tiene siempre todas; guardar otras haría creer otra cosa.
var errAdminAreas = &InputError{"permissions", "un administrador tiene todas las áreas: los permisos solo se eligen para los demás"}

// CreateUser añade una cuenta. modify deja a un operador instalar contenido y cambiar archivos; con areas en
// nil alcanza todas las áreas de todos los servidores.
func (s *Service) CreateUser(ctx context.Context, username, password string, role store.Role, modify bool, areas *store.Permissions) (store.User, error) {
	if areas != nil && role == store.RoleAdmin {
		return store.User{}, errAdminAreas
	}
	if modify && role.Valid() && role != store.RoleOperator {
		return store.User{}, errModifyRole
	}
	u, err := s.newUser(ctx, username, password, role)
	if err != nil {
		return store.User{}, err
	}
	u.Modify = modify
	if areas != nil {
		u.DefaultCaps, u.Grants = areas.Default, areas.Servers
	}
	return u, s.store.CreateUser(ctx, u)
}

// Change es lo que cambia de una cuenta. nil deja lo que hay.
type Change struct {
	Role     *store.Role
	Password *string
	// Modify es el permiso de instalar contenido y cambiar archivos; solo para operadores.
	Modify *bool
	// Permissions reemplaza las áreas; no vale para un administrador.
	Permissions *store.Permissions
}

// UpdateUser cambia una cuenta.
func (s *Service) UpdateUser(ctx context.Context, id string, c Change) (store.User, error) {
	u, err := s.store.UserByID(ctx, id)
	if err != nil {
		return store.User{}, err
	}
	if c.Role != nil && !c.Role.Valid() {
		return store.User{}, &InputError{"role", "el rol debe ser admin, operator o viewer"}
	}
	if role := cmp.Or(deref(c.Role), u.Role); c.Modify != nil && role != store.RoleOperator {
		return store.User{}, errModifyRole
	}
	if c.Permissions != nil && cmp.Or(deref(c.Role), u.Role) == store.RoleAdmin {
		return store.User{}, errAdminAreas
	}
	next := store.UserChange{Role: c.Role, Modify: c.Modify, Permissions: c.Permissions}
	if c.Password != nil {
		if err := checkPassword(u.Username, *c.Password); err != nil {
			return store.User{}, err
		}
		hash, err := s.hash(ctx, *c.Password)
		if err != nil {
			return store.User{}, err
		}
		next.PasswordHash = &hash
	}
	if err := s.store.UpdateUser(ctx, id, next); err != nil {
		return store.User{}, err
	}
	return s.store.UserByID(ctx, id)
}

func deref(r *store.Role) store.Role {
	if r == nil {
		return ""
	}
	return *r
}

// checkHash compara una contraseña con su huella, con turno.
func (s *Service) checkHash(ctx context.Context, password, hash string) (bool, error) {
	if utf8.RuneCountInString(password) > maxPassword {
		return false, nil
	}
	if err := s.acquire(ctx); err != nil {
		return false, err
	}
	defer s.release()
	return Verify(password, hash)
}

// Entry es el resultado de Login.
type Entry struct {
	User   store.User
	Cookie string
	// Known indica si el usuario existe, solo para la auditoría.
	Known bool
	// Recovery indica que entró con un código de recuperación.
	Recovery bool
}

// Login comprueba las credenciales y abre una sesión. code es el segundo factor; si hace
// falta y está vacío da ErrCodeRequired.
func (s *Service) Login(ctx context.Context, ip, username, password, code string) (e Entry, err error) {
	username = normalize(username)
	if !validName(username) || utf8.RuneCountInString(password) > maxPassword {
		username, password = "", "" // cuenta igual como intento y sigue el mismo camino
	}
	var u store.User
	if username != "" {
		u, err = s.store.UserByName(ctx, username)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return e, err
		}
		e.Known = err == nil
	}
	if wait := s.limiter.takeLogin(ip, username, u.ID, s.now()); wait > 0 {
		return e, &ThrottledError{wait}
	}
	hash := u.PasswordHash
	if !e.Known {
		hash = s.dummy // mismo tiempo de respuesta exista o no el usuario
	}
	ok, err := s.checkHash(ctx, password, hash)
	if err != nil {
		return e, err
	}
	if !ok || !e.Known {
		return e, ErrCredentials
	}
	if e.Recovery, err = s.secondFactor(ctx, u, code); err != nil {
		return e, err
	}
	s.limiter.succeedLogin(ip, username, u.ID)
	e.User = u
	e.Cookie, err = s.OpenSession(ctx, u)
	return e, err
}

// OpenSession crea una sesión y devuelve el valor firmado de su cookie.
func (s *Service) OpenSession(ctx context.Context, u store.User) (string, error) {
	raw := make([]byte, tokenBytes)
	_, _ = rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	if err := s.store.CreateSession(ctx, tokenHash(token), u, s.now()); errors.Is(err, store.ErrNotFound) {
		return "", ErrCredentials // la contraseña cambió mientras se comprobaba
	} else if err != nil {
		return "", fmt.Errorf("abrir la sesión: %w", err)
	}
	return token + "." + s.sign(token), nil
}

func (s *Service) sign(token string) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(token))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// tokenHash es lo que se guarda: robar la base de datos no da sesiones utilizables.
func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Service) verify(cookie string) (string, bool) {
	token, signature, ok := strings.Cut(cookie, ".")
	return token, ok && hmac.Equal([]byte(signature), []byte(s.sign(token)))
}

// Authenticate devuelve el usuario de una cookie, o ErrNoSession.
func (s *Service) Authenticate(ctx context.Context, cookie string) (store.User, error) {
	token, ok := s.verify(cookie)
	if !ok {
		return store.User{}, ErrNoSession
	}
	hash := tokenHash(token)
	session, err := s.store.SessionByToken(ctx, hash)
	if errors.Is(err, store.ErrNotFound) {
		return store.User{}, ErrNoSession
	}
	if err != nil {
		return store.User{}, err
	}
	now := s.now()
	if now.Sub(session.CreatedAt) > SessionLifetime || now.Sub(session.LastSeen) > SessionIdle {
		return store.User{}, errors.Join(ErrNoSession, s.store.DeleteSession(ctx, hash))
	}
	if now.Sub(session.LastSeen) > touchEvery {
		if err := s.store.TouchSession(ctx, hash, now); err != nil {
			return store.User{}, err
		}
	}
	return session.User, nil
}

// Logout cierra la sesión de una cookie.
func (s *Service) Logout(ctx context.Context, cookie string) error {
	token, ok := s.verify(cookie)
	if !ok {
		return nil
	}
	return s.store.DeleteSession(ctx, tokenHash(token))
}
