package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/skulls562/colmena/internal/google"
	"github.com/skulls562/colmena/internal/store"
)

// «Entrar con Google» (docs/API.md). Los intentos viven solo en memoria y no hay tareas de fondo: Colmena
// pregunta a Google cuando el navegador pregunta a Colmena, y nunca antes del intervalo que Google pide.

const (
	googleSetting = "google.client"

	// googleConfirmLife es lo que queda para terminar una vez aprobado el código en Google.
	googleConfirmLife = 5 * time.Minute
	googleSlowDown    = 5 * time.Second
	// Cupos separados: el registro o cuentas recién creadas no deben expulsar entradas ni bloquear a un administrador.
	maxGoogleLogins  = 40
	maxGoogleSignups = 20
	maxGoogleLinks   = 10
	maxGoogleFailure = 5

	// KnownBrowserLife es cuánto un navegador que ya entró con contraseña puede entrar solo con Google.
	KnownBrowserLife = 180 * 24 * time.Hour
)

// Estados de un intento, tal como salen por la API.
const (
	GooglePending  = "pending"
	GoogleDenied   = "denied"
	GoogleExpired  = "expired"
	GoogleUnlinked = "unlinked"
	GoogleNeed     = "need"
	GoogleDone     = "done"
	GoogleConfirm  = "confirm"
	GoogleExists   = "exists" // al registrarse: esa cuenta de Google ya tiene una aquí
)

var (
	// ErrGoogleOff: no hay credencial de Google.
	ErrGoogleOff = errors.New("«Entrar con Google» no está configurado en esta Colmena")
	// ErrGoogleAttempt: el intento no existe, caducó, ya se usó o es de otro navegador o sesión.
	ErrGoogleAttempt = errors.New("este intento con Google ya no vale: empieza de nuevo")
	// ErrGoogleTaken: esa cuenta de Google ya está vinculada a otra de Colmena.
	ErrGoogleTaken = errors.New("esa cuenta de Google ya está vinculada a otro usuario")
	// ErrGoogleBusy: demasiados intentos abiertos.
	ErrGoogleBusy = errors.New("hay demasiados intentos con Google abiertos; espera unos minutos")
	// ErrGoogleUnreachable envuelve un fallo al hablar con Google.
	ErrGoogleUnreachable = errors.New("no se pudo completar la petición a Google; revisa la conexión y la credencial")
)

// Origen de la credencial que se usa.
const (
	CredentialBuiltin = "builtin"
	CredentialCustom  = "custom"
	CredentialNone    = "none"
)

type storedCredential struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// GoogleCredential es el cliente que se usa: el propio si lo hay y, si no, el incluido al compilar. Uno propio
// que no se puede descifrar (cambió session.key) vuelve vacío: no se cae al incluido sin que nadie lo sepa.
func (s *Service) GoogleCredential(ctx context.Context) (google.Credential, string, error) {
	sealed, err := s.store.Setting(ctx, googleSetting)
	if err != nil {
		return google.Credential{}, CredentialNone, err
	}
	if sealed == "" {
		if c, ok := google.Builtin(); ok {
			return c, CredentialBuiltin, nil
		}
		return google.Credential{}, CredentialNone, nil
	}
	var c storedCredential
	if text, err := s.OpenSecret(googleSetting, sealed); err != nil || json.Unmarshal([]byte(text), &c) != nil {
		return google.Credential{}, CredentialCustom, nil
	}
	return google.Credential{ClientID: c.ClientID, ClientSecret: c.ClientSecret}, CredentialCustom, nil
}

// GoogleReady indica si se puede ofrecer Google.
func (s *Service) GoogleReady(ctx context.Context) (bool, error) {
	c, _, err := s.GoogleCredential(ctx)
	return err == nil && c.Validate() == nil, err
}

// SetGoogleCredential guarda un cliente propio; con el valor cero vuelve al incluido. Los vínculos siguen (el
// identificador de la persona no depende del cliente), pero los permisos de Drive ya no valen.
func (s *Service) SetGoogleCredential(ctx context.Context, c google.Credential) error {
	sealed := ""
	if c != (google.Credential{}) {
		if err := c.Validate(); err != nil {
			return &InputError{"client_id", err.Error()}
		}
		text, err := json.Marshal(storedCredential{c.ClientID, c.ClientSecret})
		if err != nil {
			return err
		}
		sealed = s.SealSecret(googleSetting, string(text))
	}
	if err := s.store.SetSetting(ctx, googleSetting, sealed); err != nil {
		return err
	}
	s.pending.clear()
	s.driveMu.Lock()
	s.drive = cachedDrive{}
	s.driveMu.Unlock()
	return s.store.BreakDrive(ctx)
}

