package tandem

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/instance"
)

// Desactivar sincronización con Behind=true (o dos veces a la vez) no puede anunciar un punto viejo ni 0 en Drive.
func TestDisableBehindDoesNotRevertCloud(t *testing.T) {
	_, sala, portatil, a, b := dos(t, 0)
	must(t, sala.enciende(a, ""))
	sala.write(a, "mundo/region/r.0.0.mca", "v2")
	sala.sube(a)

	// El portátil toma el turno pero se corta antes de bajar v2 (queda Behind=true y su table.json aún apunta a v1).
	portatil.net.Fail(func(op, name string) (error, bool) {
		if op == "get" || contains(name, "free.") {
			return errCut, false
		}
		return nil, true
	})
	if err := portatil.enciende(b, ""); err == nil {
		t.Fatal("debía fallar al bajar")
	}
	portatil.net.Fail(nil)
	if !portatil.Service.read(portatil.get(b)).Behind {
		t.Fatal("debía quedar Behind")
	}

	// Dos Disable a la vez sobre el portátil: suelta anunciando v2 (held.Base), nunca v1 ni 0.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() { errs[i] = portatil.Disable(ctx, b) })
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("disable: %v", errs)
	}

	must(t, sala.enciende(a, ""))
	if got := sala.read(a, "mundo/region/r.0.0.mca"); got != "v2" {
		t.Errorf("la nube retrocedió: %q", got)
	}
	if len(sala.aparte(a)) != 0 {
		t.Errorf("no debía crear copia aparte: %v", sala.aparte(a))
	}
}

// Editar archivos mientras wrapUp sube un paquete impide soltar el turno sin haber subido el cambio nuevo.
func TestWrapUpDoesNotDropEditsDuringUpload(t *testing.T) {
	_, sala, portatil, a, b := dos(t, 0)
	must(t, sala.enciende(a, ""))
	sala.write(a, "mundo/region/r.0.0.mca", "antes")
	sala.apaga(a)

	var edited atomic.Bool
	sala.net.Fail(func(op, name string) (error, bool) {
		if op == "put" && contains(name, "pack.") && edited.CompareAndSwap(false, true) {
			sala.write(a, "mundo/region/r.0.0.mca", "editado-durante-subida")
		}
		return nil, true
	})
	pasa(2*time.Minute, sala)
	if !edited.Load() {
		t.Fatal("no se disparó la edición durante la subida")
	}
	if sala.Service.read(sala.get(a)).Held == nil {
		t.Fatal("soltó el turno antes de subir el cambio hecho durante la subida")
	}
	pasa(2*time.Minute, sala)
	must(t, portatil.enciende(b, ""))
	if got := portatil.read(b, "mundo/region/r.0.0.mca"); got != "editado-durante-subida" {
		t.Errorf("se perdió el cambio hecho durante la subida: %q", got)
	}
}

