package hublink

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func pub(key ed25519.PrivateKey) ed25519.PublicKey { return key.Public().(ed25519.PublicKey) }

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &httptest.Server{Listener: ln, Config: &http.Server{Handler: h, ReadHeaderTimeout: time.Second}}
	srv.Start()
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http") + Path
}

type accepted struct {
	key ed25519.PublicKey
	err error
}

// central atiende saludos con key. Con signed, firma como si su dirección fuera esa.
func central(t *testing.T, key ed25519.PrivateKey, signed string, then func(context.Context, *Conn)) (string, chan accepted) {
	t.Helper()
	got := make(chan accepted, 10)
	var address string
	address = serve(t, func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		as := signed
		if as == "" {
			as = address
		}
		c, who, err := Accept(ctx, w, r, as, key)
		got <- accepted{who, err}
		if err != nil {
			return
		}
		defer c.CloseNow()
		if c.Ready(ctx, []string{"1"}) == nil && then != nil {
			then(ctx, c)
		}
	})
	return address, got
}

func soon(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestBothSidesProveTheirKeys(t *testing.T) {
	hub, colmena := newKey(t), newKey(t)
	address, got := central(t, hub, "", nil)
	c, err := Dial(soon(t), address, pub(hub), colmena)
	if err != nil {
		t.Fatal(err)
	}
	defer c.conn.CloseNow()
	if a := <-got; a.err != nil || !a.key.Equal(pub(colmena)) || len(c.People) != 1 {
		t.Errorf("%+v %v", a, c.People)
	}
	// Otra central, aunque diga tener la misma dirección, no engaña a Colmena, que no llega a firmar nada.
	fake, got := central(t, newKey(t), "", nil)
	if _, err := Dial(soon(t), fake, pub(hub), colmena); !errors.Is(err, ErrHub) {
		t.Error(err)
	}
	if a := <-got; a.err == nil {
		t.Error("la falsa dio por buena la conexión")
	}
	// Alguien en medio que reenvía el saludo a la verdadera: la dirección que ella firma no es la marcada.
	relayed, _ := central(t, hub, "wss://verdadera.ts.net"+Path, nil)
	if _, err := Dial(soon(t), relayed, pub(hub), colmena); !errors.Is(err, ErrHub) {
		t.Error(err)
	}
}

// raw saluda a mano para poder mentir.
func raw(t *testing.T, address string) *Conn {
	t.Helper()
	ws, _, err := websocket.Dial(soon(t), address, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return &Conn{ws}
}

func closedWith(t *testing.T, c *Conn) websocket.StatusCode {
	t.Helper()
	for {
		if _, err := c.read(soon(t)); err != nil {
			return websocket.CloseStatus(err)
		}
	}
}

func TestSignaturesOnlyWorkOnceAndHere(t *testing.T) {
	hub, colmena := newKey(t), newKey(t)
	address, _ := central(t, hub, "", nil)
	begin := func() (*Conn, greeting) {
		c := raw(t, address)
		g := greeting{address: address, hub: pub(hub), colmena: pub(colmena), colmenaNonce: make([]byte, nonceSize)}
		if err := c.writeJSON(soon(t), hello{Version, g.colmena, g.colmenaNonce}); err != nil {
			t.Fatal(err)
		}
		data, err := c.read(soon(t))
		if err != nil {
			t.Fatal(err)
		}
		in, err := Decode[challenge](data)
		if err != nil {
			t.Fatal(err)
		}
		g.hubNonce = in.Nonce
		return c, g
	}
	c, g := begin()
	good := ed25519.Sign(colmena, g.signedBy(roleColmena))
	if err := c.writeJSON(soon(t), proof{good}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.read(soon(t)); err != nil {
		t.Fatal("la firma buena no valió: ", err)
	}
	elsewhere := func(g greeting) greeting { g.address = "wss://otra.ts.net" + Path; return g }
	for name, sign := range map[string]func(greeting) []byte{
		"repetida":          func(greeting) []byte { return good },
		"para otra central": func(g greeting) []byte { return ed25519.Sign(colmena, elsewhere(g).signedBy(roleColmena)) },
		"del otro papel":    func(g greeting) []byte { return ed25519.Sign(colmena, g.signedBy(roleHub)) },
		"de otra clave":     func(g greeting) []byte { return ed25519.Sign(newKey(t), g.signedBy(roleColmena)) },
		"vacía":             func(greeting) []byte { return nil },
	} {
		c, g := begin()
		if err := c.writeJSON(soon(t), proof{sign(g)}); err != nil {
			t.Fatal(err)
		}
		if code := closedWith(t, c); code != CloseIdentity {
			t.Errorf("firma %s: %d", name, code)
		}
	}
}

func TestBadGreetings(t *testing.T) {
	address, _ := central(t, newKey(t), "", nil)
	key, nonce := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	mustJSON := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	for text, want := range map[string]websocket.StatusCode{
		`{"v":2,"algo":"nuevo"}`:                    CloseVersion,
		mustJSON(hello{Version, key[:5], nonce}):    CloseProtocol,
		mustJSON(hello{Version, key, nil}):          CloseProtocol,
		`{"v":1,"key":"","nonce":"","extra":1}`:     CloseProtocol,
		mustJSON(hello{Version, key, nonce}) + `{}`: CloseProtocol,
		`no es json`: CloseProtocol,
		`{"v":1,"key":"` + strings.Repeat("A", 5000) + `"}`: websocket.StatusMessageTooBig,
	} {
		c := raw(t, address)
		if err := c.Write(soon(t), []byte(text)); err != nil {
			t.Fatal(err)
		}
		if code := closedWith(t, c); code != want {
			t.Errorf("%.40s: %d, quería %d", text, code, want)
		}
	}
}

func TestDoGetsTheAnswerOrTheCut(t *testing.T) {
	hub := newKey(t)
	address, _ := central(t, hub, "", func(ctx context.Context, c *Conn) {
		for _, why := range []Refusal{"", Expired} {
			f, err := c.Read(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			other, _ := Encode(TypeResult, f.ID+100, Result{Failed}) // de nadie: no molesta
			out, _ := Encode(TypeResult, f.ID, Result{why})
			_, _ = c.Write(ctx, other), c.Write(ctx, out)
		}
		_, _ = c.Read(ctx) // y se corta sin contestar
	})
	c, err := Dial(soon(t), address, pub(hub), newKey(t))
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- c.Run(soon(t), Handler{}) }()
	if err := c.Do(soon(t), TypeUnlink, Person{"1"}); err != nil {
		t.Error(err)
	}
	if err := c.Do(soon(t), TypeUnlink, Person{"1"}); !errors.Is(err, Expired) {
		t.Error(err)
	}
	for range 2 { // la que esperaba al cortarse y la siguiente
		if err := c.Do(soon(t), TypeUnlink, Person{"1"}); err == nil || errors.Is(err, context.DeadlineExceeded) {
			t.Error(err)
		}
	}
	if err := <-ended; err == nil {
		t.Error("Run acabó sin error")
	}
}

func TestAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"wss://Equipo.Red.ts.net/colmena": "wss://equipo.red.ts.net/colmena", " wss://a:8443/colmena ": "wss://a:8443/colmena",
		"ws://127.0.0.1:80/colmena": "ws://127.0.0.1:80/colmena",
		"ws://a.ts.net/colmena":     "", "https://a/colmena": "", "wss://a": "", "wss://a/otra": "", "wss://u:p@a/colmena": "", "wss://a/colmena?x=1": "",
		"wss://a/colmena#x": "", "wss:///colmena": "", "ws://localhost.malo.com/colmena": "", "": "",
	} {
		if got, err := CleanAddress(in); got != want || (err == nil) != (want != "") {
			t.Errorf("%q = %q, %v", in, got, err)
		}
	}
	key := pub(newKey(t))
	if got, err := ParseKey(FormatKey(key)); err != nil || !got.Equal(key) {
		t.Error(err)
	}
	if _, err := ParseKey("corta"); err == nil {
		t.Error("admitió una clave corta")
	}
	if CodeHash("abcde-fghij") != CodeHash(" ABCDEFGHIJ ") || CodeHash("a") == CodeHash("b") {
		t.Error("la huella no ignora lo que debe")
	}
}

func TestEncodeRefusesHugeFrames(t *testing.T) {
	if _, err := Encode(TypeEdit, 1, Answer{Message: Message{Content: strings.Repeat("a", MaxFrame)}}); !errors.Is(err, ErrProtocol) {
		t.Error(err)
	}
}

func TestRunIgnoresMessagesWithoutHandlers(t *testing.T) {
	hub := newKey(t)
	address, _ := central(t, hub, "", func(ctx context.Context, c *Conn) {
		for _, frame := range []struct {
			kind string
			data any
		}{
			{TypeInteraction, Interaction{Ref: "r1", Kind: KindCommand, Person: "1", Name: "estado"}},
			{TypeUnlinked, Person{Person: "1"}},
		} {
			out, err := Encode(frame.kind, 0, frame.data)
			if err != nil {
				t.Error(err)
				return
			}
			if err := c.Write(ctx, out); err != nil {
				t.Error(err)
				return
			}
		}
		f, err := c.Read(ctx)
		if err != nil {
			t.Error(err)
			return
		}
		out, _ := Encode(TypeResult, f.ID, Result{})
		_ = c.Write(ctx, out)
	})
	c, err := Dial(soon(t), address, pub(hub), newKey(t))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Run(soon(t), Handler{}) }()
	if err := c.Do(soon(t), TypeUnlink, Person{"1"}); err != nil {
		t.Fatal(err)
	}
	<-done
}

