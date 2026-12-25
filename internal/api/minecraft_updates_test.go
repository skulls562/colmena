package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/library"
	"github.com/skulls562/colmena/internal/mc/mctest"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/templates"
)

func setupWithoutUpkeep(t *testing.T, withMinecraft, withLibrary bool) *harness {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	catalog, err := template.LoadCatalog(templates.FS)
	if err != nil {
		t.Fatal(err)
	}
	iso, err := isolate.New()
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	var logs safeBuffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := &harness{t: t, log: &logs, mc: mctest.New(t)}
	installer := install.New(h.mc.Client(), "Colmena/prueba")
	m, err := instance.NewManager(ctx, instance.Options{
		Store: db, Catalog: catalog, Isolator: iso, Installer: installer, Log: log, DataDir: dir, Exe: exe,
	})
	if err != nil {
		t.Fatal(err)
	}
	accounts, err := auth.New(db, bytes.Repeat([]byte{1}, 32), auth.Params{MemoryKB: 64, Time: 1, Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	tasks := task.NewRunner(log, m.PublishTask)
	backups, err := backup.New(backup.Options{Store: db, Manager: m, Tasks: tasks, Log: log, Dir: filepath.Join(dir, "copias")})
	if err != nil {
		t.Fatal(err)
	}
	var mcMod *server.Module
	if withMinecraft {
		mcMod = server.New(server.Options{
			DataDir: dir, UserAgent: "Colmena/prueba", Installer: installer, Isolator: iso, HTTP: h.mc.Client(),
			JavaHomes: func() []string { return h.javas },
		})
	}
	var shop *library.Library
	if withLibrary {
		shop, err = library.New(ctx, library.Options{DataDir: dir, UserAgent: "Colmena/prueba", Fetcher: installer, Settings: db, Sealer: accounts, HTTP: h.mc.Client()})
		if err != nil {
			t.Fatal(err)
		}
	}
	c, cancel := context.WithCancel(ctx)
	s, err := New(Options{
		Manager: m, Minecraft: mcMod, Library: shop, Auth: accounts, Tasks: tasks, Backups: backups,
		Store: db, Catalog: catalog, Log: log, Version: "prueba", Context: c,
		UI: fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.api, h.server, h.stop = s, httptest.NewServer(s), cancel
	t.Cleanup(func() {
		cancel()
		down, done := context.WithTimeout(ctx, patience)
		defer done()
		tasks.Shutdown()
		m.Shutdown(down)
		h.server.Close()
	})
	return h
}

func TestUpkeepRoutesReturn501WithoutUpkeep(t *testing.T) {
	cases := []struct {
		name      string
		minecraft bool
		library   bool
	}{
		{"sin_library", true, false},
		{"sin_minecraft", false, true},
		{"sin_ambos", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := setupWithoutUpkeep(t, tc.minecraft, tc.library)
			adm := h.admin()
			id := "cualquiera"
			if tc.minecraft {
				id = adm.minecraft()
			}
			base := "/api/instances/" + id + "/minecraft"
			endpoints := [][3]string{
				{"GET", base + "/updates", ""},
				{"POST", base + "/updates", `{"kind":"content","dry_run":true}`},
				{"GET", base + "/updates/u1", ""},
				{"POST", base + "/updates/u1/revert", ""},
				{"GET", base + "/staging", ""},
				{"POST", base + "/staging", `{"name":"prueba"}`},
				{"POST", base + "/staging/c1/promote", `{"dry_run":true}`},
				{"DELETE", base + "/staging/c1", ""},
				{"GET", "/api/minecraft/recipes", ""},
				{"POST", base + "/recipes/administrar/preview", `{}`},
				{"POST", base + "/recipes/administrar/apply", `{"confirm":"x"}`},
				{"GET", base + "/performance", ""},
				{"POST", base + "/performance/install", `{"dry_run":true}`},
				{"POST", base + "/performance/profile", `{"seconds":10}`},
			}
			for _, ep := range endpoints {
				r := adm.do(ep[0], ep[1], ep[2])
				if r.status != http.StatusNotImplemented || r.code() != "not_implemented" {
					t.Errorf("%s %s = %d %s; quería 501 not_implemented", ep[0], ep[1], r.status, r.body)
				}
			}
			if h.api.Recover(ctx) != nil {
				t.Error("Recover sin upkeep debe devolver nil")
			}
		})
	}
}
