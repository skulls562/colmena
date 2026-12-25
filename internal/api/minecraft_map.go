package api

import (
	"bytes"
	"image/png"
	"net/http"
	"os"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/worlds"
	"github.com/skulls562/colmena/internal/mc/worlds/mapa"
)

// minecraftMap sirve el mapa cenital del mundo. Si aún no hay, lo manda dibujar y contesta 404: el
// navegador enseña entretanto un paisaje.
func (s *Server) minecraftMap(w http.ResponseWriter, r *http.Request) error {
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	missing := fault.NotFound("todavía no hay mapa de este mundo")
	root, err := os.OpenRoot(inst.Dir())
	if err != nil {
		return missing
	}
	name, ok := worlds.Active(root, now.Version)
	root.Close()
	if !ok {
		return missing
	}
	q := mapa.Request{Dir: inst.Dir(), World: name, Online: inst.Online(), Running: inst.Online}
	if s.Textures != nil {
		q.Palette, q.Look = s.Textures.Palette()
	}
	if s.Backups != nil {
		// Sin saber de las copias, el mapa se sigue rehaciendo al apagar.
		if last, err := s.lastBackup(r.Context(), inst.ID()); err != nil {
			s.Log.Warn("copias para el mapa", "instance", inst.ID(), "error", err)
		} else if last != nil {
			q.Backup = *last
		}
	}
	img, at, err := s.maps.Get(q)
	if err != nil {
		return err
	}
	if len(img) == 0 {
		return missing
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(img))
	if err != nil || cfg.Width != mapa.Width || cfg.Height != mapa.Height {
		return missing
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "", at, bytes.NewReader(img))
	return nil
}
