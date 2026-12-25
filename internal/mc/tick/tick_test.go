package tick

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/instance"
)

// Respuestas reales: Paper 1.21.11 en un equipo en español (coma decimal), Paper 26.3 y Vanilla 26.3.
var replies = map[string]map[string]string{
	"paper 1.21.11": {
		"tps":  "[16:29:12 INFO]: TPS from last 1m, 5m, 15m: 19,9, 19,8, *20,0",
		"mspt": "[16:29:12 INFO]: Server tick times (avg/min/max) from last 5s, 10s, 1m:\n[16:29:12 INFO]: ◴ 0,6/0,3/9,8, 0,7/0,3/9,8, 1,8/0,3/98,8",
	},
	"paper 26.3": {
		"tps":  "[16:29:17 INFO]: TPS from last 1m, 5m, 15m: 19.9, 19.9, 19.9",
		"mspt": "[16:29:18 INFO]: Server tick times (avg/min/max) from last 5s, 10s, 1m:\n[16:29:18 INFO]: ◴ 0.6/0.3/13.0, 62.5/0.3/13.0, 1.7/0.3/101.2",
	},
	"purpur 1.21.11": {"tps": "[16:29:17 INFO]: TPS from last 5s, 1m, 5m, 15m: 20.2, 19.9, 19.9, 19.9"},
	"vanilla 26.3": {"tick query": "[16:29:24] [Server thread/INFO]: System chat: The game is running normally\n[16:29:24] [Server thread/INFO]: System chat: Target tick rate: 20.0 per second.\n" +
		"Average time per tick: 0.2ms (Target: 50.0ms)\n[16:29:24] [Server thread/INFO]: System chat: Percentiles: P50: 0.2ms P95: 0.4ms P99: 1.4ms. Sample: 100"},
	"fabric 1.21.1": {"tick query": "[16:29:24] [Server thread/INFO]: The game is running, but can't keep up with the target tick rate\n[16:29:24] [Server thread/INFO]: Target tick rate: 20.0 per second.\n" +
		"Average time per tick: 100.0ms (Target: 50.0ms)\n[16:29:24] [Server thread/INFO]: Percentiles: P50: 0.2ms P95: 0.4ms P99: 1.4ms. Sample: 100"},
	"paper 1.8.8":        {"tps": "[16:29:17 INFO]: TPS from last 1m, 5m, 15m: 20.0, 20.0, 20.0", "mspt": `[16:29:17 INFO]: Unknown command. Type "/help" for help.`},
	"neoforge 1.21.1":    {"tick query": "[24dic.2026 12:34:56.789] [Server thread/INFO] [net.minecraft.server.MinecraftServer/]: Unknown or incomplete command. See below for error\n[24dic.2026 12:34:56.789] [Server thread/INFO] [net.minecraft.server.MinecraftServer/]: tick query<--[HERE]"},
	"vanilla con coma 1": {"tick query": ""},
}

// fake es un servidor que contesta lo anterior.
type fake struct {
	mu      sync.Mutex
	id      string
	replies map[string]string
	noise   []string // lo que el juego escribe entre medias
	asked   []string
	seen    []string // lo que habría salido en la consola
	started time.Time
	state   instance.State
	err     error
}

func (f *fake) ID() string { return f.id }
func (f *fake) View() instance.View {
	f.mu.Lock()
	defer f.mu.Unlock()
	return instance.View{State: f.state, StartedAt: &f.started}
}

func (f *fake) Ask(_ context.Context, command string, take func(string) (bool, bool)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, command)
	if f.err != nil {
		return f.err
	}
	for _, line := range append(f.noise, strings.Split(f.replies[command], "\n")...) {
		mine, last := take(line)
		if !mine {
			f.seen = append(f.seen, line)
		}
		if last {
			return nil
		}
	}
	return context.DeadlineExceeded
}

func server1(replies map[string]string) *fake {
	return &fake{id: "i", replies: replies, started: time.Now(), state: instance.StateRunning}
}

func (r Reading) pair() (tps, mspt float64) {
	if r.TPS != nil {
		tps = *r.TPS
	}
	if r.MSPT != nil {
		mspt = *r.MSPT
	}
	return tps, mspt
}

func measure(f *fake, software, mc string) Reading {
	s := New(slog.New(slog.DiscardHandler))
	s.Read(f, software, mc)
	s.wg.Wait()
	return s.Read(f, software, mc)
}

func TestRealAnswers(t *testing.T) {
	for name, want := range map[string][2]float64{
		"paper 1.21.11": {19.9, 0.7}, "paper 26.3": {19.9, 62.5}, "purpur 1.21.11": {20, 0}, "vanilla 26.3": {20, 0.2}, "fabric 1.21.1": {10, 100},
		"paper 1.8.8": {20, 0}, "neoforge 1.21.1": {0, 0},
	} {
		software, mc, _ := strings.Cut(name, " ")
		f := server1(replies[name])
		// Lo demás que diga el juego no se toca, y lo que escriba un jugador no engaña.
		f.noise = []string{"[16:29:12 INFO]: <Ana> TPS from last 1m, 5m, 15m: 1.0, 1.0, 1.0", "[16:29:12 INFO]: Ana joined the game", "[16:29:12 INFO]: <Ana> 1/2/3, 4/5/6, 7/8/9 x"}
		tps, mspt := measure(f, software, mc).pair()
		if tps != want[0] || mspt != want[1] {
			t.Errorf("%s: %v TPS y %v MSPT, quería %v", name, tps, mspt, want)
		}
		if len(f.seen) != len(f.noise)*len(f.asked) && name != "purpur 1.21.11" {
			t.Errorf("%s: se vio %q", name, f.seen)
		}
	}
}

