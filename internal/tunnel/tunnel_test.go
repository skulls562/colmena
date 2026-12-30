package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/gate"
	"github.com/skulls562/colmena/internal/gate/mcfake"
	"github.com/skulls562/colmena/internal/gate/mcwire"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/tunnel/link"
	"github.com/skulls562/colmena/internal/tunnel/relay"
)

var ctx = context.Background()

const (
	domain = "juegos.ejemplo.com"
	friend = "127.0.0.2" // otra dirección de este equipo: la «de Internet» del amigo
)

// plainSealer guarda sin cifrar: aquí solo importa que no se guarde tal cual.
type plainSealer struct{}

func (plainSealer) SealSecret(name, secret string) string { return name + "|" + secret }
func (plainSealer) OpenSecret(name, sealed string) (string, error) {
	secret, ok := strings.CutPrefix(sealed, name+"|")
	if !ok {
		return "", errors.New("no es suyo")
	}
	return secret, nil
}

func freePorts(t *testing.T, n int) []int {
	t.Helper()
	listeners := make([]net.Listener, 0, n)
	ports := make([]int, 0, n)
	defer func() {
		for _, l := range listeners {
			l.Close()
		}
	}()
	for range n {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		listeners = append(listeners, l)
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	return ports
}

func freePort(t *testing.T) int {
	t.Helper()
	return freePorts(t, 1)[0]
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no pasó: " + what)
		}
	}
}

// host es un relay de verdad en este equipo, que se puede apagar y volver a encender.
type host struct {
	t    *testing.T
	dir  string
	cfg  relay.Config
	stop func()
}

func newHost(t *testing.T, edit func(*relay.Config)) *host {
	t.Helper()
	var lastErr error
	for range 5 {
		ports := freePorts(t, 2)
		h := &host{t: t, dir: filepath.Join(t.TempDir(), "relay"), cfg: relay.Defaults(domain)}
		control := "127.0.0.1:" + strconv.Itoa(ports[0])
		h.cfg.Public, h.cfg.Control, h.cfg.Game, h.cfg.PerMinute = control, control, "127.0.0.1:"+strconv.Itoa(ports[1]), 10_000
		if edit != nil {
			edit(&h.cfg)
		}
		if err := relay.Init(h.dir, h.cfg); err != nil {
			t.Fatal(err)
		}
		if err := h.tryStart(); err != nil {
			lastErr = err
			continue
		}
		t.Cleanup(func() { h.stop() })
		return h
	}
	t.Fatal(lastErr)
	return nil
}

func (h *host) start() {
	h.t.Helper()
	if err := h.tryStart(); err != nil {
		h.t.Fatal(err)
	}
}

func (h *host) tryStart() error {
	h.t.Helper()
	r, err := relay.Open(h.dir)
	if err != nil {
		return err
	}
	c, cancel := context.WithCancel(ctx)
	ready, done := make(chan struct{}), make(chan error, 1)
	go func() {
		done <- r.Serve(c, relay.Options{Log: slog.New(slog.DiscardHandler), Recheck: 20 * time.Millisecond, Ready: func(_, _ net.Addr) { close(ready) }})
	}()
	select {
	case <-ready:
	case err := <-done:
		cancel()
		_ = r.Close()
		return err
	}
	h.stop = sync.OnceFunc(func() {
		cancel()
		if err := errors.Join(<-done, r.Close()); err != nil {
			h.t.Error(err)
		}
	})
	return nil
}

// manage hace algo con el relay desde «otra terminal», con él en marcha.
func (h *host) manage(do func(*relay.Relay)) {
	h.t.Helper()
	r, err := relay.Open(h.dir)
	if err != nil {
		h.t.Fatal(err)
	}
	defer r.Close()
	do(r)
}

func (h *host) code(l relay.Limits) string {
	h.t.Helper()
	var code string
	h.manage(func(r *relay.Relay) {
		var err error
		if code, err = r.NewCode(ctx, "Casa", l, time.Hour); err != nil {
			h.t.Fatal(err)
		}
	})
	return code
}

func (h *host) accounts() (list []relay.Account) {
	h.t.Helper()
	h.manage(func(r *relay.Relay) {
		var err error
		if list, err = r.Accounts(ctx); err != nil {
			h.t.Fatal(err)
		}
	})
	return list
}

