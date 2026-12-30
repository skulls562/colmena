package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // lo fija RFC 6238; es lo que admiten todas las aplicaciones
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

const (
	totpPeriod  = 30 // segundos
	totpDigits  = 6
	totpWindow  = 1 // pasos de más y de menos que se aceptan por relojes desajustados
	totpSecret  = 20
	issuer      = "Colmena"
	codeCount   = 10
	codeLength  = 10
	settingRole = "totp_required_roles"
)

var (
	// ErrCodeRequired indica que la contraseña es buena y falta el segundo factor.
	ErrCodeRequired = errors.New("escribe el código de tu aplicación de verificación")
	// ErrBadCode indica un segundo factor incorrecto o ya usado.
	ErrBadCode = errors.New("el código no es válido o ya se usó")
	// ErrFactorSetup indica que el rol exige un segundo factor que aún no está activo.
	ErrFactorSetup = errors.New("tu rol exige verificación en dos pasos; actívala para continuar")

	b32 = base32.StdEncoding.WithPadding(base32.NoPadding)
)

// hotp es el código de RFC 4226 para un contador.
func hotp(secret []byte, counter uint64) string {
	mac := hmac.New(sha1.New, secret)
	_ = binary.Write(mac, binary.BigEndian, counter) // un hash nunca falla
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[at:at+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, n%1_000_000)
}

// matchStep busca qué paso de tiempo corresponde a un código, dentro de la ventana.
func matchStep(secret []byte, code string, now time.Time) (int64, bool) {
	current := now.Unix() / totpPeriod
	found, ok := int64(0), false
	for step := current - totpWindow; step <= current+totpWindow; step++ {
		if subtle.ConstantTimeCompare([]byte(hotp(secret, uint64(step))), []byte(code)) == 1 {
			found, ok = step, true
		}
	}
	return found, ok
}

func (s *Service) derive(purpose string) []byte {
	key, err := hkdf.Key(sha256.New, s.key, nil, "colmena/"+purpose, 32)
	if err != nil {
		panic(err) // solo falla con longitudes imposibles
	}
	return key
}

func (s *Service) aead(purpose string) cipher.AEAD {
	block, err := aes.NewCipher(s.derive(purpose))
	if err == nil {
		var gcm cipher.AEAD
		if gcm, err = cipher.NewGCM(block); err == nil {
			return gcm
		}
	}
	panic(err) // la clave siempre mide 32 bytes
}

// seal cifra el secreto: quien robe solo la base de datos no puede generar códigos.
func (s *Service) seal(userID string, secret []byte) string {
	return base64.RawStdEncoding.EncodeToString(sealWith(s.aead("totp"), userID, secret))
}

// sealWith cifra secret atado a owner. Lo primero que devuelve es el nonce.
func sealWith(gcm cipher.AEAD, owner string, secret []byte) []byte {
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce)
	return gcm.Seal(nonce, nonce, secret, []byte(owner))
}

var errSealed = errors.New("el secreto guardado no se puede leer: ¿cambió session.key?")

func openWith(gcm cipher.AEAD, owner string, raw []byte) ([]byte, error) {
	if len(raw) < gcm.NonceSize() {
		return nil, errSealed
	}
	secret, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(owner))
	if err != nil {
		return nil, errSealed
	}
	return secret, nil
}

func (s *Service) unseal(userID, sealed string) ([]byte, error) {
	raw, err := base64.RawStdEncoding.DecodeString(sealed)
	if err != nil {
		return nil, errors.New("el segundo factor guardado está dañado")
	}
	secret, err := openWith(s.aead("totp"), userID, raw)
	if err != nil {
		return nil, errors.New("el segundo factor no se puede leer: ¿cambió session.key?")
	}
	return secret, nil
}

// recoveryHash es lo que se guarda de un código de recuperación. No hace falta una función
// lenta: el código es aleatorio, con 50 bits, y la huella depende de una clave aparte.
func (s *Service) recoveryHash(userID, code string) string {
	mac := hmac.New(sha256.New, s.derive("recovery"))
	mac.Write([]byte(userID + "|" + code))
	return hex.EncodeToString(mac.Sum(nil))
}

