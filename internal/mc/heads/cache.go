package heads

import (
	"os"
	"path/filepath"
	"slices"
	"time"
)

// La caché son dos archivos por nombre como mucho: la cabeza (.png) o la marca de que no hay (.none). La fecha de cada
// uno es la de su caducidad. El prefijo evita los nombres reservados de Windows (un jugador puede llamarse CON).

func (s *Service) file(key, ext string) string { return filepath.Join(s.o.Dir, "p-"+key+ext) }

// cached devuelve lo guardado (nil si es «no hay» o no hay nada) y si todavía vale.
func (s *Service) cached(key string) (data []byte, fresh bool) {
	for _, ext := range []string{".png", ".none"} {
		info, err := os.Stat(s.file(key, ext))
		if err != nil {
			continue
		}
		fresh = s.o.Now().Before(info.ModTime())
		if ext == ".png" {
			if data, err = os.ReadFile(s.file(key, ext)); err != nil {
				return nil, false
			}
		}
		return data, fresh
	}
	return nil, false
}

// keep guarda el resultado. Si no se puede escribir, solo se pierde la caché: la próxima vez se vuelve a preguntar.
func (s *Service) keep(key string, data []byte, ttl time.Duration) {
	ext, other := ".png", ".none"
	if data == nil {
		ext, other = other, ext
	}
	if err := os.MkdirAll(s.o.Dir, 0o700); err != nil {
		return
	}
	_ = os.Remove(s.file(key, other))
	path := s.file(key, ext)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return
	}
	until := s.o.Now().Add(ttl)
	_ = os.Chtimes(path, until, until)
	s.trim()
}

// trim borra lo que antes caduca cuando hay más entradas de la cuenta.
func (s *Service) trim() {
	entries, err := os.ReadDir(s.o.Dir)
	if err != nil || len(entries) <= s.o.MaxEntries {
		return
	}
	type entry struct {
		name  string
		until time.Time
	}
	all := make([]entry, 0, len(entries))
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			all = append(all, entry{e.Name(), info.ModTime()})
		}
	}
	slices.SortFunc(all, func(a, b entry) int { return a.until.Compare(b.until) })
	for _, e := range all[:max(0, len(all)-s.o.MaxEntries)] {
		_ = os.Remove(filepath.Join(s.o.Dir, e.name))
	}
}
