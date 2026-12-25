package relay

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/yamux"

	"github.com/skulls562/colmena/internal/tunnel/link"
)

var ctx = context.Background()

func create(t *testing.T, edit func(*Config)) (*Relay, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "relay")
	c := Defaults("juegos.ejemplo.com")
	c.Control, c.Game = "127.0.0.1:0", "127.0.0.1:0"
	if edit != nil {
		edit(&c)
	}
	if err := Init(dir, c); err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r, dir
}

func TestInitAndOpen(t *testing.T) {
	r, dir := create(t, nil)
	if err := Init(dir, r.Config); err == nil {
		t.Error("crear encima borraría la clave y todas las cuentas dejarían de reconocer al relay")
	}
	if runtime.GOOS != "windows" {
		for _, f := range []string{keyFile, configFile, certFile} {
			if info, err := os.Stat(filepath.Join(dir, f)); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("%s: %v %v", f, info.Mode(), err)
			}
		}
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	a, _ := link.PinOf(&r.cert)
	b, _ := link.PinOf(&again.cert)
	if a != b || again.Config != r.Config {
		t.Error("al volver a abrir cambió la clave o la configuración")
	}
	if _, err := Open(t.TempDir()); err == nil || !strings.Contains(err.Error(), "init") {
		t.Error(err)
	}
	for name, body := range map[string]string{"roto": "{", "vacío": "{}"} {
		bad := t.TempDir()
		if err := os.WriteFile(filepath.Join(bad, configFile), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(bad); err == nil {
			t.Errorf("%s: debía fallar", name)
		}
	}
	if err := os.Remove(filepath.Join(dir, keyFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Error("sin clave no hay relay")
	}
}

func TestConfigIsChecked(t *testing.T) {
	good := Defaults("juegos.ejemplo.com")
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*Config){
		"dominio":   func(c *Config) { c.Domain = "localhost" },
		"pública":   func(c *Config) { c.Public = "relay" },
		"control":   func(c *Config) { c.Control = "7443" },
		"juego":     func(c *Config) { c.Game = "" },
		"saludo":    func(c *Config) { c.HelloBytes = 1 << 20 },
		"retención": func(c *Config) { c.KeepIPHours = 9999 },
		"cuenta":    func(c *Config) { c.Account.Conns = 0 },
		"ancho":     func(c *Config) { c.Account.KBps = 1 },
	} {
		c := good
		edit(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: debía rechazarse", name)
		}
	}
}

func TestCodes(t *testing.T) {
	r, _ := create(t, nil)
	if _, err := r.NewCode(ctx, "", Limits{}, time.Hour); err == nil {
		t.Error("límites vacíos")
	}
	if _, err := r.NewCode(ctx, "", r.Account, time.Second); err == nil {
		t.Error("dura muy poco")
	}
	text, err := r.NewCode(ctx, "Casa", r.Account, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	p, err := link.ParsePairing(text)
	if err != nil || p.Address != r.Public {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := r.db.redeem(ctx, p.Secret[:], []byte("t1"), time.Now().Add(2*time.Hour)); !errors.Is(err, errCode) {
		t.Errorf("vencido: %v", err)
	}
	if a, err := r.db.redeem(ctx, p.Secret[:], []byte("t1"), time.Now()); err != nil || a.Label != "Casa" || a.Limits != r.Account {
		t.Errorf("%+v %v", a, err)
	}
	if _, err := r.db.redeem(ctx, p.Secret[:], []byte("t2"), time.Now()); !errors.Is(err, errCode) {
		t.Errorf("usado: %v", err)
	}
	if _, err := r.db.signIn(ctx, []byte("t2"), time.Now()); !errors.Is(err, errToken) {
		t.Error(err)
	}
	for _, err := range []error{r.Disable(ctx, "nada", true), r.Remove(ctx, "nada"), r.SetLimits(ctx, "nada", r.Account)} {
		if !errors.Is(err, errNoAccount) {
			t.Error(err)
		}
	}
	if err := r.SetLimits(ctx, "nada", Limits{}); err == nil || errors.Is(err, errNoAccount) {
		t.Error(err)
	}
}

func account(t *testing.T, r *Relay, token string, l Limits) Account {
	t.Helper()
	text, err := r.NewCode(ctx, token, l, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := link.ParsePairing(text)
	a, err := r.db.redeem(ctx, p.Secret[:], []byte(token), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestPlayerAddressesAreForgotten(t *testing.T) {
	r, _ := create(t, nil)
	a := account(t, r, "uno", r.Account)
	now := time.Now()
	visit := func(ago time.Duration) Visit {
		return Visit{Account: a.ID, Name: "amigos", IP: "203.0.113.7", Start: now.Add(-ago), End: now.Add(-ago), In: 1, Out: 2}
	}
	if err := r.db.addVisits(ctx, []Visit{visit(time.Hour), visit(72 * time.Hour), visit(40 * 24 * time.Hour), {Account: "borrada", Start: now, End: now}}); err != nil {
		t.Fatal(err)
	}
	if err := r.db.purge(ctx, r.Config, now); err != nil {
		t.Fatal(err)
	}
	var all, withIP int
	if err := r.db.QueryRow("SELECT count(*), count(ip) FROM visits").Scan(&all, &withIP); err != nil || all != 2 || withIP != 1 {
		t.Errorf("quedaron %d, con dirección %d: %v", all, withIP, err)
	}
}

func TestOldNamesAreReleasedWhenOverTheQuota(t *testing.T) {
	r, _ := create(t, nil)
	l := r.Account
	l.Tunnels = 2
	a, b := account(t, r, "a", l), account(t, r, "b", l)
	now := time.Now()
	for n, names := range [][]string{{"aaa", "bbb"}, {"bbb", "ccc"}} {
		if failed, err := r.db.claim(ctx, a, names, now.Add(time.Duration(n)*time.Second)); err != nil || len(failed) != 0 {
			t.Fatalf("%v %v", failed, err)
		}
	}
	failed, err := r.db.claim(ctx, b, []string{"aaa", "ccc", "ddd"}, now)
	if err != nil || failed["aaa"] != nil || !errors.Is(failed["ccc"], errTaken) || !errors.Is(failed["ddd"], errQuota) {
		t.Errorf("%v %v", failed, err)
	}
}

func TestTally(t *testing.T) {
	c, now := newTally(3, 0, 2, 4), time.Now()
	for n, want := range []bool{true, true, false} {
		if c.enter("a", now) != want {
			t.Errorf("a %d", n)
		}
	}
	if !c.enter("b", now) || c.enter("c", now) {
		t.Error("total")
	}
	c.leave("a")
	if !c.enter("a", now) || c.enter("a", now) {
		t.Error("tras salir una cabe otra")
	}
	c.leave("a")
	if c.enter("a", now) {
		t.Error("pasó de las de un minuto")
	}
	if !c.enter("a", now.Add(time.Minute)) {
		t.Error("pasado el minuto, vuelve a poder")
	}
}

// TestTallyKeepsRoomForKnownAddresses: los desconocidos no pueden llenarlo todo, y ser conocido no
// salta los topes por dirección ni por minuto.
func TestTallyKeepsRoomForKnownAddresses(t *testing.T) {
	c, now := newTally(5, 2, 2, 3), time.Now()
	for n, want := range []bool{true, true, true, false} {
		if ip := string(rune('a' + n)); c.enter(ip, now) != want {
			t.Errorf("desconocido %d", n)
		}
	}
	if !c.enterKnown("amigo") || !c.enterKnown("amigo") {
		t.Error("los conocidos tienen sitio reservado")
	}
	if c.enterKnown("otro") {
		t.Error("pasó del total")
	}
	c.leave("a")
	c.leave("b")
	if c.enterKnown("amigo") {
		t.Error("pasó de las de una dirección")
	}
	c.leave("amigo")
	for range 4 {
		c.enter("amigo", now) // las del minuto se gastan aquí, quepan o no
	}
	c.leave("amigo")
	if c.enterKnown("amigo") {
		t.Error("pasó de las de un minuto")
	}
}

// TestKnownPlayers: conocida es la dirección que ya jugó un rato en esa cuenta, y solo mientras se
// guarde. Con el registro lleno se busca por índice: se mira justo cuando hay un ataque.
func TestKnownPlayers(t *testing.T) {
	r, _ := create(t, nil)
	a, b := account(t, r, "a", r.Account), account(t, r, "b", r.Account)
	now := time.Now()
	visit := func(ip string, ago, lasted time.Duration) Visit {
		return Visit{Account: a.ID, Name: "amigos", IP: ip, Start: now.Add(-ago - lasted), End: now.Add(-ago)}
	}
	if err := r.db.addVisits(ctx, []Visit{visit("203.0.113.7", time.Hour, time.Hour), visit("203.0.113.8", time.Hour, 5*time.Second), visit("203.0.113.9", 72*time.Hour, time.Hour), visit("", time.Hour, time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := r.db.purge(ctx, r.Config, now); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		account, ip string
		want        bool
	}{{a.ID, "203.0.113.7", true}, {a.ID, "203.0.113.8", false}, {a.ID, "203.0.113.9", false}, {a.ID, "", false}, {b.ID, "203.0.113.7", false}} {
		if got, err := r.db.regular(ctx, c.account, c.ip); err != nil || got != c.want {
			t.Errorf("%+v: %v %v", c, got, err)
		}
	}
	var id, parent, unused int
	var plan string
	rows, err := r.db.Query("EXPLAIN QUERY PLAN "+regularQuery, a.ID, "203.0.113.7")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() { // vale el último paso, el que recorre la tabla
		if err := rows.Scan(&id, &parent, &unused, &plan); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(plan, "visits_regular") {
		t.Errorf("no usa su índice: %s", plan)
	}
}

func TestReservedShare(t *testing.T) {
	remembers, forgets := Defaults("juegos.ejemplo.com"), Defaults("juegos.ejemplo.com")
	forgets.KeepIPHours = 0
	for _, c := range []struct {
		config      Config
		conns, want int
	}{{remembers, 40, 12}, {remembers, 1, 0}, {forgets, 40, 0}} {
		if got := c.config.reserved(c.conns); got != c.want {
			t.Errorf("%d de %d, se guardan %d horas: %d", got, c.conns, c.config.KeepIPHours, c.want)
		}
	}
}

func TestRoute(t *testing.T) {
	s := &server{Relay: &Relay{Config: Defaults("juegos.ejemplo.com")}}
	for host, want := range map[string]string{
		"amigos.juegos.ejemplo.com": "amigos", "AMIGOS.juegos.ejemplo.com.": "amigos", "codigo.amigos.juegos.ejemplo.com": "amigos",
		"juegos.ejemplo.com": "", ".juegos.ejemplo.com": "", "amigosjuegos.ejemplo.com": "", "amigos.juegos.ejemplo.com.otro.com": "", "www.juegos.ejemplo.com": "", "": "",
	} {
		if got, ok := s.route(host); ok != (want != "") || (ok && got != want) {
			t.Errorf("%q = %q %v", host, got, ok)
		}
	}
}

// serve pone en marcha un relay y devuelve su canal de control.
func serve(t *testing.T, r *Relay) (control string) {
	t.Helper()
	c, cancel := context.WithCancel(ctx)
	ready, done := make(chan string, 1), make(chan error, 1)
	go func() {
		done <- r.Serve(c, Options{Log: slog.New(slog.DiscardHandler), Ready: func(control, _ net.Addr) { ready <- control.String() }})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(20 * time.Second):
			t.Error("el relay no se cierra")
		}
	})
	return <-ready
}

func dial(t *testing.T, r *Relay, address string) *tls.Conn {
	t.Helper()
	pin, err := link.PinOf(&r.cert)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := tls.Dial("tcp", address, link.ClientTLS(pin))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	return conn
}

func TestHostileControlClients(t *testing.T) {
	r, _ := create(t, nil)
	address := serve(t, r)
	for name, x := range map[string]struct {
		hello any
		want  string
	}{
		"versión":            {link.Hello{Version: 99, Token: "x"}, link.ErrVersion},
		"credencial corta":   {link.Hello{Version: 1, Token: "x"}, link.ErrToken},
		"credencial ajena":   {link.Hello{Version: 1, Token: base64.RawURLEncoding.EncodeToString(make([]byte, link.TokenSize))}, link.ErrToken},
		"código inventado":   {link.Hello{Version: 1, Code: base64.RawURLEncoding.EncodeToString(make([]byte, link.CodeSize))}, link.ErrCode},
		"código mal escrito": {link.Hello{Version: 1, Code: "!!"}, link.ErrCode},
	} {
		conn := dial(t, r, address)
		if err := link.Write(conn, x.hello); err != nil {
			t.Fatal(err)
		}
		var w link.Welcome
		if err := link.Read(conn, &w, link.MaxHello); err != nil || w.Error != x.want || w.Token != "" || w.Domain != "" {
			t.Errorf("%s: %+v %v", name, w, err)
		}
	}
	conn := dial(t, r, address)
	_ = link.Write(conn, map[string]string{"token": strings.Repeat("x", 5000)})
	if n, err := conn.Read(make([]byte, 1)); n != 0 || err == nil {
		t.Error("un saludo enorme no se contesta")
	}
}

func TestControlAttemptsAreLimited(t *testing.T) {
	r, _ := create(t, nil)
	address := serve(t, r)
	answered := 0
	for range perMinuteControl + 5 {
		c, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		pin, _ := link.PinOf(&r.cert)
		conn := tls.Client(c, link.ClientTLS(pin))
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		if conn.Handshake() == nil {
			answered++
		}
		conn.Close()
	}
	if answered != perMinuteControl {
		t.Errorf("atendió %d", answered)
	}
}

// TestSlowGreetingsDoNotKeepColmenaOut: quien ocupa los turnos presentándose despacio no deja fuera
// a una Colmena que ya entró desde su casa.
func TestSlowGreetingsDoNotKeepColmenaOut(t *testing.T) {
	r, _ := create(t, nil)
	s := &server{Relay: r, greeting: newTally(maxGreeting, reservedGreeting, maxGreetingPerIP, perMinuteControl), homes: map[string]string{}}
	now := time.Now()
	for n := range maxGreeting {
		s.admit(s.greeting, "198.51.100."+strconv.Itoa(n), now, s.isHome)
	}
	if s.admit(s.greeting, "203.0.113.7", now, s.isHome) {
		t.Error("una dirección nueva no cabe")
	}
	s.homes["cuenta"] = "203.0.113.7"
	if !s.admit(s.greeting, "203.0.113.7", now, s.isHome) {
		t.Error("la de una Colmena que ya entró sí cabe")
	}
	if s.admit(s.greeting, "203.0.113.8", now, s.isHome) || s.admit(s.greeting, "203.0.113.8", now, nil) {
		t.Error("las demás siguen fuera")
	}
}

func TestSessionThatOpensItsOwnStreamsIsCut(t *testing.T) {
	r, _ := create(t, nil)
	token := strings.Repeat("k", link.TokenSize)
	account(t, r, token, r.Account)
	conn := dial(t, r, serve(t, r))
	if err := link.Write(conn, link.Hello{Version: 1, Token: base64.RawURLEncoding.EncodeToString([]byte(token))}); err != nil {
		t.Fatal(err)
	}
	var w link.Welcome
	if err := link.Read(conn, &w, link.MaxHello); err != nil || w.Error != "" {
		t.Fatal(w, err)
	}
	_ = conn.SetDeadline(time.Time{})
	mux, err := yamux.Client(conn, link.MuxConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer mux.Close()
	control, err := mux.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	if err := link.Write(control, link.Announce{Names: []string{"amigos", "amigos", "NO", "www"}}); err != nil {
		t.Fatal(err)
	}
	var reply link.Reply
	if err := link.Read(control, &reply, link.MaxMessage); err != nil || len(reply.Results) != 3 {
		data, _ := json.Marshal(reply)
		t.Errorf("%s %v", data, err)
	}
	for range maxStrays {
		if s, err := mux.OpenStream(); err == nil {
			_, _ = io.ReadAll(s)
		}
	}
	select {
	case <-mux.CloseChan():
	case <-time.After(10 * time.Second):
		t.Error("siguió conectada")
	}
}

func TestServeNeedsItsPorts(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, edit := range []func(*Config){func(c *Config) { c.Control = l.Addr().String() }, func(c *Config) { c.Game = l.Addr().String() }} {
		r, _ := create(t, edit)
		if err := r.Serve(ctx, Options{Log: slog.New(slog.DiscardHandler)}); err == nil {
			t.Error("el puerto estaba ocupado")
		}
	}
}
