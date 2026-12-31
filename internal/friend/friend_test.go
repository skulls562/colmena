package friend

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"testing"
)

func person(t *testing.T) Identity {
	t.Helper()
	i, err := New()
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func boxed(t *testing.T, to Public, text []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	s, err := Seal(&out, to)
	if err != nil {
		t.Fatal(err)
	}
	// A trozos raros, como lo escribe un compresor.
	for rest := text; len(rest) > 0; {
		n := min(len(rest), 7001)
		if _, err := s.Write(rest[:n]); err != nil {
			t.Fatal(err)
		}
		rest = rest[n:]
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestIdentitySurvivesStorage(t *testing.T) {
	a := person(t)
	b, err := Load(a.Secret())
	if err != nil || a.Public() != b.Public() {
		t.Fatalf("%v", err)
	}
	for _, bad := range []string{"", "!!", a.Secret()[4:]} {
		if _, err := Load(bad); err == nil {
			t.Errorf("admite %q", bad)
		}
	}
}

func TestCodeRoundTripAndMistakes(t *testing.T) {
	p := person(t).Public()
	code := p.Code()
	messy := " " + strings.ToUpper(code[:40]) + "\n" + code[40:80] + " - " + code[80:] + "\r\n"
	for _, c := range []string{code, messy} {
		if got, err := ParseCode(c); err != nil || got != p {
			t.Errorf("%q: %v", c, err)
		}
	}
	swapped := []byte(code)
	swapped[30] = map[bool]byte{true: 'b', false: 'a'}[swapped[30] == 'a']
	for _, bad := range []string{"", "hola", code[:len(code)-1], code + "a", string(swapped), strings.Replace(code, "colmena1", "colmena2", 1)} {
		if _, err := ParseCode(bad); err == nil {
			t.Errorf("admite %q", bad)
		}
	}
	other := person(t).Public()
	if p.Number() == other.Number() || p.ID() == other.ID() || len(p.Number()) != 35 || len(p.ID()) != 20 {
		t.Errorf("%q %q", p.Number(), p.ID())
	}
}

func TestSignatureIsOfOnePersonAndOneText(t *testing.T) {
	a, b := person(t), person(t)
	sig, err := a.Sign([]byte("carta"))
	if err != nil {
		t.Fatal(err)
	}
	if !a.Public().Signed([]byte("carta"), sig) {
		t.Error("no reconoce la suya")
	}
	if a.Public().Signed([]byte("cartb"), sig) || b.Public().Signed([]byte("carta"), sig) || a.Public().Signed([]byte("carta"), nil) {
		t.Error("admite una firma falsa")
	}
}

func TestBoxSizes(t *testing.T) {
	a := person(t)
	for _, n := range []int{0, 1, chunk - 1, chunk, chunk + 1, 3 * chunk, 3*chunk + 17} {
		text := make([]byte, n)
		_, _ = rand.Read(text)
		var out bytes.Buffer
		if err := a.Open(&out, bytes.NewReader(boxed(t, a.Public(), text))); err != nil || !bytes.Equal(out.Bytes(), text) {
			t.Errorf("%d bytes: %v", n, err)
		}
	}
}

func TestBoxRejectsEverythingElse(t *testing.T) {
	a := person(t)
	text := make([]byte, 3*chunk+100)
	_, _ = rand.Read(text)
	good := boxed(t, a.Public(), text)
	head, piece := len(magic)+encSize, chunk+tagSize
	at := func(i int) []byte { return good[head+i*piece : min(head+(i+1)*piece, len(good))] }
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	flipped := bytes.Clone(good)
	flipped[head+piece+5] ^= 1
	other := boxed(t, a.Public(), text)
	for name, data := range map[string][]byte{
		"vacío": nil, "otra cosa": []byte("PK\x03\x04 un zip cualquiera que no es un sobre de los nuestros, claro"), "solo la cabecera": good[:head],
		"cortado entre trozos": good[:head+2*piece], "cortado a mitad de trozo": good[:head+piece+9], "sin el último byte": good[:len(good)-1],
		"con algo detrás": join(good, []byte("x")), "en otro orden": join(good[:head], at(1), at(0), at(2), at(3)),
		"sin uno": join(good[:head], at(0), at(2), at(3)), "con uno repetido": join(good[:head], at(0), at(0), at(1), at(2), at(3)),
		"con un bit cambiado": flipped, "con un trozo de otro sobre": join(good[:head], other[head:head+piece], good[head+piece:]),
	} {
		if err := a.Open(io.Discard, bytes.NewReader(data)); err == nil {
			t.Errorf("abre uno %s", name)
		}
	}
	if err := person(t).Open(io.Discard, bytes.NewReader(good)); !errors.Is(err, errSealed) {
		t.Errorf("lo abre otra persona: %v", err)
	}
}

func TestSealRejectsAKeyThatHidesNothing(t *testing.T) {
	var zero Public // X25519 con una clave nula da siempre el mismo secreto
	if _, err := Seal(io.Discard, zero); err == nil {
		t.Error("cifra para una clave nula")
	}
}
