package modpack

import "github.com/skulls562/colmena/internal/fault"

// Look vuelve a enseñar un pack de owner que ya se preparó.
func (s *Service) Look(owner, token string) (Preview, error) {
	s.expire()
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.packs[token]
	if !ok || x.owner != owner {
		return Preview{}, fault.NotFound("ese modpack ya no está preparado; vuelve a elegirlo")
	}
	return x.preview(token), nil
}
