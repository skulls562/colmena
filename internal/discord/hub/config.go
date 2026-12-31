// Package hub es la central de un bot de Discord compartido por varias Colmena. Tiene el token y la única conexión con
// Discord; cada Colmena llama hacia fuera y se identifica con su clave (hublink). La central solo transporta: quién
// puede hacer qué lo decide cada Colmena. A cuál va cada orden sale siempre del id que da Discord y del vínculo
// guardado, nunca de lo que escriba nadie.
package hub

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

const (
	configFile = "hub.json"
	keyFile    = "hub-key.pem"
	dbFile     = "hub.db"

	dirPerm  = 0o700
	filePerm = 0o600

	// DefaultListen es dónde escucha; hacia fuera lo publica otro programa (Tailscale Funnel).
	DefaultListen = "127.0.0.1:7480"
)

// Config es lo que se guarda en hub.json.
type Config struct {
	// Address es la dirección pública, la misma que llevan fijada las Colmena: forma parte de lo que se firma.
	Address string `json:"address"`
	// Listen es dónde escucha. Solo puede ser este equipo.
	Listen string `json:"listen"`
}

func (c Config) validate() error {
	if clean, err := hublink.CleanAddress(c.Address); err != nil {
		return err
	} else if clean != c.Address {
		return fmt.Errorf("la dirección debe escribirse %s", clean)
	}
	host, port, err := net.SplitHostPort(c.Listen)
	if ip := net.ParseIP(host); err != nil || port == "" || ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("la central solo escucha en este equipo, como %s, y no en %q", DefaultListen, c.Listen)
	}
	return nil
}

// Hub es una central ya creada, abierta para usarla.
type Hub struct {
	Config
	key ed25519.PrivateKey
	db  *database
}

// Init crea la carpeta de una central nueva: su configuración y su clave. No toca una que ya existe.
func Init(dir string, c Config) error {
	clean, err := hublink.CleanAddress(c.Address)
	if err != nil {
		return err
	}
	c.Address = clean
	if err := c.validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("crear la carpeta de la central: %w", err)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	// La clave va primero y nunca se pisa: perderla obliga a cambiarla en todas las Colmena.
	if err := createFile(filepath.Join(dir, keyFile), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})); err != nil {
		return err
	}
	return createFile(filepath.Join(dir, configFile), append(data, '\n'))
}

func createFile(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("ya existe %s: aquí ya hay una central", name)
	}
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

// Open abre la central de una carpeta. La pueden abrir a la vez «serve» y las órdenes de gestión.
func Open(dir string) (*Hub, error) {
	data, err := os.ReadFile(filepath.Join(dir, configFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("en %s no hay ninguna central; créala con «colmena-bot init»", dir)
	}
	if err != nil {
		return nil, err
	}
	h := &Hub{}
	if h.Config, err = hublink.Decode[Config](data); err != nil {
		return nil, fmt.Errorf("%s no es válido", configFile)
	}
	if err := h.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", configFile, err)
	}
	if h.key, err = readKey(filepath.Join(dir, keyFile)); err != nil {
		return nil, err
	}
	if h.db, err = openDatabase(filepath.Join(dir, dbFile)); err != nil {
		return nil, err
	}
	return h, nil
}

func readKey(name string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("leer la clave de la central: %w", err)
	}
	if block, _ := pem.Decode(data); block != nil {
		if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
			if key, ok := key.(ed25519.PrivateKey); ok {
				return key, nil
			}
		}
	}
	return nil, errors.New("la clave de la central está dañada")
}

// PublicKey es la clave que llevan fijada las Colmena.
func (h *Hub) PublicKey() string { return hublink.FormatKey(h.key.Public().(ed25519.PublicKey)) }

// Close cierra sus datos.
func (h *Hub) Close() error { return h.db.Close() }
