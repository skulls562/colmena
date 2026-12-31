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
	// Cupos separados: el registro o cuentas recién creadas no deben expulsar entradas ni bloquear a la dueña del equipo.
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
		if c := s.Google.Builtin; c.Validate() == nil {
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

// desktop es el cliente con el que se elige la cuenta sin código. Con una credencial propia no se usa: es de otro
// proyecto de Google y las copias quedarían repartidas entre los dos.
func (s *Service) desktop(ctx context.Context) (google.Credential, bool, error) {
	sealed, err := s.store.Setting(ctx, googleSetting)
	if err != nil || sealed != "" {
		return google.Credential{}, false, err
	}
	c := s.Google.Desktop
	return c, c.Validate() == nil, nil
}

// GooglePicker indica si se puede elegir la cuenta sin código (solo desde el mismo equipo, que decide quien llama).
func (s *Service) GooglePicker(ctx context.Context) (bool, error) {
	_, ok, err := s.desktop(ctx)
	return ok, err
}

// GoogleReady indica si se puede ofrecer Google con código.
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
	err := s.store.BreakDrive(ctx)
	s.driveMu.Lock()
	s.drive = nil
	s.driveGen++
	s.driveMu.Unlock()
	return err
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
	// link, signup, owner, drive, userID y session no cambian: se leen sin el candado.
	link    bool
	signup  bool
	first   bool // crea la primera cuenta, la dueña del equipo
	owner   bool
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
	// browser es el viaje por el navegador; nil si es con código.
	browser  *browserFlow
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

// GoogleStart es lo que se enseña para aprobar un intento. ID va en una cookie. Con URL se elige la cuenta en el
// navegador; sin ella, se escribe UserCode en Google.
type GoogleStart struct {
	ID              string
	URL             string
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
	// First: la cuenta que se acaba de crear es la primera.
	First bool
}

// GoogleOptions es cómo se pide un intento.
type GoogleOptions struct {
	// Redirect es la dirección de vuelta en este equipo; vacía si el navegador no está en él.
	Redirect string
	// App: se aprueba en otro navegador que el que pidió el intento (la ventana de Windows).
	App bool
	// Drive pide además las copias.
	Drive bool
}

// StartGoogleLogin pide un código para entrar. old es el intento anterior del mismo navegador.
func (s *Service) StartGoogleLogin(ctx context.Context, ip, old string, o GoogleOptions) (GoogleStart, error) {
	o.Drive = false
	return s.startGoogle(ctx, ip, old, &googleAttempt{}, o)
}

// StartGoogleLink abre un intento de vincular la cuenta de quien tiene la sesión; o.Drive pide además las
// copias, en su Drive. Vuelve a exigir su contraseña y su segundo factor.
func (s *Service) StartGoogleLink(ctx context.Context, ip, old string, u store.User, cookie, password, code string, o GoogleOptions) (GoogleStart, error) {
	drive := o.Drive
	if drive {
		if err := s.Enforce(ctx, u); err != nil {
			return GoogleStart{}, err
		}
	}
	if err := s.reauth(ctx, ip, u, password, code); err != nil {
		return GoogleStart{}, err
	}
	if drive {
		if _, err := s.store.CloudLinkByUser(ctx, u.ID); err == nil {
			return GoogleStart{}, errCloudOther
		} else if !errors.Is(err, store.ErrNotFound) {
			return GoogleStart{}, err
		}
	}
	return s.startGoogle(ctx, ip, old, &googleAttempt{link: true, owner: u.Role == store.RoleOwner, drive: drive, userID: u.ID, session: s.currentToken(cookie)}, o)
}

func (s *Service) startGoogle(ctx context.Context, ip, old string, a *googleAttempt, o GoogleOptions) (GoogleStart, error) {
	cred, picker, err := s.desktop(ctx)
	if err != nil {
		return GoogleStart{}, err
	}
	picker = picker && o.Redirect != ""
	if !picker {
		if cred, _, err = s.GoogleCredential(ctx); err != nil {
			return GoogleStart{}, err
		}
	}
	if cred.Validate() != nil {
		return GoogleStart{}, ErrGoogleOff
	}
	keys := []limitKey{{key: "gs|" + addressKey(ip), max: maxPerGoogleStart}}
	if !a.owner {
		keys = append(keys, limitKey{key: "gs", max: maxGoogleStartGlobal, protected: true})
	}
	if wait := s.limiter.takeKeys(keys, s.now()); wait > 0 {
		return GoogleStart{}, &ThrottledError{wait}
	}
	a.cred, a.drive, a.created = cred, o.Drive, s.Google.Now()
	id := rand.Text()
	out := GoogleStart{ID: id, Interval: googleBrowserInterval}
	if picker {
		a.browser = newBrowserFlow(o)
		a.interval, a.expires = googleBrowserInterval, a.created.Add(googleBrowserLife)
		out.URL, out.Expires = BrowserStartPath+"?k="+a.browser.ticket, a.expires
	} else {
		d, err := s.Google.RequestCode(ctx, cred, o.Drive)
		if err != nil {
			return GoogleStart{}, fmt.Errorf("%w: %w", ErrGoogleUnreachable, err)
		}
		a.code, a.interval, a.next, a.expires = d.DeviceCode, d.Interval, a.created.Add(d.Interval), a.created.Add(d.ExpiresIn)
		out = GoogleStart{ID: id, UserCode: d.UserCode, VerificationURL: d.VerificationURL, Interval: d.Interval, Expires: a.expires}
	}
	if err := s.pending.add(id, old, a, a.created); err != nil {
		return GoogleStart{}, err
	}
	return out, nil
}

type googlePool uint8

const (
	poolLogin googlePool = iota
	poolSignup
	poolLink
	poolOwnerLink
)

func (a *googleAttempt) pool() googlePool {
	switch {
	case a.link && a.owner:
		return poolOwnerLink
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
	case poolOwnerLink, poolLink:
		return maxGoogleLinks
	case poolSignup:
		return maxGoogleSignups
	default:
		return maxGoogleLogins
	}
}

// add guarda un intento en lugar del que hubiera en ese navegador (old). Con el cupo lleno se expulsa el más viejo,
// salvo en el de vincular de la dueña del equipo, que se rechaza para no cortar un enlace a Drive en marcha.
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
		if pool == poolOwnerLink {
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
	if a.browser != nil { // lo completa la vuelta de Google, no una pregunta
		if a.browser.failed == "" && a.browser.err == nil {
			return GooglePending, nil
		}
		s.pending.drop(id, a)
		return a.browser.failed, a.browser.err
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
	if err := s.approve(ctx, a, tokens); err != nil {
		s.pending.drop(id, a) // el código ya se gastó
		return "", err
	}
	return "", nil
}

// desktopRefresh marca un token de renovación que dio el cliente de escritorio: solo se renueva con él.
const desktopRefresh = "desktop:"

// approve comprueba la identidad que dio Google y la deja en el intento. Con su candado tomado.
func (s *Service) approve(ctx context.Context, a *googleAttempt, tokens google.Tokens) error {
	identity, err := s.Google.VerifyIDToken(ctx, a.cred.ClientID, tokens.IDToken)
	if err != nil {
		if !errors.Is(err, google.ErrIDToken) && !errors.Is(err, google.ErrClock) {
			return fmt.Errorf("%w: %w", ErrGoogleUnreachable, err)
		}
		return err
	}
	a.identity, a.expires = &identity, s.Google.Now().Add(googleConfirmLife)
	if a.drive && tokens.HasDrive() && tokens.Refresh != "" { // los demás se descartan
		a.refresh = tokens.Refresh
		if a.browser != nil {
			a.refresh = desktopRefresh + tokens.Refresh
		}
	}
	return nil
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
	if a.drive && a.refresh != "" {
		g.SealedRefresh, g.DriveState = s.SealSecret("google.refresh."+u.ID, a.refresh), store.DriveOK
	}
	// Se quita del mapa al terminar LinkGoogle (aún bajo a.mu): así DisconnectDrive y SetGoogleCredential
	// esperan a que esta escritura acabe antes de borrar Drive en la base.
	defer s.pending.drop(id, a)
	if err := s.store.LinkGoogle(ctx, g); errors.Is(err, store.ErrDuplicate) {
		return store.GoogleAccount{}, ErrGoogleTaken
	} else if errors.Is(err, store.ErrOtherCloud) {
		return store.GoogleAccount{}, errCloudOther
	} else if err != nil {
		return store.GoogleAccount{}, err
	}
	return g, nil
}