// KnownBrowser devuelve el valor de la cookie que recuerda un navegador donde u entró con contraseña. Va atada
// a la huella de la contraseña: al cambiarla dejan de valer todas.
func (s *Service) KnownBrowser(u store.User) string {
	issued := s.now().Unix()
	return strconv.FormatInt(issued, 10) + "." + s.knownMAC(u, issued)
}

// Knows comprueba una cookie de KnownBrowser.
func (s *Service) Knows(u store.User, cookie string) bool {
	at, mac, _ := strings.Cut(cookie, ".")
	issued, err := strconv.ParseInt(at, 10, 64)
	if err != nil || !hmac.Equal([]byte(mac), []byte(s.knownMAC(u, issued))) {
		return false
	}
	age := s.now().Sub(time.Unix(issued, 0))
	return age >= 0 && age <= KnownBrowserLife
}

func (s *Service) knownMAC(u store.User, issued int64) string {
	mac := hmac.New(sha256.New, s.derive("known-browser"))
	fmt.Fprintf(mac, "%s|%d|%s", u.ID, issued, u.PasswordHash)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

type googleAttempt struct {
	// link, signup, admin, drive, userID y session no cambian: se leen sin el candado.
	link    bool
	signup  bool
	admin   bool
	drive   bool
	userID  string // de quién se vincula
	session string // huella de la sesión que vincula

	mu       sync.Mutex
	cred     google.Credential
	code     string // device_code: no sale nunca del servidor
	interval time.Duration
	next     time.Time
	expires  time.Time
	// Tras aprobarlo en Google.
	identity *google.Identity
	refresh  string
	account  string // usuario de Colmena vinculado, al entrar
	failures int
	gone     atomic.Bool

	created time.Time
}

type googleAttempts struct {
	mu sync.Mutex
	m  map[string]*googleAttempt
}

// GoogleStart es lo que se enseña para aprobar un intento. ID va en una cookie.
type GoogleStart struct {
	ID              string
	UserCode        string
	VerificationURL string
	Interval        time.Duration
	Expires         time.Time
}

// GoogleStep es en qué quedó un intento.
type GoogleStep struct {
	Status   string
	Interval time.Duration
	// Need son los datos que faltan: «password» y «code». Nunca dice de quién son.
	Need []string
	// Email es la cuenta de Google que se va a vincular.
	Email string
	// Entry es la sesión abierta, con GoogleDone; Proved, si además dio su contraseña.
	Entry  Entry
	Proved bool
}

// StartGoogleLogin pide un código para entrar. old es el intento anterior del mismo navegador.
func (s *Service) StartGoogleLogin(ctx context.Context, ip, old string) (GoogleStart, error) {
	return s.startGoogle(ctx, ip, old, &googleAttempt{}, false)
}

// StartGoogleLink pide un código para vincular la cuenta de quien tiene la sesión; drive pide además las
// copias y solo vale para un administrador. Vuelve a exigir su contraseña y su segundo factor.
func (s *Service) StartGoogleLink(ctx context.Context, ip, old string, u store.User, cookie, password, code string, drive bool) (GoogleStart, error) {
	if drive && u.Role != store.RoleAdmin {
		return GoogleStart{}, &InputError{"drive", "las copias en Drive son cosa de administradores"}
	}
	if drive {
		if err := s.Enforce(ctx, u); err != nil {
			return GoogleStart{}, err
		}
		if owner, err := s.store.CloudOwner(ctx); err != nil {
			return GoogleStart{}, err
		} else if owner != "" && owner != u.ID {
			return GoogleStart{}, store.ErrDriveTaken
		}
	}
	if err := s.reauth(ctx, ip, u, password, code); err != nil {
		return GoogleStart{}, err
	}
	return s.startGoogle(ctx, ip, old, &googleAttempt{link: true, admin: u.Role == store.RoleAdmin, drive: drive, userID: u.ID, session: s.currentToken(cookie)}, drive)
}

func (s *Service) startGoogle(ctx context.Context, ip, old string, a *googleAttempt, drive bool) (GoogleStart, error) {
	cred, _, err := s.GoogleCredential(ctx)
	if err != nil {
		return GoogleStart{}, err
	}
	if cred.Validate() != nil {
		return GoogleStart{}, ErrGoogleOff
	}
	keys := []limitKey{{key: "gs|" + addressKey(ip), max: maxPerGoogleStart}}
	if !a.admin {
		keys = append(keys, limitKey{key: "gs", max: maxGoogleStartGlobal, protected: true})
	}
	if wait := s.limiter.takeKeys(keys, s.now()); wait > 0 {
		return GoogleStart{}, &ThrottledError{wait}
	}
	d, err := s.Google.RequestCode(ctx, cred, drive)
	if err != nil {
		return GoogleStart{}, fmt.Errorf("%w: %w", ErrGoogleUnreachable, err)
	}
	now := s.Google.Now()
	a.cred, a.code, a.interval, a.next, a.expires, a.created = cred, d.DeviceCode, d.Interval, now.Add(d.Interval), now.Add(d.ExpiresIn), now
	id := rand.Text()
	if err := s.pending.add(id, old, a, now); err != nil {
		return GoogleStart{}, err
	}
	return GoogleStart{ID: id, UserCode: d.UserCode, VerificationURL: d.VerificationURL, Interval: d.Interval, Expires: a.expires}, nil
}

type googlePool uint8

const (
	poolLogin googlePool = iota
	poolSignup
	poolLink
	poolAdminLink
)

func (a *googleAttempt) pool() googlePool {
	switch {
	case a.link && a.admin:
		return poolAdminLink
	case a.link:
		return poolLink
	case a.signup:
		return poolSignup
	default:
		return poolLogin
	}
}

func (p googlePool) limit() int {
	switch p {
	case poolAdminLink, poolLink:
		return maxGoogleLinks
	case poolSignup:
		return maxGoogleSignups
	default:
		return maxGoogleLogins
	}
}

// add guarda un intento en lugar del que hubiera en ese navegador (old). Con el cupo lleno se expulsa el más viejo,
// salvo en el de vincular de administradores, que se rechaza para no cortar un enlace a Drive en marcha.
func (p *googleAttempts) add(id, old string, a *googleAttempt, now time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m == nil {
		p.m = map[string]*googleAttempt{}
	}
	p.removeLocked(old)
	pool := a.pool()
	count, oldest := 0, ""
	for key, other := range p.m {
		// La caducidad cambia bajo el candado de cada intento; aquí basta con la edad.
		if now.Sub(other.created) > time.Hour || (a.link && other.link && other.userID == a.userID) {
			p.removeLocked(key)
			continue
		}
		if other.pool() != pool {
			continue
		}
		count++
		if oldest == "" || other.created.Before(p.m[oldest].created) {
			oldest = key
		}
	}
	if count >= pool.limit() {
		if pool == poolAdminLink {
			return ErrGoogleBusy
		}
		p.removeLocked(oldest)
	}
	p.m[id] = a
	return nil
}

func (p *googleAttempts) removeLocked(id string) {
	if other, ok := p.m[id]; ok {
		other.gone.Store(true)
		delete(p.m, id)
	}
}

// clear invalida todos los intentos abiertos (por ejemplo, al cambiar o quitar la credencial),
// esperando a los que estén confirmándose.
func (p *googleAttempts) clear() { p.cancelWhere(func(*googleAttempt) bool { return true }) }

// cancelWhere anula los intentos que cumplen match, esperando a los que estén confirmándose.
func (p *googleAttempts) cancelWhere(match func(*googleAttempt) bool) {
	p.mu.Lock()
	var found []*googleAttempt
	for id, a := range p.m {
		if match(a) {
			found = append(found, a)
			delete(p.m, id)
		}
	}
	p.mu.Unlock() // drop toma este candado con el del intento tomado: aquí no se pueden anidar
	for _, a := range found {
		a.mu.Lock()
		a.gone.Store(true)
		a.code, a.refresh = "", ""
		a.mu.Unlock()
	}
}

func (p *googleAttempts) get(id string) *googleAttempt {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.m[id]
}

// drop olvida un intento. Se llama con su candado tomado.
func (p *googleAttempts) drop(id string, a *googleAttempt) {
	a.gone.Store(true)
	a.code, a.refresh = "", ""
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.m, id)
}

