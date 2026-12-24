package console

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/skulls562/colmena/internal/template"
)

func texts(events []Event) string {
	var out []string
	for _, e := range events {
		if e.Type == EventLine {
			out = append(out, e.Text)
		}
	}
	return strings.Join(out, ",")
}

func TestHubKeepsOnlyTheLastLines(t *testing.T) {
	h := NewHub(3, "stopped")
	if events, _ := h.Subscribe(10); len(events) != 1 || events[0].State != "stopped" {
		t.Errorf("hub vacío: %+v", events)
	}
	for i := range 5 {
		h.PublishLine(Line{Text: strconv.Itoa(i)})
		events, s := h.Subscribe(10)
		s.Cancel()
		want := []string{"0", "0,1", "0,1,2", "1,2,3", "2,3,4"}[i]
		if got := texts(events); got != want {
			t.Errorf("tras %d líneas: %s; quería %s", i+1, got, want)
		}
	}
	if events, _ := h.Subscribe(2); texts(events) != "3,4" {
		t.Errorf("recorte: %s", texts(events))
	}
}

func TestHubSnapshotThenLive(t *testing.T) {
	h := NewHub(10, "starting")
	h.PublishLine(Line{Text: "a"})
	h.PublishMetrics(&Metrics{CPU: 1})
	events, s := h.Subscribe(10)
	h.PublishState("running")
	h.PublishLine(Line{Text: "b"})
	if len(events) != 3 || events[2].Type != EventMetrics {
		t.Errorf("situación inicial: %+v", events)
	}
	if e := <-s.C; e.State != "running" {
		t.Errorf("%+v", e)
	}
	if e := <-s.C; e.Text != "b" {
		t.Errorf("%+v", e)
	}
	h.PublishMetrics(nil)
	if events, _ := h.Subscribe(10); events[len(events)-1].Type == EventMetrics {
		t.Error("sin proceso no debe haber métricas")
	}
}

func TestHubDropsSlowSubscribersAndCloses(t *testing.T) {
	h := NewHub(1, "running")
	_, slow := h.Subscribe(0)
	for range subscriberBuffer + 1 {
		h.PublishLine(Line{})
	}
	n := 0
	for range slow.C {
		n++
	}
	if n != subscriberBuffer || slow.Removed() {
		t.Errorf("recibió %d eventos, removed=%v", n, slow.Removed())
	}
	slow.Cancel()
	_, live := h.Subscribe(0)
	h.Close()
	if _, ok := <-live.C; ok || !live.Removed() {
		t.Error("cerrar el hub debe cortar y avisar")
	}
	if _, late := h.Subscribe(0); !late.Removed() {
		t.Error("no se puede suscribir a un hub cerrado")
	}
}

func TestEventJSONMatchesContract(t *testing.T) {
	cases := map[string]Event{
		`{"type":"state","state":"running"}`:                                                 {Type: EventState, State: "running"},
		`{"type":"line","ts":5,"level":"info","text":"<b>"}`:                                 {Type: EventLine, Line: &Line{TS: 5, Level: "info", Text: "<b>"}},
		`{"type":"metrics","cpu":1.5,"ram_mb":2,"ram_max_mb":3,"players":0,"players_max":4}`: {Type: EventMetrics, Metrics: &Metrics{1.5, 2, 3, 0, 4}},
	}
	for want, e := range cases {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(e); err != nil || strings.TrimSpace(b.String()) != want {
			t.Errorf("%s\nquería %s (%v)", b.String(), want, err)
		}
	}
}

func TestClean(t *testing.T) {
	cases := map[string]string{
		"hola\r\n": "hola", "\x1b[31;1mrojo\x1b[0m": "rojo", "\x1b]0;título\x07x": "x", "10%\r50%\r100%": "100%",
		"a\x00b\x07c\td": "abc\td", "se\xf1al": "señal", "x \t": "x", "\x1b": "", "abc\u202egnp": "abcgnp",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q; quería %q", in, got, want)
		}
	}
}

