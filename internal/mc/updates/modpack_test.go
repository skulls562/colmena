package updates

import (
	"bytes"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/mctest/lab"
)

func pack(t *testing.T, version, loader string, files map[string]string) []byte {
	all := map[string]string{"modrinth.index.json": `{"formatVersion":1,"game":"minecraft","versionId":"` + version + `","name":"Mi pack","files":[],"dependencies":{"minecraft":"26.3","` + loader + `":"0.20.1"}}`}
	for name, body := range files {
		all[name] = body
	}
	return lab.Zip(t, all)
}

func TestModpackOnTop(t *testing.T) {
	l := lab.New(t)
	l.Fabric()
	b := &bench{l, newEngine(l), l.Server("fabric", "26.3"), t}
	have := b.version()
	b.Publish(lab.Release{ID: "Mio", Version: "1.0", Loader: "fabric"})
	b.install("Mio")
	b.Write(b.inst, "config/uno.txt", "de antes")
	b.Write(b.inst, "world/partida.txt", "mundo")

	receive := func(body []byte) string {
		t.Helper()
		p, err := b.Modpacks.Receive(b.Ctx, "ana", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		return p.Token
	}
	uno := string(lab.Jar(t, "fabric", "uno", "1", ""))
	token := receive(pack(t, "2.0", "fabric-loader", map[string]string{"overrides/mods/uno.jar": uno, "overrides/config/uno.txt": "del pack", "overrides/start.sh": "#!/bin/sh\n",
		"overrides/mods/cliente.jar": string(lab.Zip(t, map[string]string{"fabric.mod.json": `{"id":"cliente","version":"1","environment":"client"}`}))}))
	r := Request{Kind: Modpack, Owner: "ana", Token: token}
	p := b.preview(r)
	if p.Token != token || !strings.Contains(risks(p), "mods_replaced:confirm") || !strings.Contains(risks(p), "client_left_out:info") || p.Title != "Instalar Mi pack 2.0" || len(p.Notes) == 0 {
		t.Fatalf("%+v", p)
	}
	accept := RunOptions{}
	for _, x := range p.Risks {
		accept.Accept = append(accept.Accept, x.ID)
	}
	u, err := b.do(r, accept)
	if err != nil || u.Status != Done || b.Jars(b.inst) != "uno.jar" || b.Read(b.inst, "config/uno.txt") != "del pack" || b.Read(b.inst, "start.sh") != "" || content.PackOf(b.inst.Dir()).Version != "2.0" {
		t.Fatalf("%+v %v %s", u, err, b.Jars(b.inst))
	}
	if u, err = b.undo(u.ID); err != nil || b.Jars(b.inst) != "Mio-1.0.jar" || b.Read(b.inst, "config/uno.txt") != "de antes" || content.PackOf(b.inst.Dir()) != nil || b.version() != have {
		t.Fatalf("%+v %v %s", u, err, b.Jars(b.inst))
	}

	if _, err := b.Plan(b.Ctx, b.inst, Request{Kind: Modpack, Owner: "ana", Token: receive(pack(t, "1", "neoforge", nil))}); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "servidor nuevo") {
		t.Errorf("de otro cargador no: %v", err)
	}
	// Uno que no arranca se queda apagado hasta que la persona decide.
	bad := receive(pack(t, "3.0", "fabric-loader", map[string]string{"overrides/mods/uno.jar": string(lab.Jar(t, "fabric", "uno", "1", lab.Kills))}))
	u, err = b.do(Request{Kind: Modpack, Owner: "ana", Token: bad}, accept)
	if err == nil || u.Status != Failed || b.Jars(b.inst) != "uno.jar" {
		t.Fatalf("%+v %v", u, err)
	}
	if _, err = b.undo(u.ID); err != nil || b.Jars(b.inst) != "Mio-1.0.jar" {
		t.Errorf("%v %s", err, b.Jars(b.inst))
	}
}
