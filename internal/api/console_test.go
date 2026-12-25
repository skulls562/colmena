package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
)

type wsMessage struct {
	Type, State, Level, Text, Code, Message string
	TS                                      int64
	RAMMB                                   int `json:"ram_mb"`
}

type socket struct {
	t    *testing.T
	conn *websocket.Conn
}

func (c *client) dial(id, origin string) (*websocket.Conn, *http.Response, error) {
	header := http.Header{"Cookie": {cookieName + "=" + c.cookie}}
	if origin != "" {
		header.Set("Origin", origin)
	}
	return websocket.Dial(ctx, c.h.server.URL+"/api/instances/"+id+"/console", &websocket.DialOptions{HTTPHeader: header})
}

func (c *client) socket(id string) *socket {
	c.h.t.Helper()
	conn, _, err := c.dial(id, c.h.server.URL)
	if err != nil {
		c.h.t.Fatal(err)
	}
	c.h.t.Cleanup(func() { _ = conn.CloseNow() })
	return &socket{c.h.t, conn}
}

func (s *socket) next(what string, cond func(wsMessage) bool) wsMessage {
	s.t.Helper()
	c, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	for {
		var m wsMessage
		if err := wsjson.Read(c, s.conn, &m); err != nil {
			s.t.Fatalf("esperando %s: %v", what, err)
		}
		if cond(m) {
			return m
		}
	}
}

func (s *socket) send(v any) {
	s.t.Helper()
	if err := wsjson.Write(ctx, s.conn, v); err != nil {
		s.t.Fatal(err)
	}
}

func (s *socket) command(text string) { s.t.Helper(); s.send(clientMessage{"command", text}) }

func (s *socket) closed() websocket.StatusCode {
	s.t.Helper()
	c, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	for {
		if _, _, err := s.conn.Read(c); err != nil {
			return websocket.CloseStatus(err)
		}
	}
}

func text(part string) func(wsMessage) bool {
	return func(m wsMessage) bool { return m.Type == "line" && strings.Contains(m.Text, part) }
}

func isError(code string) func(wsMessage) bool {
	return func(m wsMessage) bool { return m.Type == "error" && m.Code == code }
}

func TestConsole(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	id := c.instance()
	s := c.socket(id)
	if m := s.next("estado", func(wsMessage) bool { return true }); m.Type != "state" || m.State != "stopped" {
		t.Errorf("lo primero debe ser el estado: %+v", m)
	}
	s.command("say x")
	s.next("rechazo", isError("conflict"))
	c.want(202, "POST", "/api/instances/"+id+"/start", "")
	s.next("encendiendo", func(m wsMessage) bool { return m.State == "starting" })
	if m := s.next("listo", text("Servidor listo")); m.Level != "info" || m.TS < 1_600_000_000_000 {
		t.Errorf("%+v", m)
	}
	s.next("en marcha", func(m wsMessage) bool { return m.State == "running" })
	s.next("métricas", func(m wsMessage) bool { return m.Type == "metrics" && m.RAMMB > 0 })
	s.command("say hola supersecreto")
	s.next("eco", func(m wsMessage) bool { return m.Level == "command" && m.Text == "say hola ***" })
	s.next("respuesta", func(m wsMessage) bool { return m.Level == "chat" && strings.Contains(m.Text, "hola ***") })

	late := c.socket(id) // quien llega tarde recibe lo anterior
	late.next("historial", text("Cargando el mundo"))

	s.command("a\nstop")
	s.next("salto de línea", isError("invalid_request"))
	s.send("basura")
	s.next("mensaje raro", isError("invalid_request"))
	for range 2 * commandsPerSec {
		s.command("say spam")
	}
	s.next("límite", isError("too_many_requests"))

	audit := c.want(200, "GET", "/api/audit", "").body
	if !strings.Contains(audit, `"action":"instance.command"`) || !strings.Contains(audit, "say hola ***") || strings.Contains(audit, "supersecreto") {
		t.Errorf("auditoría de comandos: %s", audit)
	}
}