func TestReadLines(t *testing.T) {
	var got []string
	var whole []bool
	input := "uno\n\ndos\r\n" + strings.Repeat("x", maxLineBytes+10) + "\nsin final"
	if err := ReadLines(strings.NewReader(input), func(s string, w bool) { got = append(got, s); whole = append(whole, w) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[1] != "dos" || len(got[2]) != maxLineBytes || len(got[3]) != 10 || got[4] != "sin final" {
		t.Errorf("%d líneas: %.80q", len(got), got)
	}
	if !slices.Equal(whole, []bool{true, true, true, false, true}) {
		t.Errorf("líneas enteras: %v", whole)
	}
	_ = ReadLines(strings.NewReader("<Ana> x\rServidor listo\r\n"), func(s string, w bool) {
		if s != "Servidor listo" || w {
			t.Errorf("%q entera=%v", s, w)
		}
	})
	if f := NewParser(template.Patterns{Ready: regexp.MustCompile("listo")}).Parse("listo", false); f.Ready {
		t.Error("un trozo de línea no puede fingir un «listo»")
	}
	boom := errors.New("bum")
	if err := ReadLines(io.MultiReader(strings.NewReader("a\n"), iotest.ErrReader(boom)), func(string, bool) {}); !errors.Is(err, boom) {
		t.Errorf("error perdido: %v", err)
	}
}

func TestParser(t *testing.T) {
	p := NewParser(template.Patterns{
		Ready: regexp.MustCompile(`listo`), Join: regexp.MustCompile(`(?P<player>.+) entró`),
		Leave: regexp.MustCompile(`(?P<player>\w+) salió`), Chat: regexp.MustCompile(`<(?P<player>\w+)> (?P<message>.*)`),
		Level: regexp.MustCompile(`^\[(?P<level>\w+)\]`), Levels: map[string]string{"error": "error", "aviso": "warn"},
		Metrics: []*regexp.Regexp{regexp.MustCompile(`(?P<players>\d+)/(?P<players_max>\d+)`), regexp.MustCompile(`total (?P<players>\d+)`)},
	})
	if f := p.Parse("[ERROR] ay", true); f.Level != LevelError {
		t.Errorf("%+v", f)
	}
	if f := p.Parse("  en la línea 3", true); f.Level != LevelError {
		t.Error("la traza debe heredar el nivel")
	}
	if f := p.Parse("otra cosa", true); f.Level != LevelInfo {
		t.Error("una línea nueva vuelve a info")
	}
	if f := p.Parse("[AVISO] x", true); f.Level != LevelWarn {
		t.Errorf("%+v", f)
	}
	if f := p.Parse("[RARO] listo", true); f.Level != LevelInfo || !f.Ready {
		t.Errorf("%+v", f)
	}
	if f := p.Parse("<Ana> listo, Leo entró 9/9", true); f.Level != LevelChat || f.Ready || f.Join != "" || f.Players != nil {
		t.Errorf("el chat no puede fingir eventos: %+v", f)
	}
	if f := p.Parse("Ana entró", true); f.Join != "Ana" {
		t.Errorf("%+v", f)
	}
	if f := p.Parse(strings.Repeat("a", 65)+" entró", true); f.Join != "" {
		t.Error("nombre demasiado largo")
	}
	if f := p.Parse("Ana salió", true); f.Leave != "Ana" {
		t.Errorf("%+v", f)
	}
	if f := p.Parse("3/20", true); *f.Players != 3 || *f.PlayersMax != 20 {
		t.Errorf("%+v", f)
	}
	if f := p.Parse("total 99999999999999999999", true); f.Players != nil {
		t.Error("un número imposible se ignora")
	}
	if f := NewParser(template.Patterns{}).Parse("x", true); f.Level != LevelInfo || f.Ready {
		t.Errorf("%+v", f)
	}
}
