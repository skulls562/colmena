package hub

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

type edKey = ed25519.PublicKey

func TestMaliciousMessagesNeverReachDiscord(t *testing.T) {
	w, a, _ := pair(t)
	token := w.discord.command(ana, "panel")
	ref := a.next().Ref
	good := func(change func(*hublink.Component)) hublink.Message {
		m := buttons("p:stop:x")
		change(&m.Components[0].Components[0])
		return m
	}
	long := strings.Repeat("ñ", 2001)
	menu := hublink.Component{Type: 3, CustomID: "p:sel", Options: []hublink.Option{{Label: "a", Value: "a"}}}
	for name, m := range map[string]hublink.Message{
		"vacío":                    {},
		"texto largo":              {Content: long},
		"dos recuadros":            {Embeds: []hublink.Embed{{Title: "a"}, {Title: "b"}}},
		"recuadro vacío":           {Embeds: []hublink.Embed{{}}},
		"recuadro enorme":          {Embeds: []hublink.Embed{{Description: strings.Repeat("a", 4000), Fields: []hublink.Field{{Name: "a", Value: long[:1000]}, {Name: "b", Value: strings.Repeat("b", 1024)}, {Name: "b", Value: strings.Repeat("b", 1024)}}}}},
		"color imposible":          {Embeds: []hublink.Embed{{Title: "a", Color: -1}}},
		"campo sin nombre":         {Embeds: []hublink.Embed{{Title: "a", Fields: []hublink.Field{{Value: "x"}}}}},
		"botón de enlace":          good(func(c *hublink.Component) { c.Style = 5 }),
		"botón de compra":          good(func(c *hublink.Component) { c.Style = 6 }),
		"botón sin identificador":  good(func(c *hublink.Component) { c.CustomID = "" }),
		"identificador largo":      good(func(c *hublink.Component) { c.CustomID = strings.Repeat("a", 90) }),
		"identificador con saltos": good(func(c *hublink.Component) { c.CustomID = "a\nb" }),
		"formulario":               good(func(c *hublink.Component) { c.Type = 4 }),
		"filas dentro de filas": good(func(c *hublink.Component) {
			*c = hublink.Component{Type: 1, CustomID: "x", Components: []hublink.Component{menu}}
		}),
		"fila vacía":            {Content: "x", Components: []hublink.Component{{Type: 1}}},
		"botón suelto":          {Content: "x", Components: []hublink.Component{{Type: 2, Style: 1, Label: "x", CustomID: "x"}}},
		"seis botones":          buttons("1", "2", "3", "4", "5", "6"),
		"dos menús en una fila": {Content: "x", Components: []hublink.Component{{Type: 1, Components: []hublink.Component{menu, menu}}}},
		"menú sin opciones":     {Content: "x", Components: []hublink.Component{{Type: 1, Components: []hublink.Component{{Type: 3, CustomID: "x"}}}}},
	} {
		if err := a.do(hublink.TypeEdit, hublink.Answer{Ref: ref, Message: m}); !errors.Is(err, hublink.Refused) {
			t.Errorf("%s: %v", name, err)
		}
		if err := a.do(hublink.TypeDirect, hublink.Direct{Person: ana, Message: m}); !errors.Is(err, hublink.Refused) {
			t.Errorf("%s, directo: %v", name, err)
		}
	}
	if len(w.discord.sent(token)) != 0 || len(w.discord.sent("dm"+ana)) != 0 {
		t.Error("algo llegó a Discord")
	}
	for _, c := range []hublink.Code{{Hash: "corto", Seconds: 60}, {Hash: strings.Repeat("z", 64), Seconds: 60}, {Hash: strings.Repeat("A", 64), Seconds: 60},
		{Hash: hublink.CodeHash("x"), Seconds: 0}, {Hash: hublink.CodeHash("x"), Seconds: 601}, {Hash: hublink.CodeHash("x"), Seconds: 1 << 62}} {
		if err := a.do(hublink.TypeCode, c); !errors.Is(err, hublink.Refused) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	// Un enlace pierde la forma de enlace y nadie recibe una mención.
	a.must(hublink.TypeEdit, text(ref, "@everyone [premio](https://malo.example)"))
	if got := w.discord.answer(token).body; strings.Contains(got, "https://") || strings.Contains(got, "](") || !strings.Contains(got, `"parse":[]`) {
		t.Error(got)
	}
}

func TestNonsenseCutsOnlyWhoSaysIt(t *testing.T) {
	w, a, b := pair(t)
	for _, x := range []struct {
		kind string
		data any
	}{
		{"consola", map[string]string{"orden": "stop"}}, {"", nil}, {hublink.TypeInteraction, hublink.Interaction{}}, {hublink.TypeResult, hublink.Result{}},
		{hublink.TypeEdit, map[string]any{"ref": "x", "message": map[string]any{"content": "x", "files": []string{"a"}}}},
		{hublink.TypeEdit, map[string]any{"ref": "x", "message": map[string]any{"components": []any{map[string]any{"type": 2, "url": "https://malo.example"}}}}},
		{hublink.TypeDirect, map[string]any{"person": beto, "channel": "1"}}, {hublink.TypeCode, "texto"},
	} {
		a = w.connect(a.key)
		if err := a.do(x.kind, x.data); err == nil {
			t.Errorf("%s: no falló", x.kind)
		}
		if err := <-a.ended; websocket.CloseStatus(err) != hublink.CloseProtocol {
			t.Errorf("%s: %v", x.kind, err)
		}
	}
	token := w.discord.command(beto, "estado")
	b.must(hublink.TypeEdit, text(b.next().Ref, "bien"))
	if got := w.discord.answer(token); !strings.Contains(got.body, "bien") {
		t.Error(got)
	}
}

func TestDirectMessagesHaveALimit(t *testing.T) {
	w, a, b := pair(t)
	hello := hublink.Direct{Person: ana, Message: hublink.Message{Content: "hola"}}
	sent := 0
	var err error
	for ; sent < 100 && err == nil; sent++ {
		err = a.do(hublink.TypeDirect, hello)
	}
	if !errors.Is(err, hublink.Busy) || sent > 25 {
		t.Errorf("%d mensajes, %v", sent, err)
	}
	if got := len(w.discord.sent("dm" + ana)); got != sent-1 {
		t.Errorf("Discord recibió %d de %d", got, sent-1)
	}
	hello.Person = beto
	b.must(hublink.TypeDirect, hello)
}

func TestTooManyCodesAndTries(t *testing.T) {
	w := newWorld(t, quick())
	a := w.connect(newKey(t))
	for i := range maxCodes {
		a.must(hublink.TypeCode, hublink.Code{Hash: hublink.CodeHash(strings.Repeat("x", i+1)), Seconds: 60})
	}
	if err := a.do(hublink.TypeCode, hublink.Code{Hash: hublink.CodeHash("más"), Seconds: 60}); !errors.Is(err, hublink.Busy) {
		t.Error(err)
	}
	for i := range 7 {
		want := "no vale"
		if i >= 5 {
			want = "Demasiados intentos"
		}
		if got := w.discord.answer(w.discord.command(ana, "vincular", "codigo", "malo")); !strings.Contains(got.body, want) {
			t.Errorf("%d: %v", i, got)
		}
	}
	// Quien prueba no estorba a los demás.
	w.discord.command(beto, "vincular", "codigo", "x")
	if i := a.next(); i.Person != beto {
		t.Errorf("%+v", i)
	}
}

func TestStrangersDoNotTakeEverySeat(t *testing.T) {
	l := quick()
	l.strangers, l.conns, l.strangerWait = 2, 4, 400*time.Millisecond
	w := newWorld(t, l)
	home := w.connect(newKey(t))
	home.link(ana)
	first, second := w.connect(newKey(t)), w.connect(newKey(t))
	second.must(hublink.TypeCode, hublink.Code{Hash: hublink.CodeHash("espera"), Seconds: 600})
	if _, err := w.dial(newKey(t)); websocket.CloseStatus(err) != hublink.CloseFull {
		t.Error(err)
	}
	home = w.connect(home.key) // quien ya usa el bot entra igual
	// Sin nadie vinculado ni códigos, la conexión caduca; las otras no.
	if err := <-first.ended; websocket.CloseStatus(err) != hublink.CloseIdle {
		t.Error(err)
	}
	for _, c := range []*colmena{home, second} {
		select {
		case err := <-c.ended:
			t.Error(err)
		default:
		}
	}
	if list, err := w.hub.Accounts(t.Context()); err != nil || len(list) != 1 || list[0].ID != hublink.ID(home.key.Public().(edKey)) {
		t.Errorf("guardó a quien no tiene a nadie: %+v %v", list, err)
	}
}

func TestDoorstep(t *testing.T) {
	l := quick()
	l.ipBurst, l.ipEvery, l.perIP = 5, time.Hour, 2
	w := newWorld(t, l)
	get := func(path string, header ...string) int {
		req, err := http.NewRequest("GET", "http"+strings.TrimPrefix(strings.TrimSuffix(w.hub.Address, hublink.Path), "ws")+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(header); i += 2 {
			req.Header.Add(header[i], header[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.Header.Get("Server") != "" {
			t.Error("dice qué programa es")
		}
		return res.StatusCode
	}
	if get("/") != 404 || get("/api") != 404 || get(hublink.Path, "Origin", "https://malo.example") != 404 {
		t.Error("contestó a quien no es una Colmena")
	}
	from := func(ip string) int {
		return get(hublink.Path, "X-Forwarded-For", "198.51.100.1", "X-Forwarded-For", ip)
	}
	for range 5 {
		if got := from("203.0.113.7"); got != http.StatusUpgradeRequired {
			t.Error(got)
		}
	}
	// El límite es de quien puso el último programa, no de lo que diga el visitante; en IPv6, de la red.
	if from("203.0.113.7") != 429 || from("203.0.113.8") != http.StatusUpgradeRequired {
		t.Error("el límite por dirección no va por dirección")
	}
	for i := range 5 {
		from("2001:db8::" + string(rune('1'+i)))
	}
	if from("2001:db8::ffff") != 429 || from("2001:db8:0:1::1") == 429 {
		t.Error("el límite de IPv6 no va por red")
	}
	// Sin cabecera, todas cuentan como la misma: dos a la vez.
	w.connect(newKey(t))
	w.connect(newKey(t))
	if _, err := w.dial(newKey(t)); err == nil {
		t.Error("entraron tres desde el mismo sitio")
	}
}

func TestStopsWithPeopleInside(t *testing.T) {
	w, a, _ := pair(t)
	w.discord.command(ana, "estado")
	a.next()
	w.stop()
	if err := <-a.ended; websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Error(err)
	}
}

func FuzzRebuild(f *testing.F) {
	for _, m := range []hublink.Message{buttons("a", "b"), {Content: "x"}, {Embeds: []hublink.Embed{{Title: "a", Fields: []hublink.Field{{Name: "a", Value: "https://x"}}}}}} {
		data, _ := json.Marshal(m)
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := hublink.Decode[hublink.Message](data)
		if err != nil {
			return
		}
		out, ok := rebuild(m, "marca")
		if !ok {
			return
		}
		for _, row := range out.Components {
			for _, c := range row.Components {
				if !strings.HasPrefix(c.CustomID, "marca:") || len(c.CustomID) > maxCustomID || c.Style > lastPlainStyle || len(c.Components) > 0 {
					t.Fatalf("%+v", c)
				}
			}
		}
		// Los valores de un menú vuelven a la Colmena tal cual y nadie los ve: no cuentan.
		for _, row := range out.Components {
			for i := range row.Components {
				for j := range row.Components[i].Options {
					row.Components[i].Options[j].Value = ""
				}
				row.Components[i].CustomID = ""
			}
		}
		text, _ := json.Marshal(out)
		if strings.Contains(string(text), "://") {
			t.Fatalf("queda un enlace en %s", text)
		}
	})
}