func TestServersWithoutAnswerAreNotAsked(t *testing.T) {
	for name, c := range map[string][2]string{"Folia": {"folia", "1.21.11"}, "Vanilla antiguo": {"vanilla", "1.20.2"}, "sin versión": {"fabric", "latest"}} {
		f := server1(nil)
		if r := measure(f, c[0], c[1]); r != (Reading{}) || len(f.asked) != 0 {
			t.Errorf("%s: %v %v", name, r, f.asked)
		}
	}
}

func TestSamplesRarely(t *testing.T) {
	f := server1(replies["paper 26.3"])
	s := New(slog.New(slog.DiscardHandler))
	now := time.Now()
	s.now = func() time.Time { return now }
	look := func(after time.Duration) Reading {
		now = now.Add(after)
		r := s.Read(f, "paper", "26.3")
		s.wg.Wait()
		return r
	}
	if r := look(0); r != (Reading{}) {
		t.Error("la primera vez aún no se sabe")
	}
	for range 30 {
		if r := look(time.Second); r.TPS == nil || r.MSPT == nil {
			t.Fatal("falta la medida")
		}
	}
	if len(f.asked) != 2 {
		t.Errorf("en medio minuto basta una vez: %v", f.asked)
	}
	if look(time.Minute); len(f.asked) != 4 {
		t.Errorf("%v", f.asked)
	}
	if r := look(stale + time.Minute); r != (Reading{}) {
		t.Error("una medida vieja no se enseña")
	}

	// Si deja de contestar, se le deja en paz un buen rato.
	f.err = errors.New("no contesta")
	f.asked = nil
	for range patience {
		look(every)
	}
	n := len(f.asked)
	if look(every); len(f.asked) != n {
		t.Errorf("sigue insistiendo: %v", f.asked)
	}
	f.err = nil
	look(retry)
	if r := look(time.Second); r.TPS == nil {
		t.Error("debía volver a intentarlo")
	}

	// Otro encendido empieza de cero y apagado no hay medida.
	f.started = f.started.Add(time.Hour)
	if r := look(time.Second); r != (Reading{}) {
		t.Error("la medida era del encendido anterior")
	}
	f.state = instance.StateStopped
	if r := look(time.Second); r != (Reading{}) {
		t.Error("apagado no hay medida")
	}
}

func TestMissingCommandIsNotRepeated(t *testing.T) {
	f := server1(replies["paper 1.8.8"])
	s := New(slog.New(slog.DiscardHandler))
	now := time.Now()
	s.now = func() time.Time { return now }
	for range 3 {
		s.Read(f, "paper", "1.8.8")
		s.wg.Wait()
		now = now.Add(every)
	}
	if got := strings.Join(f.asked, " "); got != "tps mspt tps tps" {
		t.Errorf("%s", got)
	}
}

func TestChatCannotSpoofRejectedCommand(t *testing.T) {
	hostile := []struct {
		line, cmd string
	}{
		{"[16:29:12 INFO]: * usuario tick query<--[HERE]", "tick query"},
		{"[16:29:12 INFO]: <usuario> tick query<--[HERE]", "tick query"},
		{"[16:29:12 INFO]: * usuario tps<--[HERE]", "tps"},
		{"[16:29:12 INFO]: <usuario> mspt<--[HERE]", "mspt"},
		{"[16:29:12] [Server thread/INFO]: [Not Secure] <usuario> tick query<--[HERE]", "tick query"},
	}
	for _, c := range hostile {
		if mine, last := rejected(c.line, c.cmd); mine || last {
			t.Errorf("chat hostil aceptado como rechazo (%q, %q): mine=%v last=%v", c.line, c.cmd, mine, last)
		}
	}

	legit := []struct {
		line, cmd string
	}{
		{"[16:29:17 INFO]: mspt<--[HERE]", "mspt"},
		{"[16:29:17 INFO]: tick query<--[HERE]", "tick query"},
		{"[16:29:24] [Server thread/INFO]: System chat: tick query<--[HERE]", "tick query"},
		{"[24dic.2026 12:34:56.789] [Server thread/INFO] [net.minecraft.server.MinecraftServer/]: tick query<--[HERE]", "tick query"},
	}
	for _, c := range legit {
		if mine, last := rejected(c.line, c.cmd); !mine || !last {
			t.Errorf("línea legítima rechazada (%q, %q): mine=%v last=%v", c.line, c.cmd, mine, last)
		}
	}

	// Un jugador usando /me no puede anular la medición de TPS ni marcar el comando como inexistente.
	f := server1(replies["vanilla 26.3"])
	f.noise = []string{
		"[16:29:24] [Server thread/INFO]: * usuario tick query<--[HERE]",
		"[16:29:24] [Server thread/INFO]: <usuario> tick query<--[HERE]",
	}
	s := New(slog.New(slog.DiscardHandler))
	now := time.Now()
	s.now = func() time.Time { return now }
	for i := range 2 {
		s.Read(f, "vanilla", "26.3")
		s.wg.Wait()
		tps, mspt := s.Read(f, "vanilla", "26.3").pair()
		if tps != 20 || mspt != 0.2 {
			t.Fatalf("pasada %d: esperaba 20 TPS y 0.2 MSPT, obtuve %v / %v", i+1, tps, mspt)
		}
		now = now.Add(every)
	}
	if len(f.asked) != 2 {
		t.Errorf("el comando no debía quedar marcado como ausente: %v", f.asked)
	}
	if len(f.seen) != len(f.noise)*2 {
		t.Errorf("el chat hostil no debía ocultarse de la consola: %q", f.seen)
	}
}
