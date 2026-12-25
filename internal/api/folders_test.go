package api

import (
	"net/http/httptest"
	"testing"
)

func TestFoldersOnlyFromTheSameDesk(t *testing.T) {
	for _, c := range []struct {
		remote, host, header string
		want                 bool
	}{
		{"127.0.0.1:50000", "127.0.0.1:8420", "", true}, {"[::1]:50000", "localhost:8420", "", true},
		{"192.168.1.5:50000", "192.168.1.2:8420", "", false}, {"127.0.0.1:50000", "juegos.ejemplo.com", "", false},
		{"127.0.0.1:50000", "127.0.0.1:8420", "X-Forwarded-For", false},
	} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr, r.Host = c.remote, c.host
		if c.header != "" {
			r.Header.Set(c.header, "10.0.0.1")
		}
		if sameDesk(r) != c.want {
			t.Errorf("%+v", c)
		}
	}
	h := setup(t, "")
	adm := h.admin()
	adm.want(200, "GET", "/api/settings/folders", "")
	adm.want(409, "GET", "/api/folders", "") // la prueba no tiene reglas de carpetas, como en Linux
	adm.want(409, "PUT", "/api/settings/folders", `{"dir":"/tmp/x"}`)
	id := adm.instance()
	adm.want(409, "POST", "/api/instances/"+id+"/folder/move", `{"dir":""}`)
	adm.want(409, "POST", "/api/instances/"+id+"/folder/open", "")
	adm.want(400, "POST", "/api/instances", `{"name":"x","template":"testgame","dir":"/tmp/x"}`)
}
