package gate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pires/go-proxyproto"

	"github.com/skulls562/colmena/internal/gate/mcfake"
	"github.com/skulls562/colmena/internal/gate/mcwire"
	"github.com/skulls562/colmena/internal/store"
)

var ctx = context.Background()

const (
	inst  = "uno"
	local = "127.0.0.1"
)

type rig struct {
	t       *testing.T
	s       *Service
	db      *store.Store
	server  *mcfake.Server
	door    Door
	release func()
	events  chan Event
	client  mcfake.Dialer
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", local+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func build(t *testing.T, gated bool, edit func(*Options)) *rig {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveInstance(ctx, store.InstanceRecord{ID: inst, Config: []byte("{}"), CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	o := Options{Store: db, Log: slog.New(slog.DiscardHandler), ListenHost: local, Timeout: time.Second, MinSession: 20 * time.Millisecond, Sweep: 50 * time.Millisecond}
	if edit != nil {
		edit(&o)
	}
	r := &rig{t: t, s: New(o), db: db, server: mcfake.Serve(t, "Mundo real"), events: make(chan Event, 100)}
	r.s.Notify(func(e Event) { r.events <- e })
	r.door = Door{Instance: inst, Gated: gated, Public: freePort(t), Backend: r.server.Port, Host: local}
	r.client = mcfake.Dialer{Address: net.JoinHostPort(local, strconv.Itoa(r.door.Public)), Host: "mc.example"}
	if r.release, err = r.s.Open(r.door); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		r.release()
		down, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		r.s.Shutdown(down)
		if down.Err() != nil {
			t.Error("quedaron conexiones colgadas")
		}
		db.Close()
	})
	return r
}

func (r *rig) join(name string) *mcfake.Joined {
	r.t.Helper()
	j, err := r.client.Join(name)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { j.Close() })
	return j
}

func (r *rig) requests() []Request {
	r.t.Helper()
	list, err := r.s.Requests(ctx, inst)
	if err != nil {
		r.t.Fatal(err)
	}
	return list
}

// approve deja pasar a un nombre desde una dirección como lo haría una persona.
func (r *rig) approve(name, ip string) {
	r.t.Helper()
	now := time.Now()
	if _, err := r.db.AddAccessRequest(ctx, inst, store.AccessRequest{ID: name + ip, Name: name, IP: ip, Via: Direct, FirstAt: now, LastAt: now}, store.AccessLimits{Pending: 30, PerIP: 30}); err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.s.Approve(ctx, inst, name+ip, "admin"); err != nil {
		r.t.Fatal(err)
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no pasó: " + what)
		}
	}
}

func TestStrangerIsTurnedAwayAndAsks(t *testing.T) {
	r := build(t, true, nil)
	if j := r.join("Amigo_1"); j.Kicked != byeStranger {
		t.Errorf("%q", j.Kicked)
	}
	eventually(t, "la solicitud", func() bool { return len(r.requests()) == 1 })
	got := r.requests()[0]
	if got.Name != "Amigo_1" || got.IP != local || got.Via != Direct || got.NameKnown || got.Invited || got.Attempts != 1 {
		t.Errorf("%+v", got)
	}
	select {
	case e := <-r.events:
		if e != (Event{Instance: inst, Request: got.ID, Name: "Amigo_1", Pending: 1}) {
			t.Errorf("%+v", e)
		}
	case <-time.After(5 * time.Second):
		t.Error("no avisó")
	}
	r.join("Amigo_1")
	if len(r.server.Logins()) != 0 || len(r.requests()) != 1 {
		t.Error("un extraño llegó al servidor o un reintento se duplicó")
	}
	// Aprobado, entra al volver a intentarlo.
	if _, err := r.s.Approve(ctx, inst, got.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	if j := r.join("Amigo_1"); j.Kicked != "" {
		t.Errorf("%q", j.Kicked)
	}
	if len(r.events) != 0 {
		t.Error("un reintento no avisa otra vez")
	}
}

func TestApprovedReachesTheServerWithTheSameBytes(t *testing.T) {
	r := build(t, true, nil)
	r.approve("Amigo_1", local)
	j := r.join("Amigo_1")
	if got, err := j.Say("hola a todos"); err != nil || got != "hola a todos" {
		t.Errorf("%q %v", got, err)
	}
	logins := r.server.Logins()
	if len(logins) != 1 || logins[0].Name != "Amigo_1" || logins[0].Host != "mc.example" {
		t.Fatalf("%+v", logins)
	}
	want := string(mcfake.Hello("mc.example", mcwire.Login)[1:]) + string(mcfake.LoginStart("Amigo_1")[1:])
	if string(logins[0].Raw) != want {
		t.Errorf("% x\nquería % x", logins[0].Raw, want)
	}
	if got, err := j.Say("echame"); err != nil || got != "ADIOS" {
		t.Errorf("se perdió la despedida del servidor: %q %v", got, err)
	}
	if _, err := j.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Errorf("la conexión debía cerrarse limpia: %v", err)
	}
}

