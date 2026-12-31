package hublink

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"sync"

	"github.com/coder/websocket"
)

// maxAtOnce son las interacciones que atiende a la vez una Colmena; las demás se descartan.
const maxAtOnce = 16

// ErrHub es que al otro lado no está la central que se esperaba.
var ErrHub = errors.New("la central del bot no demostró ser la que se esperaba")

// Client es el lado de Colmena de una conexión.
type Client struct {
	// People son las personas que la central tiene unidas a esta Colmena. Quien falte aquí se desvinculó mientras no
	// había conexión; quien sobre hay que quitarlo con TypeUnlink.
	People []string

	conn *Conn

	mu      sync.Mutex
	last    uint64
	waiting map[uint64]chan Refusal
	closed  bool
}

// Dial conecta con la central de address, que tiene que demostrar que tiene la clave hub. El motivo de un rechazo se lee
// con websocket.CloseStatus.
func Dial(ctx context.Context, address string, hub ed25519.PublicKey, key ed25519.PrivateKey) (*Client, error) {
	address, err := CleanAddress(address)
	if err != nil {
		return nil, err
	}
	ws, _, err := websocket.Dial(ctx, address, &websocket.DialOptions{HTTPClient: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}})
	if err != nil {
		return nil, err
	}
	c := &Client{conn: &Conn{ws}, waiting: map[uint64]chan Refusal{}}
	ws.SetReadLimit(MaxFrame)
	if err := c.greet(ctx, address, hub, key); err != nil {
		c.conn.CloseNow()
		return nil, err
	}
	return c, nil
}

func (c *Client) greet(ctx context.Context, address string, hub ed25519.PublicKey, key ed25519.PrivateKey) error {
	g := greeting{address: address, hub: hub, colmena: key.Public().(ed25519.PublicKey), colmenaNonce: newNonce()}
	if err := c.conn.writeJSON(ctx, hello{Version, g.colmena, g.colmenaNonce}); err != nil {
		return err
	}
	data, err := c.conn.read(ctx)
	if err != nil {
		return err
	}
	in, err := Decode[challenge](data)
	if err != nil || len(in.Nonce) != nonceSize {
		return ErrProtocol
	}
	g.hubNonce = in.Nonce
	if len(hub) != ed25519.PublicKeySize || !ed25519.Verify(hub, g.signedBy(roleHub), in.Signature) {
		return ErrHub
	}
	if err := c.conn.writeJSON(ctx, proof{ed25519.Sign(key, g.signedBy(roleColmena))}); err != nil {
		return err
	}
	if data, err = c.conn.read(ctx); err != nil {
		return err
	}
	r, err := Decode[ready](data)
	if err != nil || len(r.People) > MaxPeople {
		return ErrProtocol
	}
	c.People = r.People
	return nil
}

// Close corta la conexión. Solo hace falta si no se llega a llamar a Run.
func (c *Client) Close() { c.conn.CloseNow() }

// Handler es lo que Colmena hace con lo que llega.
type Handler struct {
	// Interaction se llama en su propia goroutine y puede usar Do.
	Interaction func(ctx context.Context, i Interaction)
	// Unlinked no puede usar Do: se llama desde la lectura.
	Unlinked func(ctx context.Context, person string)
}

// Run atiende la conexión hasta que se corta o se cancela ctx. Se llama una vez; siempre devuelve un error.
func (c *Client) Run(ctx context.Context, h Handler) error {
	life, end := context.WithCancel(ctx)
	var work sync.WaitGroup
	defer work.Wait()
	defer end()
	defer c.conn.CloseNow()
	defer c.giveUp()
	work.Go(func() { c.conn.KeepAlive(life) })
	slots := make(chan struct{}, maxAtOnce)
	for {
		f, err := c.conn.Read(life)
		if err != nil {
			return err
		}
		switch f.Type {
		case TypeInteraction:
			i, err := Decode[Interaction](f.Data)
			if err != nil {
				return err
			}
			if h.Interaction == nil {
				continue
			}
			select {
			case slots <- struct{}{}:
				work.Go(func() {
					defer func() { <-slots }()
					h.Interaction(life, i)
				})
			default: // la central avisará a esa persona de que no hubo respuesta
			}
		case TypeUnlinked:
			p, err := Decode[Person](f.Data)
			if err != nil {
				return err
			}
			if h.Unlinked != nil {
				h.Unlinked(life, p.Person)
			}
		case TypeResult:
			r, err := Decode[Result](f.Data)
			if err != nil {
				return err
			}
			c.mu.Lock()
			if ch := c.waiting[f.ID]; ch != nil {
				ch <- r.Error.known()
				delete(c.waiting, f.ID)
			}
			c.mu.Unlock()
		default:
			return ErrProtocol
		}
	}
}

var errClosed = errors.New("se cortó la conexión con la central del bot")

func (c *Client) giveUp() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	for id, ch := range c.waiting {
		close(ch)
		delete(c.waiting, id)
	}
}

// Do manda un mensaje y espera a que la central lo haga. Si se niega, el error es un Refusal. Necesita Run en marcha.
func (c *Client) Do(ctx context.Context, kind string, data any) error {
	ch := make(chan Refusal, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errClosed
	}
	c.last++
	id := c.last
	c.waiting[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
	}()
	frame, err := Encode(kind, id, data)
	if err != nil {
		return err
	}
	if err := c.conn.Write(ctx, frame); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case why, ok := <-ch:
		if !ok {
			return errClosed
		}
		if why != "" {
			return why
		}
		return nil
	}
}
