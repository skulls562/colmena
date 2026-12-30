// Package mail envía correos por el SMTP que configura el dueño del equipo. Siempre cifrados: sin TLS no se envía nada.
package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Cómo se cifra: STARTTLS (puerto 587) o TLS desde el primer byte (465).
const (
	StartTLS    = "starttls"
	ImplicitTLS = "tls"
)

const timeout = 20 * time.Second

// Config es el servidor de envío.
type Config struct {
	Host     string
	Port     int
	Security string
	Username string
	Password string
	From     string
}

var hostForm = regexp.MustCompile(`^[A-Za-z0-9.:-]{1,253}$`)

// Validate comprueba la forma, no que el servidor conteste.
func (c Config) Validate() error {
	switch {
	case !hostForm.MatchString(c.Host):
		return errors.New("escribe el nombre del servidor de correo, sin «smtp://» ni espacios")
	case c.Port < 1 || c.Port > 65535:
		return errors.New("el puerto debe estar entre 1 y 65535")
	case c.Security != StartTLS && c.Security != ImplicitTLS:
		return errors.New("el cifrado debe ser STARTTLS o TLS")
	case !address(c.From):
		return errors.New("la dirección del remitente no es un correo")
	case len(c.Username) > 320 || len(c.Password) > 1024:
		return errors.New("el usuario o la contraseña son demasiado largos")
	}
	return nil
}

// address admite solo una dirección desnuda: nada que pueda añadir cabeceras ni destinatarios.
func address(a string) bool {
	parsed, err := netmail.ParseAddress(a)
	return err == nil && parsed.Address == a && !strings.ContainsAny(a, "\r\n<>, ")
}

// Sender envía. Roots solo se cambia en las pruebas; vacío son las autoridades del sistema.
type Sender struct{ Roots *x509.CertPool }

// Send manda un correo de texto.
func (s Sender) Send(ctx context.Context, c Config, to, subject, body string) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if !address(to) || strings.ContainsAny(subject, "\r\n") {
		return errors.New("el destinatario no es válido")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(c.Host, strconv.Itoa(c.Port)))
	if err != nil {
		return fmt.Errorf("conectar con el servidor de correo: %w", err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	secure := &tls.Config{ServerName: c.Host, RootCAs: s.Roots, MinVersion: tls.VersionTLS12}
	if c.Security == ImplicitTLS {
		conn = tls.Client(conn, secure)
	}
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return fmt.Errorf("hablar con el servidor de correo: %w", err)
	}
	defer client.Close()
	if c.Security == StartTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("el servidor de correo no ofrece cifrado (STARTTLS): no se envía nada")
		}
		if err := client.StartTLS(secure); err != nil {
			return fmt.Errorf("cifrar la conexión de correo: %w", err)
		}
	}
	if c.Username != "" {
		// PlainAuth se niega a mandar la contraseña sin TLS; con TLS implícito net/smtp también lo sabe.
		if err := client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return fmt.Errorf("el servidor de correo no aceptó el usuario o la contraseña: %w", err)
		}
	}
	if err := client.Mail(c.From); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\nAuto-Submitted: auto-generated\r\n\r\n",
		c.From, to, mime.QEncoding.Encode("utf-8", subject), time.Now().Format(time.RFC1123Z))
	if err != nil {
		return err
	}
	q := quotedprintable.NewWriter(w)
	if _, err := q.Write([]byte(body)); err != nil {
		return err
	}
	if err := errors.Join(q.Close(), w.Close()); err != nil {
		return err
	}
	return client.Quit()
}