func TestSmuggledIdentityNeverArrives(t *testing.T) {
	r := build(t, true, nil)
	r.approve("Amigo", local)
	r.client.Host = "mc.example\x00FML3\x0010.0.0.1\x00b255104a70e83b19914b46689a90df6a"
	r.join("Amigo")
	if l := r.server.Logins(); len(l) != 1 || l[0].Host != "mc.example" || l[0].Loader != "FML3" || strings.Contains(string(l[0].Raw), "b255104a") {
		t.Errorf("%+v", l)
	}
}

// TestAnswerTellsNothing comprueba que un extraño recibe lo mismo exista o no el nombre.
func TestAnswerTellsNothing(t *testing.T) {
	r := build(t, true, nil)
	r.approve("Admin", "203.0.113.9")
	r.approve("Malo", "203.0.113.9")
	r.join("Malo")
	eventually(t, "la solicitud", func() bool { return len(r.requests()) == 1 })
	if _, err := r.s.Reject(ctx, inst, r.requests()[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Admin", "Malo", "Nadie", "admin"} {
		if j := r.join(name); j.Kicked != byeStranger {
			t.Errorf("%s: %q", name, j.Kicked)
		}
	}
	eventually(t, "las solicitudes", func() bool { return len(r.requests()) == 3 })
	for _, q := range r.requests() {
		if q.NameKnown != strings.EqualFold(q.Name, "Admin") {
			t.Errorf("%+v", q)
		}
	}
}

func TestStatusForStrangersAndFriends(t *testing.T) {
	r := build(t, true, nil)
	if motd, err := r.client.Ping(); err != nil || motd != motdPrivate {
		t.Errorf("%q %v", motd, err)
	}
	r.approve("Amigo", local)
	if motd, err := r.client.Ping(); err != nil || motd != "Mundo real" {
		t.Errorf("%q %v", motd, err)
	}
	r.server.Close()
	if motd, err := r.client.Ping(); err != nil || motd != motdWait {
		t.Errorf("%q %v", motd, err)
	}
	if j := r.join("Amigo"); j.Kicked != motdWait {
		t.Errorf("%q", j.Kicked)
	}
}

func TestGarbageIsDroppedWithoutAnAnswer(t *testing.T) {
	r := build(t, true, nil)
	r.approve("Amigo", local)
	proxied := proxyproto.HeaderProxyFromAddrs(2, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 2})
	forged, err := proxied.Format()
	if err != nil {
		t.Fatal(err)
	}
	login := string(mcfake.Hello("x", mcwire.Login))
	for name, payload := range map[string]string{
		"ping antiguo":       "\xfe\x01",
		"web":                "GET / HTTP/1.1\r\n\r\n",
		"nombre con espacio": login + string(mcfake.LoginStart("bad name!")),
		"nombre largo":       login + string(mcfake.LoginStart(strings.Repeat("x", 40))),
		"intención rara":     string(mcfake.Hello("x", 7)),
		"paquete enorme":     "\xff\xff\x7f",
		// El puerto público no cree a quien dice venir de otra dirección.
		"cabecera PROXY v2": string(forged) + login + string(mcfake.LoginStart("Amigo")),
		"cabecera PROXY v1": "PROXY TCP4 127.0.0.1 127.0.0.1 1 2\r\n" + login + string(mcfake.LoginStart("Amigo")),
	} {
		c, err := r.client.Dial()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(c, payload)
		if n, err := c.Read(make([]byte, 10)); n != 0 || err == nil {
			t.Errorf("%s: contestó %d bytes", name, n)
		}
		c.Close()
	}
	if len(r.server.Logins()) != 0 || len(r.requests()) != 0 {
		t.Error("la basura dejó rastro")
	}
}

