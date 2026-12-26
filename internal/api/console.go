package api

import (
	"context"
	"encoding/json"
	"net/http"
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
	// operator dice si quien mira es operador o más: a los demás no se les enseñan las direcciones
	// de los jugadores. Lo renuevan las comprobaciones de sesión, porque el rol puede cambiar.
	operator atomic.Bool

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
	c := &consoleSession{s: s, r: r, conn: conn, inst: inst}
	c.operator.Store(isOperator(r))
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

	for _, e := range events {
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
		case <-check.C:
			user, err := c.s.authorize(c.r, viewer)
			if err != nil {
				return closing{closeSession, "la sesión terminó"}
			}
			c.operator.Store(user.Role.AtLeast(store.RoleOperator))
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
			if err := c.write(ctx, e); err != nil {
				return closing{websocket.StatusGoingAway, ""}
			}
		}
	}
}

func (c *consoleSession) ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return c.conn.Ping(ctx)
}

func (c *consoleSession) write(ctx context.Context, v any) error {
	if e, ok := v.(console.Event); ok && e.Line != nil && !c.operator.Load() {
		line := *e.Line // la línea es compartida con los demás: se cambia una copia
		line.Text = doctor.HideAddresses(line.Text)
		e.Line = &line
		v = e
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
		user, err := c.s.authorize(c.r, viewer)
		if err != nil {
			return closing{closeSession, "la sesión terminó"}
		}
		c.operator.Store(user.Role.AtLeast(store.RoleOperator))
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
