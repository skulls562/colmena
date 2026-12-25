package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestServeHTTPS entra como un navegador que confía en el certificado: cookie, Origin y WebSocket cifrados.
func TestServeHTTPS(t *testing.T) {
	dir := t.TempDir()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var out output
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--https", "--listen", "127.0.0.1:0", "--data", dir}, nil, &out, &out)
	}()
	address := regexp.MustCompile(`https://127\.0\.0\.1:\d+`)
	code := regexp.MustCompile(`una vez\): (\S+)`)
	wait(t, func() bool { return code.MatchString(out.String()) })
	base := address.FindString(out.String())

	pem, err := os.ReadFile(filepath.Join(dir, "colmena-https.crt"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}}
	call := func(method, path, origin, body string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp, string(data)
	}

	resp, _ := call("GET", "/api/health", base, "")
	sum := strings.ReplaceAll(fmt.Sprintf("% X", sha256.Sum256(resp.TLS.PeerCertificates[0].Raw)), " ", ":")
	if resp.StatusCode != 200 || !strings.Contains(out.String(), sum) {
		t.Errorf("%d, falta la huella %s en %s", resp.StatusCode, sum, out.String())
	}
	plain := "http" + strings.TrimPrefix(base, "https")
	setup := `{"username":"admin","password":"` + password + `","setup_code":"` + code.FindStringSubmatch(out.String())[1] + `"}`
	if resp, body := call("POST", "/api/setup", plain, setup); resp.StatusCode != 403 {
		t.Errorf("Origin sin cifrar = %d %s", resp.StatusCode, body)
	}
	resp, body := call("POST", "/api/setup", base, setup)
	cookie := resp.Header.Get("Set-Cookie")
	if resp.StatusCode != 201 || !strings.HasPrefix(cookie, "__Host-colmena_session=") || !strings.Contains(cookie, "; Secure") {
		t.Fatalf("%d %s %s", resp.StatusCode, cookie, body)
	}
	if resp, body := call("GET", "/api/me", base, ""); resp.StatusCode != 200 || strings.Contains(body, "warning") {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
	_, body = call("POST", "/api/instances", base, `{"name":"Mundo","template":"testgame"}`)
	id := regexp.MustCompile(`"id":"(\w+)"`).FindStringSubmatch(body)
	if id == nil {
		t.Fatal(body)
	}
	console := "wss" + strings.TrimPrefix(base, "https") + "/api/instances/" + id[1] + "/console"
	for origin, ok := range map[string]bool{base: true, plain: false} {
		conn, _, err := websocket.Dial(ctx, console, &websocket.DialOptions{HTTPClient: client, HTTPHeader: http.Header{"Origin": {origin}}})
		if (err == nil) != ok {
			t.Errorf("consola desde %s: %v", origin, err)
		}
		if err == nil {
			if _, _, err := conn.Read(ctx); err != nil {
				t.Error(err)
			}
			_ = conn.CloseNow()
		}
	}
	// «Abrir Colmena» sabe por esta respuesta que el puerto cifra.
	if resp, err := http.Get(plain + "/api/health"); err != nil || resp.StatusCode != 400 {
		t.Errorf("sin cifrar: %v %v", resp, err)
	} else {
		resp.Body.Close()
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no se apagó")
	}
}
