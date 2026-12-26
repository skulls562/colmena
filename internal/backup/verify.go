package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"path/filepath"
	"strings"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/task"
)

var errDamaged = fault.Conflict("la copia está dañada: su contenido no coincide con sus huellas")

// ownName valida un nombre de una copia hecha por Colmena. Es menos estricta que safepath: en
// Linux un juego puede tener archivos con nombres que Windows no admite, y hay que
// devolverlos tal cual. os.Root sigue impidiendo salir de la carpeta.
func ownName(name string) (string, error) {
	name = strings.TrimSuffix(name, "/")
	if !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsRune(name, 0) {
		return "", errors.New("la ruta no es válida en este sistema")
	}
	if first, _, _ := strings.Cut(name, "/"); strings.EqualFold(first, files.Private) && name != manifestName {
		return "", errors.New("la ruta es de uso interno")
	}
	return name, nil
}

// inspector calcula la huella de cada archivo mientras se lee y la compara al final con el
// manifiesto, que es la última entrada.
type inspector struct {
	seen     map[string]*measured
	manifest *Manifest
}

type measured struct {
	hash hash.Hash
	size int64
}

func (m *measured) Write(b []byte) (int, error) {
	m.size += int64(len(b))
	return m.hash.Write(b)
}

func newInspector() *inspector { return &inspector{seen: map[string]*measured{}} }

func (i *inspector) visit(e archive.Entry, name string, r io.Reader) (io.Reader, bool, error) {
	if i.manifest != nil || e.Special {
		return nil, false, errDamaged // nada va después del manifiesto
	}
	if name == manifestName {
		data, err := io.ReadAll(io.LimitReader(r, maxManifest+1))
		if err != nil {
			return nil, false, err
		}
		var m Manifest
		if len(data) > maxManifest || json.Unmarshal(data, &m) != nil || m.Schema != manifestSchema {
			return nil, false, errDamaged
		}
		i.manifest = &m
		return nil, true, nil
	}
	if e.Dir {
		return r, false, nil
	}
	m := &measured{hash: sha256.New()}
	i.seen[name] = m
	return io.TeeReader(r, m), false, nil
}

// check compara lo leído con el manifiesto: ni un archivo de más, de menos o distinto.
func (i *inspector) check() (Manifest, error) {
	if i.manifest == nil || len(i.manifest.Files) != len(i.seen) {
		return Manifest{}, errDamaged
	}
	for _, f := range i.manifest.Files {
		m, ok := i.seen[f.Path]
		if !ok || m.size != f.Size || hex.EncodeToString(m.hash.Sum(nil)) != f.SHA256 {
			return Manifest{}, errDamaged
		}
	}
	return *i.manifest, nil
}

// openChecked abre una copia y comprueba la huella del archivo entero.
func (s *Service) openChecked(ctx context.Context, r record, p *task.Progress) (Object, error) {
	dest, err := s.open(r.Dir)
	if err != nil {
		return nil, err
	}
	defer dest.Close()
	obj, err := dest.Open(ctx, r.Key)
	if err != nil {
		return nil, err
	}
	p.StepCoded("Comprobando el archivo", "backup.step.check_archive", nil, r.Size)
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(h, progressWriter{ctx, p}), obj)
	if err == nil && (n != r.Size || hex.EncodeToString(h.Sum(nil)) != r.SHA256) {
		err = errDamaged
	}
	if err != nil {
		return nil, errors.Join(err, obj.Close())
	}
	return obj, nil
}

type progressWriter struct {
	ctx context.Context
	p   *task.Progress
}

func (w progressWriter) Write(b []byte) (int, error) {
	w.p.Add(int64(len(b)))
	return len(b), w.ctx.Err()
}

// Verify comprueba en segundo plano que una copia esté entera y anota el resultado.
func (s *Service) Verify(ctx context.Context, instanceID, id, user string) (task.Task, error) {
	r, err := s.ready(ctx, instanceID, id)
	if err != nil {
		return task.Task{}, err
	}
	return s.Tasks.Start(task.Spec{Instance: instanceID, Kind: "backup_verify", User: user, Ref: id,
		Run: func(ctx context.Context, p *task.Progress) error {
			err := s.verify(ctx, r, p)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			v := &Verification{At: now(), OK: err == nil}
			if err != nil {
				v.Error = fault.Text(err)
				switch {
				case errors.Is(err, errDamaged):
					v.ErrorCode = "backup.err.damaged"
				case fault.Is(err, fault.KindNotFound):
					v.ErrorCode = "backup.err.missing_file"
				default:
					if _, ok := fault.As(err); !ok {
						v.ErrorCode = "task.internal"
					}
				}
			}
			// Se relee: pudo cambiar de nombre mientras se comprobaba.
			current, ferr := s.find(ctx, instanceID, id)
			if ferr != nil {
				return errors.Join(err, ferr)
			}
			current.Verified = v
			return errors.Join(err, s.save(ctx, current, false))
		}})
}

func (s *Service) verify(ctx context.Context, r record, p *task.Progress) error {
	obj, err := s.openChecked(ctx, r, p)
	if err != nil {
		return err
	}
	defer obj.Close()
	p.StepCoded("Comprobando cada archivo", "backup.step.check_files", nil, r.Size)
	i := newInspector()
	err = archive.Read(ctx, r.Format, obj, r.Size, p.Add, func(e archive.Entry, body io.Reader) error {
		name, err := ownName(e.Name)
		if err != nil {
			return errDamaged
		}
		body, mine, err := i.visit(e, name, body)
		if mine || err != nil || e.Dir {
			return err
		}
		_, err = io.Copy(io.Discard, body)
		return err
	})
	if err != nil {
		return err
	}
	_, err = i.check()
	return err
}