func (h *host) client(name string) mcfake.Dialer {
	return mcfake.Dialer{Address: h.cfg.Game, Host: name, From: friend}
}

// home es una casa con Colmena: su portería, un servidor de mentira y el cliente del túnel.
type home struct {
	t      *testing.T
	db     *store.Store
	gate   *gate.Service
	server *mcfake.Server
	tunnel *Service
	open   func()
}

func newHome(t *testing.T, gated bool) *home {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"uno", "dos"} {
		if err := db.SaveInstance(ctx, store.InstanceRecord{ID: id, Config: []byte("{}"), CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.DiscardHandler)
	h := &home{t: t, db: db, server: mcfake.Serve(t, "Mundo real"), gate: gate.New(gate.Options{Store: db, Log: log, ListenHost: "127.0.0.1", MinSession: 10 * time.Millisecond, Timeout: 3 * time.Second})}
	if h.open, err = h.gate.Open(gate.Door{Instance: "uno", Gated: gated, Public: freePort(t), Backend: h.server.Port}); err != nil {
		t.Fatal(err)
	}
	h.tunnel = h.load()
	t.Cleanup(func() {
		h.tunnel.Stop()
		h.open()
		h.gate.Shutdown(ctx)
		db.Close()
	})
	return h
}

func (h *home) load() *Service {
	h.t.Helper()
	s, err := New(ctx, Options{Store: h.db, Sealer: plainSealer{}, Log: slog.New(slog.DiscardHandler), Serve: h.gate.Serve,
		MinBackoff: 5 * time.Millisecond, MaxBackoff: 50 * time.Millisecond, Refresh: 50 * time.Millisecond, Ping: time.Second})
	if err != nil {
		h.t.Fatal(err)
	}
	return s
}

func (h *home) published(instance string) Published {
	h.t.Helper()
	p, _, err := h.tunnel.Published(ctx, instance)
	if err != nil {
		h.t.Fatal(err)
	}
	return p
}

// publish empareja, si hace falta, y espera a que el túnel esté abierto.
func (h *home) publish(r *host, name string) {
	h.t.Helper()
	if h.tunnel.Status().Phase == Off {
		if err := h.tunnel.Pair(ctx, r.code(r.cfg.Account)); err != nil {
			h.t.Fatal(err)
		}
	}
	if err := h.tunnel.Publish(ctx, "uno", name, true); err != nil {
		h.t.Fatal(err)
	}
	eventually(h.t, "túnel abierto", func() bool { return h.published("uno").Open })
}

func (h *home) requests() []gate.Request {
	h.t.Helper()
	list, err := h.gate.Requests(ctx, "uno")
	if err != nil {
		h.t.Fatal(err)
	}
	return list
}

func (h *home) approve(name string) {
	h.t.Helper()
	eventually(h.t, "la solicitud de "+name, func() bool {
		for _, q := range h.requests() {
			if q.Name == name {
				_, err := h.gate.Approve(ctx, "uno", q.ID, "admin")
				return err == nil
			}
		}
		return false
	})
}

func join(t *testing.T, d mcfake.Dialer, name string) *mcfake.Joined {
	t.Helper()
	j, err := d.Join(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { j.Close() })
	return j
}

// TestFriendComesInThroughTheRelay es el camino entero: relay, túnel, portería y servidor.
func TestFriendComesInThroughTheRelay(t *testing.T) {
	r, h := newHost(t, nil), newHome(t, true)
	h.publish(r, "amigos")
	if p := h.published("uno"); p.Address != link.PlayerAddress("amigos", domain, portOf(t, r.cfg.Game)) || !p.Enabled || p.Error != "" {
		t.Errorf("%+v", p)
	}
	d := r.client("Amigos." + domain + ".")
	if motd, err := d.Ping(); err != nil || !strings.Contains(motd, "privado") {
		t.Errorf("%q %v", motd, err)
	}
	if j := join(t, d, "Ana"); !strings.Contains(j.Kicked, "solicitud") {
		t.Fatalf("un extraño entró: %q", j.Kicked)
	}
	eventually(t, "la solicitud", func() bool { return len(h.requests()) == 1 })
	if q := h.requests()[0]; q.Name != "Ana" || q.IP != friend || q.Via != gate.Tunnel {
		t.Errorf("la portería no vio la dirección real: %+v", q)
	}
	if len(h.server.Logins()) != 0 {
		t.Error("un extraño llegó al servidor")
	}
	h.approve("Ana")
	if motd, err := d.Ping(); err != nil || motd != "Mundo real" {
		t.Errorf("%q %v", motd, err)
	}
	j := join(t, d, "Ana")
	if got, err := j.Say("hola"); err != nil || got != "hola" {
		t.Errorf("%q %v", got, err)
	}
	// La misma persona desde otra dirección, y otro nombre desde la aprobada, no pasan.
	elsewhere := d
	elsewhere.From = "127.0.0.3"
	if join(t, elsewhere, "Ana").Kicked == "" || join(t, d, "Beto").Kicked == "" {
		t.Error("la aprobación es de nombre y dirección a la vez")
	}
	eventually(t, "solo Ana dentro", func() bool { return h.tunnel.Status().Players == 1 })
	st := h.tunnel.Status()
	if st.Phase != Connected || st.Domain != domain || st.Since == nil || st.In == 0 || st.Out == 0 || st.MaxTunnels != 3 {
		t.Errorf("%+v", st)
	}
	eventually(t, "la latencia", func() bool { return h.tunnel.Status().Latency > 0 })
	if err := h.gate.Revoke(ctx, "uno", "Ana"); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Read(make([]byte, 1)); err == nil {
		t.Error("quien deja de estar aprobado tiene que salir")
	}
	eventually(t, "nadie dentro", func() bool { return h.tunnel.Status().Players == 0 })
	eventually(t, "el registro del relay", func() bool { a := r.accounts(); return len(a) == 1 && a[0].Players >= 4 && a[0].In > 0 && a[0].Out > 0 })
	if a := r.accounts()[0]; a.Label != "Casa" || fmt.Sprint(a.Names) != "[amigos]" {
		t.Errorf("%+v", a)
	}
}

func portOf(t *testing.T, address string) int {
	t.Helper()
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(port)
	return n
}

func TestInviteTravelsInTheAddress(t *testing.T) {
	r, h := newHost(t, nil), newHome(t, true)
	h.publish(r, "amigos")
	code, _, err := h.gate.Invite(ctx, "uno", "Para Ana", "admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	join(t, r.client(code+".amigos."+domain), "Ana")
	eventually(t, "la solicitud", func() bool { return len(h.requests()) == 1 })
	if q := h.requests()[0]; !q.Invited || q.Invite != "Para Ana" {
		t.Errorf("%+v", q)
	}
}

func TestStrayTrafficGetsNothing(t *testing.T) {
	r, h := newHost(t, nil), newHome(t, true)
	h.publish(r, "amigos")
	send := func(payload string) string {
		c, err := r.client("").Dial()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_, _ = io.WriteString(c, payload)
		_ = c.(*net.TCPConn).CloseWrite()
		out, _ := io.ReadAll(c)
		return string(out)
	}
	login := string(mcfake.LoginStart("Ana"))
	for name, payload := range map[string]string{
		"sin nombre":       string(mcfake.Hello("", mcwire.Login)) + login,
		"una IP":           string(mcfake.Hello("203.0.113.1", mcwire.Login)) + login,
		"otro dominio":     string(mcfake.Hello("amigos.otro.com", mcwire.Login)) + login,
		"solo el dominio":  string(mcfake.Hello(domain, mcwire.Login)) + login,
		"nombre reservado": string(mcfake.Hello("www."+domain, mcwire.Login)) + login,
		"estado de una IP": string(mcfake.Hello("203.0.113.1", mcwire.Status)) + "\x01\x00",
		"ping antiguo":     "\xfe\x01\xfa",
		"web":              "GET / HTTP/1.1\r\n\r\n",
		"saludo enorme":    string(mcwire.Packet(0, make([]byte, 2000))),
		"PROXY falso":      "PROXY TCP4 1.2.3.4 1.2.3.4 1 2\r\n" + string(mcfake.Hello("amigos."+domain, mcwire.Login)) + login,
	} {
		if out := send(payload); out != "" {
			t.Errorf("%s: contestó %q", name, out)
		}
	}
	// Un nombre con buena forma recibe lo mismo exista o no: aquí uno que no.
	if motd, err := r.client("nadie." + domain).Ping(); err != nil || !strings.Contains(motd, "no está disponible") {
		t.Errorf("%q %v", motd, err)
	}
	if j := join(t, r.client("nadie."+domain), "Ana"); !strings.Contains(j.Kicked, "no está disponible") {
		t.Errorf("%q", j.Kicked)
	}
	if len(h.requests()) != 0 {
		t.Error("algo de eso llegó a la portería")
	}
}

func TestComesBackAfterTheRelayDies(t *testing.T) {
	r, h := newHost(t, nil), newHome(t, true)
	h.publish(r, "amigos")
	d := r.client("amigos." + domain)
	join(t, d, "Ana")
	h.approve("Ana")
	inside := join(t, d, "Ana")
	r.stop()
	if _, err := inside.Read(make([]byte, 1)); err == nil {
		t.Error("sin relay no hay quien pase los bytes")
	}
	eventually(t, "darse cuenta", func() bool { s := h.tunnel.Status(); return s.Phase == Connecting && s.Error != "" })
	if p := h.published("uno"); p.Open {
		t.Error("no está abierto sin relay")
	}
	r.start()
	eventually(t, "volver", func() bool { return h.published("uno").Open })
	if j := join(t, d, "Ana"); j.Kicked != "" {
		t.Errorf("%q", j.Kicked)
	}
	// Y al reiniciar Colmena vuelve sola con lo guardado.
	h.tunnel.Stop()
	h.tunnel = h.load()
	h.tunnel.Start()
	eventually(t, "volver tras reiniciar", func() bool { return h.published("uno").Open })
}

func TestPairing(t *testing.T) {
	r, h := newHost(t, nil), newHome(t, true)
	other := newHome(t, true)
	code := r.code(r.cfg.Account)
	if err := h.tunnel.Pair(ctx, "colmena-roto"); !fault.Is(err, fault.KindInvalid) {
		t.Error(err)
	}
	if err := h.tunnel.Pair(ctx, code); err != nil {
		t.Fatal(err)
	}
	if err := h.tunnel.Pair(ctx, code); !fault.Is(err, fault.KindConflict) {
		t.Errorf("ya estaba vinculada: %v", err)
	}
	if err := other.tunnel.Pair(ctx, code); !fault.Is(err, fault.KindInvalid) || !strings.Contains(err.Error(), "ya se usó") {
		t.Errorf("el código sirvió dos veces: %v", err)
	}
	// Un impostor en la misma dirección no tiene la clave que venía en el código.
	good, err := link.ParsePairing(r.code(r.cfg.Account))
	if err != nil {
		t.Fatal(err)
	}
	good.Pin[0]++
	if err := other.tunnel.Pair(ctx, good.String()); err == nil || !strings.Contains(err.Error(), link.ErrPin.Error()) {
		t.Errorf("aceptó otra clave: %v", err)
	}
	if other.tunnel.Status().Phase != Off {
		t.Errorf("%+v", other.tunnel.Status())
	}
	saved, _ := h.db.Setting(ctx, settingKey)
	if !strings.Contains(saved, sealName+"|") {
		t.Errorf("la credencial se guardó sin pasar por el cifrado: %s", saved)
	}
	if data := readAll(t, r.dir); strings.Contains(data, strings.SplitN(strings.SplitN(saved, sealName+"|", 2)[1], `"`, 2)[0]) {
		t.Error("el relay guarda la credencial en claro")
	}
	eventually(t, "conectar", func() bool { return h.tunnel.Status().Phase == Connected })
	if err := h.tunnel.Pause(ctx, true); err != nil || h.tunnel.Status().Phase != Paused {
		t.Errorf("%v %+v", err, h.tunnel.Status())
	}
	h.tunnel.Start()
	if h.tunnel.Status().Phase != Paused {
		t.Error("la pausa se respeta")
	}
	if err := h.tunnel.Pause(ctx, false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "volver de la pausa", func() bool { return h.tunnel.Status().Phase == Connected })
	if err := h.tunnel.Unpair(ctx); err != nil || h.tunnel.Status() != (Status{Phase: Off, In: h.tunnel.Status().In, Out: h.tunnel.Status().Out}) {
		t.Errorf("%v %+v", err, h.tunnel.Status())
	}
	if err := errors.Join(h.tunnel.Unpair(ctx), h.tunnel.Pause(ctx, true)); !fault.Is(err, fault.KindConflict) {
		t.Error(err)
	}
	r.stop()
	if err := h.tunnel.Pair(ctx, r.code(r.cfg.Account)); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("con el relay apagado: %v", err)
	}
}

func readAll(t *testing.T, dir string) string {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err == nil { // en Windows el archivo de bloqueo de SQLite no se deja leer
			b.Write(data)
		}
	}
	return b.String()
}

