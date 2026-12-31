package modpack

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/task"
)

// MaxProfile es lo más que puede pesar un .mrpack del que solo se quiere la lista.
const MaxProfile = 128 << 20

// Profile es lo que dice el índice de un .mrpack. Mods son sus mods, con su huella.
type Profile struct {
	Name, Software, MCVersion string
	Mods                      []content.PackMod
}

// Profile lee solo el índice de un .mrpack: no descarga nada, no extrae nada y no lo guarda.
func (s *Service) Profile(ctx context.Context, r io.Reader) (_ Profile, err error) {
	if err := files.Room(s.Dir, 1, files.MinFree); err != nil {
		return Profile{}, err
	}
	root, err := s.open()
	if err != nil {
		return Profile{}, err
	}
	defer root.Close()
	name := "profile-" + task.NewID()
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return Profile{}, files.Explain(err)
	}
	defer func() { err = errors.Join(err, root.RemoveAll(name)) }()
	n, err := io.Copy(out, io.LimitReader(r, MaxProfile+1))
	if err = errors.Join(err, out.Close()); err != nil {
		return Profile{}, err
	}
	if n > MaxProfile {
		return Profile{}, fault.TooLarge("el modpack supera el máximo de %d MB", MaxProfile>>20)
	}
	s.reading.Lock() // después de recibirlo: quien sube despacio no hace esperar a nadie
	defer s.reading.Unlock()
	return readProfile(ctx, root, name)
}

func readProfile(ctx context.Context, root *os.Root, name string) (Profile, error) {
	var index []byte
	err := visitZip(ctx, root, name, func(_ archive.Entry, name string, r io.Reader) error {
		if name != modrinthIndex {
			return nil
		}
		if index != nil {
			return invalid("el modpack trae dos veces %s", modrinthIndex)
		}
		data, err := io.ReadAll(io.LimitReader(r, maxIndex+1))
		if len(data) > maxIndex {
			return fault.TooLarge("el índice del modpack es demasiado grande")
		}
		index = data
		return err
	})
	if err != nil {
		return Profile{}, files.Explain(err)
	}
	if index == nil {
		return Profile{}, invalid("ese archivo no es un .mrpack de Modrinth")
	}
	p, err := parseModrinth(index)
	if err != nil {
		return Profile{}, err
	}
	mods := slices.DeleteFunc(p.mods, func(m content.PackMod) bool { return !content.IsMod(m.File) })
	return Profile{p.name, p.software, p.mc, mods}, nil
}
