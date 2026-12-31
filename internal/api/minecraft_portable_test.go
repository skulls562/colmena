package api

import (
	"encoding/json"
	"strings"
	"testing"
)

type importReply struct {
	importView
	Error apiError
}

func TestExportAndImportASet(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	adm := h.admin()
	ana, luis := h.member(adm, "ana", "viewer"), h.member(adm, "luis", "viewer")
	var x setReply
	ana.want(201, "POST", "/api/minecraft/sets", `{"name":"Lo de siempre","software":"paper","mc_version":"26.3","items":[{"source":"modrinth","id":"main","version_id":"mainv1","enabled":false}]}`).into(t, &x)

	file := ana.want(200, "GET", "/api/minecraft/sets/"+x.ID+"/export", "")
	var raw json.RawMessage
	file.into(t, &raw)
	for _, private := range []string{x.ID, "ana", `"name":"Main"`, "icon"} {
		if strings.Contains(string(raw), private) {
			t.Errorf("el archivo lleva %q: %s", private, raw)
		}
	}
	luis.want(404, "GET", "/api/minecraft/sets/"+x.ID+"/export", "")

	var p importReply
	luis.send("/api/minecraft/sets/import", "perfil.json", raw).into(t, &p)
	if p.Format != "colmena" || p.Name != "Lo de siempre" || len(p.Items) != 1 || p.Items[0].Name != "Main" || p.Items[0].VersionID != "mainv1" || p.Items[0].Enabled || len(p.LeftOut) != 0 {
		t.Fatalf("%+v", p)
	}
	var list struct{ Sets []setView }
	if luis.want(200, "GET", "/api/minecraft/sets", "").into(t, &list); len(list.Sets) != 0 {
		t.Error("la vista previa no debe crear nada")
	}
	if r := luis.send("/api/minecraft/sets/import", "x.json", []byte(`{"url":"x"}`)); r.status != 400 {
		t.Errorf("un archivo cualquiera: %d", r.status)
	}
}

func TestImportMrpack(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	ana := h.member(h.admin(), "ana", "viewer")
	sum := sha512Of([]byte("uno"))
	h.mc.Set(modrinthAPI+"version_files", []byte(`{"`+sum+`":{"id":"mainv1","project_id":"main","version_number":"1.0"}}`))
	h.mc.Set(modrinthAPI+"projects", []byte(`[{"id":"main","slug":"main","title":"Main","project_type":"mod"}]`))
	file := func(path, sum string) string {
		return `{"path":"` + path + `","hashes":{"sha512":"` + sum + `"},"downloads":["https://cdn.modrinth.com/data/x.jar"],"fileSize":3}`
	}
	pack := zipped(t, map[string]string{"modrinth.index.json": `{"formatVersion":1,"game":"minecraft","versionId":"1","name":"Aventura","dependencies":{"minecraft":"26.3","fabric-loader":"0.17.0"},"files":[` +
		file("mods/main.jar", sum) + "," + file("mods/casero.jar", sha512Of([]byte("dos"))) + `]}`})
	var p importReply
	ana.send("/api/minecraft/sets/import", "a.mrpack", pack).into(t, &p)
	if p.Format != "mrpack" || p.Name != "Aventura" || p.Software != "fabric" || len(p.Items) != 1 || p.Items[0].ID != "main" || len(p.LeftOut) != 1 || p.LeftOut[0].Name != "casero.jar" {
		t.Fatalf("%+v", p)
	}
}