func TestOwnerOfTheRelayDecides(t *testing.T) {
	r, h := newHost(t, nil), newHome(t, true)
	h.publish(r, "amigos")
	id := r.accounts()[0].ID
	r.manage(func(x *relay.Relay) {
		if err := x.Disable(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	})
	eventually(t, "la suspensión", func() bool { return strings.Contains(h.tunnel.Status().Error, "suspendió") })
	r.manage(func(x *relay.Relay) {
		if err := x.Disable(ctx, id, false); err != nil {
			t.Fatal(err)
		}
	})
	eventually(t, "volver", func() bool { return h.published("uno").Open })
	r.manage(func(x *relay.Relay) {
		if err := x.Remove(ctx, id); err != nil {
			t.Fatal(err)
		}
	})
	eventually(t, "el borrado", func() bool { return strings.Contains(h.tunnel.Status().Error, "ya no reconoce") })
}

func TestNamesBelongToWhoTookThemFirst(t *testing.T) {
	r := newHost(t, nil)
	h, other := newHome(t, true), newHome(t, true)
	h.publish(r, "amigos")
	h.tunnel.Stop() // desconectada, el nombre sigue siendo suyo
	if err := other.tunnel.Pair(ctx, r.code(relay.Limits{Tunnels: 1, Conns: 5, PerIP: 5, KBps: 1000})); err != nil {
		t.Fatal(err)
	}
	if err := other.tunnel.Publish(ctx, "uno", "amigos", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "el rechazo", func() bool { return strings.Contains(other.published("uno").Error, "otra persona") })
	if err := errors.Join(other.tunnel.Publish(ctx, "uno", "panas", true), other.tunnel.Publish(ctx, "dos", "zeta", true)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "el cupo", func() bool {
		return other.published("uno").Open && strings.Contains(other.published("dos").Error, "más túneles")
	})
	if err := other.tunnel.Publish(ctx, "dos", "panas", true); !fault.Is(err, fault.KindConflict) {
		t.Error(err)
	}
	if err := other.tunnel.Publish(ctx, "dos", "NO vale", true); !fault.Is(err, fault.KindInvalid) {
		t.Error(err)
	}
	// Dejar de publicar saca también a quien ya estaba dentro.
	r.manage(func(x *relay.Relay) {
		for _, a := range r.accounts() {
			_ = x.SetLimits(ctx, a.ID, relay.Limits{Tunnels: 2, Conns: 5, PerIP: 5, KBps: 1000})
		}
	})
	d := r.client("panas." + domain)
	join(t, d, "Ana")
	other.approve("Ana")
	inside := join(t, d, "Ana")
	if inside.Kicked != "" {
		t.Fatal(inside.Kicked)
	}
	if err := other.tunnel.Publish(ctx, "uno", "panas", false); err != nil {
		t.Fatal(err)
	}
	if _, err := inside.Read(make([]byte, 1)); err == nil {
		t.Error("siguió dentro tras dejar de publicar")
	}
	eventually(t, "dejar de publicar", func() bool {
		motd, err := r.client("panas." + domain).Ping()
		return err == nil && strings.Contains(motd, "no está disponible")
	})
	// Una instancia borrada se deja de anunciar sola.
	eventually(t, "zeta abierto", func() bool { return other.published("dos").Open })
	if err := other.db.DeleteInstance(ctx, "dos"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "retirarla", func() bool {
		motd, err := r.client("zeta." + domain).Ping()
		return err == nil && strings.Contains(motd, "no está disponible")
	})
}

func TestTheNewestSessionWins(t *testing.T) {
	r, h := newHost(t, nil), newHome(t, true)
	h.publish(r, "amigos")
	twin := newHome(t, true) // una copia de la carpeta de datos en otro equipo
	text, err := h.db.Setting(ctx, settingKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := twin.db.SetSetting(ctx, settingKey, text); err != nil {
		t.Fatal(err)
	}
	twin.tunnel = twin.load()
	twin.tunnel.Start()
	eventually(t, "el aviso", func() bool { return strings.Contains(h.tunnel.Status().Error, "misma vinculación") })
}

func TestRelayLimits(t *testing.T) {
	r, h := newHost(t, nil), newHome(t, false)
	if err := h.tunnel.Pair(ctx, r.code(relay.Limits{Tunnels: 1, Conns: 3, PerIP: 2, KBps: 1000})); err != nil {
		t.Fatal(err)
	}
	h.publish(r, "amigos")
	from := func(ip string) mcfake.Dialer {
		d := r.client("amigos." + domain)
		d.From = ip
		return d
	}
	join(t, from("127.0.0.2"), "A1")
	first := join(t, from("127.0.0.2"), "A2")
	if j := join(t, from("127.0.0.2"), "A3"); !strings.Contains(j.Kicked, "no está disponible") {
		t.Errorf("tres desde la misma dirección: %q", j.Kicked)
	}
	join(t, from("127.0.0.3"), "B1")
	if j := join(t, from("127.0.0.4"), "C1"); !strings.Contains(j.Kicked, "no está disponible") {
		t.Errorf("la cuenta pasó de su límite: %q", j.Kicked)
	}
	first.Close()
	eventually(t, "un sitio libre", func() bool { j, err := from("127.0.0.4").Join("C1"); return err == nil && j.Kicked == "" })
	// Un cambio del dueño vale para la sesión abierta.
	id := r.accounts()[0].ID
	r.manage(func(x *relay.Relay) {
		if err := x.SetLimits(ctx, id, relay.Limits{Tunnels: 1, Conns: 50, PerIP: 20, KBps: 1000}); err != nil {
			t.Fatal(err)
		}
	})
	eventually(t, "el nuevo límite", func() bool { j, err := from("127.0.0.2").Join("A9"); return err == nil && j.Kicked == "" })
}

func TestBandwidthIsShared(t *testing.T) {
	r, h := newHost(t, nil), newHome(t, false)
	if err := h.tunnel.Pair(ctx, r.code(relay.Limits{Tunnels: 1, Conns: 5, PerIP: 5, KBps: 256})); err != nil {
		t.Fatal(err)
	}
	h.publish(r, "amigos")
	j := join(t, r.client("amigos."+domain), "Ana")
	// 384 KB de ida y otros tantos de vuelta: salvo los 256 de margen, a 256 KB/s son 2 segundos.
	line := strings.Repeat("x", 1023)
	start := time.Now()
	go func() {
		for range 384 {
			if _, err := fmt.Fprintln(j, line); err != nil {
				return
			}
		}
	}()
	if _, err := io.CopyN(io.Discard, j, 384<<10); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < 1200*time.Millisecond || took > 9*time.Second {
		t.Errorf("tardó %s", took)
	}
}

func TestStatusOfABrokenLink(t *testing.T) {
	h := newHome(t, true)
	for _, text := range []string{"{", `{"relay":"x","domain":"y"}`} {
		if err := h.db.SetSetting(ctx, settingKey, text); err != nil {
			t.Fatal(err)
		}
		if s := h.load(); s.Status().Phase != Off {
			t.Errorf("%q: %+v", text, s.Status())
		}
	}
	if _, ok, err := h.tunnel.Published(ctx, "uno"); ok || err != nil {
		t.Error(ok, err)
	}
	for _, reason := range []string{link.ErrCode, link.ErrToken, link.ErrDisabled, link.ErrVersion, link.ErrReplaced, link.ErrName, link.ErrTaken, link.ErrQuota, "<b>raro</b>"} {
		if text := explain(reason); text == "" || strings.Contains(text, reason) {
			t.Errorf("%s: %q", reason, text)
		}
	}
}
