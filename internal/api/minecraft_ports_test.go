package api

import (
	"net"
	"strconv"
	"testing"

	"github.com/skulls562/colmena/internal/store"
)

func TestSuggestMinecraftPort(t *testing.T) {
	h := setup(t, "")
	admin := h.admin()
	suggest := func(path string) int {
		var v struct{ Port int }
		admin.want(200, "GET", path, "").into(t, &v)
		return v.Port
	}
	first := suggest("/api/minecraft/ports/suggest")
	if first < 25565 {
		t.Fatalf("puerto %d", first)
	}
	// Otro programa ocupa el sugerido: se propone otro.
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(first)))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	second := suggest("/api/minecraft/ports/suggest")
	if second <= first {
		t.Errorf("sugirió %d con %d ocupado", second, first)
	}
	// No sirve para sondear puertos: lo que mande quien llama se ignora.
	if got := suggest("/api/minecraft/ports/suggest?port=22&from=1&host=example.com"); got != second {
		t.Errorf("los parámetros cambian la respuesta: %d", got)
	}
	// Los de otras instancias tampoco se proponen, aunque estén apagadas.
	admin.want(201, "POST", "/api/instances", `{"name":"Uno","template":"testgame","ports":{"game":`+strconv.Itoa(second)+`}}`)
	if got := suggest("/api/minecraft/ports/suggest"); got <= second {
		t.Errorf("sugirió %d, que es de otra instancia", got)
	}
	h.member(admin, "operador", store.LevelOperator).want(403, "GET", "/api/minecraft/ports/suggest", "")
}
