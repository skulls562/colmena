package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

func TestBackupsFlow(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	base := "/api/instances/" + id
	op, view := h.member(adm, "opera", store.RoleOperator), h.member(adm, "mira", store.RoleViewer)
	op.want(200, "PUT", base+"/files/content", body(m{"path": "mundo/a.txt", "content": "original"}))
	op.want(202, "POST", base+"/start", "")
	op.state(id, instance.StateRunning)

	done := op.finish(id, op.do("POST", base+"/backups", `{"name":"Buena"}`))
	if done.Status != task.Done || done.Kind != "backup" || done.Ref == "" {
		t.Fatalf("%+v", done)
	}
	one := base + "/backups/" + done.Ref
	var b backup.Backup
	r := view.want(200, "GET", one, "")
	r.into(t, &b)
	if b.Status != backup.StatusReady || !b.Hot || b.Name != "Buena" || b.User != "opera" || strings.Contains(r.body, "copias") || strings.Contains(r.body, `"dir"`) {
		t.Errorf("%s", r.body)
	}
	if done := op.finish(id, op.do("POST", one+"/verify", "")); done.Status != task.Done {
		t.Errorf("%+v", done)
	}
	file := op.want(200, "GET", one+"/download", "")
	if int64(len(file.body)) != b.Size || !strings.Contains(file.header.Get("Content-Disposition"), ".tar.zst") {
		t.Errorf("%d de %d, %v", len(file.body), b.Size, file.header)
	}
	op.want(200, "PUT", base+"/files/content", body(m{"path": "mundo/a.txt", "content": "roto"}))
	if done := adm.finish(id, adm.do("POST", one+"/restore", `{"start_after":true}`)); done.Status != task.Done {
		t.Errorf("%+v", done)
	}
	if r := op.want(200, "GET", base+"/files/content?path=mundo/a.txt", ""); !strings.Contains(r.body, `"original"`) {
		t.Error(r.body)
	}
	op.state(id, instance.StateRunning)
	op.want(200, "PATCH", one, `{"pinned":true}`)
	op.want(403, "PATCH", one, `{"pinned":false}`)
	part := op.request("GET", one+"/download", "", func(r *http.Request) { r.Header.Set("Range", "bytes=0-") })
	if part.status != 206 || strings.Count(adm.want(200, "GET", "/api/audit", "").body, "backup.download") != 2 {
		t.Error("una descarga por trozos no quedó anotada")
	}
	op.want(400, "PATCH", one, `{"size":1}`)
	op.want(403, "DELETE", one, "")
	adm.want(204, "DELETE", one, "")
	adm.want(404, "DELETE", one, "")
	adm.want(404, "GET", one+"/download", "")
	adm.want(404, "POST", one+"/restore", "{}")
	if r := view.want(200, "GET", base+"/backups", ""); !strings.Contains(r.body, `"pre_restore"`) {
		t.Error(r.body)
	}

	if r := adm.want(200, "PUT", base+"/backups/settings", `{"keep":3}`); !strings.Contains(r.body, `"min_free_mb":1024`) || !strings.Contains(r.body, `"keep":3`) {
		t.Error(r.body)
	}
	if r := adm.want(400, "PUT", base+"/backups/settings", `{"dir":"\\\\servidor\\x"}`); !strings.Contains(r.body, `"field":"dir"`) {
		t.Error(r.body)
	}
	if r := adm.want(200, "GET", base+"/backups/settings", ""); !strings.Contains(r.body, `"keep":3`) {
		t.Error(r.body)
	}
	audit := adm.want(200, "GET", "/api/audit?limit=500", "").body
	for _, want := range []string{"backup.create", "backup.verify", "backup.download", "backup.restore", "backup.restore_end", "backup.update", "backup.delete", "backup.settings"} {
		if !strings.Contains(audit, `"`+want+`"`) {
			t.Errorf("la auditoría no tiene %s", want)
		}
	}
}

func TestSchedulesFlow(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	base := "/api/instances/" + id + "/schedules"
	op, view := h.member(adm, "opera", store.RoleOperator), h.member(adm, "mira", store.RoleViewer)
	if r := view.want(200, "GET", "/api/templates", ""); !strings.Contains(r.body, `"commands":[{"key":"say"`) || !strings.Contains(r.body, `"player_join"`) || !strings.Contains(r.body, `"saves_before_backup":true`) {
		t.Error(r.body)
	}
	var hook schedule.Webhook
	r := adm.want(201, "POST", "/api/webhooks", `{"name":"Discord","url":"https://discord.example/api/webhooks/1/clavesecreta"}`)
	r.into(t, &hook)
	if strings.Contains(r.body+adm.want(200, "GET", "/api/webhooks", "").body, "clavesecreta") {
		t.Error("la clave del aviso se devuelve")
	}
	var s schedule.Schedule
	adm.want(201, "POST", base, body(m{"name": "Noche", "trigger": m{"type": "cron", "cron": "0 4 * * *"},
		"steps": []m{{"action": "start"}, {"action": "command", "command": "say", "args": m{"text": "hola"}}}})).into(t, &s)
	if s.NextRunAt == nil || !s.Enabled {
		t.Errorf("%+v", s)
	}
	one := base + "/" + s.ID
	if r := adm.want(400, "POST", base, body(m{"name": "x", "trigger": m{"type": "interval", "every_s": 60}, "steps": []m{{"action": "command", "command": "op yo"}}})); !strings.Contains(r.body, `"field":"steps.command"`) {
		t.Error(r.body)
	}
	op.want(403, "PATCH", one, `{"enabled":false}`)
	var run schedule.Run
	op.want(202, "POST", one+"/run", "").into(t, &run)
	for deadline := time.Now().Add(patience); run.FinishedAt == nil; time.Sleep(10 * time.Millisecond) {
		var runs []schedule.Run
		view.want(200, "GET", one+"/runs", "").into(t, &runs)
		if run = runs[0]; time.Now().After(deadline) {
			t.Fatal("no terminó")
		}
	}
	if run.Status != schedule.RunOK || run.User != "opera" || run.Cause != schedule.CauseManual {
		t.Errorf("%+v", run)
	}
	op.state(id, instance.StateRunning)
	adm.want(200, "PATCH", one, body(m{"enabled": false, "steps": []m{{"action": "notify", "webhook": hook.ID, "message": "hola"}}}))
	if r := view.want(200, "GET", one, ""); !strings.Contains(r.body, `"next_run_at":null`) {
		t.Error(r.body)
	}
	adm.want(409, "DELETE", "/api/webhooks/"+hook.ID, "")
	adm.want(204, "DELETE", one, "")
	adm.want(404, "GET", one, "")
	adm.want(404, "GET", one+"/runs", "")
	adm.want(404, "POST", one+"/run", "")
	adm.want(204, "DELETE", "/api/webhooks/"+hook.ID, "")
	adm.want(404, "GET", "/api/instances/noexiste00/schedules", "")
	if r := view.want(200, "GET", base, ""); strings.TrimSpace(r.body) != "[]" {
		t.Error(r.body)
	}
	audit := adm.want(200, "GET", "/api/audit?limit=500", "").body
	for _, want := range []string{"webhook.create", "webhook.delete", "schedule.create", "schedule.update", "schedule.run", "schedule.delete"} {
		if !strings.Contains(audit, `"`+want+`"`) {
			t.Errorf("la auditoría no tiene %s", want)
		}
	}
	if strings.Contains(audit+h.log.String(), "clavesecreta") {
		t.Error("la clave del aviso quedó registrada")
	}
}
