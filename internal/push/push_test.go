package push

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/netguard"
	"github.com/skulls562/colmena/internal/store"
)

var ctx = context.Background()

const phone = "https://web.push.apple.com/QGuQyavXutnMH"

// fakeSealer «cifra» con un nombre de clave: con otro no se abre.
type fakeSealer string

func (f fakeSealer) SealSecret(name, secret string) string {
	return base64.StdEncoding.EncodeToString([]byte(string(f) + "|" + name + "|" + secret))
}

func (f fakeSealer) OpenSecret(name, sealed string) (string, error) {
	data, _ := base64.StdEncoding.DecodeString(sealed)
	text, ok := strings.CutPrefix(string(data), string(f)+"|"+name+"|")
	if !ok {
		return "", errors.New("no se puede descifrar")
	}
	return text, nil
}

type sent struct {
	request *http.Request
	body    []byte
}

// fixture hace también de servicio de avisos: guarda lo que se le manda y contesta con answer.
type fixture struct {
	*Service
	t    *testing.T
	logs *bytes.Buffer

	mu     sync.Mutex
	got    []sent
	answer func(try int) (int, error)
	banned string // cuenta que no puede ver nada
}

func (f *fixture) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	f.got = append(f.got, sent{r, body})
	status, err := 201, error(nil)
	if f.answer != nil {
		status, err = f.answer(len(f.got))
	}
	if err != nil {
		return nil, err
	}
	w := httptest.NewRecorder()
	w.Header().Set("Location", "https://169.254.169.254/")
	w.WriteHeader(status)
	_, _ = w.WriteString("secreto del servicio")
	return w.Result(), nil
}

func (f *fixture) take() []sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.got
	f.got = nil
	return out
}

func setup(t *testing.T) *fixture {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	must(t, err)
	t.Cleanup(func() { db.Close() })
	for _, u := range []string{"ana", "beto"} {
		must(t, db.CreateUser(ctx, store.User{ID: u, Username: u, PasswordHash: "x", Role: store.RoleViewer}))
	}
	f := &fixture{t: t, logs: &bytes.Buffer{}}
	f.Service = New(Options{
		Store: db, Sealer: fakeSealer("k"), Log: slog.New(slog.NewTextHandler(f.logs, nil)), Client: &http.Client{Transport: f},
		Name: func(id string) (string, error) {
			if id == "borrada" {
				return "", fault.NotFound("no existe")
			}
			return "Mundo", nil
		},
		Allowed: func(_ context.Context, u store.User, _ Kind, _ string) error {
			if u.ID == f.banned {
				return errors.New("no puede")
			}
			return nil
		},
	})
	t.Cleanup(f.Shutdown)
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) subscribe(user, endpoint, lang string) *browser {
	f.t.Helper()
	b := newBrowser(f.t)
	_, _, err := f.Subscribe(ctx, user, b.subscription(endpoint, lang))
	must(f.t, err)
	return b
}

func (f *fixture) count() int {
	f.t.Helper()
	list, err := f.Store.PushSubscriptions(ctx)
	must(f.t, err)
	return len(list)
}

