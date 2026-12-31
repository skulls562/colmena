// Package cloudauth conecta las cuentas de Dropbox y OneDrive para las copias: OAuth de cliente público, sin secreto
// (PKCE sin redirección en Dropbox y código de dispositivo en Microsoft). Solo usa la biblioteca estándar.
package cloudauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/netguard"
)

// Los proveedores de este paquete.
const (
	Dropbox  = "dropbox"
	OneDrive = "onedrive"
)

// Name es cómo se llama un proveedor en los mensajes.
func Name(provider string) string {
	switch provider {
	case Dropbox:
		return "Dropbox"
	case OneDrive:
		return "OneDrive"
	}
	return "Google Drive"
}

// dropboxKey y onedriveClientID se ponen al compilar, con -ldflags -X (scripts/build.*). No son secretos: identifican a
// la app y cualquiera los saca del binario.
var dropboxKey, onedriveClientID string

const (
	dropboxAuthURL    = "https://www.dropbox.com/oauth2/authorize"
	dropboxTokenURL   = "https://api.dropboxapi.com/oauth2/token"
	dropboxAccountURL = "https://api.dropboxapi.com/2/users/get_current_account"
	deviceURL         = "https://login.microsoftonline.com/common/oauth2/v2.0/devicecode"
	tokenURL          = "https://login.microsoftonline.com/common/oauth2/v2.0/token"
	appRootURL        = "https://graph.microsoft.com/v1.0/me/drive/special/approot"

	// dropboxScopes es lo que se pide a Dropbox, con la app limitada a su carpeta.
	dropboxScopes = "account_info.read files.metadata.read files.metadata.write files.content.read files.content.write"
	// onedriveScopes limita Colmena a la carpeta de su aplicación.
	onedriveScopes = "Files.ReadWrite.AppFolder offline_access"

	requestTimeout  = 15 * time.Second
	maxBody         = 64 << 10
	defaultInterval = 5 * time.Second
	defaultExpiry   = 15 * time.Minute
)

var (
	ErrPending         = errors.New("falta aprobar el código en Microsoft")
	ErrSlowDown        = errors.New("Microsoft pide preguntar con más calma")
	ErrDenied          = errors.New("se denegó el permiso")
	ErrExpired         = errors.New("el código caducó: empieza de nuevo")
	ErrCode            = errors.New("Dropbox no acepta ese código: cópialo entero o empieza de nuevo")
	ErrScope           = errors.New("a la app de Dropbox le faltan permisos: actívalos en su pestaña Permissions y vuelve a conectar")
	ErrInvalidGrant    = errors.New("la nube ya no acepta este permiso: vuelve a conectar la cuenta")
	ErrVerificationURL = errors.New("Microsoft respondió con una dirección de verificación inesperada")
)

var (
	idForms = map[string]*regexp.Regexp{
		Dropbox:  regexp.MustCompile(`^[a-z0-9]{10,32}$`),
		OneDrive: regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
	}
	errorCodeForm = regexp.MustCompile(`^[a-z_]{1,64}$`)
)

// ValidID comprueba la forma de la app key o del client id, no que el proveedor lo acepte.
func ValidID(provider, id string) bool {
	form := idForms[provider]
	return form != nil && form.MatchString(id)
}

// APIError es un rechazo sin caso propio. Solo lleva el código, nunca el cuerpo.
type APIError struct {
	Status int
	Code   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("la nube rechazó la petición (%d, %s)", e.Status, e.Code)
}

// Client hace las peticiones. Los campos solo se cambian antes de usarlo (pruebas con servidores simulados).
type Client struct {
	HTTP              *http.Client
	DropboxAuthURL    string
	DropboxTokenURL   string
	DropboxAccountURL string
	DeviceURL         string
	TokenURL          string
	AppRootURL        string
	// Builtin son las app key y client id incluidos al compilar, por proveedor; faltan si el binario salió sin ellos.
	Builtin map[string]string
}

// New crea un cliente que solo habla HTTPS con direcciones de Internet.
func New() *Client {
	c := &Client{
		HTTP:           netguard.Policy{HTTPSOnly: true}.Client(requestTimeout),
		DropboxAuthURL: dropboxAuthURL, DropboxTokenURL: dropboxTokenURL, DropboxAccountURL: dropboxAccountURL,
		DeviceURL: deviceURL, TokenURL: tokenURL, AppRootURL: appRootURL,
		Builtin: map[string]string{},
	}
	for provider, id := range map[string]string{Dropbox: dropboxKey, OneDrive: onedriveClientID} {
		if ValidID(provider, id) {
			c.Builtin[provider] = id
		}
	}
	return c
}