// Puntos y paquetes hostiles de la nube se rechazan: desbordamientos, rutas raras, bombas tar y Exclude=["**"].
func TestUntrustedPointAndPackRejected(t *testing.T) {
	r := ref{Epoch: 1, N: 1, Nonce: "n1", ID: "id1"}
	validSum := strings.Repeat("a", 64)

	// Desbordamiento en suma de tamaños de archivos.
	big := point{
		Schema: pointSchema, Ref: r, Server: instance.Travel{Template: "testgame"},
		Packs: map[string]packInfo{"p1": {Size: 10, SHA256: validSum, Content: math.MaxInt64}},
		Files: map[string]saved{
			"a": {Size: math.MaxInt64/2 + 100, SHA256: validSum, Pack: "p1", Item: 0},
			"b": {Size: math.MaxInt64/2 + 100, SHA256: validSum, Pack: "p1", Item: 1},
		},
	}
	data, err := big.encode()
	must(t, err)
	if _, err := decodePoint(data, r); !errors.Is(err, errPoint) {
		t.Errorf("aceptó desbordamiento de tamaño: %v", err)
	}

	// fits rechaza "." y carpetas inválidas.
	for _, bad := range []point{
		{Files: map[string]saved{".": {}}},
		{Dirs: []string{"../fuera"}},
		{Dirs: []string{"."}},
	} {
		if err := fits(bad); code(err) != "sync.names" {
			t.Errorf("fits aceptó %+v: %v", bad, err)
		}
	}

	// unpack rechaza un paquete que contiene entradas de más o especiales/infladas respecto a info.Content.
	_, sala, _, a, _ := dos(t, 0)
	dir := t.TempDir()
	packPath := filepath.Join(dir, "hostil.tar.zst")
	f, err := os.Create(packPath)
	must(t, err)
	w, err := archive.NewWriter(archive.TarZst, f)
	must(t, err)
	must(t, w.File("0", 4, false, t0, strings.NewReader("hola")))
	must(t, w.File("999", 1024, false, t0, bytes.NewReader(make([]byte, 1024))))
	must(t, errors.Join(w.Close(), f.Close()))
	sum, size, err := sumFile(packPath)
	must(t, err)
	rawPack, err := os.ReadFile(packPath)
	must(t, err)

	sv := sala.get(a)
	srvID := sala.Service.read(sv).Server
	fake := &staticRemote{files: map[string][]byte{packName(srvID, "p1"): rawPack}}
	var outBuf bytes.Buffer
	asm, err := backup.NewAssembler(&outBuf, backup.Manifest{CreatedAt: t0}, nil)
	must(t, err)
	j := &job{s: sala.Service, sv: sv, inst: sala.inst(a)}
	err = j.unpack(ctx, fake, dir, "p1", packInfo{Size: size, SHA256: sum, Content: 4},
		[]piece{{name: "hola.txt", saved: saved{Size: 4, SHA256: validSum, Pack: "p1", Item: 0}}}, asm)
	if !errors.Is(err, errPoint) {
		t.Errorf("unpack debía rechazar contenido inflado: %v", err)
	}

	// Un punto malicioso con Exclude=["**"] cuando falta table.json no puede evitar la copia aparte de lo local.
	d, sala2, portatil2, a2, b2 := dos(t, 0)
	must(t, sala2.enciende(a2, ""))
	sala2.write(a2, "mundo/region/r.0.0.mca", "de-la-nube")
	sala2.sube(a2)
	d.Edit(func(name string, raw []byte) []byte {
		if !contains(name, "point.") {
			return raw
		}
		base := filepath.Base(name)
		refStr := strings.TrimSuffix(strings.TrimPrefix(base, "point."), ".json.gz")
		ref, ok := parseRef(refStr)
		if !ok {
			return raw
		}
		p, err := decodePoint(raw, ref)
		if err != nil {
			return raw
		}
		p.Exclude = []string{"mundo/**"}
		out, err := p.encode()
		if err != nil {
			return raw
		}
		return out
	})
	portatil2.write(b2, "mundo/region/r.0.0.mca", "local-valioso")
	_ = os.Remove(filepath.Join(portatil2.work(b2), tableFile))
	_ = os.RemoveAll(filepath.Join(portatil2.work(b2), "points"))
	must(t, portatil2.enciende(b2, ""))
	apart := portatil2.aparte(b2)
	if len(apart) != 1 || portatil2.read(apart[0], "mundo/region/r.0.0.mca") != "local-valioso" {
		t.Errorf("sin table.json, Exclude=['mundo/**'] saltó la copia aparte: %v", apart)
	}
}

type staticRemote struct {
	files   map[string][]byte
	folder  []cloud.Entry
	deleted []string
}

