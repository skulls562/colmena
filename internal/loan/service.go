// Package loan presta un servidor a otra persona: se le manda entero en un archivo cifrado para ella y firmado, aquí deja de
// encenderse, y cuando lo devuelve vuelve a su sitio.
//
// Lo que llega de otra persona no es de fiar aunque sea un amigo: puede traer programas que se ejecutarían en este equipo.
// Por eso, en los dos sentidos, se comprueba quién lo firma, los programas y lo que decide quién manda esperan fuera de la
// carpeta a que alguien los apruebe, y mientras tanto el servidor no se enciende. No basta para gente en la que no se
// confía: los ajustes de un plugin o un paquete de datos también pueden hacer daño y pasan (docs/PRESTAR.md).
//
// Nunca se pisa un mundo: si lo que vuelve no continúa exactamente lo que se prestó, entra como otro servidor.
package loan

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/friend"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// Sealer cifra lo que se guarda en este disco con la clave de Colmena (auth.Service).
type Sealer interface {
	SealSecret(name, secret string) string
	OpenSecret(name, sealed string) (string, error)
}

// Options configura el servicio.
type Options struct {
	Store   *store.Store
	Manager *instance.Manager
	Backups *backup.Service
	Tasks   *task.Runner
	Sealer  Sealer
	Log     *slog.Logger
	// Dir es la carpeta de trabajo, dentro de la de datos.
	Dir string
	// Next decide si se puede encender lo que no está prestado. Puede ser nil.
	Next instance.Keeper
	// Synced dice si un servidor se sincroniza con otros equipos: ese no se presta. Puede ser nil.
	Synced func(id string) bool
	// Pinned son las variables que dicen qué programa hay instalado, con su valor de verdad y no «latest». Son las únicas que
	// se toman de una devolución: el mundo puede haber pasado a esa versión. Puede ser nil.
	Pinned func(i *instance.Instance) map[string]any
	// Audit anota lo que pasa sin una petición delante.
	Audit func(user, action, target, detail string, err error)
	Now   func() time.Time
}

// Role es de qué lado de un préstamo está un servidor.
type Role string

// Lados.
const (
	RoleNone     Role = ""
	RoleLent     Role = "lent"     // es de aquí y lo tiene otra persona
	RoleBorrowed Role = "borrowed" // es de otra persona y está aquí
)

// State es en qué punto está.
type State string

// Puntos.
const (
	StateIdle     State = ""
	StateOut      State = "out"      // prestado: no se enciende aquí
	StateHere     State = "here"     // lo tiene quien lo pidió prestado
	StateSent     State = "sent"     // ya lo devolvió: no se enciende aquí
	StateArriving State = "arriving" // se está creando con lo que llegó
	StatePlacing  State = "placing"  // se está colocando la devolución
)

// record es lo que se guarda de cada servidor.
type record struct {
	Role   Role      `json:"role"`
	State  State     `json:"state"`
	Loan   string    `json:"loan"`
	Friend string    `json:"friend"` // su código
	Name   string    `json:"name"`
	At     time.Time `json:"at"`
	// Cleared es a cuántos archivos se les vaciaron las claves al prestarlo.
	Cleared int `json:"cleared"`
	// LeftOut son archivos que no salieron porque su nombre no vale en otros sistemas.
	LeftOut []string `json:"left_out,omitempty"`
	// Review son los programas de otra persona que esperan, y Author, quién los mandó. Con alguno no se enciende.
	Review []Item `json:"review,omitempty"`
	Author string `json:"author,omitempty"`

	// Lo que sigue es para terminar o deshacer una devolución cortada a la mitad. Target es la huella de la carpeta ya puesta.
	Target    string         `json:"target,omitempty"`
	Before    map[string]any `json:"before,omitempty"`
	Reinstall bool           `json:"reinstall,omitempty"`
	Came      string         `json:"came,omitempty"` // huella de la carta de esa devolución
}

