package api

import (
	"net/http"

	"github.com/skulls562/colmena/internal/mc/textures"
	"github.com/skulls562/colmena/internal/store"
)

// La pantalla que ofrece las texturas originales sale una sola vez: a la dueña del equipo, mientras no haya decidido.

const settingTexturesDecided = "textures_decided"

func (s *Server) askTextures(r *http.Request, state string) (bool, error) {
	if s.Textures == nil || state != textures.Off || currentUser(r).Role != store.RoleOwner {
		return false, nil
	}
	decided, err := s.Store.Setting(r.Context(), settingTexturesDecided)
	if err != nil || decided != "" {
		return false, err
	}
	// Quien ya la activó o la quitó antes de que existiera la pantalla solo lo tiene en la auditoría.
	before, err := s.Store.Audit(r.Context(), []string{"settings.textures"}, 1)
	return err == nil && len(before) == 0, err
}
