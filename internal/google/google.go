package google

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
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/netguard"
)

const (
	// ScopeSignIn es lo que piden entrar y vincular; ScopeDrive solo se añade para las copias.
	ScopeSignIn = "openid email profile"
	ScopeDrive  = "https://www.googleapis.com/auth/drive.file"

	deviceURL = "https://oauth2.googleapis.com/device/code"
	tokenURL  = "https://oauth2.googleapis.com/token"
	certsURL  = "https://www.googleapis.com/oauth2/v3/certs"
	authURL   = "https://accounts.google.com/o/oauth2/v2/auth"

	requestTimeout  = 15 * time.Second
	maxBody         = 64 << 10
	defaultInterval = 5 * time.Second
	defaultExpiry   = 30 * time.Minute
)

var (
	// ErrPending: la persona todavía no ha aprobado el código.
	ErrPending = errors.New("falta aprobar el código en Google")
	// ErrSlowDown: hay que preguntar menos a menudo (5 s más).
	ErrSlowDown = errors.New("Google pide preguntar con más calma")
	// ErrDenied: la persona dijo que no.
	ErrDenied = errors.New("se denegó el permiso en Google")
	// ErrExpired: el código caducó o ya se usó.
	ErrExpired = errors.New("el código de Google caducó: empieza de nuevo")
	// ErrInvalidGrant: el permiso guardado ya no vale y hay que volver a conectar.
	ErrInvalidGrant = errors.New("Google ya no acepta este permiso: vuelve a conectar la cuenta")
	// ErrVerificationURL: la dirección que habría que enseñar no es la de Google.
	ErrVerificationURL = errors.New("Google respondió con una dirección de verificación inesperada")
)

var errorCodeForm = regexp.MustCompile(`^[a-z_]{1,64}$`)

// APIError es un rechazo de Google sin caso propio. Solo lleva el código, nunca el cuerpo.
type APIError struct {
	Status int
	Code   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Google rechazó la petición (%d, %s)", e.Status, e.Code)
}

// Client hace las peticiones. Los campos solo se cambian antes de usarlo (pruebas con un Google simulado).
type Client struct {
	HTTP      *http.Client
	DeviceURL string
	TokenURL  string
	CertsURL  string
	AuthURL   string
	Now       func() time.Time
	// Builtin y Desktop son las credenciales incluidas; vacías si el binario salió sin ellas.
	Builtin Credential
	Desktop Credential

	keys keyCache
}

// New crea un cliente que solo habla HTTPS con direcciones de Internet.
func New() *Client {
	return &Client{
		HTTP:      netguard.Policy{HTTPSOnly: true}.Client(requestTimeout),
		DeviceURL: deviceURL, TokenURL: tokenURL, CertsURL: certsURL, AuthURL: authURL, Now: time.Now,
		Builtin: builtin(), Desktop: builtinDesktop(),
	}
}

// ValidVerificationURL indica si se puede enlazar la dirección donde se escribe el código.
func ValidVerificationURL(u string) bool {
	return u == "https://www.google.com/device" || u == "https://google.com/device"
}

// DeviceCode es el intento recién abierto. DeviceCode no sale nunca del servidor.
type DeviceCode struct {
	DeviceCode      string `json:"-"`
	UserCode        string
	VerificationURL string
	ExpiresIn       time.Duration
	Interval        time.Duration
}

// Tokens es lo que da Google. Ninguno sale por la API, el registro ni la auditoría.
type Tokens struct {
	Access    string `json:"-"`
	Refresh   string `json:"-"`
	IDToken   string `json:"-"`
	Scope     string
	ExpiresIn time.Duration
}

// HasDrive mira lo concedido de verdad: la persona puede desmarcar Drive.
func (t Tokens) HasDrive() bool {
	for _, s := range strings.Fields(t.Scope) {
		if s == ScopeDrive {
			return true
		}
	}
	return false
}

// RequestCode pide un código para que la persona lo escriba en Google; drive pide además las copias.
func (c *Client) RequestCode(ctx context.Context, cred Credential, drive bool) (DeviceCode, error) {
	if err := cred.Validate(); err != nil {
		return DeviceCode{}, err
	}
	scope := ScopeSignIn
	if drive {
		scope += " " + ScopeDrive
	}
	var out struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURL string `json:"verification_url"`
		ExpiresIn       int    `json:"expires_in"`
		Interval        int    `json:"interval"`
	}
	if err := c.post(ctx, c.DeviceURL, url.Values{"client_id": {cred.ClientID}, "scope": {scope}}, &out); err != nil {
		return DeviceCode{}, err
	}
	if out.DeviceCode == "" || out.UserCode == "" {
		return DeviceCode{}, errors.New("Google no devolvió un código")
	}
	if !ValidVerificationURL(out.VerificationURL) {
		return DeviceCode{}, ErrVerificationURL
	}
	d := DeviceCode{
		DeviceCode: out.DeviceCode, UserCode: out.UserCode, VerificationURL: out.VerificationURL,
		ExpiresIn: seconds(out.ExpiresIn), Interval: seconds(out.Interval),
	}
	if d.ExpiresIn <= 0 {
		d.ExpiresIn = defaultExpiry
	}
	if d.Interval <= 0 {
		d.Interval = defaultInterval
	}
	return d, nil
}

