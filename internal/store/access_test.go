package store

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

var (
	accessNow    = time.UnixMilli(1_800_000_000_000).UTC()
	accessLimits = AccessLimits{Pending: 30, PerIP: 3, Refresh: time.Minute}
)

func openWithInstance(t *testing.T) *Store {
	t.Helper()
	s := open(t)
	for _, id := range []string{"uno", "dos"} {
		if err := s.SaveInstance(ctx, InstanceRecord{ID: id, Config: []byte("{}"), CreatedAt: accessNow, UpdatedAt: accessNow}); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

var requestSeq int

func ask(t *testing.T, s *Store, name, ip string, at time.Time) bool {
	t.Helper()
	requestSeq++
	created, err := s.AddAccessRequest(ctx, "uno", AccessRequest{ID: fmt.Sprintf("r%d", requestSeq), Name: name, IP: ip, Via: "direct", FirstAt: at, LastAt: at}, accessLimits)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func pending(t *testing.T, s *Store) []AccessRequest {
	t.Helper()
	list, err := s.AccessRequests(ctx, "uno")
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func names(list []AccessRequest) []string {
	var out []string
	for _, r := range list {
		out = append(out, r.Name)
	}
	return out
}

func TestAccessRequestRetryKeepsItsPlace(t *testing.T) {
	s := openWithInstance(t)
	if !ask(t, s, "Real", "1.1.1.1", accessNow) || !ask(t, s, "Otro", "2.2.2.2", accessNow.Add(time.Second)) {
		t.Fatal("debían crearse")
	}
	if ask(t, s, "Real", "1.1.1.1", accessNow.Add(2*time.Second)) {
		t.Error("un reintento no es una solicitud nueva")
	}
	if ask(t, s, "Real", "1.1.1.1", accessNow.Add(2*time.Minute)) {
		t.Error("un reintento no es una solicitud nueva")
	}
	list := pending(t, s)
	if !slices.Equal(names(list), []string{"Otro", "Real"}) {
		t.Errorf("orden %v", names(list))
	}
	if list[1].Attempts != 2 || !list[1].LastAt.Equal(accessNow.Add(2*time.Minute)) || !list[1].FirstAt.Equal(accessNow) {
		t.Errorf("los reintentos seguidos no deben escribir y los separados sí: %+v", list[1])
	}
}

func TestAccessRequestFlood(t *testing.T) {
	s := openWithInstance(t)
	ask(t, s, "Real", "1.1.1.1", accessNow)
	for ip := range 20 {
		for n := range 5 {
			ask(t, s, fmt.Sprintf("spam%d_%d", ip, n), fmt.Sprintf("10.0.0.%d", ip), accessNow.Add(time.Second))
		}
	}
	list := pending(t, s)
	if len(list) != accessLimits.Pending || !slices.Contains(names(list), "Real") {
		t.Errorf("quedaron %d y la real está: %v", len(list), slices.Contains(names(list), "Real"))
	}
	perIP := map[string]int{}
	for _, r := range list {
		if perIP[r.IP]++; perIP[r.IP] > accessLimits.PerIP {
			t.Errorf("%s tiene %d", r.IP, perIP[r.IP])
		}
	}
	if other, _ := s.AccessRequests(ctx, "dos"); len(other) != 0 {
		t.Error("las solicitudes son de cada instancia")
	}
}

// TestRotatingAddressesDoNotPushOutAFriend cubre a quien cambia de dirección dentro de su red, que en
// IPv6 no cuesta nada, y a quien insiste frente a quien solo pasa una vez.
func TestRotatingAddressesDoNotPushOutAFriend(t *testing.T) {
	s := openWithInstance(t)
	ask(t, s, "Amiga", "2001:db8:aaaa:1::/64", accessNow)
	ask(t, s, "Insiste", "192.0.2.1", accessNow)
	ask(t, s, "Insiste", "192.0.2.1", accessNow.Add(2*time.Minute))
	for n := range 100 {
		ask(t, s, "spam", fmt.Sprintf("2001:db8:bbbb:%x::/64", n), accessNow.Add(time.Second))
	}
	if got := names(pending(t, s)); !slices.Contains(got, "Amiga") || !slices.Contains(got, "Insiste") {
		t.Errorf("%v", got)
	}
	for n := range 100 { // cada una de una red distinta: al menos queda quien insistió
		ask(t, s, "spam", fmt.Sprintf("10.%d.0.1", n), accessNow.Add(time.Second))
	}
	if got := names(pending(t, s)); !slices.Contains(got, "Insiste") {
		t.Errorf("%v", got)
	}
}

func TestInvitedRequestsSurviveAFlood(t *testing.T) {
	s := openWithInstance(t)
	add := func(id, ip string, invited bool, l AccessLimits) bool {
		created, err := s.AddAccessRequest(ctx, "uno", AccessRequest{ID: id, Name: id, IP: ip, Via: "tunnel", Invite: "Ana", Invited: invited, FirstAt: accessNow, LastAt: accessNow}, l)
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	two := AccessLimits{Pending: 2, PerIP: 3}
	add("inv1", "1.1.1.1", true, two)
	add("inv2", "1.1.1.1", true, two)
	if add("extra", "9.9.9.9", false, two) {
		// La nueva sin invitación es la única que se puede olvidar.
		t.Error("no cabía")
	}
	if add("inv3", "2.2.2.2", true, two) {
		t.Error("todas con invitación: cede la nueva")
	}
	list := pending(t, s)
	if len(list) != 2 || !list[0].Invited || list[0].Invite != "Ana" {
		t.Errorf("%+v", list)
	}
}

func TestApproveRejectAndRevoke(t *testing.T) {
	s := openWithInstance(t)
	for n := range 7 {
		at := accessNow.Add(time.Duration(n) * time.Second)
		ask(t, s, "Amigo", fmt.Sprintf("1.1.1.%d", n), at)
		if _, err := s.ApproveAccess(ctx, "uno", pending(t, s)[0].ID, "admin", at, 5); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.AllowedAccess(ctx, "uno")
	if err != nil || len(list) != 5 || list[0].IP != "1.1.1.6" || list[4].IP != "1.1.1.2" || list[0].By != "admin" {
		t.Errorf("%+v %v", list, err)
	}
	if ask(t, s, "Amigo", "1.1.1.6", accessNow) {
		t.Error("un aprobado no pide entrada")
	}
	ask(t, s, "Malo", "6.6.6.6", accessNow)
	id := pending(t, s)[0].ID
	if _, err := s.RejectAccess(ctx, "dos", id, accessNow, 500); !errors.Is(err, ErrNotFound) {
		t.Errorf("la solicitud es de otra instancia: %v", err)
	}
	if e, err := s.RejectAccess(ctx, "uno", id, accessNow, 500); err != nil || e.Name != "Malo" || e.IP != "6.6.6.6" {
		t.Errorf("%+v %v", e, err)
	}
	if ask(t, s, "Malo", "6.6.6.6", accessNow) || len(pending(t, s)) != 0 {
		t.Error("un rechazado no debe reaparecer")
	}
	if denied, err := s.DeniedAccess(ctx, "uno"); err != nil || len(denied) != 1 {
		t.Errorf("%+v %v", denied, err)
	}
	if err := errors.Join(s.ForgiveAccess(ctx, "uno", "Malo"), s.RevokeAccess(ctx, "uno", "Amigo")); err != nil {
		t.Error(err)
	}
	if !ask(t, s, "Malo", "6.6.6.6", accessNow) {
		t.Error("tras olvidar el rechazo debe poder pedir")
	}
	if list, _ := s.AllowedAccess(ctx, "uno"); len(list) != 0 {
		t.Errorf("%+v", list)
	}
	if err := s.RevokeAccess(ctx, "uno", "Amigo"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if _, err := s.ApproveAccess(ctx, "uno", "noexiste", "admin", accessNow, 5); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func TestDeniedListIsBounded(t *testing.T) {
	s := openWithInstance(t)
	for n := range 4 {
		ask(t, s, fmt.Sprintf("m%d", n), fmt.Sprintf("6.6.6.%d", n), accessNow)
		if _, err := s.RejectAccess(ctx, "uno", pending(t, s)[0].ID, accessNow.Add(time.Duration(n)*time.Second), 2); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := s.DeniedAccess(ctx, "uno"); len(list) != 2 || list[0].Name != "m3" {
		t.Errorf("%+v", list)
	}
}

func TestAccessSessionsAndPurge(t *testing.T) {
	s := openWithInstance(t)
	var last int64
	for n := range 4 {
		id, err := s.StartAccessSession(ctx, "uno", AccessSession{Name: "Ana", IP: "1.1.1.1", Via: "tunnel", StartedAt: accessNow.Add(time.Duration(n) * time.Hour)}, 3)
		if err != nil {
			t.Fatal(err)
		}
		last = id
	}
	if err := s.EndAccessSession(ctx, last, accessNow.Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	list, err := s.AccessSessions(ctx, "uno", 10)
	if err != nil || len(list) != 3 || list[0].EndedAt == nil || !list[0].EndedAt.Equal(accessNow.Add(5*time.Hour)) || list[1].EndedAt != nil || list[0].Via != "tunnel" {
		t.Errorf("%+v %v", list, err)
	}
	if _, err := s.StartAccessSession(ctx, "noexiste", AccessSession{Name: "Ana", StartedAt: accessNow}, 3); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	ask(t, s, "Vieja", "1.1.1.1", accessNow)
	if err := s.PurgeAccess(ctx, accessNow.Add(150*time.Minute), accessNow); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.AccessSessions(ctx, "uno", 10); len(list) != 1 || len(pending(t, s)) != 0 {
		t.Errorf("%+v", list)
	}
}

func TestAccessInvites(t *testing.T) {
	s := openWithInstance(t)
	invite := func(id string, until time.Time) error {
		return s.AddAccessInvite(ctx, "uno", AccessInvite{ID: id, CodeHash: "h" + id, Label: "Para Ana", By: "admin", CreatedAt: accessNow, ExpiresAt: until}, 2)
	}
	if err := errors.Join(invite("a", accessNow.Add(time.Hour)), invite("b", accessNow.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	if err := invite("c", accessNow.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Errorf("pasa del máximo: %v", err)
	}
	if list, err := s.AccessInvites(ctx, "uno", accessNow); err != nil || len(list) != 2 || list[0].Label != "Para Ana" || list[0].CodeHash != "" {
		t.Errorf("%+v %v", list, err)
	}
	if _, err := s.UseAccessInvite(ctx, "dos", "ha", accessNow); !errors.Is(err, ErrNotFound) {
		t.Errorf("es de otra instancia: %v", err)
	}
	if label, err := s.UseAccessInvite(ctx, "uno", "ha", accessNow); err != nil || label != "Para Ana" {
		t.Errorf("%q %v", label, err)
	}
	if _, err := s.UseAccessInvite(ctx, "uno", "ha", accessNow); !errors.Is(err, ErrNotFound) {
		t.Errorf("solo sirve una vez: %v", err)
	}
	if _, err := s.UseAccessInvite(ctx, "uno", "hb", accessNow.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Errorf("ya venció: %v", err)
	}
}

func TestInstanceTunnels(t *testing.T) {
	s := openWithInstance(t)
	if err := s.SetInstanceTunnel(ctx, InstanceTunnel{"uno", "amigos", true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetInstanceTunnel(ctx, InstanceTunnel{"dos", "amigos", true}); !errors.Is(err, ErrDuplicate) {
		t.Errorf("nombre repetido: %v", err)
	}
	if err := s.SetInstanceTunnel(ctx, InstanceTunnel{"noexiste", "otro", true}); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if err := s.SetInstanceTunnel(ctx, InstanceTunnel{"uno", "panas", false}); err != nil {
		t.Fatal(err)
	}
	if list, err := s.InstanceTunnels(ctx); err != nil || len(list) != 1 || list[0] != (InstanceTunnel{"uno", "panas", false}) {
		t.Errorf("%+v %v", list, err)
	}
	if err := s.DeleteInstance(ctx, "uno"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.InstanceTunnels(ctx); len(list) != 0 {
		t.Errorf("borrar la instancia deja su túnel: %+v", list)
	}
}
