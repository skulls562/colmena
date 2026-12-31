package hub

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/discord/hublink"
)

// Aquí la central y el cliente de Colmena son los de verdad; lo único falso es Discord y la casa que hay detrás.

type memory struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memory) Setting(_ context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[key], nil
}

func (s *memory) SetSetting(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = value
	return nil
}

// house es una Colmena con un servidor, «mundo», y dos cuentas: ana puede todo y leo solo mira.
type house struct {
	name string
	mu   sync.Mutex
	did  []string
}

func (h *house) AccountName(_ context.Context, id string) (string, error) { return id, nil }

func (h *house) Permit(_ context.Context, account, server string, need discord.Need) error {
	if server == "mundo" && (account == "ana" || need == discord.NeedView) {
		return nil
	}
	return &discord.Refusal{Message: "tu cuenta no puede"}
}

func (h *house) Servers(context.Context) ([]discord.Server, error) {
	return []discord.Server{{ID: "mundo", Name: "Mundo de " + h.name, State: "running", Players: []string{"Steve"}}}, nil
}

func (h *house) Details(context.Context, string, string) (discord.Details, error) {
	return discord.Details{Address: "juego.ejemplo:25565", LocalAddress: "192.168.1.20:25565"}, nil
}

func (h *house) Power(_ context.Context, account, server string, action discord.Action) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.did = append(h.did, account+" "+string(action)+" "+server)
	return nil
}

func (h *house) actions() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.did, ", ")
}

// home es una Colmena de verdad en lo que toca al bot compartido.
type home struct {
	*discord.Shared
	w     *world
	key   ed25519.PrivateKey
	store *memory
	links *discord.Links
	house *house
	stop  func()
}

func (w *world) home(name string) *home {
	w.t.Helper()
	h := &home{w: w, key: newKey(w.t), store: &memory{m: map[string]string{}}, house: &house{name: name}}
	h.links = discord.NewSharedLinks(h.store)
	h.start()
	return h
}

func (h *home) config() discord.SharedConfig {
	t := h.w.t
	target, err := discord.ParseHub(h.w.hub.Address, h.w.hub.PublicKey(), "")
	if err != nil {
		t.Fatal(err)
	}
	return discord.SharedConfig{Hub: target, Key: h.key, Config: discord.Config{Panel: h.house, Links: h.links, Log: slog.New(slog.NewTextHandler(h.w.logs, nil))}}
}

func (h *home) start() {
	h.w.t.Helper()
	shared, err := discord.NewShared(h.config())
	if err != nil {
		h.w.t.Fatal(err)
	}
	shared.Hurry(20*time.Millisecond, 100*time.Millisecond)
	h.run(shared)
}

func (h *home) run(shared *discord.Shared) {
	h.Shared = shared
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = shared.Run(ctx) }()
	h.stop = sync.OnceFunc(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			h.w.t.Error("el bot compartido no se detuvo")
		}
	})
	h.w.t.Cleanup(h.stop)
}

func (w *world) sessions() int {
	s := w.server.Load()
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}

func (h *home) connected() bool { return h.Status().Connected }
func (h *home) id() string      { return hublink.ID(h.key.Public().(ed25519.PublicKey)) }

// join une a una persona con una cuenta como lo haría ella: pide el código y lo escribe en Discord.
func (h *home) join(account, person string) {
	h.w.t.Helper()
	code, _ := h.links.NewCode(account)
	h.ready(code)
	if got := h.w.discord.answer(h.w.discord.command(person, "vincular", "codigo", code)); !strings.Contains(got.body, "Listo: tu Discord quedó unido") {
		h.w.t.Fatalf("vincular: %s", got.body)
	}
}

func (h *home) ready(code string) {
	h.w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := h.WaitCode(ctx, code); err != nil {
		h.w.t.Fatal(err)
	}
}

func (h *home) account(person string) string {
	h.w.t.Helper()
	id, err := h.links.Account(context.Background(), person)
	if err != nil {
		h.w.t.Fatal(err)
	}
	return id
}

