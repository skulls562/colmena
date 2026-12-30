package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// Lo de este archivo es para la sincronización entre equipos (paquete tandem). Lo que llega de otro equipo se monta como
// una copia normal y se coloca por el mismo camino que cualquier restauración, que guarda antes lo que había y aguanta
// un corte de luz.

// Assembler escribe una copia archivo a archivo. No comprueba las huellas: lo hace ImportSync al admitirla.
type Assembler struct {
	out *archive.Writer
	m   Manifest
}

// NewAssembler empieza una copia con esas carpetas. De m se usa lo que no son los archivos.
func NewAssembler(w io.Writer, m Manifest, dirs []string) (*Assembler, error) {
	out, err := archive.NewWriter(archive.TarZst, w)
	if err != nil {
		return nil, err
	}
	m.Schema, m.Files = manifestSchema, []ManifestFile{}
	for _, name := range dirs {
		if err := out.Dir(name, m.CreatedAt); err != nil {
			return nil, err
		}
	}
	return &Assembler{out, m}, nil
}

// Add mete un archivo.
func (a *Assembler) Add(f ManifestFile, exec bool, mod time.Time, r io.Reader) error {
	a.m.Files = append(a.m.Files, f)
	return a.out.File(f.Path, f.Size, exec, mod, r)
}

// Close escribe el manifiesto y termina la copia. No cierra el destino.
func (a *Assembler) Close() error {
	data, err := json.Marshal(a.m)
	if err != nil {
		return err
	}
	if err := a.out.File(manifestName, int64(len(data)), false, a.m.CreatedAt, bytes.NewReader(data)); err != nil {
		return err
	}
	return a.out.Close()
}

// ImportSync admite una copia montada con Assemble después de comprobarla entera, como una bajada de la nube.
func (s *Service) ImportSync(ctx context.Context, instanceID, file string, p *task.Progress) (Backup, error) {
	return s.admit(ctx, instanceID, file, "De otro equipo", systemUser, ReasonSync, p)
}

// RestoreSync es RestoreHeld, pero lo que había queda como copia de «antes de sincronizar», con su propia retención: si
// no, empujaría fuera las que la persona hizo al restaurar.
func (s *Service) RestoreSync(ctx context.Context, inst *instance.Instance, id string, p *task.Progress) (blocked bool, err error) {
	return s.restoreHeld(ctx, &restoration{s: s, inst: inst, user: systemUser, reason: ReasonPreSync, name: "Antes de sincronizar"}, id, p)
}