func (r *staticRemote) List(context.Context) ([]cloud.Entry, error) { return r.folder, nil }
func (r *staticRemote) Stored(context.Context) (int, error)         { return len(r.files), nil }
func (r *staticRemote) Put(context.Context, string, string) error   { return nil }
func (r *staticRemote) Send(context.Context, string, string, int64) error {
	return nil
}
func (r *staticRemote) Free(context.Context) (int64, bool, error) { return 0, false, nil }
func (r *staticRemote) Folder(_ context.Context, dir string) ([]cloud.Entry, error) {
	if dir == stateDir {
		return r.folder, nil
	}
	var out []cloud.Entry
	for name, b := range r.files {
		out = append(out, cloud.Entry{Path: name, Size: int64(len(b)), At: t0})
	}
	return out, nil
}
func (r *staticRemote) Get(_ context.Context, name string, w io.Writer) error {
	b, ok := r.files[name]
	if !ok {
		return errors.New("not found")
	}
	_, err := w.Write(b)
	return err
}
func (r *staticRemote) Delete(_ context.Context, names []string, _ bool) error {
	r.deleted = append(r.deleted, names...)
	return nil
}

// Remove nunca borra nada fuera de sync/data/<servidor> aunque el listado traiga "..".
func TestRemoveDoesNotEscapeServerDir(t *testing.T) {
	_, sala, _, a, _ := dos(t, 0)
	srvID := sala.Service.read(sala.get(a)).Server
	must(t, sala.Disable(ctx, a))

	c := claim{Server: srvID, Epoch: 1, Device: "dev1", Nonce: "n1"}
	f := freed{Server: srvID, Epoch: 1, Device: "dev1", Nonce: "n1"}
	fake := &staticRemote{
		folder: []cloud.Entry{{Path: c.name(), At: t0}, {Path: f.name(), At: t0}},
		files: map[string][]byte{
			"../../copia-ajena.tar.zst": []byte("x"),
			"../ajeno/point.1-1-a-b":    []byte("x"),
			"pack.ok.tar.zst":           []byte("x"),
		},
	}
	sala.Cloud = fixedCloud{fake}
	must(t, sala.Remove(ctx, user, srvID))
	for _, n := range fake.deleted {
		if strings.Contains(n, "copia-ajena") || strings.Contains(n, "ajeno") || strings.Contains(n, "..") {
			t.Errorf("Remove escapó de su carpeta: %q", n)
		}
	}
}

type fixedCloud struct{ r cloud.Remote }

func (c fixedCloud) Open(context.Context, string) (cloud.Remote, error) { return c.r, nil }
func (c fixedCloud) Explain(_ context.Context, err error) error         { return err }

// attach impide enlazar dos instancias locales al mismo servidor en la nube; Holds no confía si el reloj retrocedió;
// y un Ready más lento que trustFor sigue encendiendo si el turno sigue siendo nuestro.
func TestAttachDuplicateClockJumpAndSlowReady(t *testing.T) {
	d, sala, portatil, a, b := dos(t, 0)
	must(t, sala.enciende(a, ""))

	// attach no deja enlazar otra instancia al mismo servidor en la nube.
	name := "Otra"
	other, done, err := sala.Manager.DuplicatePrivate(ctx, a, instance.Input{Name: &name})
	must(t, err)
	done(nil)
	srvID := sala.Service.read(sala.get(a)).Server
	if err := sala.attach(ctx, other, link{Server: srvID}); code(err) != "sync.already_here" {
		t.Errorf("attach permitió duplicar servidor: %v", err)
	}

	// Si el reloj local retrocede antes de sv.verified, Holds deja de confiar.
	if !sala.Holds(a) {
		t.Fatal("debía tener el turno")
	}
	sala.set(sala.get(a), func(sv *server) { sv.verified = sala.Now().Add(time.Hour) })
	if sala.Holds(a) {
		t.Error("Holds confió con el reloj atrasado")
	}
	sala.sube(a)

	// Si Ready tarda más que trustFor (4 min), turnOn refresca la comprobación y enciende igual.
	portatil.Ready = func(context.Context, *instance.Instance, func(string)) error {
		d.Advance(4 * time.Minute)
		return nil
	}
	must(t, portatil.enciende(b, ""))
	if !portatil.inst(b).Online() {
		t.Error("no encendió tras un Ready lento")
	}
}