func TestOnlyKnownServicesAreAccepted(t *testing.T) {
	good := newBrowser(t)
	for _, endpoint := range []string{
		phone, "https://fcm.googleapis.com/fcm/send/abc:def", "https://updates.push.services.mozilla.com/wpush/v2/x", "https://db5p.notify.windows.com/w/?token=x",
	} {
		if _, err := good.subscription(endpoint, "es").check(); err != nil {
			t.Errorf("%s: %v", endpoint, err)
		}
	}
	for _, endpoint := range []string{
		"", "x", "http://fcm.googleapis.com/x", "https://127.0.0.1/x", "https://localhost/x", "https://192.168.1.1/x", "https://169.254.169.254/latest/meta-data",
		"https://example.com/x", "https://evilfcm.googleapis.com/x", "https://fcm.googleapis.com.evil.com/x", "https://fcm.googleapis.com:8443/x",
		"https://user:pass@fcm.googleapis.com/x", "https://fcm.googleapis.com@127.0.0.1/x", "https://push.apple.com.evil.com/", "https://.push.apple.com/x",
		"https://evilpush.apple.com/x", "https://[::1]/x", "file:///etc/passwd", "https://fcm.googleapis.com/" + strings.Repeat("a", maxEndpoint),
	} {
		if _, err := good.subscription(endpoint, "es").check(); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("aceptó %.80s: %v", endpoint, err)
		}
	}
	for name, change := range map[string]func(*Subscription){
		"clave corta":       func(s *Subscription) { s.Keys.P256DH = "AAAA" },
		"fuera de la curva": func(s *Subscription) { s.Keys.P256DH = b64.EncodeToString(append([]byte{4}, make([]byte, 64)...)) },
		"no es base64":      func(s *Subscription) { s.Keys.P256DH = "%%" },
		"secreto corto":     func(s *Subscription) { s.Keys.Auth = "AAAA" },
		"idioma":            func(s *Subscription) { s.Lang = "fr" },
	} {
		s := good.subscription(phone, "es")
		change(&s)
		if _, err := s.check(); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("aceptó %s: %v", name, err)
		}
	}
}

// Aunque el DNS de un servicio permitido apunte a la red local, la conexión no sale.
func TestDefaultClientCannotReachTheLocalNetwork(t *testing.T) {
	s := New(Options{})
	defer s.Shutdown()
	hit := false
	local := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer local.Close()
	resp, err := s.Client.Get(local.URL)
	if err == nil {
		resp.Body.Close()
	}
	if !errors.Is(err, netguard.ErrBlocked) || hit {
		t.Errorf("%v %v", err, hit)
	}
}

func TestNoticeReachesTheBrowserEncrypted(t *testing.T) {
	f := setup(t)
	b := f.subscribe("ana", phone, "en")
	f.Notify(Notice{Kind: Access, Instance: "abc", Player: "Steve", Pending: 2})
	f.wg.Wait()
	got := f.take()
	if len(got) != 1 {
		t.Fatalf("%d avisos; %s", len(got), f.logs)
	}
	r := got[0].request
	if r.Method != "POST" || r.URL.String() != phone || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("Ttl") != "43200" || len(r.Header.Get("Topic")) != 22 {
		t.Errorf("%s %s %v", r.Method, r.URL, r.Header)
	}
	key, err := f.vapid(ctx)
	must(t, err)
	if claims := readAuthorization(t, r.Header.Get("Authorization"), &key.PublicKey); claims["aud"] != "https://web.push.apple.com" {
		t.Error(claims)
	}
	if text := b.open(got[0].body); text != `{"kind":"access","lang":"en","instance":"abc","name":"Mundo","player":"Steve","pending":2}` {
		t.Error(text)
	}
	if bytes.Contains(got[0].body, []byte("Steve")) {
		t.Error("el nombre viaja sin cifrar")
	}
}

func TestOnlyWhoCanSeeItIsNotified(t *testing.T) {
	f := setup(t)
	f.subscribe("ana", phone+"/ana", "es")
	f.subscribe("beto", phone+"/beto", "es")
	f.banned = "beto"
	f.BackupFailed("i")
	f.wg.Wait()
	if got := f.take(); len(got) != 1 || !strings.HasSuffix(got[0].request.URL.Path, "/ana") {
		t.Errorf("%d avisos", len(got))
	}
	if f.count() != 2 {
		t.Error("perder el permiso un rato no da de baja")
	}
	f.Notify(Notice{Kind: Crash, Instance: "borrada"})
	f.wg.Wait()
	if len(f.take()) != 0 {
		t.Error("avisó de una instancia que ya no existe")
	}
}