func TestSilentConnectionsTimeOut(t *testing.T) {
	r := build(t, true, func(o *Options) { o.Timeout = 50 * time.Millisecond })
	c, err := r.client.Dial()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Now()
	if _, err := c.Read(make([]byte, 1)); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("siguió abierta %s: %v", time.Since(start), err)
	}
}

func TestLimits(t *testing.T) {
	r := build(t, true, func(o *Options) { o.Timeout = 20 * time.Second })
	d := r.s.door(inst)
	open := func(from string) bool {
		a, b := net.Pipe()
		t.Cleanup(func() { a.Close(); b.Close() })
		before := d.count()
		done := make(chan struct{})
		go func() { r.s.Serve(b, inst, netip.MustParseAddr(from)); close(done) }()
		for {
			select {
			case <-done:
				return false
			case <-time.After(time.Millisecond):
				if d.count() > before {
					return true
				}
			}
		}
	}
	for n := range maxPerIP {
		if !open("198.51.100.1") {
			t.Fatalf("la conexión %d debía caber", n)
		}
	}
	if open("198.51.100.1") {
		t.Error("una dirección pasó de su límite")
	}
	total := maxPerIP
	for n := 0; total < maxTotal-reserved; n++ {
		if !open(fmt.Sprintf("10.0.%d.%d", n/200, n%200+1)) {
			t.Fatalf("la %d debía caber", total)
		}
		total++
	}
	if open("192.0.2.1") {
		t.Error("los desconocidos ocupan los cupos reservados")
	}
	r.approve("Amigo", "192.0.2.1")
	if !open("192.0.2.1") {
		t.Error("un conocido debía caber en los cupos reservados")
	}
	// Con IPv6, cambiar de número dentro de la misma red no da más cupos.
	r.approve("Otro", "2001:db8:1:2::/64")
	for n := range maxPerIP {
		if !open(fmt.Sprintf("2001:db8:1:2::%x", n+1)) {
			t.Fatalf("la conexión IPv6 %d debía caber", n)
		}
	}
	if open("2001:db8:1:2:ffff::1") {
		t.Error("una red IPv6 pasó de su límite")
	}
}

func (d *door) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.total
}

func TestRevokedPlayerIsKicked(t *testing.T) {
	r := build(t, true, func(o *Options) { o.Sweep = time.Hour })
	r.approve("Amigo", local)
	r.approve("Otro", local)
	j, stays := r.join("Amigo"), r.join("Otro")
	if list, err := r.s.Allowed(ctx, inst); err != nil || len(list) != 2 || !list[0].Online || list[0].By != "admin" || r.s.Inside(inst) != 2 {
		t.Errorf("%+v %v", list, err)
	}
	if err := r.s.Revoke(ctx, inst, "Amigo"); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Read(make([]byte, 1)); err == nil {
		t.Error("siguió dentro")
	}
	if got, err := stays.Say("sigo"); err != nil || got != "sigo" {
		t.Errorf("echó a quien no debía: %v", err)
	}
	if j := r.join("Amigo"); j.Kicked == "" {
		t.Error("volvió a entrar")
	}
}

func TestSweepNoticesOutsideChanges(t *testing.T) {
	r := build(t, true, nil)
	r.approve("Amigo", local)
	j := r.join("Amigo")
	if err := r.db.RevokeAccess(ctx, inst, "Amigo"); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Read(make([]byte, 1)); err == nil {
		t.Error("siguió dentro")
	}
}