// ask pregunta a Google si toca. Devuelve un estado final o "" cuando ya está aprobado. Con su candado tomado.
func (s *Service) ask(ctx context.Context, id string, a *googleAttempt) (string, error) {
	now := s.Google.Now()
	if a.gone.Load() || now.After(a.expires) {
		s.pending.drop(id, a)
		return GoogleExpired, nil
	}
	if a.identity != nil {
		return "", nil
	}
	if now.Before(a.next) {
		return GooglePending, nil
	}
	a.next = now.Add(a.interval)
	tokens, err := s.Google.Poll(ctx, a.cred, a.code)
	switch {
	case errors.Is(err, google.ErrPending):
		return GooglePending, nil
	case errors.Is(err, google.ErrSlowDown):
		a.interval += googleSlowDown
		a.next = now.Add(a.interval)
		return GooglePending, nil
	case errors.Is(err, google.ErrDenied):
		s.pending.drop(id, a)
		return GoogleDenied, nil
	case errors.Is(err, google.ErrExpired):
		s.pending.drop(id, a)
		return GoogleExpired, nil
	case err != nil:
		return "", fmt.Errorf("%w: %w", ErrGoogleUnreachable, err)
	}
	identity, err := s.Google.VerifyIDToken(ctx, a.cred.ClientID, tokens.IDToken)
	if err != nil {
		s.pending.drop(id, a) // el código ya se gastó
		if !errors.Is(err, google.ErrIDToken) && !errors.Is(err, google.ErrClock) {
			return "", fmt.Errorf("%w: %w", ErrGoogleUnreachable, err)
		}
		return "", err
	}
	a.identity, a.expires = &identity, now.Add(googleConfirmLife)
	if a.link && a.drive && tokens.HasDrive() {
		a.refresh = tokens.Refresh // los demás se descartan
	}
	return "", nil
}