// Tokens es lo que da el proveedor. Ninguno sale por la API, el registro ni la auditoría.
type Tokens struct {
	Access    string `json:"-"`
	Refresh   string `json:"-"`
	Scope     string
	ExpiresIn time.Duration
}

// DropboxAddress es la página donde se autoriza. Sin redirect_uri, Dropbox enseña un código para copiar.
func (c *Client) DropboxAddress(key, verifier string) string {
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id": {key}, "response_type": {"code"}, "token_access_type": {"offline"}, "scope": {dropboxScopes},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}
	return c.DropboxAuthURL + "?" + q.Encode()
}

// DropboxExchange cambia el código que la persona pegó por los tokens.
func (c *Client) DropboxExchange(ctx context.Context, key, code, verifier string) (Tokens, error) {
	t, err := c.token(ctx, c.DropboxTokenURL, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {key}, "code": {code}, "code_verifier": {verifier},
	})
	if errorCode(err) == "invalid_grant" {
		return Tokens{}, ErrCode
	}
	if err != nil {
		return Tokens{}, err
	}
	granted := strings.Fields(t.Scope)
	for _, want := range strings.Fields(dropboxScopes) {
		if !slices.Contains(granted, want) {
			return Tokens{}, ErrScope
		}
	}
	if t.Refresh == "" {
		return Tokens{}, errors.New("Dropbox no devolvió un permiso duradero")
	}
	return t, nil
}

// DeviceCode es el intento recién abierto en Microsoft. DeviceCode no sale nunca del servidor.
type DeviceCode struct {
	DeviceCode      string `json:"-"`
	UserCode        string
	VerificationURL string
	ExpiresIn       time.Duration
	Interval        time.Duration
}

// validVerificationURL indica si se puede enlazar la dirección donde se escribe el código.
func validVerificationURL(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Scheme == "https" && u.User == nil &&
		slices.Contains([]string{"microsoft.com", "www.microsoft.com", "login.microsoftonline.com"}, u.Host)
}

// RequestCode pide un código para que la persona lo escriba en Microsoft.
func (c *Client) RequestCode(ctx context.Context, clientID string) (DeviceCode, error) {
	var out struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		URI        string `json:"verification_uri"`
		ExpiresIn  int    `json:"expires_in"`
		Interval   int    `json:"interval"`
	}
	if err := c.post(ctx, c.DeviceURL, url.Values{"client_id": {clientID}, "scope": {onedriveScopes}}, &out); err != nil {
		return DeviceCode{}, err
	}
	if out.DeviceCode == "" || out.UserCode == "" {
		return DeviceCode{}, errors.New("Microsoft no devolvió un código")
	}
	if !validVerificationURL(out.URI) {
		return DeviceCode{}, ErrVerificationURL
	}
	d := DeviceCode{DeviceCode: out.DeviceCode, UserCode: out.UserCode, VerificationURL: out.URI,
		ExpiresIn: seconds(out.ExpiresIn), Interval: seconds(out.Interval)}
	if d.ExpiresIn <= 0 {
		d.ExpiresIn = defaultExpiry
	}
	if d.Interval <= 0 {
		d.Interval = defaultInterval
	}
	return d, nil
}

// Poll pregunta una vez si el código ya se aprobó. Quien llama respeta el intervalo.
func (c *Client) Poll(ctx context.Context, clientID, deviceCode string) (Tokens, error) {
	t, err := c.token(ctx, c.TokenURL, url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "client_id": {clientID}, "device_code": {deviceCode},
	})
	switch errorCode(err) {
	case "authorization_pending":
		return Tokens{}, ErrPending
	case "slow_down":
		return Tokens{}, ErrSlowDown
	case "authorization_declined", "access_denied":
		return Tokens{}, ErrDenied
	case "expired_token", "bad_verification_code", "invalid_grant":
		return Tokens{}, ErrExpired
	}
	if err == nil && t.Refresh == "" {
		return Tokens{}, errors.New("Microsoft no devolvió un permiso duradero")
	}
	return t, err
}

