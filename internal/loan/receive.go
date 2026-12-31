package loan

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/glob"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

const (
	dirPerm  = 0o750
	filePerm = 0o640
	heldDir  = "held"
)

// Received es a qué servidor va lo que se recibió.
type Received struct {
	Instance string    `json:"instance"`
	Task     task.Task `json:"task"`
	// Returned indica que es la devolución de uno prestado y va a su sitio.
	Returned bool `json:"returned"`
}

var errTwice = conflict("loan.already_here", "ese servidor prestado ya está en este equipo")

// Receive admite un archivo de un amigo para la cuenta owner. Comprueba quién lo firma antes de tocar nada. Si es la
// devolución de un servidor que sigue prestado, vuelve a su sitio; cualquier otra cosa entra como un servidor nuevo.
// accepted es que quien lo recibe acepta las condiciones del juego.
func (s *Service) Receive(ctx context.Context, in *backup.Incoming, owner store.User, accepted bool) (Received, error) {
	// Con esto apagado solo vuelve lo que ya estaba prestado.
	if !s.On() && !s.lending(owner.ID) {
		return Received{}, ErrOff
	}
	x, err := s.open(ctx, in, owner.ID)
	if err != nil {
		return Received{}, err
	}
	handed := false
	defer func() {
		if !handed {
			x.file.Close()
		}
	}()
	if err := files.Room(filepath.Dir(in.File()), x.letter.size(), files.MinFree); err != nil {
		return Received{}, err
	}
	home, homeOf := s.home(owner.ID, x)
	if x.Kind == kindLoan && s.borrowed(owner.ID, x.Loan) {
		return Received{}, errTwice
	}
	id, back := "", home != nil
	if !s.On() && !back {
		return Received{}, ErrOff
	}
	run := func(ctx context.Context, p *task.Progress) error {
		return s.comeBack(ctx, home, x, owner, accepted, p)
	}
	discard := func() {}
	if back {
		id = home.ID()
	} else {
		inst, fill, undo, err := s.settle(ctx, x, owner, accepted, homeOf)
		if err != nil {
			return Received{}, err
		}
		id, run, discard = inst.ID(), fill, undo
	}
	done := in.Hand()
	handed = true
	t, err := s.Tasks.Start(task.Spec{Instance: id, Kind: ReceiveKind, User: owner.Username, Run: run, After: func(err error) {
		x.file.Close()
		done()
		s.Audit(owner.Username, "loan.receive", id, x.author.ID(), err)
	}})
	if err != nil {
		x.file.Close()
		done()
		discard()
		return Received{}, err
	}
	return Received{id, t, back}, nil
}