func TestOnlyCrashesAreObserved(t *testing.T) {
	f := setup(t)
	b := f.subscribe("ana", phone, "es")
	for _, k := range []instance.EventKind{instance.EventReady, instance.EventStopped, instance.EventLine, instance.EventCrashed} {
		f.Observe(instance.Event{Instance: "i", Kind: k, Text: "clave secreta"})
	}
	f.wg.Wait()
	got := f.take()
	if len(got) != 1 || b.open(got[0].body) != `{"kind":"crash","lang":"es","instance":"i","name":"Mundo"}` {
		t.Errorf("%d avisos", len(got))
	}
}

func TestNothingIsSentUntilSomeoneActivatesIt(t *testing.T) {
	f := setup(t)
	f.BackupFailed("i")
	f.wg.Wait()
	if key, err := f.Store.Setting(ctx, keySetting); len(f.take()) != 0 || key != "" || err != nil {
		t.Errorf("%q %v", key, err)
	}
}

func TestKeyIsKeptSealedAndSurvivesARestart(t *testing.T) {
	f := setup(t)
	one, err := f.PublicKey(ctx)
	must(t, err)
	if point := raw(t, one); len(point) != 65 || point[0] != 4 {
		t.Errorf("%d bytes", len(point))
	}
	f.subscribe("ana", phone, "es")
	stored, _ := f.Store.Setting(ctx, keySetting)
	private, _ := f.key.Bytes()
	if stored == "" || strings.Contains(stored, b64.EncodeToString(private)) {
		t.Errorf("guardada como %q", stored)
	}
	again := New(f.Options)
	defer again.Shutdown()
	if two, err := again.PublicKey(ctx); two != one || err != nil {
		t.Errorf("%s %v", two, err)
	}
	// Con otra session.key no se abre nada: se empieza de cero.
	o := f.Options
	o.Sealer = fakeSealer("otra")
	other := New(o)
	defer other.Shutdown()
	if three, err := other.PublicKey(ctx); three == one || err != nil || f.count() != 0 {
		t.Errorf("%s %v %d", three, err, f.count())
	}
}

func TestSubscribeAndUnsubscribe(t *testing.T) {
	f := setup(t)
	b := newBrowser(t)
	sub := b.subscription(phone, "es")
	created, host, err := f.Subscribe(ctx, "ana", sub)
	if !created || host != "web.push.apple.com" || err != nil {
		t.Errorf("%v %s %v", created, host, err)
	}
	if created, _, err := f.Subscribe(ctx, "ana", sub); created || err != nil {
		t.Errorf("%v %v", created, err)
	}
	list, _ := f.Store.PushSubscriptions(ctx)
	if len(list) != 1 || strings.Contains(list[0].Sealed+list[0].ID, "apple") {
		t.Errorf("%+v", list)
	}
	if known, err := f.Unsubscribe(ctx, "beto", phone); known || err != nil || f.count() != 1 {
		t.Errorf("quitó el de otra cuenta: %v %v", known, err)
	}
	if known, err := f.Unsubscribe(ctx, "ana", phone); !known || err != nil || f.count() != 0 {
		t.Errorf("%v %v", known, err)
	}
}

func TestGoneBrowsersAreForgotten(t *testing.T) {
	for _, status := range []int{404, 410} {
		f := setup(t)
		f.answer = func(int) (int, error) { return status, nil }
		f.subscribe("ana", phone, "es")
		f.BackupFailed("i")
		f.wg.Wait()
		if len(f.take()) != 1 || f.count() != 0 {
			t.Errorf("%d: quedan %d", status, f.count())
		}
	}
}