// Refresh cambia el token de renovación por uno de acceso. Microsoft devuelve además uno de renovación nuevo, que hay
// que guardar: el viejo caduca con el tiempo.
func (c *Client) Refresh(ctx context.Context, provider, id, refresh string) (Tokens, error) {
	address := c.DropboxTokenURL
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {id}, "refresh_token": {refresh}}
	if provider == OneDrive {
		address = c.TokenURL
		form.Set("scope", onedriveScopes)
	}
	t, err := c.token(ctx, address, form)
	if errorCode(err) == "invalid_grant" {
		return Tokens{}, ErrInvalidGrant
	}
	return t, err
}

// Account es lo que hace falta saber de la cuenta conectada.
type Account struct {
	// Name es el correo o el nombre, para enseñarlo.
	Name string
	// DriveID, DriveType y RootID son, en OneDrive, el disco y la carpeta de la aplicación.
	DriveID, DriveType, RootID string
}

var driveIDForm = regexp.MustCompile(`^[A-Za-z0-9!_.-]{1,200}$`)

// Account pregunta de quién es el acceso. En OneDrive, además, crea la carpeta de la aplicación si no está.
func (c *Client) Account(ctx context.Context, provider, access string) (Account, error) {
	method, address := http.MethodPost, c.DropboxAccountURL
	if provider == OneDrive {
		method, address = http.MethodGet, c.AppRootURL
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return Account{}, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	var out struct {
		Email  string `json:"email"`
		ID     string `json:"id"`
		Parent struct {
			DriveID   string `json:"driveId"`
			DriveType string `json:"driveType"`
		} `json:"parentReference"`
		CreatedBy struct {
			User struct {
				Name string `json:"displayName"`
			} `json:"user"`
		} `json:"createdBy"`
	}
	if err := c.send(req, &out); err != nil {
		return Account{}, err
	}
	if provider == Dropbox {
		return Account{Name: clip(out.Email)}, nil
	}
	a := Account{Name: clip(out.CreatedBy.User.Name), DriveID: out.Parent.DriveID, DriveType: out.Parent.DriveType, RootID: out.ID}
	if !driveIDForm.MatchString(a.DriveID) || !driveIDForm.MatchString(a.RootID) ||
		!slices.Contains([]string{"personal", "business", "documentLibrary"}, a.DriveType) {
		return Account{}, errors.New("Microsoft no dio la carpeta de la aplicación")
	}
	return a, nil
}

func clip(s string) string {
	r := []rune(s)
	return string(r[:min(len(r), 254)])
}

func (c *Client) token(ctx context.Context, address string, form url.Values) (Tokens, error) {
	var out struct {
		Access    string `json:"access_token"`
		Refresh   string `json:"refresh_token"`
		Scope     string `json:"scope"`
		ExpiresIn int    `json:"expires_in"`
	}
	if err := c.post(ctx, address, form, &out); err != nil {
		return Tokens{}, err
	}
	if out.Access == "" {
		return Tokens{}, errors.New("la nube no devolvió un token de acceso")
	}
	return Tokens{Access: out.Access, Refresh: out.Refresh, Scope: out.Scope, ExpiresIn: seconds(out.ExpiresIn)}, nil
}

func seconds(n int) time.Duration { return time.Duration(n) * time.Second }

func errorCode(err error) string {
	var api *APIError
	if errors.As(err, &api) {
		return api.Code
	}
	return ""
}

func (c *Client) post(ctx context.Context, address string, form url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.send(req, out)
}

// send no sigue redirecciones (llevarían el token a otra parte) y lee como mucho maxBody.
func (c *Client) send(req *http.Request, out any) error {
	hc := *c.HTTP
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("no se pudo hablar con la nube: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return fmt.Errorf("no se pudo leer la respuesta de la nube: %w", err)
	}
	if len(body) > maxBody {
		return errors.New("la respuesta de la nube es demasiado grande")
	}
	if res.StatusCode != http.StatusOK {
		var fail struct {
			Error any `json:"error"`
		}
		_ = json.Unmarshal(body, &fail) // sin JSON queda como «unknown»
		code, _ := fail.Error.(string)
		if !errorCodeForm.MatchString(code) {
			code = "unknown"
		}
		return &APIError{Status: res.StatusCode, Code: code}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return errors.New("la nube respondió algo que no se entiende")
	}
	return nil
}
