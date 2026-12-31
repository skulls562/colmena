package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/cloudauth"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

// Las nubes que no son Drive (Dropbox y OneDrive). Como con Drive, el token de renovación va cifrado en la base y el de
// acceso solo en memoria; los intentos de conectar viven solo en memoria, uno por cuenta. Una cuenta usa una nube a la
// vez.

// ProviderDrive es el nombre de Google Drive entre los proveedores de la nube.
const ProviderDrive = "drive"

const (
	cloudDropboxLife = 10 * time.Minute
	cloudPollBusy    = 5 * time.Second
	maxCloudCodes    = 5 // códigos pegados por intento
)

// ErrCloudSynced se da al conectar una de estas nubes con servidores sincronizados.
var ErrCloudSynced = fault.WithCode(fault.Conflict("tienes servidores sincronizados, que solo funcionan con Google Drive: deja de sincronizarlos antes de cambiar de nube"), "cloud.sync_on", nil)

var (
	errNoCloud       = fault.WithCode(fault.Conflict("no hay ninguna nube conectada"), "cloud.no_link", nil)
	errCloudBroken   = fault.WithCode(fault.Conflict("la nube dejó de aceptar el permiso: vuelve a conectar la cuenta"), "cloud.link_broken", nil)
	errCloudAttempt  = fault.WithCode(fault.Conflict("este intento de conectar ya no vale: empieza de nuevo"), "cloud.attempt", nil)
	errCloudOther    = fault.WithCode(fault.Conflict("ya hay otra nube conectada: desconéctala antes"), "cloud.other_provider", nil)
	errCloudProvider = fault.Invalid("provider", "proveedor desconocido")
	errCloudCode     = fault.WithCode(fault.Invalid("code", "%s", cloudauth.ErrCode.Error()), "cloud.paste_code", nil)
	errCloudScope    = fault.WithCode(fault.Conflict("%s", cloudauth.ErrScope.Error()), "cloud.scope", nil)
	errCloudDenied   = fault.WithCode(fault.Conflict("%s", cloudauth.ErrDenied.Error()), "cloud.denied", nil)
	errCloudExpired  = fault.WithCode(fault.Conflict("%s", cloudauth.ErrExpired.Error()), "cloud.expired", nil)
)

func cloudError(kind func(string, ...any) error, code, provider, format string) error {
	name := cloudauth.Name(provider)
	return fault.WithCode(kind(format, name), code, map[string]string{"provider": name})
}

func errCloudApp(provider string) error {
	return cloudError(fault.Conflict, "cloud.app_missing", provider,
		"falta la app de %s en esta Colmena: la dueña del equipo la pone en Administración, en «Conexiones»")
}

func cloudUnreachable(provider string, err error) error {
	return fmt.Errorf("%w: %w", cloudError(fault.Unavailable, "cloud.provider_unreachable", provider,
		"no se pudo hablar con %s; revisa la conexión y la app"), err)
}

// cloudSecret es el nombre con el que se cifra el token de renovación de una cuenta.
func cloudSecret(provider, userID string) string { return "cloud.refresh." + provider + "." + userID }

func cloudSetting(provider string) string { return "cloud." + provider + ".app" }

type cloudAttempt struct {
	mu               sync.Mutex // un canje a la vez
	provider, app    string
	verifier, device string
	interval         time.Duration
	next, expires    time.Time
	tries            int
}

type cloudCached struct {
	sealed string
	access CloudAccess
}

// CloudAccess es lo que hace falta para usar la nube. Es secreto: no sale por la API, el registro ni la auditoría.
type CloudAccess struct {
	Provider, ClientID         string
	Access, Refresh            string
	Expires                    time.Time
	DriveID, DriveType, RootID string
}

// CloudStart es el intento recién abierto: con URL se autoriza y se pega el código (Dropbox); sin ella se escribe
// UserCode en VerificationURL (OneDrive).
type CloudStart struct {
	URL             string
	UserCode        string
	VerificationURL string
	Interval        time.Duration
	Expires         time.Time
}

func knownCloud(provider string) bool {
	return provider == cloudauth.Dropbox || provider == cloudauth.OneDrive
}