// Poll pregunta una vez si el código ya se aprobó. Quien llama respeta el intervalo.
func (c *Client) Poll(ctx context.Context, cred Credential, deviceCode string) (Tokens, error) {
	t, err := c.token(ctx, cred, url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {deviceCode},
	})
	// Se decide por el campo «error», no por el estado HTTP.
	switch code := errorCode(err); code {
	case "authorization_pending":
		return Tokens{}, ErrPending
	case "slow_down":
		return Tokens{}, ErrSlowDown
	case "access_denied":
		return Tokens{}, ErrDenied
	case "expired_token", "invalid_grant":
		return Tokens{}, ErrExpired
	}
	if err == nil && t.IDToken == "" {
		return Tokens{}, errors.New("Google no devolvió la identidad")
	}
	return t, err
}

// Authorization es una petición de permiso por el navegador (código de autorización con PKCE).
type Authorization struct {
	Redirect string
	State    string
	Verifier string
	Drive    bool
}

// AuthAddress es la página de Google donde se elige la cuenta. Con Drive hace falta «consent» para que dé un token de
// renovación aunque ya se hubiera dado el permiso antes.
func (c *Client) AuthAddress(cred Credential, a Authorization) string {
	challenge := sha256.Sum256([]byte(a.Verifier))
	q := url.Values{
		"client_id": {cred.ClientID}, "redirect_uri": {a.Redirect}, "response_type": {"code"}, "scope": {ScopeSignIn},
		"state": {a.State}, "prompt": {"select_account"}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	if a.Drive {
		q.Set("scope", ScopeSignIn+" "+ScopeDrive)
		q.Set("access_type", "offline")
		q.Set("prompt", "consent select_account")
	}
	return c.AuthURL + "?" + q.Encode()
}

// Exchange cambia el código que Google devolvió al navegador por los tokens.
func (c *Client) Exchange(ctx context.Context, cred Credential, code string, a Authorization) (Tokens, error) {
	t, err := c.token(ctx, cred, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {a.Verifier}, "redirect_uri": {a.Redirect},
	})
	if errorCode(err) == "invalid_grant" {
		return Tokens{}, ErrExpired
	}
	if err == nil && t.IDToken == "" {
		return Tokens{}, errors.New("Google no devolvió la identidad")
	}
	return t, err
}

// Refresh cambia el token de renovación por uno de acceso.
func (c *Client) Refresh(ctx context.Context, cred Credential, refreshToken string) (Tokens, error) {
	t, err := c.token(ctx, cred, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}})
	if errorCode(err) == "invalid_grant" {
		return Tokens{}, ErrInvalidGrant
	}
	return t, err
}

func (c *Client) token(ctx context.Context, cred Credential, form url.Values) (Tokens, error) {
	if err := cred.Validate(); err != nil {
		return Tokens{}, err
	}
	form.Set("client_id", cred.ClientID)
	form.Set("client_secret", cred.ClientSecret)
	var out struct {
		Access    string `json:"access_token"`
		Refresh   string `json:"refresh_token"`
		IDToken   string `json:"id_token"`
		Scope     string `json:"scope"`
		ExpiresIn int    `json:"expires_in"`
	}
	if err := c.post(ctx, c.TokenURL, form, &out); err != nil {
		return Tokens{}, err
	}
	if out.Access == "" {
		return Tokens{}, errors.New("Google no devolvió un token de acceso")
	}
	return Tokens{Access: out.Access, Refresh: out.Refresh, IDToken: out.IDToken, Scope: out.Scope, ExpiresIn: seconds(out.ExpiresIn)}, nil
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
	status, _, body, err := c.do(req)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		var fail struct {
			Error     string `json:"error"`
			ErrorCode string `json:"error_code"` // así llega el exceso de cuota al pedir códigos
		}
		_ = json.Unmarshal(body, &fail) // sin JSON queda como «unknown»
		code := fail.Error
		if code == "" {
			code = fail.ErrorCode
		}
		if !errorCodeForm.MatchString(code) {
			code = "unknown"
		}
		return &APIError{Status: status, Code: code}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return errors.New("Google respondió algo que no se entiende")
	}
	return nil
}

// do no sigue redirecciones (llevarían el secreto a otra parte) y lee como mucho maxBody.
func (c *Client) do(req *http.Request) (int, http.Header, []byte, error) {
	hc := *c.HTTP
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := hc.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("no se pudo hablar con Google: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("no se pudo leer la respuesta de Google: %w", err)
	}
	if len(body) > maxBody {
		return 0, nil, nil, errors.New("la respuesta de Google es demasiado grande")
	}
	return res.StatusCode, res.Header, body, nil
}
