package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/gate/mcfake"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/tunnel"
	"github.com/skulls562/colmena/internal/tunnel/relay"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func soon(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(patience); !cond(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no pasó: " + what)
		}
	}
}

func (c *client) access(id string) accessView {
	c.h.t.Helper()
	var v accessView
	c.want(200, "GET", "/api/instances/"+id+"/access", "").into(c.h.t, &v)
	return v
}

// startGated enciende una instancia con portería. Otra prueba de otro paquete, a la vez, puede haber cogido el puerto
// interno: entonces se vuelve a pedir la portería para que elija otro, como hace una persona.
func startGated(adm *client, id string) {
	adm.h.t.Helper()
	for tries := 0; ; tries++ {
		r := adm.do("POST", "/api/instances/"+id+"/start", "")
		if r.status == 202 {
			return
		}
		if r.status != 409 || !strings.Contains(r.body, "otro programa usa el puerto") || tries == 10 {
			adm.h.t.Fatalf("POST /api/instances/%s/start = %d %s; quería 202", id, r.status, r.body)
		}
		adm.want(200, "PUT", "/api/instances/"+id+"/access", `{"mode":"gate"}`)
	}
}

// gatedServer deja encendido un servidor con portería y un Minecraft de mentira detrás.
func gatedServer(t *testing.T) (h *harness, adm *client, id string, game *mcfake.Server, player mcfake.Dialer) {
	t.Helper()
	h = setup(t, "")
	adm = h.admin()
	id = adm.minecraft()
	port := freePort(t)
	adm.want(200, "PATCH", "/api/instances/"+id, fmt.Sprintf(`{"ports":{"game":%d}}`, port))
	adm.want(200, "PUT", "/api/instances/"+id+"/access", `{"mode":"gate"}`)
	startGated(adm, id)
	adm.state(id, instance.StateRunning)
	inst, err := h.api.Manager.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	g, _ := inst.ActiveGate()
	game = mcfake.ServeOn(t, g.Port, "Mundo real")
	return h, adm, id, game, mcfake.Dialer{Address: "127.0.0.1:" + strconv.Itoa(port), Host: "casa"}
}