func TestRetriesOnlyWhatMayPass(t *testing.T) {
	for name, c := range map[string]struct {
		answer func(int) (int, error)
		tries  int
	}{
		"se recupera":     {func(n int) (int, error) { return []int{503, 201}[n-1], nil }, 2},
		"sin red":         {func(int) (int, error) { return 0, errors.New("sin red") }, 3},
		"no va a cambiar": {func(int) (int, error) { return 403, nil }, 1},
		"una redirección": {func(int) (int, error) { return 307, nil }, 1},
	} {
		f := setup(t)
		f.Retries = []time.Duration{time.Millisecond, time.Millisecond}
		f.answer = c.answer
		f.subscribe("ana", phone, "es")
		f.BackupFailed("i")
		f.wg.Wait()
		got := f.take()
		if len(got) != c.tries || f.count() != 1 {
			t.Errorf("%s: %d intentos, quedan %d", name, len(got), f.count())
		}
		if strings.Contains(f.logs.String(), "QGuQyavXutnMH") || strings.Contains(f.logs.String(), "secreto") {
			t.Errorf("%s: el registro enseña de más: %s", name, f.logs)
		}
	}
}

func TestTestNotice(t *testing.T) {
	f := setup(t)
	b := f.subscribe("ana", phone, "es")
	must(t, f.Test(ctx, "ana", phone))
	if got := f.take(); len(got) != 1 || b.open(got[0].body) != `{"kind":"test","lang":"es"}` {
		t.Errorf("%d avisos", len(got))
	}
	if err := f.Test(ctx, "beto", phone); !fault.Is(err, fault.KindNotFound) || len(f.take()) != 0 {
		t.Errorf("probó el de otra cuenta: %v", err)
	}
	f.answer = func(int) (int, error) { return 0, errors.New("sin red") }
	if err := f.Test(ctx, "ana", phone); !fault.Is(err, fault.KindUnavailable) {
		t.Error(err)
	}
	f.answer = func(int) (int, error) { return 403, nil }
	if err := f.Test(ctx, "ana", phone); !fault.Is(err, fault.KindConflict) || strings.Contains(err.Error(), "secreto") {
		t.Error(err)
	}
}

func TestRepeatedNoticesAreSpacedOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := setup(t)
		b := f.subscribe("ana", phone, "es")
		start := time.Now()
		var at []time.Duration
		f.answer = func(int) (int, error) { at = append(at, time.Since(start).Round(time.Second)); return 201, nil }
		// answer corre con f.mu tomado, en la goroutine del envío: at se lee y se vacía con él.
		seen := func() []time.Duration {
			f.mu.Lock()
			defer f.mu.Unlock()
			return slices.Clone(at)
		}
		for i := range 300 { // una caída cada 2 s durante 10 minutos
			f.Notify(Notice{Kind: Access, Instance: "i", Pending: i + 1})
			time.Sleep(2 * time.Second)
		}
		time.Sleep(time.Hour)
		if want := []time.Duration{0, time.Minute, 3 * time.Minute, 7 * time.Minute, 15 * time.Minute}; !slices.Equal(seen(), want) {
			t.Errorf("%v", seen())
		}
		got := f.take()
		if last := b.open(got[len(got)-1].body); !strings.Contains(last, `"pending":300`) {
			t.Errorf("perdió el último: %s", last)
		}
		// Otra instancia u otro tipo no esperan, y tras un rato en calma tampoco este.
		f.mu.Lock()
		at = nil
		f.mu.Unlock()
		f.Notify(Notice{Kind: Access, Instance: "otra"})
		f.BackupFailed("i")
		time.Sleep(time.Second)
		if got := seen(); len(got) != 2 {
			t.Errorf("%v", got)
		}
		f.Notify(Notice{Kind: Access, Instance: "i"})
		time.Sleep(time.Second)
		if got := seen(); len(got) != 3 {
			t.Errorf("%v", got)
		}
	})
}

func TestShutdownDropsWhatWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := setup(t)
		f.subscribe("ana", phone, "es")
		f.BackupFailed("i")
		f.BackupFailed("i")
		synctest.Wait()
		f.Shutdown()
		time.Sleep(time.Hour)
		f.BackupFailed("j")
		time.Sleep(time.Second)
		if got := f.take(); len(got) != 1 {
			t.Errorf("%d avisos", len(got))
		}
	})
}