// compact quita lo que la gente añade al copiar un código.
func compact(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
}

func (s *Service) newCodes(userID string) (plain, hashes []string) {
	for range codeCount {
		code := rand.Text()[:codeLength]
		plain = append(plain, strings.ToLower(code[:codeLength/2]+"-"+code[codeLength/2:]))
		hashes = append(hashes, s.recoveryHash(userID, code))
	}
	return plain, hashes
}

// Factor es la situación del segundo factor de una cuenta.
type Factor struct {
	Enabled   bool `json:"enabled"`
	Required  bool `json:"required"`
	CodesLeft int  `json:"recovery_codes_left"`
}

// Factor devuelve la situación del segundo factor de u.
func (s *Service) Factor(ctx context.Context, u store.User) (Factor, error) {
	f := Factor{Required: slices.Contains(s.RequiredRoles(), u.Role)}
	t, err := s.store.TOTP(ctx, u.ID)
	if errors.Is(err, store.ErrNotFound) {
		return f, nil
	}
	if t.Confirmed {
		f.Enabled, f.CodesLeft = true, t.CodesLeft
	}
	return f, err
}

// Enforce falla con ErrFactorSetup si el rol de u exige un segundo factor que no tiene.
func (s *Service) Enforce(ctx context.Context, u store.User) error {
	if !slices.Contains(s.RequiredRoles(), u.Role) {
		return nil
	}
	f, err := s.Factor(ctx, u)
	if err == nil && !f.Enabled {
		return ErrFactorSetup
	}
	return err
}

// RequiredRoles son los roles que deben tener segundo factor.
func (s *Service) RequiredRoles() []store.Role {
	if roles := s.required.Load(); roles != nil {
		return *roles
	}
	return nil
}

func (s *Service) loadRequiredRoles(ctx context.Context) error {
	text, err := s.store.Setting(ctx, settingRole)
	if err != nil {
		return err
	}
	roles := []store.Role{}
	for name := range strings.SplitSeq(text, ",") {
		role := store.Role(name)
		if name == "operator" || name == "viewer" { // de antes de que los servidores tuvieran dueño
			role = store.RoleMember
		}
		if role.Valid() && !slices.Contains(roles, role) {
			roles = append(roles, role)
		}
	}
	s.required.Store(&roles)
	return nil
}

// SetRequiredRoles cambia qué roles deben tener segundo factor. actor debe cumplirlo ya, para
// que nadie se quede fuera al activarlo.
func (s *Service) SetRequiredRoles(ctx context.Context, actor store.User, roles []store.Role) error {
	names := []string{}
	for _, r := range roles {
		if !r.Valid() {
			return &InputError{"totp_required_roles", "los roles son admin y member"}
		}
		if !slices.Contains(names, string(r)) {
			names = append(names, string(r))
		}
	}
	if slices.Contains(roles, actor.Role) {
		if f, err := s.Factor(ctx, actor); err != nil {
			return err
		} else if !f.Enabled {
			return fault.Conflict("activa antes la verificación en dos pasos en tu propia cuenta")
		}
	}
	if err := s.store.SetSetting(ctx, settingRole, strings.Join(names, ",")); err != nil {
		return err
	}
	return s.loadRequiredRoles(ctx)
}

// secondFactor comprueba el código de una cuenta que ya demostró su contraseña. recovery
// indica que se gastó un código de recuperación.
func (s *Service) secondFactor(ctx context.Context, u store.User, code string) (recovery bool, err error) {
	t, err := s.store.TOTP(ctx, u.ID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !t.Confirmed) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if code = compact(code); code == "" {
		return false, ErrCodeRequired
	}
	// Se cuenta por cuenta y no por dirección: con la contraseña en la mano, repartir los
	// intentos entre muchas direcciones no debe servir para adivinar seis cifras.
	key := "f|" + u.ID
	if wait := s.limiter.takeProtected(key, maxPerFactor, s.now()); wait > 0 {
		return false, &ThrottledError{wait}
	}
	if len(code) == totpDigits {
		err = s.useCode(ctx, u.ID, t, code)
	} else {
		recovery, err = true, s.store.UseRecoveryCode(ctx, u.ID, s.recoveryHash(u.ID, code))
	}
	if errors.Is(err, store.ErrNotFound) {
		return false, ErrBadCode
	}
	if err == nil {
		s.limiter.forgetProtected(key)
	}
	return recovery, err
}