// open descifra lo recibido y borra el cifrado, que ya no hace falta.
func (s *Service) open(ctx context.Context, in *backup.Incoming, owner string) (*parcel, error) {
	if in.File() == "" {
		return nil, errHostile
	}
	me, err := s.identity(ctx, owner)
	if err != nil {
		return nil, err
	}
	known, err := s.known(ctx, owner)
	if err != nil {
		return nil, err
	}
	sealed, err := os.Open(in.File())
	if err != nil {
		return nil, err
	}
	defer sealed.Close()
	info, err := sealed.Stat()
	if err != nil {
		return nil, err
	}
	if err := files.Room(filepath.Dir(in.File()), info.Size(), files.MinFree); err != nil {
		return nil, err
	}
	plain, err := os.OpenFile(filepath.Join(filepath.Dir(in.File()), "abierto"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, files.Explain(err)
	}
	x, err := openParcel(reader{ctx, sealed}, plain, me, known)
	if err != nil {
		return nil, errors.Join(files.Explain(err), plain.Close())
	}
	return x, nil
}

// home busca el servidor al que vuelve una devolución. inst es nil si ya no sigue prestado a quien la firma; entonces
// like, si no está vacío, es el que se prestó aquella vez, para saber qué programas eran ya suyos.
func (s *Service) home(owner string, x *parcel) (inst *instance.Instance, like string) {
	if x.Kind != kindReturn {
		return nil, ""
	}
	for _, i := range s.Manager.OwnedBy(owner) {
		r := s.record(i.ID())
		if r.Loan != x.Loan || r.Role == RoleBorrowed {
			continue
		}
		if r.Role == RoleLent && r.Friend == x.author.Code() && x.Server.Template == i.Template().ID {
			return i, i.ID()
		}
		return nil, i.ID()
	}
	return nil, ""
}

func (s *Service) lending(owner string) bool {
	return slices.ContainsFunc(s.Manager.OwnedBy(owner), func(i *instance.Instance) bool { return s.record(i.ID()).Role == RoleLent })
}

func (s *Service) borrowed(owner, loan string) bool {
	return slices.ContainsFunc(s.Manager.OwnedBy(owner), func(i *instance.Instance) bool {
		r := s.record(i.ID())
		return r.Role == RoleBorrowed && r.Loan == loan
	})
}

// ---- como un servidor nuevo ----

// settle crea, reservado, el servidor en el que entrará lo recibido. fill lo llena en una tarea y undo lo borra si esa tarea
// no llega a empezar.
func (s *Service) settle(ctx context.Context, x *parcel, owner store.User, accepted bool, like string) (*instance.Instance, func(context.Context, *task.Progress) error, func(), error) {
	name, r := short(x.Name, maxServerName), record{Role: RoleBorrowed, State: StateArriving, Loan: x.Loan, Friend: x.author.Code(), Name: x.name,
		At: s.Now().UTC().Truncate(time.Second), Cleared: max(x.Cleared, 0)}
	if x.Kind == kindReturn {
		tail := " (devuelto)"
		name, r.Role = short(x.Name, maxServerName-len([]rune(tail)))+tail, RoleNone
	}
	mine, _, err := s.readBase(like)
	if err != nil {
		s.Log.Warn("leer cómo era un servidor prestado", "instance", like, "error", err)
	}
	// Solo la plantilla y sus variables: los puertos, las etiquetas y la zona horaria son de quien recibe.
	inst, release, err := s.Manager.Import(ctx, owner.ID, name, instance.Portable{Template: x.Server.Template, Variables: x.Server.Variables}, accepted)
	if err != nil {
		return nil, nil, nil, err
	}
	undo := func() {
		if err := s.Manager.PurgeHeld(context.Background(), inst.ID()); err != nil {
			s.Log.Error("borrar un servidor que no se pudo recibir", "instance", inst.ID(), "error", err)
			inst.Block("no se pudo terminar ni limpiar; cierra los programas que usen su carpeta y reinicia Colmena")
			return
		}
		s.forget(inst.ID())
		release()
	}
	// Los servidores pueden estar en otro disco que lo recibido.
	for _, dir := range []string{inst.Dir(), s.Dir} {
		if err := room(dir, x.letter.size(), files.MinFree); err != nil {
			undo()
			return nil, nil, nil, err
		}
	}
	// Antes de que haya un solo archivo: pase lo que pase, no se enciende hasta que termine.
	if err := s.save(inst.ID(), r); err != nil {
		undo()
		return nil, nil, nil, err
	}
	fill := func(ctx context.Context, p *task.Progress) error {
		review, err := s.unpack(ctx, inst, x, mine, p)
		if err != nil {
			undo()
			return err
		}
		if r.State = StateHere; r.Role == RoleNone {
			r = record{} // ya es un servidor más
		}
		r.Review, r.Author = review, x.name
		ierr := inst.InstallHeld(ctx, func(step string) { p.Step(step, 0) })
		if err := s.save(inst.ID(), r); err != nil {
			release() // sigue sin poder encenderse: lo guardado dice que está a medias
			return err
		}
		if ierr != nil {
			inst.SetInstalled("no se pudo terminar de instalar; usa «Reinstalar»")
		}
		release()
		return ierr
	}
	return inst, fill, undo, nil
}

const maxServerName = 60

// room la cambian las pruebas.
var room = files.Room

func (s *Service) forget(id string) {
	s.mu.Lock()
	delete(s.recs, id)
	s.mu.Unlock()
	if err := os.RemoveAll(s.work(id)); err != nil {
		s.Log.Warn("borrar lo de un préstamo", "instance", id, "error", err)
	}
}

// unpack llena la carpeta vacía de un servidor nuevo. Los programas se quedan fuera, salvo los que ya eran de quien recibe.
func (s *Service) unpack(ctx context.Context, inst *instance.Instance, x *parcel, mine tree, p *task.Progress) ([]Item, error) {
	root, err := os.OpenRoot(inst.Dir())
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.MkdirAll(files.Private, dirPerm); err != nil {
		return nil, err
	}
	for _, name := range x.Dirs {
		if err := root.MkdirAll(name, dirPerm); err != nil {
			return nil, files.Explain(err)
		}
	}
	h, err := s.holder(inst.ID())
	if err != nil {
		return nil, err
	}
	p.StepCoded("Extrayendo", "backup.step.extract", nil, x.size)
	err = x.each(ctx, p.Add, func(name string, f sentFile, e archive.Entry, head []byte, r io.Reader) error {
		if kind := kindOf(name, head); kind != KindData && (mine.Files[name].Sent != f.SHA256) {
			return h.hold(Item{name, kind, ChangeNew, f.Size, f.SHA256}, r)
		}
		if remade(name) {
			return nil
		}
		if name == props.FileName {
			data, err := readProps(r)
			if err != nil {
				return err
			}
			r = bytes.NewReader(harmless(root, data))
		}
		return create(root, name, e.ModTime, r)
	})
	return h.items(), files.Explain(err)
}

// harmless prepara un server.properties ajeno para usarlo entero.
func harmless(root *os.Root, data []byte) []byte {
	// Con un nivel más alto, un paquete de datos podría nombrar operadores.
	return backup.Harmless(root, props.Parse(data).Without("function-permission-level").Bytes())
}

func readProps(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, backup.MaxRedacted+1))
	if err == nil && len(data) > backup.MaxRedacted {
		err = errHostile
	}
	return data, err
}

