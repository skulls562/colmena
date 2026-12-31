package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Gateway de Discord: https://docs.discord.com/developers/events/gateway

const (
	opDispatch       = 0
	opHeartbeat      = 1
	opIdentify       = 2
	opResume         = 6
	opReconnect      = 7
	opInvalidSession = 9
	opHello          = 10
	opHeartbeatAck   = 11

	// maxEvent sobra para el READY de un bot en muchos servidores de Discord.
	maxEvent        = 4 << 20
	maxSessionID    = 256
	helloTimeout    = 30 * time.Second
	writeTimeout    = 10 * time.Second
	maxHeartbeat    = 5 * time.Minute
	maxSessionReset = 24 * time.Hour
)

// event es un mensaje que llega por el Gateway.
type event struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d"`
	S  *int64          `json:"s"`
	T  string          `json:"t"`
}

type command struct {
	Op int `json:"op"`
	D  any `json:"d"`
}

// gatewaySession es lo que hace falta para reanudar sin perder órdenes.
type gatewaySession struct {
	id, resumeURL, appID string
	seq                  atomic.Int64
	identifiedAt         time.Time
	// readyAt indica desde cuándo funcionó la última conexión: evita reiniciar el backoff en cortes seguidos.
	readyAt time.Time
}

func (g *gatewaySession) forget() {
	g.id, g.resumeURL = "", ""
	g.seq.Store(0)
}

// Run mantiene el bot conectado hasta que se cancele ctx (devuelve nil) o hasta un fallo que reintentar no arregla
// (ErrToken o ErrRefused).
func (b *Bot) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer b.handles.Wait()
	defer cancel()
	defer b.alerts.Stop()
	b.handles.Go(func() { b.watchEvents(ctx) })
	b.handles.Go(func() { b.sendAlerts(ctx) })
	s := &gatewaySession{}
	wait := b.minBackoff
	for {
		s.readyAt = time.Time{}
		err := b.connect(ctx, s)
		b.setStatus(func(st *Status) { st.Connected = false })
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrToken) || errors.Is(err, ErrRefused) {
			b.setStatus(func(st *Status) { st.Problem = err.Error() })
			b.log.Error("el bot de Discord se detuvo", "error", err)
			return err
		}
		if !s.readyAt.IsZero() && time.Since(s.readyAt) >= b.healthyAfter {
			wait = b.minBackoff
		}
		b.setStatus(func(st *Status) { st.Problem = err.Error() })
		b.log.Warn("se cortó el bot de Discord; se vuelve a conectar", "error", err)
		if !sleep(ctx, wait+rand.N(wait/2+1)) {
			return nil
		}
		wait = min(2*wait, b.maxBackoff)
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// gatewayURL pregunta a Discord dónde conectarse y respeta su cupo diario de identificaciones.
func (b *Bot) gatewayURL(ctx context.Context) (string, error) {
	var out struct {
		URL   string `json:"url"`
		Limit struct {
			Remaining  *int  `json:"remaining"`
			ResetAfter int64 `json:"reset_after"` // milisegundos
		} `json:"session_start_limit"`
	}
	if err := b.request(ctx, "GET", "/gateway/bot", "pedir el Gateway", true, nil, &out); err != nil {
		return "", err
	}
	if out.Limit.Remaining != nil && *out.Limit.Remaining <= 0 {
		wait := b.maxBackoff
		if out.Limit.ResetAfter > 0 {
			ms := min(out.Limit.ResetAfter, int64(maxSessionReset/time.Millisecond))
			wait = time.Duration(ms) * time.Millisecond
		}
		b.log.Warn("Discord no admite más inicios de sesión del bot por ahora", "espera", wait)
		if !sleep(ctx, wait) {
			return "", ctx.Err()
		}
		return "", errors.New("Discord agotó el cupo diario de inicios de sesión")
	}
	return out.URL, nil
}

