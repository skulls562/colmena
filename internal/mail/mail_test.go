package mail

import (
	"context"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/mail/mailtest"
)

func config(s *mailtest.Server, security string) Config {
	return Config{Host: "127.0.0.1", Port: s.Port, Security: security, Username: "colmena", Password: "clave-smtp", From: "colmena@ejemplo.com"}
}

func TestSendIsAlwaysEncrypted(t *testing.T) {
	for security, mode := range map[string]mailtest.Mode{StartTLS: mailtest.StartTLS, ImplicitTLS: mailtest.Implicit} {
		s := mailtest.New(t, mode)
		err := Sender{Roots: s.Roots}.Send(context.Background(), config(s, security), "ana@ejemplo.com", "Código de Colmena", "123456\n")
		if err != nil {
			t.Fatal(security, err)
		}
		got := s.Messages()
		if len(got) != 1 || !got[0].Secure || got[0].To != "ana@ejemplo.com" || got[0].Password != "clave-smtp" || !strings.Contains(got[0].Data, "123456") ||
			strings.Contains(got[0].Data, "Código de") { // el asunto va codificado
			t.Fatalf("%s: %+v", security, got)
		}
	}
}

func TestSendRefusesWithoutTLSOrTrust(t *testing.T) {
	plain := mailtest.New(t, mailtest.NoTLS)
	if err := (Sender{Roots: plain.Roots}).Send(context.Background(), config(plain, StartTLS), "ana@ejemplo.com", "a", "b"); err == nil {
		t.Fatal("envió sin cifrar")
	}
	other := mailtest.New(t, mailtest.StartTLS)
	if err := (Sender{}).Send(context.Background(), config(other, StartTLS), "ana@ejemplo.com", "a", "b"); err == nil {
		t.Fatal("se fió de un certificado desconocido")
	}
	if len(plain.Messages())+len(other.Messages()) != 0 {
		t.Fatal("llegó algo")
	}
}

func TestNoHeaderInjection(t *testing.T) {
	s := mailtest.New(t, mailtest.StartTLS)
	for _, to := range []string{"ana@ejemplo.com\r\nBcc: otro@ejemplo.com", "a@b.com,c@d.com", ""} {
		if err := (Sender{Roots: s.Roots}).Send(context.Background(), config(s, StartTLS), to, "a", "b"); err == nil {
			t.Errorf("aceptó %q", to)
		}
	}
	good := config(s, StartTLS)
	for _, edit := range []func(*Config){
		func(c *Config) { c.Host = "" }, func(c *Config) { c.Host = "a b" }, func(c *Config) { c.Port = 0 },
		func(c *Config) { c.Security = "none" }, func(c *Config) { c.From = "x\r\ny@z.com" },
	} {
		c := good
		edit(&c)
		if c.Validate() == nil {
			t.Errorf("válida: %+v", c)
		}
	}
}