// Item es un archivo que espera a que lo aprueben.
type Item struct {
	Path   string `json:"path"`
	Kind   Kind   `json:"kind"`
	Change Change `json:"change"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Change es qué le pasa a ese archivo si se aprueba.
type Change string

// Cambios.
const (
	ChangeNew     Change = "new"
	ChangeUpdated Change = "changed"
	ChangeRemoved Change = "removed"
)

const maxReview = 5000

// Service presta servidores y recibe los que prestan o devuelven.
type Service struct {
	Options
	on atomic.Bool

	mu   sync.Mutex
	recs map[string]record
}

// setting guarda si se puede prestar. Apagado mientras nadie lo encienda.
const setting = "loans.on"

// New prepara el servicio y lee lo que quedó de la última vez.
func New(ctx context.Context, o Options) (*Service, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	s := &Service{Options: o, recs: map[string]record{}}
	value, err := o.Store.Setting(ctx, setting)
	if err != nil {
		return nil, err
	}
	s.on.Store(value == "true")
	docs, err := o.Store.Docs(ctx, store.Loans, "")
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		var r record
		if err := json.Unmarshal(d.Data, &r); err != nil {
			return nil, err
		}
		s.recs[d.ID] = r
	}
	if err := os.MkdirAll(o.Dir, workPerm); err != nil {
		return nil, err
	}
	return s, s.sweep()
}

const workPerm = 0o700

// sweep borra lo de los servidores que ya no están.
func (s *Service) sweep() error {
	list, err := os.ReadDir(s.Dir)
	for _, e := range list {
		if _, ok := s.recs[e.Name()]; !ok {
			err = errors.Join(err, os.RemoveAll(s.work(e.Name())))
		}
	}
	return err
}

func (s *Service) work(id string) string { return filepath.Join(s.Dir, id) }

// On dice si esta Colmena permite prestar.
func (s *Service) On() bool { return s.on.Load() }

// SetOn lo permite o no. Apagarlo no suelta nada: lo prestado sigue prestado y lo que espera revisión sigue esperando.
func (s *Service) SetOn(ctx context.Context, on bool) error {
	value := "false"
	if on {
		value = "true"
	}
	if err := s.Store.SetSetting(ctx, setting, value); err != nil {
		return err
	}
	s.on.Store(on)
	return nil
}

func conflict(code, message string) error {
	return fault.WithCode(fault.Conflict("%s", message), code, nil)
}

// Los que lee cualquiera con quien se comparta el servidor no dicen de quién se trata.
var (
	// ErrOff es la respuesta mientras prestar está apagado.
	ErrOff      = fault.WithCode(fault.NotFound("prestar servidores está apagado en esta Colmena"), "loan.off", nil)
	errLent     = conflict("loan.lent", "este servidor está prestado; recupéralo para encenderlo aquí")
	errSent     = conflict("loan.sent", "este servidor ya se devolvió; para seguir jugando aquí, dilo primero en su préstamo")
	errReview   = conflict("loan.review_first", "hay programas de otra persona sin revisar; decide qué haces con ellos antes de encenderlo")
	errHalf     = conflict("loan.half", "no se terminó de colocar lo que mandó otra persona")
	errSynced   = conflict("loan.synced", "este servidor se sincroniza con tus otros equipos; deja de sincronizarlo antes de prestarlo")
	errBorrowed = conflict("loan.not_yours", "este servidor te lo prestaron: devuélvelo a su dueña en lugar de prestarlo")
	errNotLent  = conflict("loan.not_lent", "este servidor no está prestado")
	errOnLoan   = conflict("loan.no_sync", "un servidor prestado no se puede sincronizar con otros equipos")
	errRunning  = fault.WithCode(fault.Conflict("apaga el servidor antes"), "server.stop_first", nil)
	errFriend   = fault.WithCode(fault.NotFound("ese amigo no existe"), "loan.no_friend", nil)
	errSelf     = fault.WithCode(fault.Invalid("code", "ese es tu propio código; pega el de la otra persona"), "loan.own_code", nil)
	errBusy     = conflict("loan.friend_busy", "tienes un servidor a medias con esa persona; termínalo antes de quitarla")
)

// ---- quién enciende ----

func (r record) refusal() error {
	switch {
	case r.State == StateOut:
		return errLent
	case r.State == StateSent:
		return errSent
	case r.State == StateArriving || r.State == StatePlacing:
		return errHalf
	case len(r.Review) > 0:
		return errReview
	}
	return nil
}

func (s *Service) refusal(id string) error { return s.record(id).refusal() }

// Holds cumple instance.Keeper.
func (s *Service) Holds(id string) bool {
	return s.refusal(id) == nil && (s.Next == nil || s.Next.Holds(id))
}

// Ask cumple instance.Keeper.
func (s *Service) Ask(id string) error {
	if err := s.refusal(id); err != nil || s.Next == nil {
		return err
	}
	return s.Next.Ask(id)
}

// Take cumple instance.Keeper.
func (s *Service) Take(ctx context.Context, id string) error {
	if err := s.refusal(id); err != nil || s.Next == nil {
		return err
	}
	return s.Next.Take(ctx, id)
}

// Busy dice por qué un servidor no se puede sincronizar con otros equipos: está a medias de un préstamo.
func (s *Service) Busy(id string) error {
	if r := s.record(id); r.Role != RoleNone {
		return errOnLoan
	}
	return s.refusal(id)
}

func (s *Service) record(id string) record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recs[id]
}

// save guarda lo de un servidor. Si no se pudo guardar, no cambia.
func (s *Service) save(id string, r record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.Store.PutDoc(ctx, store.Loans, store.Doc{ID: id, InstanceID: id, Data: data, CreatedAt: s.Now()}); err != nil {
		return err
	}
	s.recs[id] = r
	return nil
}

// settled es lo que queda al terminar un préstamo. Se recuerda cuál era para que una devolución tardía o repetida sepa a qué
// servidor se parece, no para colocarla encima.
func (r record) settled() record { return record{Loan: r.Loan, Review: r.Review, Author: r.Author} }

// ---- personas ----

// Me es la identidad de una cuenta, para dársela a sus amigos.
type Me struct {
	Code   string `json:"code"`
	Number string `json:"number"`
}

// Person es un amigo.
type Person struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Number string    `json:"number"`
	At     time.Time `json:"added_at"`
}

func sealName(user string) string { return "friend:" + user }

func (s *Service) identity(ctx context.Context, user string) (friend.Identity, error) {
	sealed, err := s.Store.FriendKey(ctx, user, "")
	if errors.Is(err, store.ErrNotFound) {
		fresh, ferr := friend.New()
		if ferr != nil {
			return friend.Identity{}, ferr
		}
		// Si otra petición guardó antes la suya, vale aquella.
		sealed, err = s.Store.FriendKey(ctx, user, s.Sealer.SealSecret(sealName(user), fresh.Secret()))
	}
	if err != nil {
		return friend.Identity{}, err
	}
	secret, err := s.Sealer.OpenSecret(sealName(user), sealed)
	if err != nil {
		return friend.Identity{}, err
	}
	return friend.Load(secret)
}

// Me da la identidad de una cuenta; la crea la primera vez.
func (s *Service) Me(ctx context.Context, user string) (Me, error) {
	i, err := s.identity(ctx, user)
	if err != nil {
		return Me{}, err
	}
	return Me{i.Public().Code(), i.Public().Number()}, nil
}

// Friends son los amigos de una cuenta.
func (s *Service) Friends(ctx context.Context, user string) ([]Person, error) {
	list, err := s.Store.Friends(ctx, user)
	out := []Person{}
	for _, f := range list {
		p, err := friend.ParseCode(f.Code)
		if err != nil {
			return nil, err
		}
		out = append(out, Person{f.ID, f.Name, p.Number(), f.CreatedAt})
	}
	return out, err
}

const (
	maxFriendName = 40
	maxFriends    = 200
)

// AddFriend apunta a alguien por su código.
func (s *Service) AddFriend(ctx context.Context, user, name, code string) (Person, error) {
	if !s.On() {
		return Person{}, ErrOff
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxFriendName || !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return Person{}, fault.WithCode(fault.Invalid("name", "escribe un nombre de hasta %d letras", maxFriendName), "loan.bad_name", nil)
	}
	p, err := friend.ParseCode(code)
	if err != nil {
		return Person{}, err
	}
	me, err := s.identity(ctx, user)
	if err != nil {
		return Person{}, err
	}
	if me.Public() == p {
		return Person{}, errSelf
	}
	list, err := s.Store.Friends(ctx, user)
	if err != nil {
		return Person{}, err
	}
	if len(list) >= maxFriends {
		return Person{}, conflict("loan.too_many_friends", "ya tienes demasiados amigos apuntados; quita alguno")
	}
	f := store.Friend{ID: p.ID(), Name: name, Code: p.Code(), CreatedAt: s.Now().UTC().Truncate(time.Millisecond)}
	return Person{f.ID, f.Name, p.Number(), f.CreatedAt}, s.Store.PutFriend(ctx, user, f)
}

// RemoveFriend olvida a alguien. No puede con quien tiene un servidor a medias: su devolución dejaría de reconocerse.
func (s *Service) RemoveFriend(ctx context.Context, user, id string) error {
	for _, inst := range s.Manager.OwnedBy(user) {
		if r := s.record(inst.ID()); r.Role != RoleNone && friendID(r.Friend) == id {
			return errBusy
		}
	}
	if err := s.Store.DeleteFriend(ctx, user, id); !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return errFriend
}

func friendID(code string) string {
	p, err := friend.ParseCode(code)
	if err != nil {
		return ""
	}
	return p.ID()
}

// known son los amigos de una cuenta por sus claves.
func (s *Service) known(ctx context.Context, user string) (map[friend.Public]string, error) {
	list, err := s.Store.Friends(ctx, user)
	out := map[friend.Public]string{}
	for _, f := range list {
		if p, err := friend.ParseCode(f.Code); err == nil {
			out[p] = f.Name
		}
	}
	return out, err
}

// ---- estado ----

// Status es lo que se enseña de un servidor.
type Status struct {
	Role    Role       `json:"role"`
	State   State      `json:"state"`
	Friend  string     `json:"friend,omitempty"`
	At      *time.Time `json:"at,omitempty"`
	Cleared int        `json:"cleared,omitempty"`
	LeftOut []string   `json:"left_out,omitempty"`
	Review  []Item     `json:"review"`
	Author  string     `json:"author,omitempty"`
	// Blocked indica que no se puede encender por esto.
	Blocked bool `json:"blocked"`
}

// Status dice cómo está el préstamo de un servidor. Sin mine no cuenta con quién ni qué llegó.
func (s *Service) Status(id string, mine bool) Status {
	r := s.record(id)
	out := Status{Role: r.Role, State: r.State, Review: []Item{}, Blocked: r.refusal() != nil}
	if !mine {
		return out
	}
	out.Friend, out.Cleared, out.LeftOut, out.Author = r.Name, r.Cleared, r.LeftOut, r.Author
	if r.Role != RoleNone {
		out.At = &r.At
	}
	out.Review = append(out.Review, r.Review...)
	return out
}

// IDs son los servidores con algo que contar.
func (s *Service) IDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Sorted(maps.Keys(s.recs)), func(id string) bool {
		r := s.recs[id]
		if _, err := s.Manager.Get(id); err != nil { // se borró
			return true
		}
		return r.Role == RoleNone && r.refusal() == nil
	})
}

// ---- en el disco de trabajo ----

const baseFile = "base.json"

// writeBase guarda cómo estaba la carpeta al soltarla. Va cifrada, como lo de la sincronización.
func (s *Service) writeBase(id string, t tree) error {
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.work(id), workPerm); err != nil {
		return err
	}
	name := filepath.Join(s.work(id), baseFile)
	f, err := os.OpenFile(name+".nuevo", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(s.Sealer.SealSecret("loan:"+id, string(data)))
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(name+".nuevo", name)
}

// readBase lee lo que guardó writeBase; ok es false si no hay.
func (s *Service) readBase(id string) (t tree, ok bool, err error) {
	data, err := os.ReadFile(filepath.Join(s.work(id), baseFile))
	if errors.Is(err, fs.ErrNotExist) {
		return tree{}, false, nil
	}
	if err != nil {
		return tree{}, false, err
	}
	text, err := s.Sealer.OpenSecret("loan:"+id, string(data))
	if err == nil {
		err = json.Unmarshal([]byte(text), &t)
	}
	return t, err == nil, err
}

func short(name string, n int) string {
	if r := []rune(name); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return cmp.Or(name, "Servidor")
}