// routed dice si la central tiene a alguien unido a esta Colmena.
func (h *home) routed(person string) bool {
	h.w.t.Helper()
	to, err := h.w.hub.db.routeOf(context.Background(), person)
	if err != nil {
		h.w.t.Fatal(err)
	}
	return to.colmena == h.id()
}

func TestSharedBotEndToEnd(t *testing.T) {
	w := newWorld(t, quick())
	h := w.home("Ana")
	h.join("ana", "501")

	panel := w.discord.answer(w.discord.command("501", "panel"))
	for _, want := range []string{"Mundo de Ana", "Steve", "juego.ejemplo:25565", "p:stop:mundo"} {
		if !strings.Contains(panel.body, want) {
			t.Errorf("falta %q en el panel: %s", want, panel.body)
		}
	}
	if strings.Contains(panel.body, "p:pin:") {
		t.Error("en el bot compartido no se puede fijar")
	}
	if strings.Contains(panel.body, "192.168.") || strings.Contains(panel.body, "En tu red") {
		t.Errorf("a la central le llegó la dirección de la red de casa: %s", panel.body)
	}

	// Apagar pide confirmación y la confirmación apaga.
	tag := w.tag("501")
	confirm := w.discord.answer(w.discord.press("501", tag+":p:stop:mundo"))
	if h.house.actions() != "" || !strings.Contains(confirm.body, "¿Seguro que quieres apagar") {
		t.Fatalf("hizo %q sin confirmar: %s", h.house.actions(), confirm.body)
	}
	w.discord.answer(w.discord.press("501", buttonID(t, confirm.body)))
	if h.house.actions() != "ana stop mundo" {
		t.Fatalf("hizo %q", h.house.actions())
	}

	// Quien solo mira ve el servidor y no lo enciende.
	h.join("leo", "502")
	if got := w.discord.answer(w.discord.command("502", "encender", "servidor", "mundo")); !strings.Contains(got.body, "tu cuenta no puede") {
		t.Errorf("leo encendió: %s", got.body)
	}
	if h.house.actions() != "ana stop mundo" {
		t.Errorf("hizo %q", h.house.actions())
	}
}

func TestSharedBotSuggestsAndAlerts(t *testing.T) {
	w := newWorld(t, quick())
	h := w.home("Ana")
	h.join("ana", "501")

	token := w.discord.send("501", 4, map[string]any{"data": map[string]any{"name": "apagar", "options": []any{map[string]any{"name": "servidor", "value": "mun", "focused": true}}}})
	eventually(t, "la sugerencia", func() bool {
		for _, c := range w.discord.sent("/callback") {
			if strings.Contains(c.path, token) && strings.Contains(c.body, "Mundo de Ana") {
				return true
			}
		}
		return false
	})

	w.discord.answer(w.discord.press("501", w.tag("501")+":p:alerts:mundo"))
	eventually(t, "el saludo de los avisos", func() bool { return len(w.discord.sent("/channels/dm501/")) == 1 })
	eventually(t, "que queden activados", func() bool { return h.links.AlertsOn(context.Background(), "501") })
	h.Observe(discord.Event{Server: "mundo", Kind: discord.EventCrashed})
	eventually(t, "el aviso", func() bool {
		all := w.discord.sent("/channels/dm501/")
		return len(all) == 2 && strings.Contains(all[1].body, "se cerró con un fallo")
	})
}

func TestSharedBotConnectsOnlyWhenNeeded(t *testing.T) {
	w := newWorld(t, quick())
	h := w.home("Ana")
	eventually(t, "que espere", func() bool { return h.Status().Idle })
	time.Sleep(150 * time.Millisecond)
	if w.sessions() != 0 || h.connected() {
		t.Fatal("se conectó sin nadie vinculado")
	}

	// Un código la conecta y, si se anula, se vuelve a desconectar.
	code, _ := h.links.NewCode("ana")
	h.ready(code)
	h.links.DropCode("ana")
	eventually(t, "que se desconecte", func() bool { return h.Status().Idle })

	h.join("ana", "501")
	if err := h.links.Unlink(context.Background(), "ana"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "que la central lo olvide y se desconecte", func() bool { return !h.routed("501") && h.Status().Idle })
	if got := w.discord.answer(w.discord.command("501", "panel")); !strings.Contains(got.body, "no está unido") {
		t.Fatal(got.body)
	}
}