func (s *Service) useCode(ctx context.Context, userID string, t store.TOTP, code string) error {
	secret, err := s.unseal(userID, t.Secret)
	if err != nil {
		return err
	}
	step, ok := matchStep(secret, code, s.now())
	if !ok {
		return ErrBadCode
	}
	return s.store.UseTOTPStep(ctx, userID, step) // ErrNotFound: ese código ya se usó
}

// reauth vuelve a pedir la contraseña (y el segundo factor si lo hay) antes de un cambio
// delicado: una sesión robada no basta para quedarse con la cuenta.
func (s *Service) reauth(ctx context.Context, ip string, u store.User, password, code string) error {
	if wait := s.limiter.takeLogin(ip, u.Username, u.ID, s.now()); wait > 0 {
		return &ThrottledError{wait}
	}
	ok, err := s.checkHash(ctx, password, u.PasswordHash)
	if err != nil {
		return err
	}
	if !ok {
		return &InputError{"password", "la contraseña no es correcta"}
	}
	if _, err := s.secondFactor(ctx, u, code); errors.Is(err, ErrCodeRequired) || errors.Is(err, ErrBadCode) {
		return &InputError{"code", err.Error()} // un 401 parecería que la sesión terminó
	} else if err != nil {
		return err
	}
	s.limiter.succeedLogin(ip, u.Username, u.ID)
	return nil
}

// Reauth vuelve a pedir la contraseña y, si la cuenta tiene segundo factor, un código válido
// antes de una acción delicada sobre otras cuentas. Los fallos son *InputError con los campos
// password y code; el límite de intentos es el mismo del inicio de sesión.
func (s *Service) Reauth(ctx context.Context, ip string, u store.User, password, code string) error {
	return s.reauth(ctx, ip, u, password, code)
}

// BeginTOTP crea un segundo factor sin activar y devuelve el secreto y la dirección para el
// código QR.
func (s *Service) BeginTOTP(ctx context.Context, ip string, u store.User, password string) (secret, address string, err error) {
	if f, err := s.Factor(ctx, u); err != nil {
		return "", "", err
	} else if f.Enabled {
		return "", "", fault.Conflict("la verificación en dos pasos ya está activa")
	}
	if err := s.reauth(ctx, ip, u, password, ""); err != nil {
		return "", "", err
	}
	raw := make([]byte, totpSecret)
	_, _ = rand.Read(raw)
	if err := s.store.BeginTOTP(ctx, u.ID, s.seal(u.ID, raw), s.now().UnixMilli()); errors.Is(err, store.ErrDuplicate) {
		return "", "", fault.Conflict("la verificación en dos pasos ya está activa")
	} else if err != nil {
		return "", "", err
	}
	secret = b32.EncodeToString(raw)
	params := url.Values{"secret": {secret}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {fmt.Sprint(totpDigits)}, "period": {fmt.Sprint(totpPeriod)}}
	return secret, "otpauth://totp/" + url.PathEscape(issuer+":"+u.Username) + "?" + params.Encode(), nil
}