func TestAccessThroughTheGate(t *testing.T) {
	h, adm, id, game, player := gatedServer(t)
	op, mira := h.member(adm, "opera", store.LevelOperator), h.member(adm, "mira", store.LevelViewer)
	base := "/api/instances/" + id + "/access"
	ws := mira.dialConsole(id)

	if v := adm.access(id); v.Mode != modeGate || v.RestartRequired || v.Pending != 0 || v.Tunnel.Phase != tunnel.Off || v.Tunnel.Address != nil || len(v.Warnings) != 1 {
		t.Errorf("%+v", v)
	}
	if motd, err := player.Ping(); err != nil || !strings.Contains(motd, "privado") {
		t.Errorf("%q %v", motd, err)
	}
	if j, err := player.Join("Ana"); err != nil || j.Kicked == "" {
		t.Fatalf("un extraño entró: %v", err)
	}
	// El aviso llega por el WebSocket de siempre, sin la dirección.
	c, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	for {
		_, data, err := ws.Read(c)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `"type":"access"`) {
			if !strings.Contains(string(data), `"name":"Ana"`) || strings.Contains(string(data), "127.0.0.1") {
				t.Errorf("%s", data)
			}
			break
		}
	}
	var pending struct{ Requests []requestView }
	mira.want(200, "GET", base+"/requests", "").into(t, &pending)
	if len(pending.Requests) != 1 || pending.Requests[0].Name != "Ana" || pending.Requests[0].IP != "127.0.0.x" || pending.Requests[0].Via != "direct" {
		t.Fatalf("%+v", pending)
	}
	op.want(200, "GET", base+"/requests", "").into(t, &pending)
	request := pending.Requests[0]
	if request.IP != "127.0.0.1" {
		t.Errorf("%+v", request)
	}
	mira.want(403, "POST", base+"/requests/"+request.ID+"/approve", "")
	op.want(200, "POST", base+"/requests/"+request.ID+"/approve", "").into(t, &pending)
	if len(pending.Requests) != 0 {
		t.Errorf("%+v", pending)
	}
	op.want(404, "POST", base+"/requests/"+request.ID+"/reject", "")
	if motd, err := player.Ping(); err != nil || motd != "Mundo real" {
		t.Errorf("%q %v", motd, err)
	}
	j, err := player.Join("Ana")
	if err != nil || j.Kicked != "" {
		t.Fatalf("%+v %v", j, err)
	}
	defer j.Close()
	if l := game.Logins(); len(l) != 1 || l[0].Name != "Ana" {
		t.Errorf("%+v", l)
	}
	var lists struct {
		Allowed []allowedView
		Denied  []deniedView
	}
	op.want(200, "GET", base+"/allowed", "").into(t, &lists)
	if len(lists.Allowed) != 1 || lists.Allowed[0].ApprovedBy != "opera" || !lists.Allowed[0].Online || lists.Allowed[0].Addresses[0] != "127.0.0.1" {
		t.Errorf("%+v", lists)
	}
	// El resumen y los jugadores preguntan al servidor real, no a la portería.
	if n := adm.players("/api/instances/" + id); n.Count.Source != "ping" {
		t.Errorf("%+v", n.Count)
	}
	if o := adm.want(200, "GET", "/api/instances/"+id+"/minecraft/overview", ""); strings.Contains(o.body, "127.0.0.1:") {
		t.Errorf("la dirección para los amigos: %s", o.body)
	}
	op.want(204, "DELETE", base+"/allowed/Ana", "")
	if _, err := j.Read(make([]byte, 1)); err == nil {
		t.Error("siguió dentro")
	}
	op.want(404, "DELETE", base+"/allowed/Ana", "")
	if j, err := player.Join("Malo"); err != nil || j.Kicked == "" {
		t.Fatal(err)
	}
	soon(t, "la solicitud", func() bool { return adm.access(id).Pending == 1 })
	op.want(200, "GET", base+"/requests", "").into(t, &pending)
	op.want(200, "POST", base+"/requests/"+pending.Requests[0].ID+"/reject", "")
	op.want(200, "GET", base+"/allowed", "").into(t, &lists)
	if len(lists.Denied) != 1 || lists.Denied[0].Name != "Malo" {
		t.Errorf("%+v", lists)
	}
	op.want(204, "DELETE", base+"/denied/Malo", "")
	var sessions struct{ Sessions []sessionView }
	mira.want(200, "GET", base+"/sessions?limit=5", "").into(t, &sessions)
	mira.want(400, "GET", base+"/sessions?limit=x", "")

	// Un código sin túnel no tiene dirección donde ir, y no se guarda en la auditoría.
	var invite struct {
		Code    string
		Address *string
	}
	op.want(201, "POST", base+"/invites", `{"label":"Para Beto","hours":2}`).into(t, &invite)
	if invite.Address != nil || invite.Code == "" || len(adm.access(id).Invites) != 1 {
		t.Errorf("%+v", invite)
	}
	op.want(400, "POST", base+"/invites", `{"hours":0}`)
	log := adm.audit().body
	for _, want := range []string{"access.mode", "access.approve", "Ana desde 127.0.0.1", "access.reject", "access.revoke", "access.forgive", "access.invite"} {
		if !strings.Contains(log, want) {
			t.Errorf("falta en la auditoría: %s", want)
		}
	}
	if strings.Contains(log, invite.Code) {
		t.Error("el código quedó en la auditoría")
	}
}

func TestAccessModes(t *testing.T) {
	h, adm, id, _, _ := gatedServer(t)
	path := "/api/instances/" + id + "/access"
	whitelist := func() string {
		var p struct{ Properties map[string]string }
		adm.want(200, "GET", "/api/instances/"+id+"/minecraft/properties", "").into(t, &p)
		return p.Properties["white-list"]
	}
	put := func(mode string) accessView {
		var v accessView
		adm.want(200, "PUT", path, `{"mode":"`+mode+`"}`).into(t, &v)
		return v
	}
	if v := put(modeWhitelist); v.Mode != modeWhitelist || !v.RestartRequired || whitelist() != "true" {
		t.Errorf("%+v", v)
	}
	if v := put(modeGate); v.Mode != modeGate || whitelist() != "false" {
		t.Errorf("%+v", v)
	}
	put(modeWhitelist)
	adm.want(202, "POST", "/api/instances/"+id+"/stop", "")
	adm.state(id, instance.StateStopped)
	if v := adm.access(id); v.RestartRequired {
		t.Errorf("apagado no hay nada pendiente: %+v", v)
	}
	adm.want(202, "POST", "/api/instances/"+id+"/start", "")
	adm.state(id, instance.StateRunning)
	if v := adm.access(id); v.Mode != modeWhitelist || v.RestartRequired {
		t.Errorf("%+v", v)
	}
	if v := put(modeOpen); v.Mode != modeOpen || !v.RestartRequired || whitelist() != "false" {
		t.Errorf("cambiar la lista blanca también pide reiniciar: %+v", v)
	}
	adm.want(200, "PUT", "/api/instances/"+id+"/minecraft/properties", `{"properties":{"online-mode":"false"}}`)
	if v := adm.access(id); !v.OfflineMode || !strings.Contains(strings.Join(v.Warnings, " "), "nombre de otro") {
		t.Errorf("%+v", v)
	}
	if v := put(modeGate); !strings.Contains(strings.Join(v.Warnings, " "), "falsificar") {
		t.Errorf("%+v", v)
	}
	adm.want(400, "PUT", path, `{"mode":"todos"}`)
	other := adm.instance()
	adm.want(404, "PUT", "/api/instances/"+other+"/access", `{"mode":"gate"}`)
	_ = h
}

