package hublink

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

const (
	nonceSize    = 32
	maxGreeting  = 4 << 10
	writeTimeout = 10 * time.Second
	pingEvery    = 30 * time.Second
	pingTimeout  = 15 * time.Second
)

// Por qué cierra la central. Se leen con websocket.CloseStatus.
const (
	CloseVersion  websocket.StatusCode = 4001 // no se entiende esta versión: hay que actualizar
	CloseIdentity websocket.StatusCode = 4002 // la firma no vale
	CloseDisabled websocket.StatusCode = 4003 // quien lleva la central suspendió esta Colmena
	CloseFull     websocket.StatusCode = 4004 // no caben más
	CloseReplaced websocket.StatusCode = 4005 // entró otra conexión con la misma clave
	CloseIdle     websocket.StatusCode = 4006 // sin nadie vinculado ni códigos pendientes
	CloseProtocol websocket.StatusCode = 4007 // mensaje no válido o conexión que no lee
)

// El saludo: hello → challenge → proof → ready. Cada parte firma los dos números de un solo uso, las dos claves, la
// versión y la dirección: una firma no sirve otra vez, ni en otra central, ni como si fuera de la otra parte.
type hello struct {
	Version int    `json:"v"`
	Key     []byte `json:"key"`
	Nonce   []byte `json:"nonce"`
}

type challenge struct {
	Nonce     []byte `json:"nonce"`
	Signature []byte `json:"signature"`
}

type proof struct {
	Signature []byte `json:"signature"`
}

type ready struct {
	People []string `json:"people"`
}

const (
	roleHub     = "central"
	roleColmena = "colmena"
)

type greeting struct {
	address                string
	hub, colmena           ed25519.PublicKey
	colmenaNonce, hubNonce []byte
}

func (g greeting) signedBy(role string) []byte {
	return fmt.Appendf(nil, "colmena-hub/%d %s\n%s\n%x\n%x\n%x\n%x", Version, role, g.address, g.hub, g.colmena, g.colmenaNonce, g.hubNonce)
}

func newNonce() []byte {
	b := make([]byte, nonceSize)
	_, _ = rand.Read(b) // no falla: si el sistema no da azar, el programa se detiene
	return b
}

// Conn es una conexión, ya identificada, por la que pasan mensajes.
type Conn struct{ ws *websocket.Conn }

// Read espera el mensaje siguiente.
func (c *Conn) Read(ctx context.Context) (Frame, error) {
	data, err := c.read(ctx)
	if err != nil {
		return Frame{}, err
	}
	return Decode[Frame](data)
}

func (c *Conn) read(ctx context.Context) ([]byte, error) {
	kind, data, err := c.ws.Read(ctx)
	if err == nil && kind != websocket.MessageText {
		return nil, ErrProtocol
	}
	return data, err
}

// Write manda lo que preparó Encode.
func (c *Conn) Write(ctx context.Context, frame []byte) error {
	// Sin la cancelación de quien llama: la biblioteca cortaría la conexión entera, y al apagar se perdería el aviso.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	return c.ws.Write(ctx, websocket.MessageText, frame)
}

func (c *Conn) writeJSON(ctx context.Context, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.Write(ctx, data)
}

// KeepAlive comprueba cada poco que la otra parte sigue ahí y, si no, corta. Alguien tiene que estar en Read.
func (c *Conn) KeepAlive(ctx context.Context) {
	tick := time.NewTicker(pingEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		wait, cancel := context.WithTimeout(ctx, pingTimeout)
		err := c.ws.Ping(wait)
		cancel()
		if err != nil {
			c.CloseNow()
			return
		}
	}
}

// Close cierra diciendo por qué.
func (c *Conn) Close(code websocket.StatusCode) { _ = c.ws.Close(code, "") }

// CloseNow corta sin despedirse.
func (c *Conn) CloseNow() { _ = c.ws.CloseNow() }

// Accept atiende en la central el saludo de una Colmena y devuelve su clave, que ya demostró tener. Si falla, la
// petición queda contestada o la conexión, cerrada.
func Accept(ctx context.Context, w http.ResponseWriter, r *http.Request, address string, key ed25519.PrivateKey) (*Conn, ed25519.PublicKey, error) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return nil, nil, err
	}
	c := &Conn{ws}
	ws.SetReadLimit(maxGreeting)
	colmena, code, err := c.greet(ctx, address, key)
	if err != nil {
		c.Close(code)
		c.CloseNow()
		return nil, nil, err
	}
	ws.SetReadLimit(MaxFrame)
	return c, colmena, nil
}

func (c *Conn) greet(ctx context.Context, address string, key ed25519.PrivateKey) (ed25519.PublicKey, websocket.StatusCode, error) {
	data, err := c.read(ctx)
	if err != nil {
		return nil, CloseProtocol, err
	}
	// La versión se mira antes que nada: una más nueva puede traer campos que esta no conoce.
	var v struct {
		Version int `json:"v"`
	}
	if json.Unmarshal(data, &v) == nil && v.Version != Version {
		return nil, CloseVersion, errors.New("versión distinta del protocolo")
	}
	in, err := Decode[hello](data)
	if err != nil || len(in.Key) != ed25519.PublicKeySize || len(in.Nonce) != nonceSize {
		return nil, CloseProtocol, ErrProtocol
	}
	g := greeting{address, key.Public().(ed25519.PublicKey), in.Key, in.Nonce, newNonce()}
	if err := c.writeJSON(ctx, challenge{g.hubNonce, ed25519.Sign(key, g.signedBy(roleHub))}); err != nil {
		return nil, CloseProtocol, err
	}
	if data, err = c.read(ctx); err != nil {
		return nil, CloseProtocol, err
	}
	p, err := Decode[proof](data)
	if err != nil {
		return nil, CloseProtocol, err
	}
	if !ed25519.Verify(g.colmena, g.signedBy(roleColmena), p.Signature) {
		return nil, CloseIdentity, errors.New("la firma de la Colmena no vale")
	}
	return g.colmena, 0, nil
}

// Ready termina el saludo: dice a Colmena quién sigue unido a ella, para que las dos listas coincidan.
func (c *Conn) Ready(ctx context.Context, people []string) error {
	return c.writeJSON(ctx, ready{people})
}