func TestSharedBotUnlinkFromDiscord(t *testing.T) {
	w := newWorld(t, quick())
	h := w.home("Ana")
	h.join("ana", "501")
	w.discord.answer(w.discord.command("501", "desvincular"))
	eventually(t, "que se quite aquí", func() bool { return h.account("501") == "" && h.Status().Idle })
}

// Lo que cambia mientras no hay conexión, a un lado o al otro, se pone al día al volver.
func TestSharedBotCatchesUpAfterBeingOffline(t *testing.T) {
	w := newWorld(t, quick())
	h := w.home("Ana")
	h.join("ana", "501")
	h.join("leo", "502")
	h.stop()

	w.discord.answer(w.discord.command("502", "desvincular"))
	// Como al cambiar la contraseña de ana por terminal: el último vínculo se quita sin que nadie se lo diga a la central.
	if err := discord.UnlinkAll(context.Background(), h.store, "ana"); err != nil {
		t.Fatal(err)
	}
	if got := w.discord.answer(w.discord.command("501", "encender", "servidor", "mundo")); !strings.Contains(got.body, "apagada o sin conexión") {
		t.Fatal(got.body)
	}
	h.start()
	eventually(t, "que las dos listas coincidan", func() bool {
		return h.account("502") == "" && !h.routed("501") && h.Status().Idle
	})
	if h.house.actions() != "" {
		t.Fatalf("hizo %q", h.house.actions())
	}
}

func TestSharedBotReconnects(t *testing.T) {
	w := newWorld(t, quick())
	h := w.home("Ana")
	h.join("ana", "501")
	first := w.server.Load().session(h.id())
	first.conn.CloseNow()
	eventually(t, "que vuelva", func() bool { x := w.server.Load().session(h.id()); return x != nil && x != first && h.connected() })
	if got := w.discord.answer(w.discord.command("501", "estado")); !strings.Contains(got.body, "Mundo de Ana") {
		t.Fatal(got.body)
	}
}

// Unir otro Discord a la misma cuenta suelta el anterior también en la central.
func TestSharedBotMovesAccountToAnotherPerson(t *testing.T) {
	w := newWorld(t, quick())
	h := w.home("Ana")
	h.join("ana", "501")
	h.join("ana", "599")
	eventually(t, "que la central suelte el anterior", func() bool { return !h.routed("501") && h.routed("599") })
	if h.account("501") != "" || h.account("599") != "ana" {
		t.Fatal("los vínculos de aquí no cambiaron")
	}
}

// Quien se une a otra Colmena deja de poder nada en la primera.
func TestSharedBotPersonMovesToAnotherColmena(t *testing.T) {
	w := newWorld(t, quick())
	a, b := w.home("Ana"), w.home("Bea")
	a.join("ana", "501")
	b.join("ana", "501")
	eventually(t, "que la primera lo olvide", func() bool { return a.account("501") == "" && a.Status().Idle })
	w.discord.answer(w.discord.command("501", "encender", "servidor", "mundo"))
	if a.house.actions() != "" || b.house.actions() != "ana start mundo" {
		t.Fatalf("a hizo %q y b, %q", a.house.actions(), b.house.actions())
	}
}

// Si la central no guarda el vínculo, tampoco queda aquí.
func TestSharedBotUndoesARefusedLink(t *testing.T) {
	w := newWorld(t, quick())
	h := w.home("Ana")
	code, _ := h.links.NewCode("ana")
	h.ready(code)
	if _, err := w.hub.db.Exec("CREATE TRIGGER no BEFORE INSERT ON people BEGIN SELECT RAISE(ABORT, 'no'); END"); err != nil {
		t.Fatal(err)
	}
	w.discord.command("501", "vincular", "codigo", code)
	eventually(t, "que se deshaga", func() bool { return h.account("501") == "" && h.Status().Idle })
}