// TestRealIPInTheGame enciende la IP real, reinicia y comprueba que el juego, la lista de jugadores y los
// avisos lo notan, y que quien solo mira sigue sin ver direcciones.
func TestRealIPInTheGame(t *testing.T) {
	h, adm, id, game, player := gatedServer(t)
	path := "/api/instances/" + id + "/access"
	put := func(body string) (v accessView) {
		t.Helper()
		adm.want(200, "PUT", path, body).into(t, &v)
		return v
	}
	if v := adm.access(id); v.RealIP || !v.RealIPSupported {
		t.Errorf("apagada por defecto y posible en Paper: %+v", v)
	}
	for _, mode := range []string{modeOpen, modeWhitelist} {
		if r := adm.want(400, "PUT", path, `{"mode":"`+mode+`","real_ip":true}`); !strings.Contains(r.body, `"field":"real_ip"`) {
			t.Error(r.body)
		}
	}
	if v := put(`{"mode":"gate","real_ip":true}`); !v.RealIP || !v.RestartRequired || !strings.Contains(strings.Join(v.Warnings, " "), "127.0.0.1") {
		t.Errorf("hasta reiniciar sigue como antes: %+v", v)
	}
	if v := put(`{"mode":"gate"}`); !v.RealIP {
		t.Error("sin decirlo, no cambia")
	}
	adm.want(202, "POST", "/api/instances/"+id+"/stop", "")
	adm.state(id, instance.StateStopped)
	game.Close()
	startGated(adm, id)
	adm.state(id, instance.StateRunning)
	inst, err := h.api.Manager.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	active, _ := inst.ActiveGate()
	game = mcfake.ServeProxied(t, active.Port, "Mundo real")
	if text, err := os.ReadFile(filepath.Join(inst.Dir(), "config", "paper-global.yml")); err != nil || !strings.Contains(string(text), "proxy-protocol: true") {
		t.Errorf("%s %v", text, err)
	}
	if v := adm.access(id); !v.RealIP || v.RestartRequired || len(v.Warnings) != 0 {
		t.Errorf("%+v", v)
	}

	if _, err := player.Join("Ana"); err != nil {
		t.Fatal(err)
	}
	soon(t, "la solicitud", func() bool { return adm.access(id).Pending == 1 })
	var pending struct{ Requests []requestView }
	adm.want(200, "GET", path+"/requests", "").into(t, &pending)
	adm.want(200, "POST", path+"/requests/"+pending.Requests[0].ID+"/approve", "")
	j, err := player.Join("Ana")
	if err != nil || j.Kicked != "" {
		t.Fatalf("%v %+v", err, j)
	}
	defer j.Close()
	if l := game.Logins(); len(l) != 1 || l[0].From != j.LocalAddr().String() {
		t.Errorf("el juego vio %+v; quería %s", l, j.LocalAddr())
	}
	// Las preguntas de la propia Colmena también tienen que llevar la cabecera.
	var players playersView
	adm.want(200, "GET", "/api/instances/"+id+"/minecraft/players", "").into(t, &players)
	if players.Count.Source != "ping" {
		t.Errorf("%+v", players.Count)
	}
	mira := h.member(adm, "mira", store.LevelViewer)
	if r := mira.want(200, "GET", path+"/sessions", ""); strings.Contains(r.body, "127.0.0.1") {
		t.Error(r.body)
	}
	mira.want(403, "PUT", path, `{"mode":"gate","real_ip":false}`)
	if v := put(`{"mode":"gate","real_ip":false}`); v.RealIP || !v.RestartRequired {
		t.Errorf("%+v", v)
	}
	if log := adm.audit().body; !strings.Contains(log, "gate con IP real") || !strings.Contains(log, "gate sin IP real") {
		t.Error("falta en la auditoría")
	}
}