// TestOneFlooderDoesNotSilenceOthers cubre a quien pide entrada sin parar desde una dirección: las
// solicitudes y las invitaciones de los demás se tienen que guardar igual.
func TestOneFlooderDoesNotSilenceOthers(t *testing.T) {
	r := build(t, true, nil)
	d := r.s.door(inst)
	for n := range 500 {
		d.ask(fmt.Sprintf("spam%d", n), "198.51.100.66", Direct, "")
	}
	for n := range 10 {
		d.ask(fmt.Sprintf("Amigo%d", n), fmt.Sprintf("203.0.113.%d", n), Direct, "")
	}
	friends := 0
	for _, q := range r.requests() {
		if strings.HasPrefix(q.Name, "Amigo") {
			friends++
		}
	}
	if friends != 10 {
		t.Errorf("se guardaron %d de 10", friends)
	}
	// Ni una avalancha desde muchas direcciones gasta el carril de las invitaciones.
	for n := range 500 {
		d.ask("spam", fmt.Sprintf("10.1.%d.%d", n/200, n%200), Direct, "")
	}
	code, _, err := r.s.Invite(ctx, inst, "Ana", "admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	d.ask("Ana", "192.0.2.9", Direct, code+".x")
	if !slices.ContainsFunc(r.requests(), func(q Request) bool { return q.Name == "Ana" && q.Invited }) {
		t.Error("la invitación se perdió")
	}
}

func TestSessions(t *testing.T) {
	r := build(t, true, func(o *Options) { o.MinSession = 100 * time.Millisecond })
	r.approve("Amigo", local)
	r.join("Amigo").Close() // demasiado corta
	j := r.join("Amigo")
	sessions := func() []Session {
		list, err := r.s.Sessions(ctx, inst, 10)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	eventually(t, "la visita", func() bool { return len(sessions()) == 1 && sessions()[0].Online })
	j.Close()
	eventually(t, "el final", func() bool { return sessions()[0].EndedAt != nil })
	if got := sessions(); len(got) != 1 || got[0].Online || got[0].Name != "Amigo" || got[0].EndedAt.Sub(got[0].StartedAt) < 100*time.Millisecond {
		t.Errorf("%+v", got)
	}
}

func TestInvitesOnlyVouch(t *testing.T) {
	r := build(t, true, nil)
	code, v, err := r.s.Invite(ctx, inst, "  Para Ana ", "admin", DefaultInvite)
	if err != nil || len(code) != codeLength || v.Label != "Para Ana" {
		t.Fatalf("%q %+v %v", code, v, err)
	}
	r.client.Host = strings.ToUpper(code) + ".amigos.ejemplo.com"
	if j := r.join("Ana"); j.Kicked != byeStranger {
		t.Errorf("la invitación no aprueba sola: %q", j.Kicked)
	}
	eventually(t, "la solicitud", func() bool { return len(r.requests()) == 1 })
	if q := r.requests()[0]; !q.Invited || q.Invite != "Para Ana" {
		t.Errorf("%+v", q)
	}
	if e := <-r.events; !e.Invited {
		t.Errorf("%+v", e)
	}
	r.join("Aprovechado")
	eventually(t, "la segunda", func() bool { return len(r.requests()) == 2 })
	if q := r.requests()[0]; q.Invited {
		t.Errorf("el código sirvió dos veces: %+v", q)
	}
	if list, _ := r.s.Invites(ctx, inst); len(list) != 0 {
		t.Errorf("%+v", list)
	}
	for _, bad := range []struct {
		label string
		lasts time.Duration
	}{{"a\nb", time.Hour}, {strings.Repeat("x", 41), time.Hour}, {"x", time.Minute}, {"x", 1000 * time.Hour}} {
		if _, _, err := r.s.Invite(ctx, inst, bad.label, "admin", bad.lasts); err == nil {
			t.Errorf("%+v debía rechazarse", bad)
		}
	}
	for range maxInvites {
		if _, _, err := r.s.Invite(ctx, inst, "", "admin", time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := r.s.Invite(ctx, inst, "", "admin", time.Hour); err == nil {
		t.Error("sin tope de invitaciones")
	}
}

func TestDeniedCanBeForgiven(t *testing.T) {
	r := build(t, true, nil)
	r.join("Error")
	eventually(t, "la solicitud", func() bool { return len(r.requests()) == 1 })
	if _, err := r.s.Reject(ctx, inst, r.requests()[0].ID); err != nil {
		t.Fatal(err)
	}
	code, _, err := r.s.Invite(ctx, inst, "", "admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r.client.Host = code + ".x"
	r.join("Error")
	if denied, err := r.s.Denied(ctx, inst); err != nil || len(denied) != 1 || len(r.requests()) != 0 {
		t.Errorf("%+v %v", denied, err)
	}
	if err := r.s.Forgive(ctx, inst, "Error"); err != nil {
		t.Fatal(err)
	}
	r.join("Error")
	eventually(t, "la solicitud con el código intacto", func() bool { l := r.requests(); return len(l) == 1 && l[0].Invited })
	for _, err := range []error{r.s.Forgive(ctx, inst, "Nadie"), r.s.Revoke(ctx, inst, "Nadie")} {
		if !errors.Is(err, errNoPlayer) {
			t.Error(err)
		}
	}
	_, errA := r.s.Approve(ctx, inst, "nada", "admin")
	_, errR := r.s.Reject(ctx, inst, "nada")
	if !errors.Is(errA, errNoRequest) || !errors.Is(errR, errNoRequest) {
		t.Error(errA, errR)
	}
}

func TestReleaseFreesThePortAndCutsPlayers(t *testing.T) {
	r := build(t, true, nil)
	if _, err := r.s.Open(r.door); err == nil {
		t.Error("dos porterías en el mismo puerto")
	}
	other := r.door
	other.Public = freePort(t)
	if _, err := r.s.Open(other); err == nil {
		t.Error("dos porterías de la misma instancia")
	}
	r.approve("Amigo", local)
	j := r.join("Amigo")
	r.release()
	l, err := net.Listen("tcp", r.client.Address)
	if err != nil {
		t.Fatalf("el puerto sigue ocupado: %v", err)
	}
	l.Close()
	if _, err := j.Read(make([]byte, 1)); err == nil {
		t.Error("siguió dentro")
	}
	r.release = func() {}
}

func tunnelPipe(t *testing.T, r *rig, from string) net.Conn {
	t.Helper()
	l, err := net.Listen("tcp", local+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	far, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	go r.s.Serve(far, inst, netip.MustParseAddr(from))
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	return c
}

func TestTunnelUsesTheRealAddress(t *testing.T) {
	r := build(t, true, nil)
	r.approve("Amigo", local) // desde casa, no desde donde llega ahora
	c := tunnelPipe(t, r, "::ffff:203.0.113.7")
	_, _ = c.Write(append(mcfake.Hello("x", mcwire.Login), mcfake.LoginStart("Amigo")...))
	if out, err := io.ReadAll(c); err != nil || !strings.Contains(string(out), "solicitud") {
		t.Errorf("%q %v", out, err)
	}
	eventually(t, "la solicitud", func() bool { return len(r.requests()) == 1 })
	if q := r.requests()[0]; q.IP != "203.0.113.7" || q.Via != Tunnel || !q.NameKnown {
		t.Errorf("%+v", q)
	}
}

// TestRealAddressReachesTheServer: el servidor ve a cada uno desde su dirección entera, por la portería y por
// el túnel, y el resto de los bytes no cambia.
func TestRealAddressReachesTheServer(t *testing.T) {
	r := build(t, true, nil)
	r.release()
	r.server = mcfake.ServeProxied(t, 0, "Mundo real")
	r.door.Backend, r.door.RealIP = r.server.Port, true
	var err error
	if r.release, err = r.s.Open(r.door); err != nil {
		t.Fatal(err)
	}
	r.approve("Amigo", local)
	if motd, err := r.client.Ping(); err != nil || motd != "Mundo real" {
		t.Errorf("%q %v", motd, err)
	}
	j := r.join("Amigo")
	if got, err := j.Say("hola"); err != nil || got != "hola" {
		t.Errorf("%q %v", got, err)
	}
	last := func() mcfake.Login { l := r.server.Logins(); return l[len(l)-1] }
	if from := last().From; from != j.LocalAddr().String() {
		t.Errorf("directo: %s, quería %s", from, j.LocalAddr())
	}
	want := string(mcfake.Hello("mc.example", mcwire.Login)[1:]) + string(mcfake.LoginStart("Amigo")[1:])
	if string(last().Raw) != want {
		t.Errorf("% x\nquería % x", last().Raw, want)
	}
	// En IPv6 se aprueba la red de la casa, pero el juego ve la dirección entera.
	r.approve("Lejos", "2001:db8:1:2::/64")
	r.approve("Lejos", "203.0.113.7")
	for from, want := range map[string]string{"::ffff:203.0.113.7": "203.0.113.7:0", "2001:db8:1:2:a:b:c:d": "[2001:db8:1:2:a:b:c:d]:0"} {
		c := tunnelPipe(t, r, from)
		_, _ = c.Write(append(mcfake.Hello("x", mcwire.Login), mcfake.LoginStart("Lejos")...))
		buf := make([]byte, 16)
		if n, err := c.Read(buf); err != nil || string(buf[:n]) != "HOLA Lejos\n" {
			t.Errorf("%s: %q %v", from, buf[:n], err)
		}
		if got := last().From; got != want {
			t.Errorf("túnel desde %s: %s", from, got)
		}
	}
	// Una cabecera inventada por quien llama sigue sin valer nada en el puerto público.
	forged, err := mcwire.ProxyHeader(netip.MustParseAddrPort("203.0.113.7:1"), 1)
	if err != nil {
		t.Fatal(err)
	}
	before := len(r.server.Logins())
	c, err := r.client.Dial()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write(append(append(forged, mcfake.Hello("x", mcwire.Login)...), mcfake.LoginStart("Lejos")...))
	if n, err := c.Read(make([]byte, 10)); n != 0 || err == nil || len(r.server.Logins()) != before {
		t.Error("el puerto público creyó una cabecera ajena")
	}
}

func TestOpenServerThroughTheTunnel(t *testing.T) {
	r := build(t, false, nil)
	if c, err := net.DialTimeout("tcp", r.client.Address, time.Second); err == nil {
		c.Close()
		t.Error("sin portería no debe abrir el puerto público: es del juego")
	}
	c := tunnelPipe(t, r, "203.0.113.7")
	_, _ = c.Write(append(mcfake.Hello("x", mcwire.Login), mcfake.LoginStart("Cualquiera")...))
	buf := make([]byte, 16)
	if n, err := c.Read(buf); err != nil || string(buf[:n]) != "HOLA Cualquiera\n" {
		t.Errorf("%q %v", buf[:n], err)
	}
}

// TestChosenAddressIsRespected cubre un servidor que ya estaba limitado a una dirección: la portería
// no lo abre a las demás redes. La dirección por defecto de esta prueba no es de este equipo.
func TestChosenAddressIsRespected(t *testing.T) {
	r := build(t, true, func(o *Options) { o.ListenHost = "203.0.113.1" })
	if motd, err := r.client.Ping(); err != nil || motd != motdPrivate {
		t.Errorf("%q %v", motd, err)
	}
	other := Door{Instance: "dos", Gated: true, Public: freePort(t), Backend: 1}
	if _, err := r.s.Open(other); err == nil {
		t.Error("sin dirección elegida vale la de por defecto")
	}
}

func TestAsleepServerAnswers(t *testing.T) {
	r := build(t, true, nil)
	r.release()
	r.release = func() {}
	c := tunnelPipe(t, r, "203.0.113.7")
	_, _ = c.Write(append(mcfake.Hello("x", mcwire.Status), 1, 0))
	buf := make([]byte, 512)
	if n, err := c.Read(buf); err != nil || !strings.Contains(string(buf[:n]), "apagado") {
		t.Errorf("%q %v", buf[:n], err)
	}
	c = tunnelPipe(t, r, "203.0.113.7")
	_, _ = c.Write(append(mcfake.Hello("x", mcwire.Login), mcfake.LoginStart("Ana")...))
	if out, err := io.ReadAll(c); err != nil || !strings.Contains(string(out), "apagado") {
		t.Errorf("%q %v", out, err)
	}
	c = tunnelPipe(t, r, "203.0.113.7")
	_, _ = c.Write([]byte("GET / HTTP/1.1\r\n\r\n"))
	if out, _ := io.ReadAll(c); len(out) != 0 {
		t.Errorf("%q", out)
	}
}

// TestManyAtOnce mezcla entradas, aprobaciones y expulsiones para que -race vea los cruces.
func TestManyAtOnce(t *testing.T) {
	r := build(t, true, func(o *Options) { o.Sweep = time.Millisecond })
	var wg sync.WaitGroup
	for n := range 6 {
		wg.Go(func() {
			name := fmt.Sprintf("P%d", n)
			for range 5 {
				j, err := r.client.Join(name)
				if err == nil {
					j.Close()
				}
				if list, err := r.s.Requests(ctx, inst); err == nil {
					for _, q := range list {
						_, _ = r.s.Approve(ctx, inst, q.ID, "admin")
					}
				}
				_, _ = r.s.Allowed(ctx, inst)
				_, _ = r.s.Sessions(ctx, inst, 5)
				if n%2 == 0 {
					_ = r.s.Revoke(ctx, inst, name)
				}
			}
		})
	}
	wg.Wait()
}

type sleepy struct {
	mu    sync.Mutex
	busy  bool
	woken int
}

func (s *sleepy) Listed(name string) bool { return name == "Ana" }
func (s *sleepy) Ready() bool             { s.mu.Lock(); defer s.mu.Unlock(); return !s.busy }
func (s *sleepy) Wake()                   { s.mu.Lock(); defer s.mu.Unlock(); s.woken++ }
func (s *sleepy) count() int              { s.mu.Lock(); defer s.mu.Unlock(); return s.woken }

func TestOnlyKnownPlayersWakeASleepingServer(t *testing.T) {
	for _, gated := range []bool{false, true} {
		r := build(t, gated, nil)
		r.release()
		if gated {
			r.approve("Ana", local)
		}
		w := &sleepy{}
		release, err := r.s.Sleep(r.door, w)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)

		if motd, err := r.client.Ping(); err != nil || motd != motdDormant || w.count() != 0 {
			t.Fatalf("un ping no enciende nada: %q %v %d", motd, err, w.count())
		}
		r.join("Desconocido")
		time.Sleep(100 * time.Millisecond)
		if w.count() != 0 {
			t.Fatalf("gated=%v: un desconocido encendió el servidor", gated)
		}
		r.join("Ana")
		eventually(t, "se enciende", func() bool { return w.count() == 1 })
		for range wakeBurst + 2 {
			r.join("Ana")
		}
		time.Sleep(200 * time.Millisecond)
		if w.count() != wakeIPBurst {
			t.Errorf("gated=%v: el límite por IP no frenó: %d (quería %d)", gated, w.count(), wakeIPBurst)
		}
	}
}

func TestUngatedWakeHasNoOracleAndLimitsPerIP(t *testing.T) {
	r := build(t, false, nil)
	r.release()
	w := &sleepy{}
	release, err := r.s.Sleep(r.door, w)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)

	if j := r.join("Desconocido"); j.Kicked != byeDormant || w.count() != 0 {
		t.Fatalf("desconocido: msg=%q woken=%d", j.Kicked, w.count())
	}
	if j := r.join("Ana"); j.Kicked != byeDormant {
		t.Fatalf("conocido reveló diferencia: %q (quería %q)", j.Kicked, byeDormant)
	}
	eventually(t, "primer despertar", func() bool { return w.count() == 1 })

	w.mu.Lock()
	w.busy = true
	w.mu.Unlock()
	if j := r.join("Ana"); j.Kicked != byeDormant {
		t.Fatalf("ocupado reveló diferencia: %q", j.Kicked)
	}
	w.mu.Lock()
	w.busy = false
	w.mu.Unlock()

	for range wakeIPBurst + 2 {
		if j := r.join("Ana"); j.Kicked != byeDormant {
			t.Fatalf("limitado reveló diferencia: %q", j.Kicked)
		}
	}
	time.Sleep(150 * time.Millisecond)
	if w.count() != wakeIPBurst {
		t.Fatalf("una sola IP despertó %d veces; límite=%d", w.count(), wakeIPBurst)
	}

	wakeFrom := func(from, name string) {
		t.Helper()
		c := tunnelPipe(t, r, from)
		_, _ = c.Write(append(mcfake.Hello("x", mcwire.Login), mcfake.LoginStart(name)...))
		out, err := io.ReadAll(c)
		c.Close()
		if err != nil || !strings.Contains(string(out), byeDormant) {
			t.Fatalf("%s (%s): %q %v", from, name, out, err)
		}
	}
	// Otra IP todavía dispone del cupo global restante hasta wakeBurst.
	wakeFrom("203.0.113.7", "Ana")
	eventually(t, "despertar desde otra IP", func() bool { return w.count() == wakeBurst })
	// Una tercera IP queda frenada por el tope global de la instancia.
	wakeFrom("203.0.113.8", "Ana")
	time.Sleep(150 * time.Millisecond)
	if w.count() != wakeBurst {
		t.Errorf("se superó el límite global: %d", w.count())
	}
}
