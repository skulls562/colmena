package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/mail"
	"github.com/skulls562/colmena/internal/store"
)

// Códigos por correo: para crear una cuenta con correo y para recuperar su contraseña. Los códigos viven solo en
// memoria, caducan, admiten pocos fallos y solo se guarda su huella.

const (
	smtpSetting = "smtp"

	mailCodeLife  = 10 * time.Minute
	mailCodeTries = 5
	maxMailCodes  = 200

	codeSignup  = "signup"
	codeRecover = "recover"

	maxMailPerAddress = 5  // correos pedidos por dirección de red
	maxMailGlobal     = 30 // y en total
	maxMailPerMailbox = 3  // al mismo buzón
	maxCodeGuesses    = 20 // códigos probados por dirección de red
)

var (
	// ErrNoMail: nadie configuró el envío.
	ErrNoMail = errors.New("esta Colmena no tiene envío de correos configurado: usa un nombre de usuario o Google, o pide a quien la instaló que lo configure")
	// ErrMailCode no aclara si el código está mal, caducó o no había ninguno.
	ErrMailCode = &InputError{"code", "el código no es correcto o ya caducó: pide otro"}
	// ErrMailSend: el servidor de correo no lo aceptó.
	ErrMailSend = errors.New("no se pudo enviar el correo; avisa a quien administra este equipo")
)

func isEmail(name string) bool { return strings.Contains(name, "@") }

type storedSMTP struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	Username string `json:"username"`
	Password string `json:"password"`
	From     string `json:"from"`
}

// SMTP devuelve el envío configurado. Uno que no se puede descifrar (cambió session.key) cuenta como sin configurar.
func (s *Service) SMTP(ctx context.Context) (mail.Config, bool, error) {
	sealed, err := s.store.Setting(ctx, smtpSetting)
	if err != nil || sealed == "" {
		return mail.Config{}, false, err
	}
	var c storedSMTP
	if text, err := s.OpenSecret(smtpSetting, sealed); err != nil || json.Unmarshal([]byte(text), &c) != nil {
		return mail.Config{}, false, nil
	}
	return mail.Config(c), true, nil
}

// SetSMTP guarda el envío, cifrado; con el valor cero lo quita. Sin contraseña se conserva la anterior, pero solo si
// va al mismo servidor y usuario: si no, se la llevaría otro.
func (s *Service) SetSMTP(ctx context.Context, c mail.Config) error {
	sealed := ""
	if c != (mail.Config{}) {
		if c.Password == "" && c.Username != "" {
			old, ok, err := s.SMTP(ctx)
			if err != nil {
				return err
			}
			if !ok || old.Host != c.Host || old.Port != c.Port || old.Security != c.Security || old.Username != c.Username {
				return &InputError{"password", "escribe la contraseña del correo"}
			}
			c.Password = old.Password
		}
		if err := c.Validate(); err != nil {
			return &InputError{"host", err.Error()}
		}
		text, err := json.Marshal(storedSMTP(c))
		if err != nil {
			return err
		}
		sealed = s.SealSecret(smtpSetting, string(text))
	}
	s.codes.clear()
	return s.store.SetSetting(ctx, smtpSetting, sealed)
}

type mailCode struct {
	sum     []byte
	expires time.Time
	tries   int
}

type mailCodes struct {
	mu sync.Mutex
	m  map[string]*mailCode
}

func (p *mailCodes) clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.m = nil
}

func (s *Service) codeSum(key, code string) []byte {
	mac := hmac.New(sha256.New, s.derive("mail-code"))
	fmt.Fprintf(mac, "%s|%s", key, code)
	return mac.Sum(nil)
}

// newCode sustituye el código de ese propósito y correo. Con el cupo lleno se va el que antes caduca.
func (s *Service) newCode(purpose, email string) (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	key, now := purpose+"|"+email, s.now()
	p := &s.codes
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m == nil {
		p.m = map[string]*mailCode{}
	}
	delete(p.m, key)
	first := ""
	for k, c := range p.m {
		if now.After(c.expires) {
			delete(p.m, k)
		} else if first == "" || c.expires.Before(p.m[first].expires) {
			first = k
		}
	}
	if len(p.m) >= maxMailCodes {
		delete(p.m, first)
	}
	p.m[key] = &mailCode{sum: s.codeSum(key, code), expires: now.Add(mailCodeLife)}
	return code, nil
}

// spendCode comprueba un código y, si es bueno, lo gasta.
func (s *Service) spendCode(purpose, email, code string) bool {
	key := purpose + "|" + email
	p := &s.codes
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.m[key]
	if c == nil || s.now().After(c.expires) {
		delete(p.m, key)
		return false
	}
	if !hmac.Equal(c.sum, s.codeSum(key, strings.TrimSpace(code))) {
		if c.tries++; c.tries >= mailCodeTries {
			delete(p.m, key)
		}
		return false
	}
	delete(p.m, key)
	return true
}

