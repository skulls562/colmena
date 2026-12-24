package perf

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/mctest/lab"
	"github.com/skulls562/colmena/internal/mc/tick"
	"github.com/skulls562/colmena/internal/mc/updates"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	lab.MaybeRunGame()
	os.Exit(m.Run())
}

// sample es una respuesta de spark capturada de un servidor de verdad (Paper y Fabric 1.21.x).
func sample(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestParseRealAnswers(t *testing.T) {
	n := parseNumbers(strings.Split(sample(t, "paper-health")+sample(t, "paper-gc"), "\n"))
	if n.TPS == nil || n.TPS.Last1m != 20 || n.Ticks10s.Max != 37.2 || n.Ticks1m.P95 != 0.8 || n.CPU.System1m != 28 || n.CPU.Process1m != 1 || *n.Memory != (Memory{1434, 2048, 72}) {
		t.Errorf("%+v %+v %+v %+v", n.TPS, n.Ticks1m, n.CPU, n.Memory)
	}
	if len(n.Collector) != 3 || n.Collector[0] != (Collector{"G1 Young Generation", 13, 29.15, 13}) || n.Collector[1].EveryS != 81 || n.Collector[2].Collections != 0 {
		t.Errorf("%+v", n.Collector)
	}
	f := parseNumbers(strings.Split(sample(t, "fabric-health"), "\n"))
	if f.TPS.Last1m != 15.69 || f.Ticks1m.Max != 11158 || f.Memory.UsedMB != 267 {
		t.Errorf("%+v", f)
	}
	if odd := parseNumbers([]string{"> TPS from last 5s, 10s, 1m, 5m, 15m:", "mucho", "[x]: <ana> 1, 2, 3, 4, 5", "> Memory usage:", "x"}); odd.TPS != nil || odd.Memory != nil {
		t.Errorf("%+v", odd)
	}
}

func TestProfilePathsAreNotTrusted(t *testing.T) {
	for name, want := range map[string]string{
		`plugins\spark\profile-2026-12-24_16.48.22.sparkprofile`: "plugins/spark/profile-2026-12-24_16.48.22.sparkprofile", `.\config\spark\profile-x.sparkprofile`: "config/spark/profile-x.sparkprofile",
		"plugins/spark/../../server.jar": "", "plugins/otro/profile-x.sparkprofile": "", "plugins/spark/otro.sparkprofile": "", "/plugins/spark/profile-x.sparkprofile": "", "C:/x/profile-x.sparkprofile": "", "": "",
	} {
		if got, ok := cleanProfile(name); ok != (want != "") || ok && got != want {
			t.Errorf("%q → %q %v", name, got, ok)
		}
	}
}

type bench struct {
	*lab.Lab
	s         *Service
	inst      *instance.Instance
	incidents []doctor.Incident
}

func setup(t *testing.T, software string) *bench {
	t.Helper()
	l := lab.New(t)
	l.Paper("26.3", 1)
	l.Fabric()
	engine := updates.New(updates.Options{
		Store: l.Store, Manager: l.Manager, Backups: l.Backups, Tasks: l.Tasks, Content: l.Library.Content, Releases: l.Minecraft.Releases, Modpacks: l.Library.Modpacks,
		Incidents: l.Doctor.Incidents, Audit: l.Audit, Log: l.Log, Settle: 200 * time.Millisecond, Ready: 30 * time.Second,
	})
	b := &bench{Lab: l}
	b.s = New(Options{Settings: l.Store, Tasks: l.Tasks, Content: l.Library.Content, Updates: engine, Ticks: tick.New(l.Log), Audit: l.Audit, Log: l.Log, Second: 5 * time.Millisecond,
		Incidents: func(string) []doctor.Incident { return b.incidents }})
	b.inst = l.Server(software, "26.3")
	return b
}

func (b *bench) answers(files map[string]string) {
	b.T.Helper()
	for command, name := range files {
		data, err := os.ReadFile("testdata/" + name + ".txt")
		if err != nil {
			b.T.Fatal(err)
		}
		b.Write(b.inst, "respuestas/"+strings.ReplaceAll(command, " ", "_")+".txt", string(data))
	}
}

func (b *bench) profile(r Request) (Report, error) {
	b.T.Helper()
	r.User = "ana"
	t, err := b.s.Profile(b.Ctx, b.inst, r)
	if err != nil {
		return Report{}, err
	}
	if err := b.Wait(b.inst.ID(), t); err != nil {
		return Report{}, err
	}
	s, err := b.s.Status(b.Ctx, b.inst)
	if err != nil || len(s.Reports) == 0 || s.Reports[0].ID != t.Ref {
		b.T.Fatalf("%+v %v", s, err)
	}
	return s.Reports[0], nil
}

func (b *bench) console() string {
	events, sub := b.inst.Subscribe(500)
	sub.Cancel()
	var out strings.Builder
	for _, e := range events {
		if e.Type == console.EventLine {
			out.WriteString(e.Text + "\n")
		}
	}
	return out.String()
}

var paperAnswers = map[string]string{
	"spark profiler start": "paper-start", "spark health": "paper-health", "spark gc": "paper-gc", "spark profiler stop --save-to-file": "paper-stop", "spark profiler stop": "share", "spark profiler cancel": "cancel",
}

func TestProfileWithSparkStaysOnThisComputer(t *testing.T) {
	b := setup(t, "paper")
	if _, err := b.profile(Request{}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("apagado no se mide: %v", err)
	}
	b.answers(paperAnswers)
	b.Start(b.inst)
	r, err := b.profile(Request{Seconds: 10})
	if err != nil || r.Source != "spark" || r.State != "ok" || r.Title != "El servidor va fluido" || r.TPS.Last1m != 20 || len(r.Collector) != 3 || r.Link != "" || r.File != "plugins/spark/profile-2026-12-24_16.48.22.sparkprofile" || r.Seconds != 10 || r.User != "ana" {
		t.Fatalf("%+v %v", r, err)
	}
	if text := b.console(); strings.Contains(text, "TPS from") || strings.Contains(text, "Profiler is") {
		t.Errorf("la consola no se llena de respuestas: %s", text)
	}
	for _, bad := range []int{-1, 5, 500} {
		if _, err := b.profile(Request{Seconds: bad}); !fault.Is(err, fault.KindInvalid) {
			t.Error(bad, err)
		}
	}
	// Subirlo es otra cosa: hay que pedirlo y aceptar el aviso.
	if _, err := b.profile(Request{Seconds: 10, Share: true}); !errors.Is(err, ErrNotice) || !strings.Contains(err.Error(), "spark.lucko.me") {
		t.Errorf("%v", err)
	}
	r, err = b.profile(Request{Seconds: 10, Share: true, AcceptUpload: true})
	if err != nil || r.Link != "https://spark.lucko.me/AbCd1234" || r.File != "" || !b.Audited("ana", TaskKind, "subido") {
		t.Errorf("%+v %v", r, err)
	}
	// Se guardan las últimas y el archivo de las viejas se borra.
	b.Write(b.inst, "plugins/spark/profile-2026-12-24_16.48.22.sparkprofile", "x")
	for range keepReports + 1 {
		if _, err := b.profile(Request{Seconds: 10}); err != nil {
			t.Fatal(err)
		}
	}
	s, err := b.s.Status(b.Ctx, b.inst)
	if err != nil || len(s.Reports) != keepReports || s.Spark != SparkBundled || !s.Online || s.UploadNotice == "" || b.Read(b.inst, "plugins/spark/profile-2026-12-24_16.48.22.sparkprofile") != "" {
		t.Errorf("%+v %v", s, err)
	}
	if _, err := b.s.Plan(b.Ctx, b.inst); !fault.Is(err, fault.KindConflict) {
		t.Errorf("ya lo trae: %v", err)
	}
}

func TestProfileProblems(t *testing.T) {
	b := setup(t, "paper")
	b.answers(map[string]string{"spark profiler start": "busy"})
	b.Start(b.inst)
	if _, err := b.profile(Request{Seconds: 10}); err == nil || !strings.Contains(err.Error(), "otra persona") {
		t.Error(err)
	}
	b.answers(map[string]string{"spark profiler start": "unknown"})
	if _, err := b.profile(Request{Seconds: 10}); err == nil || !strings.Contains(err.Error(), "no conoce spark") {
		t.Error(err)
	}
	// Cancelar no lo deja midiendo.
	b.answers(paperAnswers)
	b.s.Second = time.Minute
	tk, err := b.s.Profile(b.Ctx, b.inst, Request{Seconds: 10})
	if err != nil {
		t.Fatal(err)
	}
	b.Until("midiendo", func() bool { x, err := b.Tasks.Get(b.inst.ID(), tk.ID); return err == nil && x.Step == "Midiendo" })
	if err := b.Tasks.Cancel(b.inst.ID(), tk.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.Wait(b.inst.ID(), tk); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	b.s.Second = 5 * time.Millisecond
	if s, _ := b.s.Status(b.Ctx, b.inst); len(s.Reports) != 0 {
		t.Errorf("%+v", s.Reports)
	}
	if _, err := b.profile(Request{Seconds: 10}); err != nil {
		t.Errorf("después se puede volver a medir: %v", err)
	}
}

func TestWithoutSparkThereIsStillASummary(t *testing.T) {
	b := setup(t, "fabric")
	s, err := b.s.Status(b.Ctx, b.inst)
	if err != nil || s.Spark != SparkMissing || s.Online {
		t.Fatalf("%+v %v", s, err)
	}
	b.Start(b.inst)
	b.Until("consumo", func() bool { return b.inst.View().Metrics != nil })
	b.incidents = []doctor.Incident{{Rule: "lag", Title: "Va con retraso", LastAt: time.Now().Add(time.Hour)}, {Rule: "eula", Title: "otra cosa", LastAt: time.Now().Add(time.Hour)}}
	r, err := b.profile(Request{Seconds: 10})
	if err != nil || r.Source != "colmena" || r.Memory == nil || r.CPU == nil || r.State != "warn" || len(r.Incidents) != 1 || r.File != "" {
		t.Errorf("%+v %v", r, err)
	}
	if _, err := b.profile(Request{Seconds: 10, Share: true, AcceptUpload: true}); !fault.Is(err, fault.KindConflict) {
		t.Error(err)
	}

	// Instalarlo es un cambio como los demás: con copia, comprobación y marcha atrás.
	if _, err := b.s.Plan(b.Ctx, b.inst); err == nil {
		t.Error("en la tienda de mentira todavía no está")
	}
	b.Publish(lab.Release{ID: sparkID, Version: "1.10", Loader: "fabric"})
	plan, err := b.s.Plan(b.Ctx, b.inst)
	if err != nil || plan.Title != "Instalar spark" || len(plan.Changes) != 1 {
		t.Fatalf("%+v %v", plan, err)
	}
	u, tk, err := b.s.Updates.Run(b.Ctx, b.inst, plan, updates.RunOptions{User: "ana"})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Wait(b.inst.ID(), tk); err != nil {
		t.Fatal(err)
	}
	if u, err = b.s.Updates.Get(b.Ctx, b.inst.ID(), u.ID); err != nil || u.Status != updates.Done || !b.inst.Online() {
		t.Errorf("%+v %v", u, err)
	}
	if s, err := b.s.Status(b.Ctx, b.inst); err != nil || s.Spark != SparkInstalled {
		t.Errorf("%+v %v", s, err)
	}
}

func TestVerdicts(t *testing.T) {
	s := New(Options{})
	judge := func(n Numbers) Report {
		r := Report{Numbers: n}
		s.judge("x", &r)
		return r
	}
	for what, c := range map[string]struct {
		n            Numbers
		state, title string
	}{
		"lento":     {Numbers{TPS: &TPS{Last1m: 12}, Ticks1m: &Ticks{P95: 90}}, "bad", "12.0 TPS"},
		"justo":     {Numbers{TPS: &TPS{Last1m: 19}}, "warn", "algo justo"},
		"ciclos":    {Numbers{TPS: &TPS{Last1m: 20}, Ticks1m: &Ticks{P95: 60}}, "bad", "60 ms"},
		"sin holga": {Numbers{TPS: &TPS{Last1m: 20}, Ticks1m: &Ticks{P95: 45}}, "warn", "poco margen"},
		"tirón":     {Numbers{TPS: &TPS{Last1m: 20}, Ticks1m: &Ticks{P95: 5, Max: 900}}, "warn", "tirón"},
		"memoria":   {Numbers{TPS: &TPS{Last1m: 20}, Memory: &Memory{1900, 2048, 93}}, "warn", "memoria"},
		"pausas":    {Numbers{TPS: &TPS{Last1m: 20}, Collector: []Collector{{"G1 Young Generation", 9, 300, 2}}}, "warn", "Java para"},
		"nada":      {Numbers{}, "warn", "No se pudo"},
	} {
		if r := judge(c.n); r.State != c.state || !strings.Contains(r.Title, c.title) || c.state != "ok" && what != "ciclos" && what != "sin holga" && len(r.Advice) == 0 {
			t.Errorf("%s: %+v", what, r)
		}
	}
}