// PollGoogleLogin pregunta por un intento de entrar. known da la cookie de navegador conocido de una cuenta.
// Si no falta nada, abre la sesión.
func (s *Service) PollGoogleLogin(ctx context.Context, ip, id string, known func(userID string) string) (GoogleStep, error) {
	return s.googleLogin(ctx, ip, id, "", "", false, known)
}

// FinishGoogleLogin completa con la contraseña o el código que faltaban.
func (s *Service) FinishGoogleLogin(ctx context.Context, ip, id, password, code string, known func(userID string) string) (GoogleStep, error) {
	step, err := s.googleLogin(ctx, ip, id, password, code, true, known)
	if err == nil && (step.Status == GoogleExpired || step.Status == GoogleUnlinked) {
		return GoogleStep{}, ErrGoogleAttempt
	}
	return step, err
}

// googleLogin es el único sitio que abre una sesión con Google, todo bajo el candado del intento.
func (s *Service) googleLogin(ctx context.Context, ip, id, password, code string, finish bool, known func(string) string) (step GoogleStep, err error) {
	a := s.pending.get(id)
	if a == nil || a.link || a.signup {
		if finish {
			return GoogleStep{}, ErrGoogleAttempt
		}
		return GoogleStep{Status: GoogleExpired}, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if finish && (a.gone.Load() || a.identity == nil) {
		return GoogleStep{}, ErrGoogleAttempt
	}
	status, err := s.ask(ctx, id, a)
	if err != nil || status != "" {
		return GoogleStep{Status: status, Interval: a.interval}, err
	}
	// El vínculo y la cuenta se releen cada vez: pudieron desvincularse o cambiar mientras tanto.
	link, err := s.store.GoogleBySubject(ctx, a.identity.Subject)
	if errors.Is(err, store.ErrNotFound) || (err == nil && a.account != "" && a.account != link.UserID) {
		s.pending.drop(id, a)
		return GoogleStep{Status: GoogleUnlinked}, nil
	}
	if err != nil {
		return step, err
	}
	a.account = link.UserID
	u, err := s.store.UserByID(ctx, link.UserID)
	if err != nil {
		return step, err
	}
	need := []string{}
	trusted := s.Knows(u, known(u.ID))
	if !trusted {
		need = append(need, "password")
	}
	factor, err := s.Factor(ctx, u)
	if err != nil {
		return step, err
	}
	if factor.Enabled {
		need = append(need, "code")
	}
	missing := (!trusted && password == "") || (factor.Enabled && compact(code) == "")
	if missing {
		return GoogleStep{Status: GoogleNeed, Need: need, Interval: a.interval}, nil
	}
	fail := func(err error) (GoogleStep, error) {
		if a.failures++; a.failures >= maxGoogleFailure {
			s.pending.drop(id, a)
		}
		// Con el usuario para la auditoría; la API no lo devuelve.
		return GoogleStep{Entry: Entry{User: u, Known: true}}, err
	}
	checked := !trusted || factor.Enabled
	if checked {
		if wait := s.limiter.takeLogin(ip, u.Username, u.ID, s.now()); wait > 0 {
			return step, &ThrottledError{wait}
		}
	}
	if !trusted {
		ok, err := s.checkHash(ctx, password, u.PasswordHash)
		if err != nil {
			return step, err
		}
		if !ok {
			return fail(ErrCredentials)
		}
	}
	recovery, err := s.secondFactor(ctx, u, code)
	if errors.Is(err, ErrBadCode) {
		return fail(err)
	}
	if err != nil {
		return step, err
	}
	if checked {
		s.limiter.succeedLogin(ip, u.Username, u.ID)
	}
	s.pending.drop(id, a) // antes de abrir la sesión: no se puede repetir
	cookie, err := s.OpenSession(ctx, u)
	if err != nil {
		return step, err
	}
	return GoogleStep{Status: GoogleDone, Proved: !trusted, Entry: Entry{User: u, Cookie: cookie, Known: true, Recovery: recovery}}, nil
}

// linkAttempt devuelve, con su candado tomado, el intento de vincular de esa cuenta y esa sesión.
func (s *Service) linkAttempt(id string, u store.User, cookie string) *googleAttempt {
	a := s.pending.get(id)
	if a == nil || !a.link || a.userID != u.ID || a.session != s.currentToken(cookie) {
		return nil
	}
	a.mu.Lock()
	return a
}

// PollGoogleLink pregunta por un intento de vincular. Aprobado, enseña el correo para confirmarlo.
func (s *Service) PollGoogleLink(ctx context.Context, id string, u store.User, cookie string) (GoogleStep, error) {
	a := s.linkAttempt(id, u, cookie)
	if a == nil {
		return GoogleStep{Status: GoogleExpired}, nil
	}
	defer a.mu.Unlock()
	status, err := s.ask(ctx, id, a)
	if err != nil || status != "" {
		return GoogleStep{Status: status, Interval: a.interval}, err
	}
	return GoogleStep{Status: GoogleConfirm, Email: a.identity.Email, Interval: a.interval}, nil
}

// ConfirmGoogleLink guarda el vínculo.
func (s *Service) ConfirmGoogleLink(ctx context.Context, id string, u store.User, cookie string) (store.GoogleAccount, error) {
	a := s.linkAttempt(id, u, cookie)
	if a == nil {
		return store.GoogleAccount{}, ErrGoogleAttempt
	}
	defer a.mu.Unlock()
	if a.gone.Load() || a.identity == nil || s.Google.Now().After(a.expires) {
		if !a.gone.Load() && s.Google.Now().After(a.expires) {
			s.pending.drop(id, a)
		}
		return store.GoogleAccount{}, ErrGoogleAttempt
	}
	if a.drive {
		if err := s.Enforce(ctx, u); err != nil {
			return store.GoogleAccount{}, err
		}
	}
	g := store.GoogleAccount{UserID: u.ID, Subject: a.identity.Subject, Email: a.identity.Email, DriveState: store.DriveOff, LinkedAt: s.now()}
	if a.drive && a.refresh != "" && u.Role == store.RoleAdmin {
		g.SealedRefresh, g.DriveState = s.SealSecret("google.refresh."+u.ID, a.refresh), store.DriveOK
	}
	// Se quita del mapa al terminar LinkGoogle (aún bajo a.mu): así DisconnectDrive y SetGoogleCredential
	// esperan a que esta escritura acabe antes de borrar Drive en la base.
	defer s.pending.drop(id, a)
	if err := s.store.LinkGoogle(ctx, g); errors.Is(err, store.ErrDuplicate) {
		return store.GoogleAccount{}, ErrGoogleTaken
	} else if err != nil {
		return store.GoogleAccount{}, err
	}
	return g, nil
}
