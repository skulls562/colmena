package friend

import (
	"bufio"
	"crypto/hpke"
	"errors"
	"io"

	"github.com/skulls562/colmena/internal/fault"
)

// Un sobre es: magic, la clave de un solo uso de HPKE y el contenido en trozos de chunk bytes, cada uno cifrado y numerado
// por HPKE. El último va marcado: no se puede quitar, repetir, cambiar de orden ni recortar ninguno sin que se note.
const (
	magic   = "colmena-sobre-1\n"
	encSize = 32
	chunk   = 64 << 10
	tagSize = 16
)

var (
	middle = []byte{0}
	last   = []byte{1}

	errNotBox = fault.WithCode(fault.Invalid("file", "ese archivo no es un servidor prestado de Colmena"), "loan.not_a_box", nil)
	errSealed = fault.WithCode(fault.Invalid("file", "ese archivo no es para ti o llegó incompleto; pide que te lo manden otra vez"), "loan.cannot_open", nil)
)

// Sealer escribe un sobre. Sin Close está incompleto y no se puede abrir.
type Sealer struct {
	w    io.Writer
	to   *hpke.Sender
	held []byte
}

// Seal empieza en w un sobre que solo puede abrir to. No dice quién lo manda: para eso se firma lo que va dentro.
func Seal(w io.Writer, to Public) (*Sealer, error) {
	key, err := to.lock()
	if err != nil {
		return nil, errCode
	}
	enc, sender, err := hpke.NewSender(key, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), []byte(magic))
	if err != nil {
		return nil, errCode
	}
	if _, err := io.WriteString(w, magic); err != nil {
		return nil, err
	}
	_, err = w.Write(enc)
	return &Sealer{w: w, to: sender, held: make([]byte, 0, chunk)}, err
}

func (s *Sealer) flush(mark []byte) error {
	out, err := s.to.Seal(mark, s.held)
	if err != nil {
		return err
	}
	s.held = s.held[:0]
	_, err = s.w.Write(out)
	return err
}

// Write cumple io.Writer.
func (s *Sealer) Write(b []byte) (n int, err error) {
	for len(b) > 0 {
		if len(s.held) == chunk { // hay más: el que está lleno no era el último
			if err := s.flush(middle); err != nil {
				return n, err
			}
		}
		k := min(chunk-len(s.held), len(b))
		s.held = append(s.held, b[:k]...)
		b, n = b[k:], n+k
	}
	return n, nil
}

// Close escribe el último trozo. No cierra el destino.
func (s *Sealer) Close() error { return s.flush(last) }

// Open escribe en w lo que lleva un sobre para i. Hasta que no devuelve nil no vale nada de lo escrito: puede faltar el
// final.
func (i Identity) Open(w io.Writer, r io.Reader) error {
	in := bufio.NewReaderSize(r, chunk+tagSize)
	head := make([]byte, len(magic)+encSize)
	switch _, err := io.ReadFull(in, head); {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return errNotBox
	case err != nil:
		return err
	case string(head[:len(magic)]) != magic:
		return errNotBox
	}
	key, err := i.unlock()
	if err != nil {
		return err
	}
	from, err := hpke.NewRecipient(head[len(magic):], key, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), []byte(magic))
	if err != nil {
		return errSealed
	}
	buf := make([]byte, chunk+tagSize)
	for {
		n, err := io.ReadFull(in, buf)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		mark := middle
		if _, more := in.Peek(1); errors.Is(more, io.EOF) {
			mark = last
		} else if more != nil {
			return more
		}
		plain, err := from.Open(mark, buf[:n])
		if err != nil {
			return errSealed
		}
		if _, err := w.Write(plain); err != nil {
			return err
		}
		if mark[0] == last[0] {
			return nil
		}
	}
}