// CloudLink dice qué nube usa una cuenta, cómo está y con qué nombre; provider vacío si ninguna.
func (s *Service) CloudLink(ctx context.Context, userID string) (provider, state, account string, err error) {
	l, err := s.store.CloudLinkByUser(ctx, userID)
	if err == nil {
		return l.Provider, l.State, l.Account, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return "", "", "", err
	}
	state, account, err = s.Drive(ctx, userID)
	if state != store.DriveOff {
		provider = ProviderDrive
	}
	return provider, state, account, err
}

// CloudCredential es la app key o client id que se usa: el propio si lo hay y, si no, el incluido al compilar.
func (s *Service) CloudCredential(ctx context.Context, provider string) (id, source string, err error) {
	if !knownCloud(provider) {
		return "", CredentialNone, errCloudProvider
	}
	own, err := s.store.Setting(ctx, cloudSetting(provider))
	switch {
	case err != nil:
		return "", CredentialNone, err
	case own != "":
		return own, CredentialCustom, nil
	case s.Cloud.Builtin[provider] != "":
		return s.Cloud.Builtin[provider], CredentialBuiltin, nil
	}
	return "", CredentialNone, nil
}

// SetCloudCredential guarda una app propia; vacía vuelve a la incluida. Los permisos dados a otra app ya no valen.
func (s *Service) SetCloudCredential(ctx context.Context, provider, id string) error {
	if !knownCloud(provider) {
		return errCloudProvider
	}
	if id != "" && !cloudauth.ValidID(provider, id) {
		return fault.WithCode(fault.Invalid("client_id", "eso no tiene la forma de una app de %s", cloudauth.Name(provider)),
			"cloud.app_form", map[string]string{"provider": cloudauth.Name(provider)})
	}
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	if err := s.store.SetSetting(ctx, cloudSetting(provider), id); err != nil {
		return err
	}
	for user, a := range s.cloudTries {
		if a.provider == provider {
			delete(s.cloudTries, user)
		}
	}
	for user, c := range s.cloudCache {
		if c.access.Provider == provider {
			delete(s.cloudCache, user)
		}
	}
	return s.store.BreakCloudLinks(ctx, provider)
}

// StartCloudLink abre un intento de conectar la nube de u. Quien llama ya comprobó que es u (Reauth).
func (s *Service) StartCloudLink(ctx context.Context, u store.User, provider string) (CloudStart, error) {
	if err := s.Enforce(ctx, u); err != nil {
		return CloudStart{}, err
	}
	app, _, err := s.CloudCredential(ctx, provider)
	if err != nil {
		return CloudStart{}, err
	}
	if app == "" {
		return CloudStart{}, errCloudApp(provider)
	}
	if used, _, _, err := s.CloudLink(ctx, u.ID); err != nil {
		return CloudStart{}, err
	} else if used != "" && used != provider {
		return CloudStart{}, errCloudOther
	}
	a := &cloudAttempt{provider: provider, app: app}
	var out CloudStart
	if provider == cloudauth.Dropbox {
		a.verifier = rand.Text() + rand.Text() // PKCE pide al menos 43 caracteres
		a.expires = s.now().Add(cloudDropboxLife)
		out = CloudStart{URL: s.Cloud.DropboxAddress(app, a.verifier), Expires: a.expires}
	} else {
		d, err := s.Cloud.RequestCode(ctx, app)
		if err != nil {
			return CloudStart{}, cloudUnreachable(provider, err)
		}
		a.device, a.interval, a.next, a.expires = d.DeviceCode, d.Interval, s.now().Add(d.Interval), s.now().Add(d.ExpiresIn)
		out = CloudStart{UserCode: d.UserCode, VerificationURL: d.VerificationURL, Interval: d.Interval, Expires: a.expires}
	}
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	if s.cloudTries == nil {
		s.cloudTries = map[string]*cloudAttempt{}
	}
	maps.DeleteFunc(s.cloudTries, func(_ string, old *cloudAttempt) bool { return !s.now().Before(old.expires) })
	s.cloudTries[u.ID] = a
	return out, nil
}

