package loan

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/friend"
	"github.com/skulls562/colmena/internal/instance"
)

// Lo que se manda es un sobre (friend.Seal) con: el tamaño de la carta, la carta, su firma y un tar.zst con los archivos.
// La carta lleva la huella de cada archivo, así que firmarla es firmarlos todos.

const (
	letterSchema = 1
	maxLetter    = 64 << 20
	maxFiles     = 200_000
	// maxParts es cuántas piezas puede tener el JSON de una carta: seis por archivo y una por carpeta, con margen. Sin tope,
	// 64 MB de listas vacías ocuparían casi 2 GB al leerlos.
	maxParts   = 8 * maxFiles
	maxContent = 1 << 50 // evita desbordamientos al sumar tamaños ajenos
	signSize   = 64

	kindLoan   = "loan"
	kindReturn = "return"
)

// sentFile es un archivo de la carta.
type sentFile struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type letter struct {
	Schema int    `json:"schema"`
	Kind   string `json:"kind"`
	// Loan nombra el préstamo: la devolución lleva el mismo.
	Loan string `json:"loan"`
	// From y To son los códigos de las dos personas. Con To dentro de lo firmado, quien recibe un sobre no puede volver a
	// cerrarlo para otra persona y hacerlo pasar por uno que le mandaron a ella.
	From    string              `json:"from"`
	To      string              `json:"to"`
	At      time.Time           `json:"at"` // reloj de quien lo manda: solo para enseñarlo
	Name    string              `json:"name"`
	Server  instance.Portable   `json:"server"`
	Dirs    []string            `json:"dirs"`
	Files   map[string]sentFile `json:"files"`
	Cleared int                 `json:"cleared"` // archivos a los que se les vaciaron las claves
}

var (
	errHostile  = fault.WithCode(fault.Invalid("file", "el archivo prestado no cuadra con lo que firmó quien lo manda; no se tocó nada"), "loan.does_not_match", nil)
	errStranger = fault.WithCode(fault.Invalid("file", "ese archivo no lo firma ninguno de tus amigos; añade primero el código de quien te lo manda"), "loan.unknown_author", nil)
	errVersion  = fault.WithCode(fault.Invalid("file", "ese archivo lo hizo otra versión de Colmena; actualiza las dos"), "server.other_version", nil)
	errMoved    = fault.WithCode(fault.Conflict("los archivos del servidor cambiaron después de prepararlo; recupéralo y vuelve a empezar"), "loan.changed", nil)
	errTooMany  = fault.WithCode(fault.TooLarge("el servidor tiene demasiados archivos para prestarlo"), "loan.too_many_files", nil)
	loanForm    = regexp.MustCompile(`^[a-z0-9]{20}$`)
	sumForm     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// size es lo que ocupan sus archivos.
func (l letter) size() (n int64) {
	for _, f := range l.Files {
		n += f.Size
	}
	return n
}

// send escribe el sobre en w con los archivos de root, que tienen que ser los que dice la carta.
func send(ctx context.Context, w io.Writer, me friend.Identity, to friend.Public, l letter, root *os.Root, secrets []string) error {
	text, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if len(text) > maxLetter || len(l.Files) > maxFiles {
		return errTooMany
	}
	signature, err := me.Sign(text)
	if err != nil {
		return err
	}
	out, err := friend.Seal(w, to)
	if err != nil {
		return err
	}
	for _, part := range [][]byte{binary.BigEndian.AppendUint32(nil, uint32(len(text))), text, signature} {
		if _, err := out.Write(part); err != nil {
			return err
		}
	}
	pack, err := archive.NewWriter(archive.TarZst, out)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(l.Files)) {
		if err := sendFile(ctx, pack, root, name, l.Files[name], secrets); err != nil {
			return err
		}
	}
	return errors.Join(pack.Close(), out.Close())
}

func sendFile(ctx context.Context, pack *archive.Writer, root *os.Root, name string, f sentFile, secrets []string) error {
	in, mod, err := outgoing(root, name, secrets)
	if err != nil {
		return errors.Join(errMoved, err)
	}
	defer in.Close()
	h := sha256.New()
	err = pack.File(name, f.Size, false, mod, io.TeeReader(reader{ctx, in}, h))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || err == nil && hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return errMoved
	}
	return err
}

// parcel es un sobre ya abierto, con su carta comprobada. Los archivos se comprueban al leerlos; ver each.
type parcel struct {
	letter
	author friend.Public
	name   string // cómo llama quien lo recibe a quien lo manda
	file   *os.File
	sum    string // huella de la carta
	from   int64  // dónde empiezan los archivos
	size   int64
}