func create(root *os.Root, name string, mod time.Time, r io.Reader) error {
	if err := root.MkdirAll(path.Dir(name), dirPerm); err != nil {
		return err
	}
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	if err = errors.Join(err, out.Close()); err == nil {
		mod = sane(mod)
		_ = root.Chtimes(name, mod, mod) // solo es informativo
	}
	return err
}

func sane(mod time.Time) time.Time {
	if now := time.Now(); mod.Year() < 1980 || mod.After(now.Add(24*time.Hour)) {
		return now
	}
	return mod
}

// ---- de vuelta a su sitio ----

// comeBack coloca una devolución encima de lo que se prestó, si aquí no cambió nada desde entonces. Si cambió, o si algo no
// encaja, entra como un servidor aparte y el de aquí se queda como está.
func (s *Service) comeBack(ctx context.Context, inst *instance.Instance, x *parcel, owner store.User, accepted bool, p *task.Progress) error {
	release, err := hold(inst)
	if err != nil {
		return err
	}
	blocked := false
	defer func() {
		if !blocked {
			release()
		}
	}()
	id := inst.ID()
	r := s.record(id)
	if r.Role != RoleLent || r.Loan != x.Loan { // se recuperó mientras tanto
		return s.beside(ctx, x, owner, accepted, id, p)
	}
	p.StepCoded("Comparando los archivos", "sync.step.compare", nil, 0)
	base, ok, err := s.readBase(id)
	if err != nil {
		s.Log.Warn("leer cómo estaba un servidor prestado", "instance", id, "error", err)
	}
	_, secrets := inst.ForStranger()
	now, err := look(ctx, inst, secrets)
	if err != nil {
		return files.Explain(err)
	}
	here := digest(now.locals())
	if r.State == StatePlacing && here == r.Target { // un corte llegó después de colocarla
		if err := s.finish(ctx, inst, r, p); err != nil || r.Came == x.sum {
			return err
		}
		return s.beside(ctx, x, owner, accepted, id, p) // esta es otra
	}
	if !ok || here != digest(base.locals()) || !fits(x.letter, now) || s.switched(inst, x.Server.Variables) {
		return s.beside(ctx, x, owner, accepted, id, p)
	}
	r, err = s.revert(ctx, id, r) // de un intento anterior
	if err != nil {
		return err
	}
	blocked, err = s.place(ctx, inst, x, r, base, now, owner.Username, p)
	return err
}

