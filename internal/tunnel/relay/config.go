// Package relay es el servidor opcional que cada persona instala en un servidor suyo para que sus amigos
// lleguen a los servidores de Minecraft de su casa sin abrir puertos. Lee el saludo de cada
// jugador para saber a qué túnel va y pasa los bytes; no conoce nombres ni listas de jugadores:
// eso lo decide la portería de quien publica.
package relay

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/tunnel/link"
)

const (
	configFile = "relay.json"
	certFile   = "relay-cert.pem"
	keyFile    = "relay-key.pem"
	dbFile     = "relay.db"

	dirPerm  = 0o700
	filePerm = 0o600
	// certLife es largo a propósito: Colmena no mira la fecha, solo la clave.
	certLife = 30 * 365 * 24 * time.Hour
)

// Limits son los de una cuenta.
type Limits struct {
	// Tunnels son los nombres que puede tener y Conns, los jugadores a la vez entre todos ellos.
	Tunnels int `json:"tunnels"`
	Conns   int `json:"conns"`
	// PerIP son las conexiones a la vez de una misma dirección a la cuenta.
	PerIP int `json:"per_ip"`
	// KBps es el ancho de banda de la cuenta, en kilobytes por segundo, sumando los dos sentidos.
	KBps int `json:"kbps"`
}

// Validate comprueba que tengan sentido.
func (l Limits) Validate() error {
	for _, x := range []struct {
		what          string
		value, lo, hi int
	}{{"túneles", l.Tunnels, 1, 1000}, {"conexiones", l.Conns, 1, 100_000}, {"conexiones por dirección", l.PerIP, 1, 1000}, {"ancho de banda (KB/s)", l.KBps, 16, 10_000_000}} {
		if x.value < x.lo || x.value > x.hi {
			return fmt.Errorf("%s: debe estar entre %d y %d", x.what, x.lo, x.hi)
		}
	}
	return nil
}

// Config es lo que se guarda en relay.json. Se puede editar a mano; se lee al arrancar.
type Config struct {
	// Domain es el dominio con comodín: los túneles son <nombre>.<Domain>.
	Domain string `json:"domain"`
	// Public es la dirección a la que se conecta Colmena, tal como va en los códigos.
	Public string `json:"public"`
	// Control y Game son dónde escucha para Colmena y para los jugadores.
	Control string `json:"control"`
	Game    string `json:"game"`
	// GamePort es el puerto que ven los jugadores, si no es el de Game.
	GamePort int `json:"game_port,omitempty"`
	// Account son los límites de una cuenta nueva si el código no trae otros.
	Account Limits `json:"account"`

	// Límites de todo el relay. PerIP y PerMinute son por dirección de jugador.
	Conns     int `json:"conns"`
	PerIP     int `json:"per_ip"`
	PerMinute int `json:"per_minute"`
	// HelloBytes y HelloSeconds acotan el saludo, e IdleSeconds, el silencio de un jugador.
	HelloBytes   int `json:"hello_bytes"`
	HelloSeconds int `json:"hello_seconds"`
	IdleSeconds  int `json:"idle_seconds"`

	// KeepIPHours es cuánto se guarda la dirección de los jugadores (0, nunca se guarda) y
	// KeepDays, el resto del registro de conexiones.
	KeepIPHours int `json:"keep_ip_hours"`
	KeepDays    int `json:"keep_days"`
}

// reserved son los cupos de una cuenta que solo ocupan las direcciones que ya jugaron en ella. Sin
// guardar direcciones nadie es conocido, así que no se reserva nada.
func (c Config) reserved(conns int) int {
	if c.KeepIPHours == 0 {
		return 0
	}
	return conns * reservedPercent / 100
}

// Defaults son los valores recomendados para un VPS pequeño.
func Defaults(domain string) Config {
	return Config{
		Domain: domain, Public: "relay." + domain + ":7443", Control: ":7443", Game: ":25565",
		Account: Limits{Tunnels: 3, Conns: 40, PerIP: 6, KBps: 2048},
		Conns:   500, PerIP: 12, PerMinute: 60, HelloBytes: 1024, HelloSeconds: 5, IdleSeconds: 120, KeepIPHours: 48, KeepDays: 30,
	}
}