// connect abre una conexión y la atiende hasta que se corta. Siempre devuelve un error.
func (b *Bot) connect(ctx context.Context, s *gatewaySession) error {
	address, resume := s.resumeURL, s.id != ""
	if !resume {
		if d := time.Until(s.identifiedAt.Add(b.identifyGap)); d > 0 && !sleep(ctx, d) {
			return ctx.Err()
		}
		var err error
		if address, err = b.gatewayURL(ctx); err != nil {
			return err
		}
	}
	u, err := url.Parse(address)
	if err != nil || !b.gatewayAllowed(address) {
		s.forget()
		return errors.New("la dirección del Gateway no es de Discord")
	}
	u.RawQuery = "v=10&encoding=json"
	u.Fragment = ""

	dial, cancelDial := context.WithTimeout(ctx, helloTimeout)
	defer cancelDial()
	conn, _, err := websocket.Dial(dial, u.String(), &websocket.DialOptions{
		HTTPClient: b.wsClient,
		HTTPHeader: http.Header{"User-Agent": {b.agent}},
	})
	if err != nil {
		if resume {
			s.forget() // si la dirección de reanudar no responde, se empieza de nuevo
		}
		var withURL *url.Error
		if errors.As(err, &withURL) {
			err = withURL.Err
		}
		return fmt.Errorf("conectar con el Gateway de Discord: %w", err)
	}
	var beatWG sync.WaitGroup
	defer beatWG.Wait()
	defer func() { _ = conn.CloseNow() }() // cortar sin cerrar deja la sesión viva para reanudarla
	conn.SetReadLimit(maxEvent)

	// Al parar el bot se cierra con 1000: Discord lo da por desconectado en el acto.
	life, end := context.WithCancel(context.WithoutCancel(ctx))
	defer end()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close(websocket.StatusNormalClosure, "") })
	defer stop()

	var hello struct {
		Interval int64 `json:"heartbeat_interval"`
	}
	first, cancelHello := context.WithTimeout(life, helloTimeout)
	defer cancelHello()
	var in event
	if err := wsjson.Read(first, conn, &in); err != nil {
		return s.closed(err)
	}
	minBeat := max(b.minHeartbeat.Milliseconds(), 1)
	if in.Op != opHello || json.Unmarshal(in.D, &hello) != nil ||
		hello.Interval < minBeat || hello.Interval > maxHeartbeat.Milliseconds() {
		return errors.New("Discord no saludó como se esperaba")
	}

	// Sin intents: las órdenes de barra llegan igual y el bot no lee los mensajes de nadie.
	login := command{opIdentify, map[string]any{"token": b.token.reveal(), "intents": 0,
		"properties": map[string]string{"os": runtime.GOOS, "browser": "colmena", "device": "colmena"}}}
	if resume {
		login = command{opResume, map[string]any{"token": b.token.reveal(), "session_id": s.id, "seq": s.seq.Load()}}
	} else {
		s.identifiedAt = time.Now()
	}
	if err := write(life, conn, login); err != nil {
		return errors.New("no se pudo iniciar la sesión en Discord")
	}

	var acked atomic.Bool
	acked.Store(true)
	every := time.Duration(hello.Interval) * time.Millisecond
	beatWG.Go(func() { b.heartbeat(life, conn, s, every, &acked) })

	for {
		var in event
		if err := wsjson.Read(life, conn, &in); err != nil {
			return s.closed(err)
		}
		if in.S != nil {
			s.seq.Store(*in.S)
		}
		switch in.Op {
		case opDispatch:
			b.dispatch(ctx, s, in)
		case opHeartbeat:
			if err := write(life, conn, beat(s)); err != nil {
				return errors.New("no se pudo responder a Discord")
			}
		case opHeartbeatAck:
			acked.Store(true)
		case opReconnect:
			return errors.New("Discord pidió volver a conectar")
		case opInvalidSession:
			var resumable bool
			if json.Unmarshal(in.D, &resumable) != nil || !resumable {
				s.forget()
			}
			return errors.New("Discord dio por inválida la sesión")
		}
	}
}

// closed traduce un corte. No repite el texto que mande Discord: solo el código.
func (g *gatewaySession) closed(err error) error {
	code := websocket.CloseStatus(err)
	switch code {
	case 4004:
		return ErrToken
	case 4010, 4011, 4012, 4013, 4014: // no se reintenta
		return fmt.Errorf("%w (código %d)", ErrRefused, code)
	case 4003, 4007, 4009: // la sesión ya no sirve
		g.forget()
	case -1:
		return errors.New("se cortó la conexión con Discord")
	}
	return fmt.Errorf("Discord cerró la conexión con el código %d", code)
}

func write(ctx context.Context, conn *websocket.Conn, v command) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return wsjson.Write(ctx, conn, v)
}

func beat(s *gatewaySession) command {
	if seq := s.seq.Load(); seq > 0 {
		return command{opHeartbeat, seq}
	}
	return command{opHeartbeat, nil}
}

// heartbeat late hasta que acaba la conexión. Si Discord no contestó el latido anterior, la conexión está muerta.
func (b *Bot) heartbeat(ctx context.Context, conn *websocket.Conn, s *gatewaySession, every time.Duration, acked *atomic.Bool) {
	wait := rand.N(every) // el primero, repartido como pide Discord
	for sleep(ctx, wait) {
		wait = every
		if !acked.Swap(false) || write(ctx, conn, beat(s)) != nil {
			_ = conn.CloseNow()
			return
		}
	}
}

// dispatch atiende un evento. Las órdenes van aparte para no frenar la lectura ni los latidos.
func (b *Bot) dispatch(ctx context.Context, s *gatewaySession, in event) {
	switch in.T {
	case "READY":
		var ready struct {
			SessionID string `json:"session_id"`
			ResumeURL string `json:"resume_gateway_url"`
			App       struct {
				ID string `json:"id"`
			} `json:"application"`
			User struct {
				Username string `json:"username"`
			} `json:"user"`
		}
		if err := json.Unmarshal(in.D, &ready); err != nil || !safeID(ready.App.ID) {
			b.log.Warn("Discord mandó un READY que no se entiende")
			return
		}
		s.appID, s.readyAt = ready.App.ID, time.Now()
		if ready.SessionID != "" && len(ready.SessionID) <= maxSessionID && b.gatewayAllowed(ready.ResumeURL) {
			s.id, s.resumeURL = ready.SessionID, ready.ResumeURL
		} else {
			s.forget()
		}
		b.setStatus(func(st *Status) {
			*st = Status{Connected: true, Name: clip(ready.User.Username, maxChoice), ApplicationID: ready.App.ID}
		})
		if b.registerState.CompareAndSwap(0, 1) {
			b.handles.Go(func() { b.register(ctx, ready.App.ID) })
		}
	case "RESUMED":
		s.readyAt = time.Now()
		b.setStatus(func(st *Status) { st.Connected, st.Problem = true, "" })
	case "INTERACTION_CREATE":
		var i interaction
		if err := json.Unmarshal(in.D, &i); err != nil {
			b.log.Warn("Discord mandó una orden que no se entiende")
			return
		}
		if s.appID == "" || i.ApplicationID != s.appID {
			b.log.Warn("Discord mandó una orden para otra aplicación")
			return
		}
		select {
		case b.busy <- struct{}{}:
			b.handles.Go(func() {
				defer func() { <-b.busy }()
				if b.forward != nil {
					b.forward(ctx, i)
					return
				}
				b.handle(ctx, i)
			})
		default:
			b.log.Warn("demasiadas órdenes de Discord a la vez; se descarta una")
		}
	}
}
