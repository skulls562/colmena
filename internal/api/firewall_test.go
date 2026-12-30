package api

import (
	"context"
	"testing"

	"github.com/skulls562/colmena/internal/store"
)

type fakeFirewall struct{ allowed bool }

func (f *fakeFirewall) Allowed(context.Context, []int) (bool, error) { return f.allowed, nil }
func (f *fakeFirewall) Allow(context.Context, []int) error           { f.allowed = true; return nil }

func TestFirewallAsksOnceAndOnlyForAdmins(t *testing.T) {
	h := setup(t, "")
	admin := h.admin()
	var v firewallView
	admin.want(200, "GET", "/api/host/firewall", "").into(t, &v)
	if v.Supported {
		t.Fatal("sin Firewall no hay nada que ofrecer")
	}
	admin.want(409, "POST", "/api/host/firewall", "")
	h.api.Firewall = &fakeFirewall{}
	admin.want(200, "GET", "/api/host/firewall", "").into(t, &v)
	if !v.Supported || v.Allowed || v.Asked || !v.Local {
		t.Fatalf("%+v", v)
	}
	h.member(admin, "operador", store.LevelOperator).want(403, "POST", "/api/host/firewall", "")
	admin.want(202, "POST", "/api/host/firewall", "")
	admin.want(200, "GET", "/api/host/firewall", "").into(t, &v)
	if !v.Allowed || !v.Asked {
		t.Fatalf("%+v", v)
	}
}
