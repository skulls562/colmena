package api

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/imagefit"
	"github.com/skulls562/colmena/internal/instance"
)

// Imágenes que sube una persona: el icono que enseña Minecraft y la portada en Colmena.

const (
	iconFile                = "server-icon.png"
	iconSide                = 64
	coverWidth, coverHeight = 640, 360
	coversDir               = "covers"
)

// readImage lee el cuerpo de la petición y devuelve un PNG del tamaño pedido, acotando la memoria simultánea.
func (s *Server) readImage(w http.ResponseWriter, r *http.Request, width, height int) ([]byte, error) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, imagefit.MaxBytes+1))
	if err != nil {
		var large *http.MaxBytesError
		if !errors.As(err, &large) {
			return nil, err
		}
		return imagefit.PNG(nil, width, height) // demasiado grande: mismo error sin reservar 5 MB extra
	}
	return s.fitPNG(r, data, width, height)
}

// fitPNG redibuja una imagen de cualquiera como un PNG de ese tamaño, de una en una para acotar la memoria.
func (s *Server) fitPNG(r *http.Request, data []byte, width, height int) ([]byte, error) {
	if s.imageDecode != nil {
		select {
		case s.imageDecode <- struct{}{}:
			defer func() {
				debug.FreeOSMemory()
				<-s.imageDecode
			}()
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	return imagefit.PNG(data, width, height)
}

func sendPNG(w http.ResponseWriter, r *http.Request, data []byte, at time.Time) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "", at, bytes.NewReader(data))
}

// smallPNG lee un PNG ya guardado; uno demasiado grande o que no lo es cuenta como que no está.
func smallPNG(root *os.Root, name string) ([]byte, time.Time, error) {
	missing := fault.NotFound("no hay ninguna imagen")
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > imagefit.MaxBytes {
		return nil, time.Time{}, missing
	}
	data, err := root.ReadFile(name)
	if err != nil || !bytes.HasPrefix(data, []byte("\x89PNG\r\n")) {
		return nil, time.Time{}, missing
	}
	return data, info.ModTime(), nil
}

func (s *Server) getIcon(w http.ResponseWriter, r *http.Request) error {
	if _, _, err := s.minecraft(r); err != nil {
		return err
	}
	return s.use(r, false, func(_ *instance.Instance, f *files.Folder) error {
		data, at, err := smallPNG(f.Root(), iconFile)
		if err != nil {
			return err
		}
		sendPNG(w, r, data, at)
		return nil
	})
}

func (s *Server) putIcon(w http.ResponseWriter, r *http.Request) error {
	if _, _, err := s.minecraft(r); err != nil {
		return err
	}
	data, err := s.readImage(w, r, iconSide, iconSide)
	if err != nil {
		return err
	}
	return s.change(w, r, "minecraft.icon", iconFile, http.StatusNoContent, func(f *files.Folder) (any, error) {
		// Se quita primero: si fuera un enlace, no se escribe a través de él.
		if err := f.Root().Remove(iconFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, files.Explain(err)
		}
		return nil, files.Explain(f.Root().WriteFile(iconFile, data, 0o640))
	})
}

func (s *Server) deleteIcon(w http.ResponseWriter, r *http.Request) error {
	if _, _, err := s.minecraft(r); err != nil {
		return err
	}
	return s.change(w, r, "minecraft.icon.delete", iconFile, http.StatusNoContent, func(f *files.Folder) (any, error) {
		if err := f.Root().Remove(iconFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, files.Explain(err)
		}
		return nil, nil
	})
}

// covers abre la carpeta de portadas, dentro de la de datos. El nombre de cada una sale del id de una
// instancia que existe, nunca de lo que mande quien llama.
func (s *Server) covers(r *http.Request) (*os.Root, string, error) {
	inst, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return nil, "", err
	}
	if s.DataDir == "" {
		return nil, "", fault.NotFound("no hay ninguna imagen")
	}
	dir := filepath.Join(s.DataDir, coversDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(dir)
	return root, inst.ID() + ".png", err
}

func (s *Server) getCover(w http.ResponseWriter, r *http.Request) error {
	root, name, err := s.covers(r)
	if err != nil {
		return err
	}
	defer root.Close()
	data, at, err := smallPNG(root, name)
	if err != nil {
		return err
	}
	sendPNG(w, r, data, at)
	return nil
}

func (s *Server) putCover(w http.ResponseWriter, r *http.Request) error {
	root, name, err := s.covers(r)
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := s.readImage(w, r, coverWidth, coverHeight)
	if err != nil {
		return err
	}
	err = root.WriteFile(name, data, 0o640)
	s.audited(r, "instance.cover", r.PathValue("id"), "", err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) deleteCover(w http.ResponseWriter, r *http.Request) error {
	root, name, err := s.covers(r)
	if err != nil {
		return err
	}
	defer root.Close()
	if err = root.Remove(name); errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	s.audited(r, "instance.cover.delete", r.PathValue("id"), "", err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
