package app

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// Los nombres empiezan por «colmena»: así protectDataDir los reconoce como propios.
	httpsCertFile = "colmena-https.crt"
	httpsKeyFile  = "colmena-https.key"

	// certificateLife no pasa de los 398 días que admiten los navegadores.
	certificateLife = 397 * 24 * time.Hour
	renewBefore     = 30 * 24 * time.Hour

	ownCheckEvery   = time.Hour
	ownerCheckEvery = time.Minute // el del dueño lo renueva otro programa (certbot, tailscale cert)
)

// certificates da el certificado de cada conexión y lo cambia sin reiniciar cuando se renueva.
type certificates struct {
	log   *slog.Logger
	load  func(now time.Time) (*tls.Certificate, error)
	every time.Duration
	now   func() time.Time

	mu      sync.Mutex
	current *tls.Certificate
	next    time.Time
}

// newCertificates prepara el HTTPS propio; devuelve nil si no se pidió. Con --tls-cert y --tls-key usa el
// del dueño; si no, uno autofirmado que guarda en la carpeta de datos.
func newCertificates(cfg Config, dir string, listen net.IP, public *url.URL) (*certificates, error) {
	c := &certificates{log: cfg.Log, now: time.Now}
	switch {
	case (cfg.TLSCert == "") != (cfg.TLSKey == ""):
		return nil, errors.New("--tls-cert y --tls-key van juntos: el certificado y su clave")
	case cfg.TLSCert != "":
		c.every = ownerCheckEvery
		c.load = func(now time.Time) (*tls.Certificate, error) {
			cert, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
			if err != nil {
				return nil, fmt.Errorf("no se pudo usar el certificado de --tls-cert y --tls-key: %w", err)
			}
			return &cert, nil
		}
	case cfg.HTTPS:
		names := certificateNames(listen, public, hostname())
		c.every = ownCheckEvery
		c.load = func(now time.Time) (*tls.Certificate, error) { return ownCertificate(dir, names, now, cfg.Log) }
	default:
		return nil, nil
	}
	now := c.now()
	cert, err := c.load(now)
	if err != nil {
		return nil, err
	}
	if now.After(cert.Leaf.NotAfter) {
		c.log.Warn("el certificado de --tls-cert está vencido: los navegadores lo rechazarán", "expired", cert.Leaf.NotAfter)
	}
	c.current, c.next = cert, now.Add(c.every)
	return c, nil
}

// config solo ofrece HTTP/1.1, que es por donde van los WebSocket de la consola.
func (c *certificates) config() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}, GetCertificate: c.get}
}

func (c *certificates) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if now.Before(c.next) {
		return c.current, nil
	}
	c.next = now.Add(c.every)
	cert, err := c.load(now)
	if err != nil {
		c.log.Error("no se pudo renovar el certificado HTTPS; sigue el anterior", "expires", c.current.Leaf.NotAfter, "error", err)
		return c.current, nil
	}
	if !slices.EqualFunc(cert.Certificate, c.current.Certificate, bytes.Equal) { // también si solo cambian los intermedios
		c.current = cert
		c.log.Info("certificado HTTPS cambiado", "sha256", fingerprint(cert), "expires", cert.Leaf.NotAfter)
	}
	return c.current, nil
}

func (c *certificates) fingerprint() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return fingerprint(c.current)
}

// fingerprint es la huella SHA-256 tal como la enseñan los navegadores.
func fingerprint(cert *tls.Certificate) string {
	sum := sha256.Sum256(cert.Certificate[0])
	return strings.ReplaceAll(fmt.Sprintf("% X", sum[:]), " ", ":")
}

