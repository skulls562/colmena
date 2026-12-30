// Package mailtest es un servidor SMTP de mentira, con TLS de verdad y sin salir del equipo.
package mailtest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// Message es un correo recibido; Secure dice si llegó cifrado.
type Message struct {
	From, To, Data string
	User, Password string
	Secure         bool
}

// Server escucha en 127.0.0.1.
type Server struct {
	Port  int
	Roots *x509.CertPool

	// implicit cifra desde el primer byte; plain no ofrece STARTTLS.
	implicit, plain bool
	config          *tls.Config
	mu              sync.Mutex
	got             []Message
	fail            bool
}

// Mode es cómo se cifra.
type Mode int

const (
	StartTLS Mode = iota
	Implicit
	NoTLS
)

// New arranca un servidor que dura lo que la prueba.
func New(t testing.TB, mode Mode) *Server {
	t.Helper()
	cert, roots := certificate(t)
	s := &Server{Roots: roots, implicit: mode == Implicit, plain: mode == NoTLS, config: &tls.Config{Certificates: []tls.Certificate{cert}}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.Port = l.Addr().(*net.TCPAddr).Port
	var open sync.WaitGroup
	t.Cleanup(func() { l.Close(); open.Wait() })
	open.Add(1)
	go func() {
		defer open.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			open.Add(1)
			go func() { defer open.Done(); s.serve(c) }()
		}
	}()
	return s
}

// Messages es lo recibido hasta ahora.
func (s *Server) Messages() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Message(nil), s.got...)
}

// Fail hace que se rechacen los envíos.
func (s *Server) Fail(fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = fail
}

func (s *Server) serve(c net.Conn) {
	defer func() { c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	secure := false
	if s.implicit {
		c, secure = tls.Server(c, s.config), true
	}
	in := bufio.NewReader(c)
	say := func(line string) { _, _ = c.Write([]byte(line + "\r\n")) }
	say("220 prueba ESMTP")
	var m Message
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		verb, arg, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		switch strings.ToUpper(verb) {
		case "EHLO", "HELO":
			say("250-prueba")
			if !secure && !s.plain {
				say("250-STARTTLS")
			}
			say("250 AUTH PLAIN")
		case "STARTTLS":
			say("220 adelante")
			t := tls.Server(c, s.config)
			if t.Handshake() != nil {
				return
			}
			c, in, secure = t, bufio.NewReader(t), true
		case "AUTH":
			_, blob, _ := strings.Cut(arg, " ")
			raw, _ := base64.StdEncoding.DecodeString(blob)
			if parts := strings.Split(string(raw), "\x00"); len(parts) == 3 {
				m.User, m.Password = parts[1], parts[2]
			}
			say("235 bien")
		case "MAIL":
			m.From = arg
			say("250 ok")
		case "RCPT":
			m.To = strings.TrimSuffix(strings.TrimPrefix(arg, "TO:<"), ">")
			say("250 ok")
		case "DATA":
			say("354 manda")
			var data strings.Builder
			for {
				l, err := in.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				data.WriteString(l)
			}
			s.mu.Lock()
			fail := s.fail
			if !fail {
				m.Data, m.Secure = data.String(), secure
				s.got = append(s.got, m)
			}
			s.mu.Unlock()
			if fail {
				say("554 no")
			} else {
				say("250 ok")
			}
		case "QUIT":
			say("221 adiós")
			return
		default:
			say("250 ok")
		}
	}
}

func certificate(t testing.TB) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "prueba"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, roots
}
