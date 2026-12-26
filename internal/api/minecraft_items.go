package api

import (
	"net/http"

	"github.com/skulls562/colmena/internal/mc/items"
)

// minecraftItems son los objetos de la versión del servidor. La primera vez se preparan en segundo
// plano: mientras tanto contesta «loading».
func (s *Server) minecraftItems(w http.ResponseWriter, r *http.Request) error {
	_, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	list := items.List{State: items.Unavailable, Version: now.Version, Items: []items.Item{}}
	if s.Items != nil {
		list = s.Items.Get(now.Version)
	}
	s.writeJSON(w, http.StatusOK, list)
	return nil
}