// beside mete lo recibido en un servidor aparte dentro de la tarea de otro.
func (s *Service) beside(ctx context.Context, x *parcel, owner store.User, accepted bool, like string, p *task.Progress) error {
	made, fill, _, err := s.settle(ctx, x, owner, accepted, like)
	if err != nil {
		return err
	}
	if err := fill(ctx, p); err != nil {
		return err
	}
	name := made.View().Name
	p.MessageCoded("Lo que volvió no encaja con lo que hay aquí, así que no se tocó. La devolución quedó en otro servidor: «"+name+"»", "loan.msg.beside", map[string]string{"name": name})
	s.Audit("", "loan.beside", like, made.ID(), nil)
	return nil
}

// fits dice si los nombres que llegan caben junto a los que hay sin pisar otro que solo cambia en las mayúsculas.
func fits(l letter, now tree) bool {
	names, dirs := map[string]bool{}, slices.Concat(l.Dirs, now.Dirs)
	for name := range l.Files {
		names[name] = true
	}
	for name := range now.Files {
		names[name] = true
	}
	return distinct(slices.Collect(maps.Keys(names)), dirs)
}

// place monta una copia normal con lo que vuelve, la comprueba entera y la coloca como cualquier restauración, que guarda
// antes lo que había y aguanta un corte de luz.
func (s *Service) place(ctx context.Context, inst *instance.Instance, x *parcel, r record, base, now tree, user string, p *task.Progress) (blocked bool, err error) {
	id := inst.ID()
	dir := filepath.Join(s.work(id), "incoming")
	if err := errors.Join(os.RemoveAll(dir), os.MkdirAll(dir, workPerm)); err != nil {
		return false, files.Explain(err)
	}
	defer os.RemoveAll(dir)
	if err := files.Room(dir, 3*x.letter.size(), files.MinFree); err != nil {
		return false, err
	}
	name := filepath.Join(dir, "copia.tar.zst")
	next, err := s.assemble(ctx, inst, x, base, now, name, p)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, files.Explain(err)
	}
	b, err := s.Backups.ImportSync(ctx, id, name, p)
	if err != nil {
		return false, files.Explain(err)
	}
	defer s.drop(id, b.ID)
	if err := os.Remove(name); err != nil {
		s.Log.Warn("borrar un archivo de paso", "error", err)
	}

	// Desde aquí un corte se arregla con lo que queda apuntado: ver comeBack y Recover.
	r.State, r.Target, r.Came, r.Review, r.Author = StatePlacing, digest(next.sums), x.sum, next.review, x.name
	keys, changed := s.version(inst, x.Server.Variables)
	r.Reinstall = changed
	if changed {
		have, _ := inst.Portable()
		r.Before = map[string]any{}
		for _, key := range keys {
			r.Before[key] = have.Variables[key]
		}
	}
	if err := s.save(id, r); err != nil {
		return false, err
	}
	undo := func(cause error) error {
		_, err := s.revert(context.WithoutCancel(ctx), id, r)
		return errors.Join(cause, err)
	}
	if changed {
		if err := s.Manager.AdoptFrom(ctx, id, x.Server.Variables, keys); err != nil {
			return false, undo(err)
		}
	}
	if blocked, err = s.Backups.RestoreReturned(ctx, inst, b.ID, user, p); blocked {
		return true, files.Explain(err)
	}
	if err != nil {
		return false, undo(files.Explain(err))
	}
	return false, s.finish(ctx, inst, r, p)
}

// switched dice si volvió con otro software. Pasar de Paper a Vanilla, por ejemplo, apagaría los plugins de aquí, también los
// que protegen el servidor, sin que nadie lo apruebe.
func (s *Service) switched(inst *instance.Instance, theirs map[string]any) bool {
	mine, known := s.pinned(inst)["software"]
	other, came := theirs["software"]
	return known && came && !reflect.DeepEqual(mine, other)
}

// version compara el programa instalado con el que usó la otra persona.
func (s *Service) version(inst *instance.Instance, theirs map[string]any) (keys []string, changed bool) {
	for key, value := range s.pinned(inst) {
		keys = append(keys, key)
		if other, ok := theirs[key]; ok && !reflect.DeepEqual(other, value) {
			changed = true
		}
	}
	return keys, changed
}