// TestRealIPIsNotOfferedToOthers: Vanilla no entiende la cabecera.
func TestRealIPIsNotOfferedToOthers(t *testing.T) {
	h, adm, id, _, _ := gatedServer(t)
	inst, err := h.api.Manager.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(inst.Dir(), "colmena.lock.json")
	data, err := os.ReadFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, []byte(strings.Replace(string(data), `"paper"`, `"vanilla"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if v := adm.access(id); v.RealIPSupported || v.RealIP {
		t.Errorf("%+v", v)
	}
	adm.want(409, "PUT", "/api/instances/"+id+"/access", `{"mode":"gate","real_ip":true}`)
	adm.want(200, "PUT", "/api/instances/"+id+"/access", `{"mode":"gate","real_ip":false}`)
}

func startRelay(t *testing.T) (r *relay.Relay, cfg relay.Config) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "relay")
	cfg = relay.Defaults("juegos.ejemplo.com")
	cfg.Control, cfg.Game = "127.0.0.1:"+strconv.Itoa(freePort(t)), "127.0.0.1:"+strconv.Itoa(freePort(t))
	cfg.Public = cfg.Control
	if err := relay.Init(dir, cfg); err != nil {
		t.Fatal(err)
	}
	r, err := relay.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, cancel := context.WithCancel(ctx)
	ready, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		if err := r.Serve(c, relay.Options{Log: slog.New(slog.DiscardHandler), Ready: func(_, _ net.Addr) { close(ready) }}); err != nil {
			t.Error(err)
		}
	}()
	<-ready
	t.Cleanup(func() { cancel(); <-done; r.Close() })
	return r, cfg
}

func TestTunnelFromTheAPI(t *testing.T) {
	_, adm, id, _, _ := gatedServer(t)
	r, cfg := startRelay(t)
	code, err := r.NewCode(ctx, "Casa", cfg.Account, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	status := func() (v tunnelView) {
		adm.want(200, "GET", "/api/tunnel", "").into(t, &v)
		return v
	}
	if v := status(); v.Phase != tunnel.Off {
		t.Errorf("%+v", v)
	}
	adm.want(409, "PUT", "/api/tunnel", `{"paused":true}`)
	adm.want(409, "DELETE", "/api/tunnel", "")
	if e := adm.want(400, "POST", "/api/tunnel", `{"code":"colmena-x"}`); !strings.Contains(e.body, `"field":"code"`) {
		t.Error(e.body)
	}
	body, _ := json.Marshal(map[string]string{"code": code})
	adm.want(200, "POST", "/api/tunnel", string(body))
	adm.want(400, "PUT", "/api/instances/"+id+"/tunnel", `{"enabled":true}`)
	adm.want(400, "PUT", "/api/instances/"+id+"/tunnel", `{"name":"amigos"}`)
	var p publishedView
	adm.want(200, "PUT", "/api/instances/"+id+"/tunnel", `{"enabled":true,"name":" Amigos "}`).into(t, &p)
	_, port, _ := net.SplitHostPort(cfg.Game)
	if want := "amigos.juegos.ejemplo.com:" + port; p.Address == nil || *p.Address != want || p.Name != "amigos" {
		t.Errorf("%+v", p)
	}
	soon(t, "túnel abierto", func() bool { return adm.access(id).Tunnel.Open })
	friend := mcfake.Dialer{Address: cfg.Game, Host: "amigos.juegos.ejemplo.com", From: "127.0.0.9"}
	if j, err := friend.Join("Ana"); err != nil || j.Kicked == "" {
		t.Fatal(err)
	}
	soon(t, "la solicitud", func() bool { return adm.access(id).Pending == 1 })
	var pending struct{ Requests []requestView }
	adm.want(200, "GET", "/api/instances/"+id+"/access/requests", "").into(t, &pending)
	if q := pending.Requests[0]; q.IP != "127.0.0.9" || q.Via != "tunnel" {
		t.Errorf("%+v", q)
	}
	var invite struct {
		Code    string
		Address *string
	}
	adm.want(201, "POST", "/api/instances/"+id+"/access/invites", `{}`).into(t, &invite)
	if invite.Address == nil || *invite.Address != invite.Code+"."+*p.Address {
		t.Errorf("%+v", invite)
	}
	var card inviteCard
	adm.want(201, "POST", "/api/instances/"+id+"/minecraft/invite", `{"label":"Para Ana","hours":2}`).into(t, &card)
	if card.Scope != scopeInternet || card.Invite == nil || card.Invite.Label != "Para Ana" || card.Address != card.Invite.Code+"."+*p.Address || !strings.Contains(card.Text, card.Address) || !strings.Contains(card.Text, "Servidor privado") {
		t.Errorf("%+v", card)
	}
	if adm.want(200, "GET", "/api/instances/"+id+"/minecraft/invite", "").into(t, &card); card.Invite != nil || card.Address != *p.Address {
		t.Errorf("el código solo se ve al crearlo: %+v", card)
	}
	adm.want(200, "PUT", "/api/tunnel", `{"paused":true}`)
	if v := status(); v.Phase != tunnel.Paused || v.Domain != "juegos.ejemplo.com" {
		t.Errorf("%+v", v)
	}
	adm.want(200, "PUT", "/api/tunnel", `{"paused":false}`)
	soon(t, "volver", func() bool { v := status(); return v.Phase == tunnel.Connected && v.Since != nil && v.LatencyMS != nil })
	adm.want(200, "PUT", "/api/instances/"+id+"/tunnel", `{"enabled":false}`).into(t, &p)
	if p.Enabled || p.Name != "amigos" {
		t.Errorf("%+v", p)
	}
	adm.want(400, "PUT", "/api/tunnel", `{}`)
	adm.want(204, "DELETE", "/api/tunnel", "")
	log := adm.audit().body
	for _, want := range []string{"tunnel.pair", "tunnel.publish", "publicado como amigos", "tunnel.pause", "tunnel.unpair"} {
		if !strings.Contains(log, want) {
			t.Errorf("falta en la auditoría: %s", want)
		}
	}
	if strings.Contains(log, code) || strings.Contains(adm.h.log.String(), code) {
		t.Error("el código quedó escrito")
	}
}

func TestAccessPiecesAreNotForOtherGames(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	for _, path := range []string{"", "/requests", "/allowed", "/sessions"} {
		adm.want(404, "GET", "/api/instances/"+id+"/access"+path, "")
	}
	adm.want(404, "PUT", "/api/instances/"+id+"/tunnel", `{"enabled":true,"name":"amigos"}`)
	adm.want(404, "POST", "/api/instances/"+id+"/access/invites", `{}`)
	adm.want(404, "DELETE", "/api/instances/"+id+"/access/allowed/x", "")
	adm.want(404, "POST", "/api/instances/"+id+"/access/requests/x/approve", "")
}

func TestOperatorCannotEnableWakeViaSleep(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	op := h.member(adm, "opera", store.LevelOperator)
	inst, err := h.api.Manager.Get(id)
	if err != nil {
		t.Fatal(err)
	}

	op.want(403, "POST", "/api/instances/"+id+"/sleep", "")
	if v := adm.access(id); v.Wake.On || inst.Asleep() {
		t.Fatalf("un operador activó wake o durmió sin permiso: wake=%+v asleep=%v", v.Wake, inst.Asleep())
	}

	// Una vez que un administrador activa wake, un operador sí puede dormir la instancia.
	adm.want(200, "PUT", "/api/instances/"+id+"/access/wake", `{"on":true,"idle_minutes":10}`)
	adm.want(202, "POST", "/api/instances/"+id+"/stop", "")
	if inst.Asleep() {
		t.Fatal("tras apagar a mano no debe seguir dormida")
	}
	op.want(202, "POST", "/api/instances/"+id+"/sleep", "")
	if v := adm.access(id); !v.Wake.On || v.Wake.IdleMinutes != 10 || !inst.Asleep() {
		t.Errorf("el operador debía poder dormir con wake ya activo: wake=%+v asleep=%v", v.Wake, inst.Asleep())
	}

	// Un administrador puede activar wake directamente con sleep.
	adm.want(200, "PUT", "/api/instances/"+id+"/access/wake", `{"on":false}`)
	adm.want(202, "POST", "/api/instances/"+id+"/sleep", "")
	if v := adm.access(id); !v.Wake.On || !inst.Asleep() {
		t.Errorf("el administrador debía poder activar wake con sleep: wake=%+v asleep=%v", v.Wake, inst.Asleep())
	}
}
