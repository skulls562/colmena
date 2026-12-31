package api

import (
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/instance"
)

func TestToggleContent(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	adm := h.admin()
	id := adm.minecraft()
	op := h.editor(adm, "opera")
	base := "/api/instances/" + id + "/content"
	op.want(201, "POST", base, `{"source":"modrinth","content_id":"main"}`)

	h.member(adm, "mira", "viewer").want(403, "POST", base+"/toggle", `{"items":[{"id":"main"}],"enabled":false}`)
	for body, status := range map[string]int{
		`{"items":[{"id":"main"}]}`:                         400, // sin decir qué se quiere
		`{"items":[],"enabled":false}`:                      400,
		`{"items":[{"id":"nada"}],"enabled":false}`:         404,
		`{"items":[{"id":"lib"}],"enabled":false}`:          409, // Main lo necesita
		`{"items":[{"id":"main"}],"enabled":false,"mas":1}`: 400,
	} {
		if r := op.do("POST", base+"/toggle", body); r.status != status {
			t.Errorf("%s: %d %s", body, r.status, r.body)
		}
	}
	var out struct {
		Changed  []itemView
		Warnings []string
	}
	op.want(200, "POST", base+"/toggle", `{"items":[{"source":"modrinth","id":"main"},{"id":"lib"}],"enabled":false}`).into(t, &out)
	if len(out.Changed) != 2 || out.Changed[0].Enabled || !strings.HasSuffix(out.Changed[0].File, ".jar.disabled") {
		t.Fatalf("%+v", out)
	}
	op.want(200, "POST", base+"/toggle", `{"items":[{"id":"main"}],"enabled":true}`).into(t, &out)
	if len(out.Changed) != 2 || !out.Changed[1].Enabled || len(out.Warnings) != 1 {
		t.Fatalf("%+v", out)
	}
	var list struct {
		Items []itemView
		Undo  *struct{ Action string }
	}
	op.want(200, "POST", base+"/rollback", "").into(t, &list)
	if len(list.Items) != 2 || list.Items[0].Enabled || list.Undo == nil || list.Undo.Action != "disable" {
		t.Errorf("%+v", list)
	}
	op.want(202, "POST", "/api/instances/"+id+"/start", "")
	op.state(id, instance.StateRunning)
	if r := op.do("POST", base+"/toggle", `{"items":[{"id":"main"}],"enabled":true}`); r.status != 409 || !strings.Contains(r.body, "apaga el servidor") {
		t.Errorf("%d %s", r.status, r.body)
	}
	entries := adm.audit().body
	for _, want := range []string{"content.disable", "content.enable", "Main 1.0, Lib 1.0"} {
		if !strings.Contains(entries, want) {
			t.Errorf("la auditoría no tiene %q", want)
		}
	}
}