// revert deshace lo apuntado de una devolución que no se colocó: sigue prestado.
func (s *Service) revert(ctx context.Context, id string, r record) (record, error) {
	if r.State != StatePlacing {
		return r, nil
	}
	if r.Reinstall {
		if _, err := s.Manager.Update(ctx, id, instance.Input{Variables: r.Before}); err != nil {
			return r, err
		}
	}
	r.State, r.Target, r.Came, r.Before, r.Reinstall, r.Review, r.Author = StateOut, "", "", nil, false, nil, ""
	return r, s.save(id, r)
}

// finish termina una devolución ya colocada.
func (s *Service) finish(ctx context.Context, inst *instance.Instance, r record, p *task.Progress) error {
	var ierr error
	if r.Reinstall {
		// El mundo puede haber pasado a otra versión: con el programa de antes se estropearía.
		if ierr = inst.InstallHeld(ctx, func(step string) { p.Step(step, 0) }); ierr != nil {
			inst.SetInstalled("la otra persona usó otra versión y no se pudo instalar; usa «Reinstalar»")
		}
	}
	return errors.Join(s.save(inst.ID(), r.settled()), ierr)
}

func (s *Service) drop(id, copied string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.Backups.Delete(ctx, id, copied); err != nil {
		s.Log.Warn("borrar una copia de paso", "instance", id, "error", err)
	}
}

// mix es la carpeta que va a quedar: lo que vuelve, más lo que se conserva de aquí.
type mix struct {
	sums   map[string]string
	review []Item
}

func (s *Service) assemble(ctx context.Context, inst *instance.Instance, x *parcel, base, now tree, name string, p *task.Progress) (mix, error) {
	out := mix{sums: map[string]string{}}
	root, err := os.OpenRoot(inst.Dir())
	if err != nil {
		return out, err
	}
	defer root.Close()
	exclude, err := glob.Parse(inst.Template().Backup.Exclude)
	if err != nil {
		return out, err
	}
	file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return out, err
	}
	defer file.Close()
	a, err := backup.NewAssembler(file, backup.Manifest{ID: x.Loan, Instance: inst.ID(), InstanceName: inst.View().Name, Template: inst.Template().ID,
		CreatedAt: s.Now().UTC().Truncate(time.Second), Exclude: inst.Template().Backup.Exclude, Skipped: now.Stay}, slices.Sorted(slices.Values(slices.DeleteFunc(slices.Clone(x.Dirs), exclude.Match))))
	if err != nil {
		return out, err
	}
	h, err := s.holder(inst.ID())
	if err != nil {
		return out, err
	}
	keep := []string{} // se quedan los de aquí
	p.StepCoded("Comprobando cada archivo", "backup.step.check_files", nil, x.size)
	err = x.each(ctx, p.Add, func(name string, f sentFile, e archive.Entry, head []byte, r io.Reader) error {
		if exclude.Match(name) {
			return nil // aquí se queda lo de aquí
		}
		old, had := base.Files[name]
		if !had && remade(name) {
			return nil
		}
		if had && (old.Sent == f.SHA256 || remade(name)) {
			keep = append(keep, name) // sigue igual, y aquí están sus claves
			return nil
		}
		if name == props.FileName {
			theirs, err := readProps(r)
			if err != nil {
				return err
			}
			data, err := mergeProps(root, theirs, x.letter)
			if err != nil {
				return err
			}
			out.sums[name] = sumOf(data)
			return a.Add(backup.ManifestFile{Path: name, Size: int64(len(data)), SHA256: out.sums[name]}, false, sane(e.ModTime), bytes.NewReader(data))
		}
		kind := kindOf(name, head)
		if kind == KindData && had && old.cleared() {
			kind = KindSecret
		}
		if kind == KindData {
			out.sums[name] = f.SHA256
			return a.Add(backup.ManifestFile{Path: name, Size: f.Size, SHA256: f.SHA256}, false, sane(e.ModTime), r)
		}
		change := ChangeNew
		if had {
			change = ChangeUpdated
			keep = append(keep, name)
		}
		return h.hold(Item{name, kind, change, f.Size, f.SHA256}, r)
	})
	if err != nil {
		return out, err
	}
	for name := range base.Files {
		if _, ok := x.Files[name]; ok {
			continue
		}
		head, err := headOf(root, name)
		if err != nil {
			return out, err
		}
		kind := kindOf(name, head)
		if kind == KindData && base.Files[name].cleared() {
			kind = KindSecret
		}
		if name == props.FileName || remade(name) {
			keep = append(keep, name)
			continue
		}
		// Quitar un programa también lo decide su dueña: puede ser el que protege el servidor.
		if kind != KindData {
			keep = append(keep, name)
			if err := h.note(Item{Path: name, Kind: kind, Change: ChangeRemoved}); err != nil {
				return out, err
			}
		}
	}
	slices.Sort(keep)
	for _, name := range keep {
		if out.sums[name], err = addLocal(ctx, a, root, name, base.Files[name].Local); err != nil {
			return out, err
		}
	}
	out.review = h.items()
	return out, errors.Join(a.Close(), file.Sync(), file.Close())
}

