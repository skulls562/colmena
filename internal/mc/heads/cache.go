package heads

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
)

// La caché son dos archivos por nombre como mucho: la cabeza (.png) o la marca de que no hay (.none). La fecha de cada
// uno es la de su caducidad. El prefijo evita los nombres reservados de Windows (un jugador puede llamarse CON).

const maxCachedHead = 32 << 10 // un PNG de 64×64 cabe con holgura

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

func cacheName(key, ext string) (string, bool) {
	if !ValidName(key) || key != strings.ToLower(key) {
		return "", false
	}
	return "p-" + key + ext, true
}

func isCacheEntry(name string) bool {
	if !strings.HasPrefix(name, "p-") {
		return false
	}
	var base string
	switch {
	case strings.HasSuffix(name, ".png"):
		base = strings.TrimSuffix(strings.TrimPrefix(name, "p-"), ".png")
	case strings.HasSuffix(name, ".none"):
		base = strings.TrimSuffix(strings.TrimPrefix(name, "p-"), ".none")
	default:
		return false
	}
	return ValidName(base) && base == strings.ToLower(base)
}

// cached devuelve lo guardado (nil si es «no hay» o no hay nada) y si todavía vale.
func (s *Service) cached(key string) (data []byte, fresh bool) {
	if s.o.Dir == "" {
		return nil, false
	}
	root, err := os.OpenRoot(s.o.Dir)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	for _, ext := range []string{".png", ".none"} {
		name, ok := cacheName(key, ext)
		if !ok {
			return nil, false
		}
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if ext == ".none" {
			if info.Size() != 0 {
				continue
			}
			return nil, s.o.Now().Before(info.ModTime())
		}
		if info.Size() <= 0 || info.Size() > maxCachedHead {
			continue
		}
		f, err := root.Open(name)
		if err != nil {
			continue
		}
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > maxCachedHead {
			_ = f.Close()
			continue
		}
		data, err = io.ReadAll(io.LimitReader(f, maxCachedHead+1))
		_ = f.Close()
		if err != nil || len(data) == 0 || len(data) > maxCachedHead || !bytes.HasPrefix(data, pngMagic) {
			continue
		}
		return data, s.o.Now().Before(fi.ModTime())
	}
	return nil, false
}

// keep guarda el resultado. Si no se puede escribir, solo se pierde la caché: la próxima vez se vuelve a preguntar.
func (s *Service) keep(key string, data []byte, ttl time.Duration) {
	if s.o.Dir == "" {
		return
	}
	ext, other := ".png", ".none"
	if data == nil {
		ext, other = other, ext
	} else if len(data) == 0 || len(data) > maxCachedHead || !bytes.HasPrefix(data, pngMagic) {
		return
	}
	name, ok := cacheName(key, ext)
	otherName, _ := cacheName(key, other)
	if !ok {
		return
	}
	if err := os.MkdirAll(s.o.Dir, 0o700); err != nil {
		s.logCacheErr(err)
		return
	}
	root, err := os.OpenRoot(s.o.Dir)
	if err != nil {
		s.logCacheErr(err)
		return
	}
	defer root.Close()
	tmp := "t-" + key + ".tmp"
	if err := root.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.logCacheErr(err)
		return
	}
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		s.logCacheErr(err)
		return
	}
	if len(data) > 0 {
		_, err = f.Write(data)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		_ = root.Remove(tmp)
		s.logCacheErr(err)
		return
	}
	until := s.o.Now().Add(ttl)
	if err := root.Chtimes(tmp, until, until); err != nil {
		_ = root.Remove(tmp)
		s.logCacheErr(err)
		return
	}
	if err := root.Rename(tmp, name); err != nil {
		_ = root.Remove(tmp)
		s.logCacheErr(err)
		return
	}
	if err := root.Remove(otherName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.logCacheErr(err)
	}
	s.trim(root)
}

// trim borra lo que antes caduca cuando hay más entradas de la cuenta.
func (s *Service) trim(root *os.Root) {
	dir, err := root.Open(".")
	if err != nil {
		return
	}
	entries, err := dir.ReadDir(-1)
	_ = dir.Close()
	if err != nil || len(entries) <= s.o.MaxEntries {
		return
	}
	type entry struct {
		name  string
		until time.Time
	}
	all := make([]entry, 0, len(entries))
	for _, e := range entries {
		if !isCacheEntry(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			all = append(all, entry{e.Name(), info.ModTime()})
		}
	}
	drop := len(all) - s.o.MaxEntries
	if drop <= 0 {
		return
	}
	slices.SortFunc(all, func(a, b entry) int { return a.until.Compare(b.until) })
	for _, e := range all[:drop] {
		if err := root.Remove(e.name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.logCacheErr(err)
		}
	}
}

// logCacheErr anota un fallo de disco sin el nombre del archivo, que lleva el del jugador.
func (s *Service) logCacheErr(err error) {
	var pe *os.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		err = le.Err
	}
	s.o.Log.Warn("no se pudo actualizar la caché de cabezas", "error", err)
}
