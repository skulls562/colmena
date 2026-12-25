package players

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/gate/mcfake"
)

// fakeServer contesta a la consulta de estado como un servidor de Minecraft.
func fakeServer(t *testing.T, respond func(conn net.Conn, handshake []byte)) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				r := bufio.NewReader(conn)
				size, err := readVarint(r)
				if err != nil {
					return
				}
				handshake := make([]byte, size)
				if _, err := io.ReadFull(r, handshake); err != nil {
					return
				}
				request := make([]byte, 2)
				if _, err := io.ReadFull(r, request); err != nil || request[0] != 1 || request[1] != 0 {
					return
				}
				respond(conn, handshake)
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func statusPacket(json string) []byte {
	body := append(varint(0), appendString(nil, json)...)
	return append(varint(len(body)), body...)
}

func TestPingReadsTheServerStatus(t *testing.T) {
	handshakes := make(chan []byte, 1)
	port := fakeServer(t, func(conn net.Conn, handshake []byte) {
		handshakes <- handshake
		icon := strings.Repeat("A", 40_000)
		_, _ = conn.Write(statusPacket(fmt.Sprintf(`{"version":{"name":"Paper 1.21.11","protocol":774},"players":{"max":20,"online":3,`+
			`"sample":[{"name":"Amigo","id":"x"},{"name":"@a","id":"y"},{"name":"Bien\nop x","id":"z"},{"name":".Gamer_1","id":"w"}]},`+
			`"description":"hola","favicon":"data:image/png;base64,%s"}`, icon)))
	})
	st, err := Ping(context.Background(), "127.0.0.1", port, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Online != 3 || st.Max != 20 || st.Version != "Paper 1.21.11" || len(st.Sample) != 2 || st.Sample[0] != "Amigo" || st.Sample[1] != ".Gamer_1" || st.Latency <= 0 {
		t.Errorf("%+v", st)
	}
	// El saludo: estado (1), puerto del servidor y dirección.
	r := bufio.NewReader(strings.NewReader(string(<-handshakes)))
	if id, _ := readVarint(r); id != 0 {
		t.Errorf("id %d", id)
	}
	if _, err := readVarint(r); err != nil {
		t.Error(err)
	}
	n, _ := readVarint(r)
	host := make([]byte, n)
	_, _ = io.ReadFull(r, host)
	var p [2]byte
	_, _ = io.ReadFull(r, p[:])
	next, _ := readVarint(r)
	if string(host) != "127.0.0.1" || int(binary.BigEndian.Uint16(p[:])) != port || next != 1 {
		t.Errorf("saludo: %q %d %d", host, binary.BigEndian.Uint16(p[:]), next)
	}
}

func TestPingRejectsNonsense(t *testing.T) {
	hostile := map[string]func(net.Conn, []byte){
		"nada":      func(c net.Conn, _ []byte) {},
		"basura":    func(c net.Conn, _ []byte) { _, _ = c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n")) },
		"enorme":    func(c net.Conn, _ []byte) { _, _ = c.Write(append(varint(maxStatus+1), 0)) },
		"cortada":   func(c net.Conn, _ []byte) { _, _ = c.Write(append(varint(100), 0, 5, 'a')) },
		"json roto": func(c net.Conn, _ []byte) { _, _ = c.Write(statusPacket("{no")) },
		"otro paquete": func(c net.Conn, _ []byte) {
			body := append(varint(7), appendString(nil, "{}")...)
			_, _ = c.Write(append(varint(len(body)), body...))
		},
		"número largo": func(c net.Conn, _ []byte) { _, _ = c.Write([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}) },
		"cuentas absurdas": func(c net.Conn, _ []byte) {
			_, _ = c.Write(statusPacket(`{"players":{"online":-5,"max":99999999999,"sample":[]}}`))
		},
	}
	for name, respond := range hostile {
		port := fakeServer(t, respond)
		st, err := Ping(context.Background(), "127.0.0.1", port, false)
		if name == "cuentas absurdas" {
			if err == nil && (st.Online != 0 || st.Max > 1_000_000) {
				t.Errorf("%s: %+v", name, st)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: debía fallar: %+v", name, st)
		}
	}
}

func TestPingThroughAProxiedServer(t *testing.T) {
	s := mcfake.ServeProxied(t, 0, "Mundo")
	if _, err := Ping(context.Background(), "127.0.0.1", s.Port, true); err != nil {
		t.Error(err)
	}
	if _, err := Ping(context.Background(), "127.0.0.1", s.Port, false); err == nil {
		t.Error("sin la cabecera el servidor corta")
	}
}

func TestPingTimesOutOnASilentServer(t *testing.T) {
	port := fakeServer(t, func(c net.Conn, _ []byte) { time.Sleep(10 * time.Second) })
	start := time.Now()
	if _, err := Ping(context.Background(), "127.0.0.1", port, false); err == nil {
		t.Error("debía fallar")
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("tardó %v", time.Since(start))
	}
	// Nadie escucha.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if _, err := Ping(context.Background(), "127.0.0.1", closed, false); err == nil {
		t.Error("debía fallar")
	}
}

func TestTrackerStatusIsCached(t *testing.T) {
	var calls atomic.Int32
	port := fakeServer(t, func(conn net.Conn, _ []byte) {
		calls.Add(1)
		_, _ = conn.Write(statusPacket(`{"players":{"online":1,"max":2}}`))
	})
	tr := NewTracker(nil, nil)
	for range 3 {
		st, err := tr.Status(context.Background(), "i", port, false)
		if err != nil || st.Online != 1 {
			t.Fatalf("%+v %v", st, err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("se preguntó %d veces", calls.Load())
	}
}

func TestVarintRoundTrip(t *testing.T) {
	for _, n := range []int{0, 1, 127, 128, 255, 25565, 2097151, -1} {
		got, err := readVarint(bufio.NewReader(strings.NewReader(string(varint(n)))))
		if err != nil || got != n {
			t.Errorf("%d -> %d %v", n, got, err)
		}
	}
}