// openParcel abre en plain el sobre de in y comprueba quién lo firma. known son los amigos de quien lo recibe, por código.
func openParcel(in io.Reader, plain *os.File, me friend.Identity, known map[friend.Public]string) (*parcel, error) {
	if err := me.Open(plain, in); err != nil {
		return nil, err
	}
	info, err := plain.Stat()
	if err != nil {
		return nil, err
	}
	var head [4]byte
	if _, err := plain.ReadAt(head[:], 0); err != nil {
		return nil, errHostile
	}
	n := int64(binary.BigEndian.Uint32(head[:]))
	from := 4 + n + signSize
	if n > maxLetter || from > info.Size() {
		return nil, errHostile
	}
	text := make([]byte, n+signSize)
	if _, err := plain.ReadAt(text, 4); err != nil {
		return nil, err
	}
	text, signature := text[:n], text[n:]
	var who struct{ From, To string }
	if json.Unmarshal(text, &who) != nil {
		return nil, errHostile
	}
	author, err := friend.ParseCode(who.From)
	if err != nil {
		return nil, errHostile
	}
	name, ok := known[author]
	if !ok {
		return nil, errStranger
	}
	if !author.Signed(text, signature) || who.To != me.Public().Code() {
		return nil, errHostile
	}
	if parts(text) > maxParts {
		return nil, errHostile
	}
	p := &parcel{author: author, name: name, file: plain, sum: sumOf(text), from: from, size: info.Size() - from}
	if json.Unmarshal(text, &p.letter) != nil {
		return nil, errHostile
	}
	if p.Schema != letterSchema {
		return nil, errVersion
	}
	return p, p.check()
}

// parts cuenta las piezas de un JSON: lo que ocupa al leerlo depende de ellas y no de su tamaño.
func parts(text []byte) (n int) {
	quoted := false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case !quoted && (c == ',' || c == ':' || c == '[' || c == '{'):
			n++
		}
	}
	return n
}

// check no se fía de nada de lo que dice la carta, aunque la firme un amigo.
func (l letter) check() error {
	if (l.Kind != kindLoan && l.Kind != kindReturn) || !loanForm.MatchString(l.Loan) || l.Server.Template == "" || len(l.Files) > maxFiles || len(l.Dirs) > maxFiles {
		return errHostile
	}
	var total int64
	for name, f := range l.Files {
		if !usable(name) || f.Size < 0 || f.Size > maxContent-total || !sumForm.MatchString(f.SHA256) {
			return errHostile
		}
		total += f.Size
	}
	for _, name := range l.Dirs {
		if !usable(name) {
			return errHostile
		}
	}
	if !distinct(slices.Collect(maps.Keys(l.Files)), l.Dirs) {
		return errHostile
	}
	return nil
}

// distinct dice si esos archivos y carpetas caben en cualquier sistema sin pisarse: ni un archivo que también es carpeta ni
// dos nombres que solo cambian en las mayúsculas.
func distinct(names []string, dirs []string) bool {
	spelled, isFile := map[string]string{}, map[string]bool{}
	// Un solo nombre puede pedir cientos de carpetas, así que se cuentan también las que nadie nombra.
	most := 2*maxFiles + len(names)
	add := func(name string) bool {
		key := fold(name)
		old, ok := spelled[key]
		spelled[key] = name
		return len(spelled) <= most && (!ok || old == name && !isFile[key])
	}
	for _, name := range names {
		if _, ok := spelled[fold(name)]; ok || !add(name) {
			return false
		}
		isFile[fold(name)] = true
	}
	for _, name := range append(slices.Clone(names), dirs...) {
		if !isFile[fold(name)] && !add(name) {
			return false
		}
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if !add(dir) {
				return false
			}
		}
	}
	return !slices.ContainsFunc(dirs, func(d string) bool { return isFile[fold(d)] })
}

// each recorre los archivos y comprueba que sean exactamente los que se firmaron: ni uno de más, de menos o distinto. use
// recibe el principio de cada uno para reconocerlo y puede no leerlo entero.
func (p *parcel) each(ctx context.Context, progress func(int64), use func(name string, f sentFile, e archive.Entry, head []byte, r io.Reader) error) error {
	seen := map[string]bool{}
	err := archive.Read(ctx, archive.TarZst, io.NewSectionReader(p.file, p.from, p.size), p.size, progress, func(e archive.Entry, r io.Reader) error {
		f, ok := p.Files[e.Name]
		if !ok || e.Dir || e.Special || seen[e.Name] || e.Size != f.Size {
			return errHostile
		}
		seen[e.Name] = true
		h := sha256.New()
		tee := io.TeeReader(r, h)
		head := make([]byte, headSize)
		n, err := io.ReadFull(tee, head)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		head = head[:n]
		if err := use(e.Name, f, e, head, io.MultiReader(bytes.NewReader(head), tee)); err != nil {
			return err
		}
		if _, err := io.Copy(io.Discard, tee); err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
			return errHostile
		}
		return nil
	})
	if err == nil && len(seen) != len(p.Files) {
		err = errHostile
	}
	return err
}