// Validate comprueba la configuración entera.
func (c Config) Validate() error {
	if !link.ValidDomain(c.Domain) {
		return fmt.Errorf("el dominio %q no vale; debe ser como juegos.ejemplo.com, en minúsculas", c.Domain)
	}
	if !link.ValidAddress(c.Public) {
		return fmt.Errorf("la dirección pública %q no vale; debe ser como relay.ejemplo.com:7443", c.Public)
	}
	for _, listen := range []string{c.Control, c.Game} {
		if _, err := net.ResolveTCPAddr("tcp", listen); err != nil || !strings.Contains(listen, ":") {
			return fmt.Errorf("no se puede escuchar en %q; usa :puerto o ip:puerto", listen)
		}
	}
	for _, x := range []struct {
		key           string
		value, lo, hi int
	}{
		{"game_port", c.GamePort, 0, 65535}, {"conns", c.Conns, 1, 100_000}, {"per_ip", c.PerIP, 1, 1000}, {"per_minute", c.PerMinute, 1, 10_000},
		{"hello_bytes", c.HelloBytes, 300, 4096}, {"hello_seconds", c.HelloSeconds, 1, 60}, {"idle_seconds", c.IdleSeconds, 30, 3600},
		{"keep_ip_hours", c.KeepIPHours, 0, 24 * 30}, {"keep_days", c.KeepDays, 1, 365},
	} {
		if x.value < x.lo || x.value > x.hi {
			return fmt.Errorf("%s: debe estar entre %d y %d", x.key, x.lo, x.hi)
		}
	}
	return c.Account.Validate()
}

// Init crea la carpeta de un relay nuevo: su configuración y su clave. No toca uno que ya existe.
func Init(dir string, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("crear la carpeta del relay: %w", err)
	}
	if _, err := os.Stat(filepath.Join(dir, configFile)); err == nil {
		return fmt.Errorf("ya hay un relay en %s; para cambiarlo, edita %s", dir, configFile)
	}
	cert, key, err := newCertificate()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	// La configuración va la última: si algo falla antes, se puede repetir.
	for _, f := range []struct {
		name string
		data []byte
	}{{keyFile, key}, {certFile, cert}, {configFile, append(data, '\n')}} {
		if err := createFile(filepath.Join(dir, f.name), f.data); err != nil {
			return err
		}
	}
	return nil
}

func createFile(name string, data []byte) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

func newCertificate() (cert, key []byte, err error) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	tpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "colmena-relay"}, DNSNames: []string{"colmena-relay"},
		NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(certLife), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &private.PublicKey, private)
	if err != nil {
		return nil, nil, err
	}
	secret, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret}), nil
}

// Relay es un relay ya creado, abierto para usarlo.
type Relay struct {
	Config
	cert tls.Certificate
	db   *database
}

// ReadConfig lee la configuración de un relay.
func ReadConfig(dir string) (Config, error) {
	data, err := os.ReadFile(filepath.Join(dir, configFile))
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("en %s no hay ningún relay; créalo con «colmena-relay init»", dir)
	}
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return Config{}, fmt.Errorf("%s no es un JSON válido: %w", configFile, err)
	}
	if err := c.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", configFile, err)
	}
	return c, nil
}

// PlayerPort es el puerto que ven los jugadores.
func (c Config) PlayerPort() int {
	if c.GamePort != 0 {
		return c.GamePort
	}
	a, err := net.ResolveTCPAddr("tcp", c.Game)
	if err != nil {
		return link.DefaultGamePort // Validate ya lo comprobó
	}
	return a.Port
}

// Open abre el relay de una carpeta. Lo pueden abrir a la vez «serve» y las órdenes de gestión.
func Open(dir string) (*Relay, error) {
	c, err := ReadConfig(dir)
	if err != nil {
		return nil, err
	}
	r := &Relay{Config: c}
	if r.cert, err = tls.LoadX509KeyPair(filepath.Join(dir, certFile), filepath.Join(dir, keyFile)); err != nil {
		return nil, fmt.Errorf("leer la clave del relay: %w", err)
	}
	if r.db, err = openDatabase(filepath.Join(dir, dbFile)); err != nil {
		return nil, err
	}
	return r, nil
}

// Close cierra sus datos.
func (r *Relay) Close() error { return r.db.Close() }