func TestSharedBotSaysWhyItCannotConnect(t *testing.T) {
	w := newWorld(t, quick())
	problem := func(h *home, code string) {
		t.Helper()
		eventually(t, code, func() bool { return h.Status().Code == code })
		if h.connected() || h.Status().Problem == "" {
			t.Errorf("%+v", h.Status())
		}
	}

	// Suspendida.
	h := w.home("Ana")
	h.join("ana", "501")
	if err := w.hub.Disable(context.Background(), h.id(), true); err != nil {
		t.Fatal(err)
	}
	problem(h, discord.HubRefused)
	if h.account("501") != "ana" {
		t.Error("suspenderla quitó el vínculo")
	}

	// Una central que no es la que se fijó no recibe nada.
	other := &home{w: w, key: newKey(t), store: &memory{m: map[string]string{}}, house: &house{}}
	other.links = discord.NewSharedLinks(other.store)
	c := other.config()
	c.Hub.Key = newKey(t).Public().(ed25519.PublicKey)
	shared, err := discord.NewShared(c)
	if err != nil {
		t.Fatal(err)
	}
	other.run(shared)
	code, _ := other.links.NewCode("ana")
	problem(other, discord.HubIdentity)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if other.WaitCode(ctx, code) == nil {
		t.Error("dio por anunciado un código")
	}

	// Una copia de la carpeta de datos: la segunda ocupa el sitio y la primera lo dice en vez de pelearse.
	x := w.home("Bea")
	x.join("ana", "503")
	clone := &home{w: w, key: x.key, store: &memory{m: map[string]string{}}, house: &house{}}
	x.store.mu.Lock()
	for k, v := range x.store.m {
		clone.store.m[k] = v
	}
	x.store.mu.Unlock()
	clone.links = discord.NewSharedLinks(clone.store)
	clone.start()
	problem(x, discord.HubReplaced)

	// Apagada.
	w.stop()
	problem(clone, discord.HubOffline)
}

// Una central hostil manda lo que quiere, y aun así no pasa de lo que puede la persona vinculada.
func TestSharedBotDoesNotTrustTheHub(t *testing.T) {
	w := newWorld(t, quick())
	h := w.home("Ana")
	h.join("leo", "502")
	x := w.server.Load().session(h.id())
	send := func(in hublink.Interaction) { w.server.Load().tell(x, hublink.TypeInteraction, 0, in) }

	for i, in := range []hublink.Interaction{
		{Kind: hublink.KindCommand, Person: "999", Name: "encender", Options: map[string]string{"servidor": "mundo"}},     // sin vincular
		{Kind: hublink.KindCommand, Person: "502", Name: "encender", Options: map[string]string{"servidor": "mundo"}},     // sin permiso
		{Kind: hublink.KindButton, Person: "502", CustomID: "y:stop:mundo:abcdef", Private: true},                         // confirmación inventada
		{Kind: hublink.KindButton, Person: "502", CustomID: "p:pin:mundo", Private: true},                                 // fijar
		{Kind: hublink.KindButton, Person: "502", CustomID: "p:start:mundo"},                                              // un panel fijado que no existe
		{Kind: hublink.KindCommand, Person: "../502", Name: "estado"},                                                     // persona rara
		{Kind: hublink.KindCommand, Person: "502", Name: "vincular", Options: map[string]string{"codigo": "AAAAA-AAAAA"}}, // código inventado
		{Kind: "consola", Person: "502", Name: "say hola"},
	} {
		in.Ref = "ref" + string(rune('a'+i))
		send(in)
	}
	eventually(t, "que siga atendiendo", func() bool {
		return strings.Contains(w.discord.answer(w.discord.command("502", "estado")).body, "Mundo de Ana")
	})
	if h.house.actions() != "" || h.account("999") != "" || h.account("502") != "leo" {
		t.Fatalf("hizo %q", h.house.actions())
	}
}