// useMailCode exige envío configurado, cuenta el intento y gasta el código.
func (s *Service) useMailCode(ctx context.Context, ip, purpose, email, code string) error {
	if _, ok, err := s.SMTP(ctx); err != nil {
		return err
	} else if !ok {
		return ErrNoMail
	}
	if strings.TrimSpace(code) == "" {
		return &InputError{"code", "escribe el código que te llegó al correo"}
	}
	if wait := s.limiter.takeKeys([]limitKey{{key: "mv|" + purpose + "|" + addressKey(ip), max: maxCodeGuesses}}, s.now()); wait > 0 {
		return &ThrottledError{wait}
	}
	if !s.spendCode(purpose, email, code) {
		return ErrMailCode
	}
	return nil
}

func (s *Service) takeMail(purpose, ip, email string) error {
	wait := s.limiter.takeKeys([]limitKey{
		{key: "mt|" + purpose + "|" + email, max: maxMailPerMailbox},
		{key: "ms|" + purpose + "|" + addressKey(ip), max: maxMailPerAddress},
		{key: "ms|" + purpose, max: maxMailGlobal, protected: true},
	}, s.now())
	if wait > 0 {
		return &ThrottledError{wait}
	}
	return nil
}

func (s *Service) sendCode(ctx context.Context, c mail.Config, purpose, email, subject, what string) error {
	code, err := s.newCode(purpose, email)
	if err != nil {
		return err
	}
	body := fmt.Sprintf("%s\n\n%s\n\nCaduca en %d minutos. Si no lo pediste tú, no hagas nada.\n\n---\n\nYour Colmena code is above. It expires in %d minutes. If you did not ask for it, ignore this message.\n",
		what, code, int(mailCodeLife.Minutes()), int(mailCodeLife.Minutes()))
	if err := s.Mail.Send(ctx, c, email, subject, body); err != nil {
		s.spendCode(purpose, email, code)
		return fmt.Errorf("%w: %w", ErrMailSend, err)
	}
	return nil
}

// RegisterCode manda el código con el que se crea una cuenta con correo.
func (s *Service) RegisterCode(ctx context.Context, ip, email, password string) error {
	if err := s.canRegister(ctx); err != nil {
		return err
	}
	c, ok, err := s.SMTP(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoMail
	}
	email = normalize(email)
	if !isEmail(email) {
		return &InputError{"username", "escribe un correo"}
	}
	if err := checkNewAccount(email, password); err != nil {
		return err
	}
	if err := s.takeMail(codeSignup, ip, email); err != nil {
		return err
	}
	if _, err := s.store.UserByName(ctx, email); err == nil {
		return ErrNameTaken
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return s.sendCode(ctx, c, codeSignup, email, "Tu código de Colmena / Your Colmena code", "Este es el código para crear tu cuenta de Colmena:")
}

// recoverable devuelve la cuenta de ese correo, solo si se comprobó que es suyo.
func (s *Service) recoverable(ctx context.Context, email string) (store.User, error) {
	u, err := s.store.UserByName(ctx, email)
	if err != nil {
		return u, err
	}
	ok, err := s.store.EmailVerified(ctx, u.ID)
	if err == nil && !ok {
		err = store.ErrNotFound
	}
	return u, err
}

// RecoverCode manda un código para cambiar la contraseña. Responde igual haya cuenta o no; un fallo al enviar se
// devuelve aparte (sendErr) para anotarlo sin contárselo a quien pregunta.
func (s *Service) RecoverCode(ctx context.Context, ip, email string) (sendErr, err error) {
	c, ok, err := s.SMTP(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNoMail
	}
	email = normalize(email)
	if !isEmail(email) || !validName(email) {
		return nil, &InputError{"username", "escribe el correo de tu cuenta"}
	}
	if err := s.takeMail(codeRecover, ip, email); err != nil {
		return nil, err
	}
	if _, err := s.recoverable(ctx, email); errors.Is(err, store.ErrNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return s.sendCode(ctx, c, codeRecover, email, "Recupera tu cuenta de Colmena / Recover your Colmena account",
		"Este es el código para poner una contraseña nueva en tu cuenta de Colmena:"), nil
}

// Recover cambia la contraseña con el código del correo y cierra las sesiones. No abre ninguna: la verificación en
// dos pasos, si la tiene, se sigue pidiendo al entrar.
func (s *Service) Recover(ctx context.Context, ip, email, code, password string) (store.User, error) {
	email = normalize(email)
	if err := checkPassword(email, password); err != nil {
		return store.User{}, err
	}
	if err := s.useMailCode(ctx, ip, codeRecover, email, code); err != nil {
		return store.User{}, err
	}
	u, err := s.recoverable(ctx, email)
	if errors.Is(err, store.ErrNotFound) {
		return store.User{}, ErrMailCode
	}
	if err != nil {
		return store.User{}, err
	}
	return s.SetPassword(ctx, u.ID, password)
}
