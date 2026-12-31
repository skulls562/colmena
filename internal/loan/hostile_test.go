package loan

import (
	"archive/tar"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/skulls562/colmena/internal/cloud/cloudtest"
	"github.com/skulls562/colmena/internal/friend"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// forged monta un sobre a mano, con una carta y unos archivos que no tienen por qué cuadrar.
func forged(t *testing.T, signer friend.Identity, to friend.Public, l letter, files []tar.Header, bodies map[string]string) []byte {
	t.Helper()
	text, err := json.Marshal(l)
	must(t, err)
	sig, err := signer.Sign(text)
	must(t, err)
	var out bytes.Buffer
	box, err := friend.Seal(&out, to)
	must(t, err)
	for _, part := range [][]byte{binary.BigEndian.AppendUint32(nil, uint32(len(text))), text, sig} {
		_, err := box.Write(part)
		must(t, err)
	}
	z, err := zstd.NewWriter(box)
	must(t, err)
	w := tar.NewWriter(z)
	for _, h := range files {
		h.Mode, h.Size = 0o777, int64(len(bodies[h.Name]))
		must(t, w.WriteHeader(&h))
		_, err := w.Write([]byte(bodies[h.Name]))
		must(t, err)
	}
	must(t, errors.Join(w.Close(), z.Close(), box.Close()))
	return out.Bytes()
}

func plain(l letter, bodies map[string]string) (letter, []tar.Header) {
	l.Files = map[string]sentFile{}
	var list []tar.Header
	for _, name := range slices.Sorted(maps.Keys(bodies)) {
		l.Files[name] = sentFile{int64(len(bodies[name])), sumOf([]byte(bodies[name]))}
		list = append(list, tar.Header{Name: name, Typeflag: tar.TypeReg})
	}
	return l, list
}

// Nada de esto puede dejar rastro: ni un servidor nuevo ni un archivo fuera de sitio.
func TestHostileParcels(t *testing.T) {
	d := cloudtest.New()
	luis, mala := newPC(t, d, "luis"), newPC(t, d, "mala")
	luis.knows(mala)
	me, err := luis.identity(ctx, "luis")
	must(t, err)
	her, err := mala.identity(ctx, "mala")
	must(t, err)
	other, err := friend.New()
	must(t, err)
	good := letter{Schema: letterSchema, Kind: kindLoan, Loan: task.NewID() + task.NewID(), From: her.Public().Code(), To: me.Public().Code(), Name: "x", Server: instance.Portable{Template: "mundo"}}
	bodies := map[string]string{"world/level.dat": "nivel"}

	for name, c := range map[string]struct {
		code string
		make func() []byte
	}{
		"la firma otra persona": {"loan.does_not_match", func() []byte { l, f := plain(good, bodies); return forged(t, other, me.Public(), l, f, bodies) }},
		"de un desconocido": {"loan.unknown_author", func() []byte {
			l, f := plain(good, bodies)
			l.From = other.Public().Code()
			return forged(t, other, me.Public(), l, f, bodies)
		}},
		"iba para otra persona": {"loan.does_not_match", func() []byte {
			l, f := plain(good, bodies)
			l.To = other.Public().Code()
			return forged(t, her, me.Public(), l, f, bodies)
		}},
		"cifrado para otra persona": {"loan.cannot_open", func() []byte { l, f := plain(good, bodies); return forged(t, her, other.Public(), l, f, bodies) }},
		"cortado": {"loan.cannot_open", func() []byte {
			l, f := plain(good, bodies)
			data := forged(t, her, me.Public(), l, f, bodies)
			return data[:len(data)-20]
		}},
		"no es un préstamo": {"loan.not_a_box", func() []byte { return []byte("PK\x03\x04 cualquier cosa que no es un sobre de Colmena") }},
		"otra versión": {"server.other_version", func() []byte {
			l, f := plain(good, bodies)
			l.Schema = 9
			return forged(t, her, me.Public(), l, f, bodies)
		}},
		"se sale de la carpeta": {"loan.does_not_match", func() []byte {
			b := map[string]string{"../fuera.txt": "x"}
			l, f := plain(good, b)
			return forged(t, her, me.Public(), l, f, b)
		}},
		"trae el programa del servidor": {"loan.does_not_match", func() []byte {
			b := map[string]string{"server.jar": "x"}
			l, f := plain(good, b)
			return forged(t, her, me.Public(), l, f, b)
		}},
		"toca lo privado de Colmena": {"loan.does_not_match", func() []byte {
			b := map[string]string{".Colmena/instalacion.json": "x"}
			l, f := plain(good, b)
			return forged(t, her, me.Public(), l, f, b)
		}},
		"dos nombres que se pisan": {"loan.does_not_match", func() []byte {
			b := map[string]string{"plugins/a.yml": "x", "Plugins/A.yml": "y"}
			l, f := plain(good, b)
			return forged(t, her, me.Public(), l, f, b)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := luis.gets(c.make())
			luis.wantCode(err, c.code)
			if ids := luis.Manager.IDs(); len(ids) != 0 {
				t.Errorf("quedaron %v", ids)
			}
		})
	}

	// Lo que solo se ve al leer los archivos también deshace el servidor entero.
	for name, c := range map[string]func(l letter, f []tar.Header) ([]tar.Header, map[string]string){
		"otro contenido": func(_ letter, f []tar.Header) ([]tar.Header, map[string]string) {
			return f, map[string]string{"world/level.dat": "nivol"}
		},
		"uno de más": func(_ letter, f []tar.Header) ([]tar.Header, map[string]string) {
			return append(f, tar.Header{Name: "plugins/x.jar", Typeflag: tar.TypeReg}), map[string]string{"world/level.dat": "nivel", "plugins/x.jar": "PK"}
		},
		"uno de menos": func(letter, []tar.Header) ([]tar.Header, map[string]string) { return nil, nil },
		"repetido":     func(_ letter, f []tar.Header) ([]tar.Header, map[string]string) { return append(f, f...), bodies },
		"un enlace": func(letter, []tar.Header) ([]tar.Header, map[string]string) {
			return []tar.Header{{Name: "world/level.dat", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			l, f := plain(good, bodies)
			f, b := c(l, f)
			_, err := luis.gets(forged(t, her, me.Public(), l, f, b))
			if err == nil {
				t.Error("entró")
			}
			if ids := luis.Manager.IDs(); len(ids) != 0 {
				t.Errorf("quedaron %v", ids)
			}
			if left, _ := os.ReadDir(filepath.Join(luis.dir, "loans")); len(left) != 0 {
				t.Errorf("quedó trabajo a medias: %v", left)
			}
		})
	}

	// Una carta correcta que además pide cambiar cómo se ejecuta el servidor entra sin eso.
	l, f := plain(good, bodies)
	l.Server.Variables = map[string]any{"java": "-javaagent:malo.jar", "ram": 60000, "clave": "x"}
	got, err := luis.gets(forged(t, her, me.Public(), l, f, bodies))
	must(t, err)
	v := luis.inst(got.Instance).Travel()
	if v.Variables["java"] != nil && v.Variables["java"] != "" || v.Secrets["clave"] == "x" {
		t.Errorf("%+v", v)
	}
	if ram, _ := luis.inst(got.Instance).Portable(); ram.Variables["ram"] == 60000 {
		t.Error("decide la memoria de otro equipo")
	}
	// Y dos veces el mismo préstamo no son dos servidores.
	_, err = luis.gets(forged(t, her, me.Public(), l, f, bodies))
	luis.wantCode(err, "loan.already_here")
}

// Quien pidió prestado un servidor no puede devolver otro en su lugar, ni alguien distinto devolver el de otro.
func TestOnlyTheBorrowerReturns(t *testing.T) {
	ana, luis, a, _ := prestado(t)
	d := cloudtest.New()
	mala := newPC(t, d, "mala")
	ana.knows(mala)
	her, err := mala.identity(ctx, "mala")
	must(t, err)
	me, err := ana.identity(ctx, "ana")
	must(t, err)
	bodies := map[string]string{"world/level.dat": "falso"}
	l, f := plain(letter{Schema: letterSchema, Kind: kindReturn, Loan: ana.record(a).Loan, From: her.Public().Code(), To: me.Public().Code(), Name: "x",
		Server: instance.Portable{Template: "mundo"}}, bodies)
	got, err := ana.gets(forged(t, her, me.Public(), l, f, bodies))
	must(t, err)
	if got.Returned || got.Instance == a {
		t.Errorf("%+v", got)
	}
	ana.wantFiles(a, map[string]string{"world/level.dat": "nivel"})
	if st := ana.Status(a, true); st.State != StateOut || st.Friend != luis.name {
		t.Errorf("%+v", st)
	}
}

// Lo que la plantilla deja fuera de las copias se queda como está aquí, aunque venga en la devolución.
func TestReturnCannotTouchWhatStays(t *testing.T) {
	ana, luis, a, _ := prestado(t)
	him, err := luis.identity(ctx, "luis")
	must(t, err)
	me, err := ana.identity(ctx, "ana")
	must(t, err)
	bodies := map[string]string{"world/level.dat": "nivel", "basura/x": "suyo", "basura/y": "suyo"}
	l, f := plain(letter{Schema: letterSchema, Kind: kindReturn, Loan: ana.record(a).Loan, From: him.Public().Code(), To: me.Public().Code(), Name: "x",
		Server: instance.Portable{Template: "mundo"}, Dirs: []string{"basura"}}, bodies)
	got, err := ana.gets(forged(t, him, me.Public(), l, f, bodies))
	must(t, err)
	if !got.Returned {
		t.Errorf("%+v", got)
	}
	ana.wantFiles(a, map[string]string{"basura/x": "no sale", "basura/y": none, "server.jar": "programa", "plugins/casa/clave.key": "privada", "plugins/casa.jar": jar})
}

func TestApprovalsAreForWhatWasSeen(t *testing.T) {
	_, luis, _, b := prestado(t)
	sum := luis.Status(b, true).Review[1].SHA256
	luis.wantCode(luis.Decide(ctx, b, []Approval{{"plugins/casa.jar", sumOf([]byte("otra cosa"))}}), "loan.review_changed")
	luis.wantCode(luis.Decide(ctx, b, []Approval{{"plugins/otro.jar", sum}}), "loan.review_changed")
	// Si alguien cambia lo guardado, no se pone.
	must(t, os.WriteFile(filepath.Join(luis.dir, "loans", b, heldDir, sum), []byte(evil), 0o600))
	luis.wantCode(luis.Decide(ctx, b, []Approval{{"plugins/casa.jar", sum}}), "loan.held_changed")
	luis.wantFiles(b, map[string]string{"plugins/casa.jar": none, "plugins/casa.jar" + partSuffix: none})
	luis.wantCode(luis.starts(b), "loan.review_first")
}

// Reiniciar no suelta nada, y un corte mientras se colocaba la devolución se termina o se deshace.
func TestCutWhilePlacing(t *testing.T) {
	ana, luis, a, b := prestado(t)
	luis.close()
	luis.open()
	luis.wantCode(luis.starts(b), "loan.review_first")
	luis.decides(b, "ops.json")
	luis.write(b, "world/region/r.0.0.mca", "v2")
	luis.write(b, "plugins/malo.jar", evil)
	_, err := luis.Manager.Update(ctx, b, instance.Input{Variables: map[string]any{"mc_version": "1.22"}})
	must(t, err)
	must(t, luis.returns(b))
	data := luis.parcel(b)

	// Se fue la luz con la versión ya cambiada y antes de colocar los archivos.
	cut := func() {
		r := ana.record(a)
		r.State, r.Target, r.Reinstall, r.Before = StatePlacing, "aún no", true, map[string]any{"mc_version": "1.21"}
		r.Review = []Item{{Path: "plugins/malo.jar", Kind: KindProgram, Change: ChangeNew}}
		must(t, ana.save(a, r))
		_, err := ana.Manager.Update(ctx, a, instance.Input{Variables: map[string]any{"mc_version": "1.22"}})
		must(t, err)
		ana.close()
		ana.open()
		ana.wantCode(ana.starts(a), "loan.half")
	}
	version := func() any { v, _ := ana.inst(a).Portable(); return v.Variables["mc_version"] }
	cut()
	must(t, ana.recovers(a))
	if version() != "1.21" || ana.Status(a, true).Blocked {
		t.Errorf("%v %+v", version(), ana.Status(a, true))
	}
	must(t, ana.starts(a))

	// Otra vez, pero volviendo a cargar el archivo: esta vez se coloca.
	must(t, ana.lends(a, luis))
	r := ana.record(a)
	r.Loan = luis.record(b).Loan
	must(t, ana.save(a, r))
	cut()
	got, err := ana.gets(data)
	must(t, err)
	if got.Instance != a || version() != "1.22" || ana.read(a, "world/region/r.0.0.mca") != "v2" {
		t.Fatalf("%+v %v", got, version())
	}
	want := "plugins/casa.jar:program:removed plugins/malo.jar:program:new"
	if w := ana.waiting(a); w != want {
		t.Errorf("esperan %q", w)
	}

	// Y si el corte llegó después de colocarla, se termina sin repetirla ni perder lo que espera.
	now, err := look(ctx, ana.inst(a), nil)
	must(t, err)
	r = ana.record(a)
	r.Role, r.State, r.Friend, r.Target = RoleLent, StatePlacing, luis.record(b).Friend, digest(now.locals())
	must(t, ana.save(a, r))
	ana.close()
	ana.open()
	must(t, ana.recovers(a))
	if w := ana.waiting(a); w != want {
		t.Errorf("esperan %q", w)
	}
	if len(ana.others(a)) != 0 {
		t.Error("se duplicó")
	}
}
