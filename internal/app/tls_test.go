package app

import (
	"bytes"
	"crypto/tls"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func own(t *testing.T, dir string, now time.Time, names ...string) *tls.Certificate {
	t.Helper()
	cert, err := ownCertificate(dir, names, now, quiet())
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func TestOwnCertificate(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	openToEveryone(t, dir)
	first := own(t, dir, now, "localhost", "127.0.0.1", "192.168.1.5")
	leaf := first.Leaf
	for _, name := range []string{"localhost", "127.0.0.1", "192.168.1.5"} {
		if err := leaf.VerifyHostname(name); err != nil {
			t.Error(err)
		}
	}
	// Quien confíe en él no debe confiar en nada más: no puede firmar otros certificados.
	if leaf.IsCA || !leaf.BasicConstraintsValid {
		t.Error("el certificado no puede ser una autoridad")
	}
	// Apple rechaza los de más de 825 días y los navegadores, los de más de 398.
	if life := leaf.NotAfter.Sub(leaf.NotBefore); life > 398*24*time.Hour {
		t.Errorf("dura %v", life)
	}
	if !closedToOthers(t, filepath.Join(dir, httpsKeyFile)) {
		t.Error("la clave queda abierta a otras cuentas")
	}
	if err := onlyOurs(dir); err != nil {
		t.Error(err)
	}
	same := func(a, b *tls.Certificate) bool { return fingerprint(a) == fingerprint(b) }
	if again := own(t, dir, now, "localhost", "192.168.1.5"); !same(first, again) {
		t.Error("cambió sin motivo: quien ya aceptó la huella vuelve a ver el aviso")
	}
	if early := own(t, dir, leaf.NotAfter.Add(-renewBefore-time.Hour), "localhost"); !same(first, early) {
		t.Error("se renovó antes de tiempo")
	}
	// Una dirección nueva obliga a otro, que conserva las de antes: volver a la red anterior no lo cambia.
	moved := own(t, dir, now, "localhost", "10.0.0.7")
	if same(first, moved) || moved.Leaf.VerifyHostname("10.0.0.7") != nil || moved.Leaf.VerifyHostname("192.168.1.5") != nil {
		t.Errorf("%v %v", moved.Leaf.DNSNames, moved.Leaf.IPAddresses)
	}
	if back := own(t, dir, now, "localhost", "192.168.1.5"); !same(moved, back) {
		t.Error("cambió al volver a la red de antes")
	}
	later := moved.Leaf.NotAfter.Add(-renewBefore + time.Hour)
	renewed := own(t, dir, later, "localhost")
	if same(moved, renewed) || !renewed.Leaf.NotAfter.After(later.Add(300*24*time.Hour)) || renewed.Leaf.VerifyHostname("10.0.0.7") == nil {
		t.Errorf("renovado hasta %v con %v", renewed.Leaf.NotAfter, renewed.Leaf.IPAddresses)
	}
	if again := own(t, dir, later, "localhost"); !same(renewed, again) {
		t.Error("el renovado no quedó guardado")
	}
	write(t, filepath.Join(dir, httpsCertFile), "roto")
	if fixed := own(t, dir, later, "localhost"); same(renewed, fixed) {
		t.Error("un certificado dañado se cambia por otro")
	}
}

func TestCertificateNames(t *testing.T) {
	names := certificateNames(net.ParseIP("fd00::5"), &url.URL{Host: "Juegos.Ejemplo.com:8420"}, "mi-equipo")
	for _, want := range []string{"localhost", "127.0.0.1", "::1", "mi-equipo", "mi-equipo.local", "fd00::5", "juegos.ejemplo.com"} {
		if !slices.Contains(names, want) {
			t.Errorf("falta %s en %v", want, names)
		}
	}
	odd := certificateNames(net.IPv4zero, nil, "PC de Ñoño")
	if slices.ContainsFunc(odd, func(n string) bool { return strings.Contains(n, "ñ") || n == "0.0.0.0" }) {
		t.Errorf("%v", odd)
	}
	own(t, t.TempDir(), time.Now(), odd...)
}

func TestCertificateChangesWhileRunning(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	var log bytes.Buffer
	c, err := newCertificates(Config{HTTPS: true, Log: slog.New(slog.NewTextHandler(&log, nil))}, dir, net.IPv4(127, 0, 0, 1), nil)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return now }
	get := func() string {
		t.Helper()
		cert, err := c.get(nil)
		if err != nil {
			t.Fatal(err)
		}
		return fingerprint(cert)
	}
	first := get()
	now = now.Add(24 * time.Hour)
	if get() != first {
		t.Error("cambió sin motivo")
	}
	now = now.Add(certificateLife)
	second := get()
	if second == first || !strings.Contains(log.String(), second) {
		t.Errorf("sin renovar o sin decir la huella nueva: %s", log.String())
	}
}

func TestOwnersCertificate(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	first, second := own(t, a, time.Now(), "juegos.ejemplo.com"), own(t, b, time.Now(), "juegos.ejemplo.com")
	crt, key := filepath.Join(a, httpsCertFile), filepath.Join(a, httpsKeyFile)
	data := t.TempDir()
	open := func(crt, key string) (*certificates, error) {
		return newCertificates(Config{TLSCert: crt, TLSKey: key, Log: quiet()}, data, nil, nil)
	}
	for _, bad := range [][2]string{{crt, ""}, {"", key}, {crt, filepath.Join(b, httpsKeyFile)}, {filepath.Join(a, "no-existe"), key}} {
		if _, err := open(bad[0], bad[1]); err == nil || !strings.Contains(err.Error(), "--tls-") {
			t.Errorf("%v: %v", bad, err)
		}
	}
	c, err := open(crt, key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	c.now = func() time.Time { return now }
	check := func(want *tls.Certificate, why string) {
		t.Helper()
		now = now.Add(time.Hour)
		if got, err := c.get(nil); err != nil || fingerprint(got) != fingerprint(want) {
			t.Errorf("%s: %v", why, err)
		}
	}
	check(first, "el del dueño")
	// Quien lo renueva cambia un archivo y luego el otro: a medias sigue valiendo el anterior.
	copyFile(t, filepath.Join(b, httpsCertFile), crt)
	check(first, "a medio cambiar")
	copyFile(t, filepath.Join(b, httpsKeyFile), key)
	check(second, "renovado")
	// Añadir el certificado intermedio que faltaba no cambia la huella, pero también hay que servirlo.
	leaf, err := os.ReadFile(crt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(crt, append(leaf, leaf...), 0o600); err != nil {
		t.Fatal(err)
	}
	check(second, "con intermedios")
	if got, _ := c.get(nil); len(got.Certificate) != 2 {
		t.Error("sigue la cadena de antes")
	}
	if entries, err := os.ReadDir(data); err != nil || len(entries) != 0 {
		t.Errorf("con uno propio no se crea otro: %v %v", entries, err)
	}
	if none, err := newCertificates(Config{Log: quiet()}, data, nil, nil); none != nil || err != nil {
		t.Errorf("sin pedirlo no hay HTTPS: %v %v", none, err)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPlainPublicURLWithHTTPS(t *testing.T) {
	if err := checkPublicScheme(&url.URL{Scheme: "http", Host: "x"}, true); err == nil {
		t.Error("una dirección externa sin cifrar no encaja con HTTPS propio: ninguna petición pasaría la comprobación de Origin")
	}
	for _, u := range []*url.URL{nil, {Scheme: "https", Host: "x"}} {
		if err := checkPublicScheme(u, true); err != nil {
			t.Error(err)
		}
	}
}