// ConfirmTOTP activa el segundo factor con un primer código, cierra las demás sesiones y
// devuelve los códigos de recuperación, que no se vuelven a mostrar.
func (s *Service) ConfirmTOTP(ctx context.Context, u store.User, cookie, code string) ([]string, error) {
	t, err := s.store.TOTP(ctx, u.ID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && t.Confirmed) {
		return nil, fault.Conflict("no hay ninguna activación a medias; empieza de nuevo")
	}
	if err != nil {
		return nil, err
	}
	key := "f|" + u.ID
	if wait := s.limiter.takeProtected(key, maxPerFactor, s.now()); wait > 0 {
		return nil, &ThrottledError{wait}
	}
	secret, err := s.unseal(u.ID, t.Secret)
	if err != nil {
		return nil, err
	}
	step, ok := matchStep(secret, compact(code), s.now())
	if !ok {
		return nil, &InputError{"code", "el código no coincide; revisa que la hora del teléfono sea correcta"}
	}
	plain, hashes := s.newCodes(u.ID)
	if err := s.store.ConfirmTOTP(ctx, u.ID, step, hashes, s.currentToken(cookie)); errors.Is(err, store.ErrNotFound) {
		return nil, fault.Conflict("no hay ninguna activación a medias; empieza de nuevo")
	} else if err != nil {
		return nil, err
	}
	s.limiter.forgetProtected(key)
	return plain, nil
}

func (s *Service) currentToken(cookie string) string {
	token, ok := s.verify(cookie)
	if !ok {
		return ""
	}
	return tokenHash(token)
}

// needFactor falla si la cuenta no tiene segundo factor activo.
func (s *Service) needFactor(ctx context.Context, u store.User) error {
	f, err := s.Factor(ctx, u)
	if err == nil && !f.Enabled {
		return fault.Conflict("la verificación en dos pasos no está activa")
	}
	return err
}

// DisableTOTP quita el segundo factor de la propia cuenta y cierra sus otras sesiones.
func (s *Service) DisableTOTP(ctx context.Context, ip string, u store.User, cookie, password, code string) error {
	if err := s.needFactor(ctx, u); err != nil {
		return err
	}
	if slices.Contains(s.RequiredRoles(), u.Role) {
		return fault.Conflict("tu rol exige la verificación en dos pasos")
	}
	if err := s.reauth(ctx, ip, u, password, code); err != nil {
		return err
	}
	return s.store.DeleteTOTP(ctx, u.ID, s.currentToken(cookie))
}

// RenewRecoveryCodes reemplaza los códigos de recuperación.
func (s *Service) RenewRecoveryCodes(ctx context.Context, ip string, u store.User, password, code string) ([]string, error) {
	if err := s.needFactor(ctx, u); err != nil {
		return nil, err
	}
	if err := s.reauth(ctx, ip, u, password, code); err != nil {
		return nil, err
	}
	plain, hashes := s.newCodes(u.ID)
	return plain, s.store.ReplaceRecoveryCodes(ctx, u.ID, hashes)
}

// ResetTOTP quita el segundo factor de otra cuenta (perdió el teléfono y los códigos) y cierra
// todas sus sesiones.
func (s *Service) ResetTOTP(ctx context.Context, userID string) (store.User, error) {
	u, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return store.User{}, err
	}
	if err := s.store.DeleteTOTP(ctx, userID, ""); errors.Is(err, store.ErrNotFound) {
		return u, fault.Conflict("esa cuenta no tiene verificación en dos pasos")
	} else if err != nil {
		return u, err
	}
	return u, nil
}

// ChangePassword cambia la propia contraseña, cierra todas las sesiones y abre una nueva.
func (s *Service) ChangePassword(ctx context.Context, ip string, u store.User, current, next, code string) (cookie string, err error) {
	if err := checkPassword(u.Username, next); err != nil {
		return "", renameField(err, "new_password")
	}
	if current == next {
		return "", &InputError{"new_password", "la contraseña nueva debe ser distinta"}
	}
	if err := s.reauth(ctx, ip, u, current, code); err != nil {
		return "", err
	}
	if u, err = s.UpdateUser(ctx, u.ID, Change{Password: &next}); err != nil {
		return "", err
	}
	return s.OpenSession(ctx, u)
}

func renameField(err error, field string) error {
	var ie *InputError
	if errors.As(err, &ie) {
		return &InputError{field, ie.Message}
	}
	return err
}