// Las direcciones de los jugadores no son para quien solo mira: ni en vivo ni en el historial.
func TestConsoleHidesAddressesFromViewers(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	adm.want(202, "POST", "/api/instances/"+id+"/start", "")
	adm.state(id, instance.StateRunning)
	view := h.member(adm, "mira", store.RoleViewer)
	op := h.member(adm, "opera", store.RoleOperator)
	const ip = "203.0.113.7"
	viewLive, opLive := view.socket(id), op.socket(id)
	opLive.command("say Ana[/" + ip + ":51234] logged in")
	if m := opLive.next("operador", text("logged in")); !strings.Contains(m.Text, ip) {
		t.Errorf("un operador necesita ver la dirección: %q", m.Text)
	}
	if m := viewLive.next("en vivo", text("logged in")); strings.Contains(m.Text, ip) || !strings.Contains(m.Text, "[ip]") {
		t.Errorf("un viewer ve la dirección en vivo: %q", m.Text)
	}
	if m := view.socket(id).next("historial", text("logged in")); strings.Contains(m.Text, ip) || !strings.Contains(m.Text, "[ip]") {
		t.Errorf("un viewer ve la dirección en el historial: %q", m.Text)
	}
	if m := op.socket(id).next("historial", text("logged in")); !strings.Contains(m.Text, ip) {
		t.Errorf("el historial de un operador la lleva: %q", m.Text)
	}
}

func TestConsoleRolesAndSessions(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	adm.want(202, "POST", "/api/instances/"+id+"/start", "")
	adm.state(id, instance.StateRunning)

	view := h.member(adm, "mira", store.RoleViewer)
	s := view.socket(id)
	s.next("puede mirar", text("Servidor listo"))
	s.command("stop")
	s.next("no puede mandar", isError("forbidden"))
	if v := adm.state(id, instance.StateRunning); v.State != instance.StateRunning {
		t.Error("un viewer apagó el servidor")
	}
	view.want(204, "POST", "/api/logout", "")
	if code := s.closed(); code != closeSession {
		t.Errorf("al cerrar sesión: código %d", code)
	}

	op := h.member(adm, "opera", store.RoleOperator)
	s = op.socket(id)
	s.command("stop")
	s.next("apagada", func(m wsMessage) bool { return m.State == "stopped" })
	adm.state(id, instance.StateStopped)
	adm.want(204, "DELETE", "/api/instances/"+id, "")
	if code := s.closed(); code != closeDeleted {
		t.Errorf("al borrar la instancia: código %d", code)
	}
}

func TestConsoleRejectsForeignOriginsAndStrangers(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	id := c.instance()
	for _, origin := range []string{"", "http://evil.example"} {
		if _, resp, err := c.dial(id, origin); err == nil || resp.StatusCode != 403 {
			t.Errorf("Origin %q: %v", origin, err)
		}
	}
	if _, resp, err := (&client{h: h}).dial(id, h.server.URL); err == nil || resp.StatusCode != 401 {
		t.Errorf("sin sesión: %v", err)
	}
	if _, resp, err := c.dial("noexiste00", h.server.URL); err == nil || resp.StatusCode != 404 {
		t.Errorf("instancia inexistente: %v", err)
	}
	s := c.socket(id)
	h.stop()
	if code := s.closed(); code != websocket.StatusGoingAway {
		t.Errorf("al apagar Colmena: código %d", code)
	}
}

func TestCommandWindow(t *testing.T) {
	c := &consoleSession{}
	now := time.Now()
	for range commandsPerSec {
		if !c.allow(now) {
			t.Fatal("dentro del límite")
		}
	}
	if c.allow(now) || !c.allow(now.Add(time.Second)) {
		t.Error("ventana mal calculada")
	}
}
