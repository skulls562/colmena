package api

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/store"
)

func TestPerUserLimitSlidingWindow(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	l := &perUserLimit{max: 2, window: time.Minute, now: func() time.Time { return now }}
	for i := range 2 {
		if ok, _ := l.allow("ana"); !ok {
			t.Fatalf("la petición %d debía pasar", i+1)
		}
	}
	now = now.Add(20 * time.Second)
	ok, wait := l.allow("ana")
	if ok || wait != 40*time.Second {
		t.Fatalf("la tercera debía esperar 40 s: ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.allow("luis"); !ok {
		t.Error("otro usuario no debe notar el límite de ana")
	}
	now = now.Add(41 * time.Second)
	if ok, _ := l.allow("ana"); !ok {
		t.Error("pasada la ventana debía volver a pasar")
	}
	now = now.Add(2 * time.Minute)
	l.allow("luis")
	if len(l.seen) != 1 {
		t.Errorf("los usuarios inactivos se olvidan: %d", len(l.seen))
	}
}

func TestSourceRateLimit(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	h.api.sources.max = 3
	adm := h.admin()
	id := adm.minecraft()
	op := h.member(adm, "opera", store.RoleOperator)
	search := "/api/minecraft/content/search?q=main"

	for range 3 {
		op.want(200, "GET", search, "")
	}
	r := op.want(429, "GET", search, "")
	if r.code() != "too_many_requests" || !strings.Contains(r.body, "tiendas") {
		t.Errorf("mensaje: %s", r.body)
	}
	if secs, err := strconv.Atoi(r.header.Get("Retry-After")); err != nil || secs < 1 || secs > 61 {
		t.Errorf("Retry-After=%q", r.header.Get("Retry-After"))
	}
	// Todas las rutas que consultan tiendas comparten la cuenta del usuario.
	op.want(429, "GET", "/api/minecraft/modpacks/search?q=p", "")
	op.want(429, "GET", "/api/minecraft/content/modrinth/main", "")
	op.want(429, "POST", "/api/instances/"+id+"/content/update-all", `{"dry_run":true}`)
	// Otro usuario tiene su propia cuenta.
	adm.want(200, "GET", search, "")
	adm.want(200, "GET", search, "")
	adm.want(200, "GET", search, "")
	adm.want(429, "POST", "/api/minecraft/modpacks/preview", `{"id":"p"}`)
	// Lo que no sale a Internet no cuenta.
	op.want(200, "GET", "/api/instances/"+id+"/content?updates=false", "")
}