// El motivo de una negativa acaba en el registro de Colmena: solo puede ser uno de los conocidos.
func TestDoDoesNotRepeatAnInventedRefusal(t *testing.T) {
	hub := newKey(t)
	address, _ := central(t, hub, "", func(ctx context.Context, c *Conn) {
		for _, why := range []Refusal{Refusal(strings.Repeat("x", 60<<10)), Busy} {
			f, err := c.Read(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			out, err := Encode(TypeResult, f.ID, Result{Error: why})
			if err != nil {
				t.Error(err)
				return
			}
			_ = c.Write(ctx, out)
		}
		_, _ = c.Read(ctx)
	})
	c, err := Dial(soon(t), address, pub(hub), newKey(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(soon(t))
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx, Handler{}) }()
	if err := c.Do(soon(t), TypeUnlink, Person{"1"}); !errors.Is(err, Failed) {
		t.Errorf("repitió lo que dijo la central (%d letras)", len(err.Error()))
	}
	if err := c.Do(soon(t), TypeUnlink, Person{"1"}); !errors.Is(err, Busy) {
		t.Error(err)
	}
	cancel()
	<-done
}

// FuzzDecode comprueba que nada de lo que mande un extraño hace fallar la lectura, y que lo leído se puede repetir.
func FuzzDecode(f *testing.F) {
	for _, s := range []string{`{"type":"edit","id":1,"data":{"ref":"a","message":{"content":"x","embeds":null,"components":[{"type":1}]}}}`,
		`{"type":"code","data":{"hash":"00","seconds":-1}}`, `[]`, `null`, `{"type":1}`, `{"data":{"data":{}}}`, "\xff"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		frame, err := Decode[Frame](data)
		if err != nil {
			return
		}
		if a, err := Decode[Answer](frame.Data); err == nil {
			again, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Decode[Answer](again); err != nil {
				t.Fatalf("%s: %v", again, err)
			}
		}
		_, _ = Decode[Code](frame.Data)
		_, _ = Decode[Choices](frame.Data)
		_, _ = Decode[Direct](frame.Data)
		_, _ = Decode[Interaction](frame.Data)
	})
}