// ownCertificate devuelve el autofirmado que hay guardado, o crea otro si falta, está dañado, está por
// vencer o no cubre un nombre nuevo. Cambiarlo cambia la huella y el navegador vuelve a preguntar, así que
// al crear otro por un nombre nuevo se conservan los que ya tenía.
func ownCertificate(dir string, names []string, now time.Time, log *slog.Logger) (*tls.Certificate, error) {
	crt, key := filepath.Join(dir, httpsCertFile), filepath.Join(dir, httpsKeyFile)
	cert, err := tls.LoadX509KeyPair(crt, key)
	var unreadable *fs.PathError
	switch {
	case err == nil:
		missing := slices.ContainsFunc(names, func(name string) bool { return cert.Leaf.VerifyHostname(name) != nil })
		if now.Add(renewBefore).Before(cert.Leaf.NotAfter) {
			if !missing {
				return &cert, nil
			}
			names = append(slices.Clone(names), covered(cert.Leaf)...)
		}
	case errors.Is(err, fs.ErrNotExist):
	case errors.As(err, &unreadable):
		return nil, fmt.Errorf("leer el certificado HTTPS: %w", err)
	default:
		log.Warn("el certificado HTTPS guardado está dañado; se crea otro", "error", err)
	}
	certPEM, keyPEM, err := newCertificate(names, now)
	if err != nil {
		return nil, fmt.Errorf("crear el certificado HTTPS: %w", err)
	}
	// Si se corta entre los dos, la pareja no encaja y la próxima vez se crea otra.
	if err := errors.Join(writePrivate(key, keyPEM), writePrivate(crt, certPEM)); err != nil {
		return nil, fmt.Errorf("guardar el certificado HTTPS: %w", err)
	}
	cert, err = tls.X509KeyPair(certPEM, keyPEM)
	return &cert, err
}

// newCertificate no crea una autoridad: aunque alguien confíe en él y le roben la clave, no sirve para
// hacerse pasar por otros sitios.
func newCertificate(names []string, now time.Time) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	t := &x509.Certificate{
		Subject: pkix.Name{CommonName: "Colmena"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(certificateLife - time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true,
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		if ip := net.ParseIP(name); ip != nil {
			t.IPAddresses = append(t.IPAddresses, ip)
		} else {
			t.DNSNames = append(t.DNSNames, name)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return nil, nil, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), nil
}

func covered(leaf *x509.Certificate) []string {
	names := slices.Clone(leaf.DNSNames)
	for _, ip := range leaf.IPAddresses {
		names = append(names, ip.String())
	}
	return names
}

// writePrivate cambia el archivo de golpe y lo cierra a otras cuentas antes de escribir en él.
func writePrivate(name string, data []byte) error {
	tmp := name + ".nuevo"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_ = secureFile(tmp) // si no se puede, el dueño ya tiene el aviso de la carpeta
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// dnsName deja fuera los nombres que un certificado no admite, como un equipo con espacios o tildes.
var dnsName = regexp.MustCompile(`^[a-z0-9_]([a-z0-9._-]{0,251}[a-z0-9_])?$`)

// certificateNames son los nombres y direcciones por los que se puede entrar a este equipo.
func certificateNames(listen net.IP, public *url.URL, host string) []string {
	names := []string{"localhost", "127.0.0.1", "::1"}
	add := func(name string) {
		name = strings.ToLower(name)
		if (net.ParseIP(name) != nil || dnsName.MatchString(name)) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	add(host)
	if host != "" && !strings.Contains(host, ".") {
		add(host + ".local")
	}
	if listen != nil && !listen.IsUnspecified() {
		add(listen.String())
	}
	if public != nil {
		add(public.Hostname())
	}
	for _, addr := range localAddresses() {
		add(addr.String())
	}
	return names
}

// localAddresses son las IPv4 de las redes de este equipo, incluida la de Tailscale. Las IPv6 cambian solas
// cada día y renovarían el certificado en cada arranque; lo mismo pasa con las redes internas de Windows.
func localAddresses() []netip.Addr {
	var out []netip.Addr
	cards, _ := net.Interfaces() // sin la lista, quedan localhost y lo que se pase a mano
	for _, card := range cards {
		if card.Flags&net.FlagUp == 0 || strings.HasPrefix(card.Name, "vEthernet (WSL") || strings.HasPrefix(card.Name, "vEthernet (Default") {
			continue
		}
		addrs, _ := card.Addrs()
		for _, a := range addrs {
			prefix, err := netip.ParsePrefix(a.String())
			if err == nil && prefix.Addr().Is4() && !prefix.Addr().IsLinkLocalUnicast() {
				out = append(out, prefix.Addr())
			}
		}
	}
	return out
}

func hostname() string {
	name, _ := os.Hostname()
	return name
}

// checkPublicScheme evita una dirección externa que no puede funcionar: el navegador diría https y Colmena
// esperaría http, y rechazaría todos los cambios.
func checkPublicScheme(public *url.URL, https bool) error {
	if https && public != nil && public.Scheme != "https" {
		return fmt.Errorf("con HTTPS, --public-url debe empezar por https://, no %q", public.String())
	}
	return nil
}