func (s *Service) cloudAttempt(userID, provider string) (*cloudAttempt, error) {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	a := s.cloudTries[userID]
	if a == nil || a.provider != provider || !s.now().Before(a.expires) {
		return nil, errCloudAttempt
	}
	return a, nil
}

func (s *Service) dropCloudAttempt(userID string, a *cloudAttempt) {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	if s.cloudTries[userID] == a {
		delete(s.cloudTries, userID)
	}
}

var pastedCode = regexp.MustCompile(`^[A-Za-z0-9_-]{10,512}$`)

// FinishCloudLink cambia el código que la persona pegó (Dropbox) y conecta.
func (s *Service) FinishCloudLink(ctx context.Context, userID, provider, code string) error {
	a, err := s.cloudAttempt(userID, provider)
	if err != nil {
		return err
	}
	if a.verifier == "" {
		return errCloudAttempt
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.tries++; a.tries > maxCloudCodes {
		s.dropCloudAttempt(userID, a)
		return errCloudAttempt
	}
	code = strings.TrimSpace(code)
	if !pastedCode.MatchString(code) {
		return errCloudCode
	}
	tokens, err := s.Cloud.DropboxExchange(ctx, a.app, code, a.verifier)
	switch {
	case errors.Is(err, cloudauth.ErrCode):
		return errCloudCode
	case errors.Is(err, cloudauth.ErrScope):
		return errCloudScope
	case err != nil:
		return cloudUnreachable(provider, err)
	}
	return s.saveCloud(ctx, userID, a, tokens)
}

// PollCloudLink pregunta si el código de Microsoft ya se aprobó; done indica que ya está conectada. interval es lo que
// hay que esperar antes de volver a preguntar.
func (s *Service) PollCloudLink(ctx context.Context, userID, provider string) (done bool, interval time.Duration, err error) {
	a, err := s.cloudAttempt(userID, provider)
	if err != nil {
		return false, 0, err
	}
	if a.device == "" {
		return false, 0, errCloudAttempt
	}
	if !a.mu.TryLock() {
		return false, cloudPollBusy, nil // otra petición está preguntando; el intervalo es suyo
	}
	defer a.mu.Unlock()
	if s.now().Before(a.next) {
		return false, a.interval, nil
	}
	tokens, err := s.Cloud.Poll(ctx, a.app, a.device)
	switch {
	case errors.Is(err, cloudauth.ErrSlowDown):
		a.interval += 5 * time.Second
		fallthrough
	case errors.Is(err, cloudauth.ErrPending):
		a.next = s.now().Add(a.interval)
		return false, a.interval, nil
	case errors.Is(err, cloudauth.ErrDenied):
		s.dropCloudAttempt(userID, a)
		return false, 0, errCloudDenied
	case errors.Is(err, cloudauth.ErrExpired):
		s.dropCloudAttempt(userID, a)
		return false, 0, errCloudExpired
	case err != nil:
		a.next = s.now().Add(a.interval)
		return false, a.interval, cloudUnreachable(provider, err)
	}
	if err := s.saveCloud(ctx, userID, a, tokens); err != nil {
		return false, 0, err
	}
	return true, 0, nil
}

// saveCloud guarda la conexión, salvo que el intento ya no sea el de la cuenta (se desconectó o se empezó otro) o la app
// haya cambiado desde que se abrió.
func (s *Service) saveCloud(ctx context.Context, userID string, a *cloudAttempt, t cloudauth.Tokens) error {
	account, err := s.Cloud.Account(ctx, a.provider, t.Access)
	if err != nil {
		return cloudUnreachable(a.provider, err)
	}
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	if s.cloudTries[userID] != a {
		return errCloudAttempt
	}
	delete(s.cloudTries, userID)
	if app, _, err := s.CloudCredential(ctx, a.provider); err != nil {
		return err
	} else if app != a.app {
		return errCloudAttempt
	}
	delete(s.cloudCache, userID)
	err = s.store.SaveCloudLink(ctx, store.CloudLink{
		UserID: userID, Provider: a.provider, Account: account.Name, State: store.DriveOK,
		Sealed:  s.SealSecret(cloudSecret(a.provider, userID), t.Refresh),
		DriveID: account.DriveID, DriveType: account.DriveType, RootID: account.RootID, LinkedAt: s.now(),
	})
	switch {
	case errors.Is(err, store.ErrOtherCloud):
		return errCloudOther
	case errors.Is(err, store.ErrSynced):
		return ErrCloudSynced
	}
	return err
}

// CloudToken devuelve el acceso a la nube de una cuenta que usa Dropbox u OneDrive.
func (s *Service) CloudToken(ctx context.Context, userID string) (CloudAccess, error) {
	// De una en una: dos renovaciones a la vez con el mismo token dejarían en memoria otro que el guardado, y si el
	// proveedor solo lo admite una vez, la segunda fallaría.
	turn, _ := s.cloudTurn.LoadOrStore(userID, new(sync.Mutex))
	turn.(*sync.Mutex).Lock()
	defer turn.(*sync.Mutex).Unlock()
	l, err := s.store.CloudLinkByUser(ctx, userID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return CloudAccess{}, errNoCloud
	case err != nil:
		return CloudAccess{}, err
	case l.State != store.DriveOK:
		return CloudAccess{}, errCloudBroken
	}
	broken := func() (CloudAccess, error) {
		return CloudAccess{}, errors.Join(errCloudBroken, s.store.BreakCloudLink(ctx, userID, l.Sealed))
	}
	refresh, err := s.OpenSecret(cloudSecret(l.Provider, userID), l.Sealed)
	if err != nil { // cambió session.key
		return broken()
	}
	app, _, err := s.CloudCredential(ctx, l.Provider)
	if err != nil {
		return CloudAccess{}, err
	}
	if app == "" {
		return CloudAccess{}, errCloudApp(l.Provider)
	}
	s.cloudMu.Lock()
	c := s.cloudCache[userID]
	s.cloudMu.Unlock()
	if c.sealed == l.Sealed && c.access.ClientID == app && c.access.Expires.Sub(s.now()) > driveMargin {
		return c.access, nil
	}
	tokens, err := s.Cloud.Refresh(ctx, l.Provider, app, refresh)
	if errors.Is(err, cloudauth.ErrInvalidGrant) {
		return broken()
	}
	if err != nil {
		return CloudAccess{}, cloudUnreachable(l.Provider, err)
	}
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	// Se relee: pudo desconectarse o cambiarse mientras la nube contestaba.
	now, err := s.store.CloudLinkByUser(ctx, userID)
	if err != nil || now.Provider != l.Provider || !now.LinkedAt.Equal(l.LinkedAt) {
		return CloudAccess{}, errNoCloud
	}
	if now.State != store.DriveOK {
		return CloudAccess{}, errCloudBroken
	}
	sealed := now.Sealed
	if tokens.Refresh != "" && tokens.Refresh != refresh {
		// Microsoft da uno de renovación nuevo cada vez: se guarda para que la conexión no caduque.
		next := s.SealSecret(cloudSecret(l.Provider, userID), tokens.Refresh)
		if err := s.store.RotateCloudLink(ctx, userID, l.Sealed, next); err != nil {
			return CloudAccess{}, err
		}
		if now.Sealed == l.Sealed {
			sealed = next
		}
		refresh = tokens.Refresh
	}
	out := CloudAccess{Provider: l.Provider, ClientID: app, Access: tokens.Access, Refresh: refresh,
		Expires: s.now().Add(tokens.ExpiresIn), DriveID: l.DriveID, DriveType: l.DriveType, RootID: l.RootID}
	if s.cloudCache == nil {
		s.cloudCache = map[string]cloudCached{}
	}
	s.cloudCache[userID] = cloudCached{sealed, out}
	return out, nil
}

// DisconnectCloud olvida la nube de una cuenta, sea cual sea, y anula sus intentos a medias. El vínculo con Google para
// entrar sigue.
func (s *Service) DisconnectCloud(ctx context.Context, userID string) error {
	s.cloudMu.Lock()
	delete(s.cloudTries, userID)
	delete(s.cloudCache, userID)
	err := s.store.DeleteCloudLink(ctx, userID)
	s.cloudMu.Unlock()
	return errors.Join(err, s.DisconnectDrive(ctx, userID))
}