// Cada orden de encender deja una línea en la auditoría: una central hostil, que no se frena a sí misma, no puede mandar
// miles.
func TestSharedBotSlowsDownAFloodingHub(t *testing.T) {
	const orders = 1500
	key, sent := newKey(t), make(chan struct{})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := "ws://" + ln.Addr().String() + hublink.Path
	srv := &httptest.Server{Listener: ln, Config: &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithoutCancel(r.Context())
		c, _, err := hublink.Accept(ctx, w, r, address, key)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.CloseNow()
		if err := c.Ready(ctx, []string{"501"}); err != nil {
			t.Error(err)
			return
		}
		go func() {
			defer close(sent)
			for i := range orders {
				frame, _ := hublink.Encode(hublink.TypeInteraction, 0, hublink.Interaction{Ref: fmt.Sprintf("ref%d", i),
					Kind: hublink.KindCommand, Person: "501", Name: "encender", Options: map[string]string{"servidor": "mundo"}})
				if c.Write(ctx, frame) != nil {
					return
				}
				if i%10 == 0 {
					time.Sleep(time.Millisecond)
				}
			}
		}()
		for { // contesta a todo que sí, enseguida
			f, err := c.Read(ctx)
			if err != nil {
				return
			}
			ok, _ := hublink.Encode(hublink.TypeResult, f.ID, hublink.Result{})
			if c.Write(ctx, ok) != nil {
				return
			}
		}
	})}}
	srv.Start()
	t.Cleanup(srv.Close)

	h := &home{w: &world{t: t}, store: &memory{m: map[string]string{}}, house: &house{}}
	h.links = discord.NewSharedLinks(h.store)
	code, _ := h.links.NewCode("ana")
	if _, err := h.links.Redeem(context.Background(), code, "501", "Ana"); err != nil {
		t.Fatal(err)
	}
	shared, err := discord.NewShared(discord.SharedConfig{Hub: discord.Hub{Address: address, Key: key.Public().(ed25519.PublicKey)}, Key: newKey(t),
		Config: discord.Config{Panel: h.house, Links: h.links, Log: slog.New(slog.DiscardHandler)}})
	if err != nil {
		t.Fatal(err)
	}
	h.run(shared)
	select {
	case <-sent:
	case <-time.After(20 * time.Second):
		t.Fatal("la central no terminó")
	}
	time.Sleep(200 * time.Millisecond)
	h.house.mu.Lock()
	defer h.house.mu.Unlock()
	if n := len(h.house.did); n == 0 || n > 150 {
		t.Fatalf("atendió %d órdenes de %d", n, orders)
	}
}

// Los vínculos de los dos bots no se mezclan.
func TestSharedLinksAreSeparate(t *testing.T) {
	ctx := context.Background()
	store := &memory{m: map[string]string{}}
	own, shared := discord.NewLinks(store), discord.NewSharedLinks(store)
	code, _ := own.NewCode("ana")
	if _, err := shared.Redeem(ctx, code, "501", "Ana"); !errors.Is(err, discord.ErrCode) {
		t.Fatalf("el compartido aceptó un código del propio: %v", err)
	}
	for _, l := range []*discord.Links{own, shared} {
		code, _ := l.NewCode("ana")
		if _, err := l.Redeem(ctx, code, "501", "Ana"); err != nil {
			t.Fatal(err)
		}
	}
	if err := shared.UnlinkDiscord(ctx, "501"); err != nil {
		t.Fatal(err)
	}
	if id, _ := own.Account(ctx, "501"); id != "ana" {
		t.Fatal("quitar el compartido quitó el propio")
	}
	if err := discord.UnlinkAll(ctx, store, "ana"); err != nil {
		t.Fatal(err)
	}
	if id, _ := own.Account(ctx, "501"); id != "" {
		t.Fatal("UnlinkAll dejó el propio")
	}
}
