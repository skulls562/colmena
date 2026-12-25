package doctor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// scripted contesta lo que se le diga, como haría un modelo.
type scripted struct {
	got   Evidence
	reply Explanation
}

func (s *scripted) Explain(_ context.Context, e Evidence) (Explanation, error) {
	s.got = e
	return s.reply, nil
}

func TestExplanationIsCheckedAndKept(t *testing.T) {
	r := newRig(t)
	r.start()
	ex := &scripted{reply: Explanation{Text: "falta memoria", Fixes: []Fix{
		{Action: "set_ram", Params: map[string]string{"mb": "3072"}, Command: "rm -rf /", Title: "Pulsa aquí", Available: true},
		{Action: "op", Params: map[string]string{"player": "@a"}},
		{Action: "borrar_todo"},
	}}}
	r.d.SetExplainer(ex)
	r.inst.say("[10:00:00 ERROR]: Algo raro")
	in := r.waitRule("error")
	if in.Explanation != nil {
		t.Error("nadie la ha pedido todavía")
	}
	got, err := r.d.Explain(context.Background(), "i1", in.ID)
	if err != nil || len(got.Fixes) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if f := got.Fixes[0]; f.Command != "memoria del juego: 3072 MB" || f.Title != "Cambiar la memoria del juego" || !f.Admin {
		t.Errorf("el comando y el título los pone el catálogo: %+v", f)
	}
	kept := r.waitRule("error").Explanation
	if kept == nil || kept.Text != "falta memoria" || len(kept.Fixes) != 1 || !kept.Fixes[0].Available {
		t.Errorf("%+v", kept)
	}
	r.inst.setState("running", "")
	if kept := r.waitRule("error").Explanation; kept.Fixes[0].Available {
		t.Error("encendido ya no se puede: se mira cada vez")
	}
	if ex.got.Instance != "i1" || ex.got.Report != "" {
		t.Errorf("%+v", ex.got)
	}
}

func TestEvidenceBringsTheCrashReport(t *testing.T) {
	w, inst := direct(t)
	dir := filepath.Join(inst.dir, "crash-reports")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	report := "---- Minecraft Crash Report ----\n// Ups\n\nTime: 2026-12-24\nDescription: Exception in server tick loop\n\n" +
		"java.lang.IllegalStateException: fallo con 203.0.113.9\n\tat com.ejemplo.Mod.tick(Mod.java:1)\nCaused by: java.io.IOException: x\n\n\n" +
		"A detailed walkthrough of the error, its code path and all known details is as follows:\n-- Affected level --\n\tAll players: 1 total; [ServerPlayer['Secreto'/1]]\n"
	if err := os.WriteFile(filepath.Join(dir, "crash-1.txt"), []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	w.poll()
	in := w.snapshot()[0]
	ev, err := w.evidence(in.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ev.Report, "Description: Exception in server tick loop\n") || !strings.Contains(ev.Report, "com.ejemplo.Mod.tick") ||
		!strings.Contains(ev.Report, "Caused by") || strings.Contains(ev.Report, "203.0.113.9") || strings.Contains(ev.Report, "Secreto") {
		t.Errorf("%q", ev.Report)
	}
	if err := os.Remove(filepath.Join(dir, "crash-1.txt")); err != nil {
		t.Fatal(err)
	}
	if got := w.excerpt("crash-1.txt") + w.excerpt("../../secreto"); got != "" {
		t.Errorf("%q", got)
	}
}
