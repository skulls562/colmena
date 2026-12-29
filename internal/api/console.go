package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/store"
)

const (
	consoleBacklog = 500
	maxMessage     = 8 << 10
	writeTimeout   = 10 * time.Second
	commandsPerSec = 10

	closeSession websocket.StatusCode = 4401
	closeDeleted websocket.StatusCode = 4404
)

type clientMessage struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type errorMessage struct {
	Type          string            `json:"type"`
	Code          string            `json:"code"`
	Message       string            `json:"message"`
	MessageCode   string            `json:"message_code,omitempty"`
	MessageParams map[string]string `json:"message_params,omitempty"`
}

// consoleSession es un WebSocket de consola abierto.
type consoleSession struct {
	s    *Server
	r    *http.Request
	conn *websocket.Conn
	inst *instance.Instance
	// user es quien mira, renovado con cada comprobación porque sus permisos pueden cambiar. checking
	// ordena las comprobaciones para que una vieja no pise a otra nueva.
	user     atomic.Pointer[store.User]
	checking sync.Mutex
	// changed se cierra cuando cambia alguna cuenta; solo lo toca la goroutine que escribe.
	changed <-chan struct{}

	// Límite de comandos; solo lo toca la goroutine que lee.
	windowStart time.Time
	windowCount int
}

func (s *Server) console(w http.ResponseWriter, r *http.Request) error {
	inst, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	// secure ya comprobó Origin, también para --public-url, que la biblioteca no conoce.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return nil // Accept ya respondió
	}
	conn.SetReadLimit(maxMessage)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	c := &consoleSession{s: s, r: r, conn: conn, inst: inst, changed: s.accountsChanged()}
	user := currentUser(r)
	c.user.Store(&user)
	end := c.serve(ctx)
	// Se cierra antes de cancelar ctx: cancelar una lectura corta la conexión en seco y
	// el navegador no llegaría a saber el motivo.
	_ = conn.Close(end.code, end.reason)
	return nil
}

type closing struct {
	code   websocket.StatusCode
	reason string
}

// serve atiende la conexión y devuelve por qué terminó.
func (c *consoleSession) serve(ctx context.Context) closing {
	events, sub := c.inst.Subscribe(consoleBacklog)
	defer sub.Cancel()

	reader := make(chan closing, 1)
	go func() { reader <- c.read(ctx) }()

	// Algo pudo cambiar entre la comprobación de la ruta y aquí.
	if end, ok := c.recheck(); !ok {
		return end
	}
	for _, e := range events {
		if end, ok := c.current(); !ok {
			return end
		}
		if err := c.write(ctx, e); err != nil {
			return closing{websocket.StatusGoingAway, ""}
		}
	}
	check := time.NewTicker(c.s.sessionCheck)
	defer check.Stop()
	for {
		select {
		case <-c.s.Context.Done():
			return closing{websocket.StatusGoingAway, "Colmena se está apagando"}
		case end := <-reader:
			return end
		case <-c.changed:
			if end, ok := c.current(); !ok {
				return end
			}
		case <-check.C:
			if end, ok := c.recheck(); !ok {
				return end
			}
			if err := c.ping(ctx); err != nil {
				return closing{websocket.StatusGoingAway, ""}
			}
		case e, ok := <-sub.C:
			switch {
			case !ok && sub.Removed():
				return closing{closeDeleted, "la instancia se borró"}
			case !ok:
				return closing{websocket.StatusTryAgainLater, "la conexión va demasiado lenta"}
			}
			if end, ok := c.current(); !ok {
				return end
			}
			if err := c.write(ctx, e); err != nil {
				return closing{websocket.StatusGoingAway, ""}
			}
		}
	}
}

// consoleRoute es lo que se vuelve a pedir con la conexión abierta: ver el servidor. La consola se mira aparte,
// en cada cosa que se manda o se recibe.
var consoleRoute = route{access: viewer, area: inView}

// recheck vuelve a comprobar la sesión y los permisos; false es que hay que cerrar.
func (c *consoleSession) recheck() (closing, bool) {
	c.checking.Lock()
	defer c.checking.Unlock()
	user, err := c.s.authorize(c.r, consoleRoute, c.inst.ID())
	switch {
	case errors.Is(err, instance.ErrNotFound):
		return closing{closeDeleted, "ya no puedes ver este servidor"}, false
	case err != nil:
		return closing{closeSession, "la sesión terminó"}, false
	}
	c.user.Store(&user)
	return closing{}, true
}

// current comprueba de nuevo si desde la última vez cambió alguna cuenta. Se llama antes de mandar nada.
func (c *consoleSession) current() (closing, bool) {
	select {
	case <-c.changed:
		c.changed = c.s.accountsChanged()
		return c.recheck()
	default:
		return closing{}, true
	}
}

func (c *consoleSession) ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return c.conn.Ping(ctx)
}

func (c *consoleSession) write(ctx context.Context, v any) error {
	if e, ok := v.(console.Event); ok {
		user := *c.user.Load()
		if !c.s.sees(user, c.inst.ID(), eventArea(e)) {
			return nil
		}
		if e.Task != nil {
			t := c.s.taskFor(user, c.inst.ID(), *e.Task)
			e.Task = &t
			v = e
		}
		if e.Line != nil && !user.Role.AtLeast(store.RoleOperator) {
			line := *e.Line // la línea es compartida con los demás: se cambia una copia
			line.Text = doctor.HideAddresses(line.Text)
			e.Line = &line
			v = e
		}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return c.conn.Write(ctx, websocket.MessageText, data)
}

func (c *consoleSession) read(ctx context.Context) closing {
	for {
		kind, data, err := c.conn.Read(ctx)
		if err != nil {
			return closing{websocket.StatusNormalClosure, ""}
		}
		if end, ok := c.recheck(); !ok {
			return end
		}
		user := *c.user.Load()
		if err := c.handle(user, kind, data); err != nil {
			e := toAPIError(err)
			if c.write(ctx, errorMessage{Type: "error", Code: e.Code, Message: e.Message, MessageCode: e.MessageCode, MessageParams: e.MessageParams}) != nil {
				return closing{websocket.StatusGoingAway, ""}
			}
		}
	}
}

// handle procesa un mensaje. El rol se mira en cada uno: puede cambiar con la consola abierta.
func (c *consoleSession) handle(user store.User, kind websocket.MessageType, data []byte) error {
	if !c.allow(time.Now()) {
		return &apiError{Status: http.StatusTooManyRequests, Code: "too_many_requests", Message: "demasiados comandos seguidos", MessageCode: "api.console_rate_limit"}
	}
	var m clientMessage
	if kind != websocket.MessageText || json.Unmarshal(data, &m) != nil || m.Type != "command" {
		return badRequestCoded("", "mensaje no válido", "api.console_invalid_message")
	}
	if !user.Role.AtLeast(store.RoleOperator) {
		return &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "tu rol no puede enviar comandos", MessageCode: "api.console_forbidden"}
	}
	if err := checkArea(user, c.inst.ID(), store.CapConsole); err != nil {
		return err
	}
	err := c.s.Manager.Command(c.inst.ID(), m.Text)
	c.s.record(c.r, user.Username, "instance.command", c.inst.ID(), c.inst.Redact(console.Clean(m.Text)), err)
	return err
}

func (c *consoleSession) allow(now time.Time) bool {
	if now.Sub(c.windowStart) >= time.Second {
		c.windowStart, c.windowCount = now, 0
	}
	c.windowCount++
	return c.windowCount <= commandsPerSec
}