func headOf(root *os.Root, name string) ([]byte, error) {
	f, _, err := archive.OpenRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	head := make([]byte, headSize)
	n, err := io.ReadFull(f, head)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil
	}
	return head[:n], err
}

func addLocal(ctx context.Context, a *backup.Assembler, root *os.Root, name, sum string) (string, error) {
	f, info, err := archive.OpenRegular(root, name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	exec := info.Mode().Perm()&0o100 != 0
	return sum, a.Add(backup.ManifestFile{Path: name, Size: info.Size(), SHA256: sum}, exec, info.ModTime(), reader{ctx, f})
}

// ownProps son los ajustes que llevan a otras direcciones o archivos: tampoco se toman.
var ownProps = []string{"text-filtering", "resource-pack", "bug-report-link"}

// mergeProps deja el server.properties de aquí y toma del que vuelve solo los ajustes del juego. Los de seguridad, red,
// consolas remotas y claves los decide su dueña.
func mergeProps(root *os.Root, data []byte, l letter) ([]byte, error) {
	f, _, err := archive.OpenRegular(root, props.FileName)
	if errors.Is(err, fs.ErrNotExist) {
		return harmless(root, data), nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	theirs := props.Parse(data)
	if data, err = readProps(f); err != nil {
		return nil, err
	}
	mc, _ := l.Server.Variables["mc_version"].(string)
	mine := props.Parse(data)
	for key := range theirs.Map() {
		value := theirs.Value(mc, key)
		s, known := props.Known(key)
		if !known || s.Locked != "" || props.AdminOnly(key) || slices.ContainsFunc(ownProps, func(part string) bool { return strings.Contains(key, part) }) {
			continue
		}
		if _, ok := l.Files[value+"/level.dat"]; key == "level-name" && !ok {
			continue // solo se cambia de mundo a uno que haya venido
		}
		// Lo que no valga se queda como estaba.
		if next, _, err := props.Change(mc, mine, map[string]string{key: value}); err == nil {
			mine = next
		}
	}
	return mine.Bytes(), nil
}

// ---- lo que espera ----

// holder guarda fuera de la carpeta del servidor lo que hay que aprobar, con su huella por nombre: ni su nombre ni su
// extensión llegan al disco.
type holder struct {
	dir  string
	list []Item
}

func (s *Service) holder(id string) (*holder, error) {
	h := &holder{dir: filepath.Join(s.work(id), heldDir)}
	return h, errors.Join(os.RemoveAll(h.dir), os.MkdirAll(h.dir, workPerm))
}

func (h *holder) note(i Item) error {
	if len(h.list) >= maxReview {
		return fault.WithCode(fault.TooLarge("trae demasiados programas para revisarlos"), "loan.too_many_programs", nil)
	}
	h.list = append(h.list, i)
	return nil
}

func (h *holder) hold(i Item, r io.Reader) error {
	if err := h.note(i); err != nil {
		return err
	}
	out, err := os.OpenFile(filepath.Join(h.dir, i.SHA256), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil // el mismo contenido con otro nombre; each comprueba igual su huella
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	return errors.Join(err, out.Close())
}

func (h *holder) items() []Item {
	slices.SortFunc(h.list, func(a, b Item) int { return strings.Compare(a.Path, b.Path) })
	return h.list
}
