package api

import (
	"bytes"
	"context"
	"net/http"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/textures"
)

// Texturas originales de Minecraft: apagadas hasta que la dueña del equipo las pide, y solo con sesión.

func (s *Server) texturesStatus(w http.ResponseWriter, r *http.Request) error {
	st := textures.Status{State: textures.Off}
	if s.Textures != nil {
		st = s.Textures.Status()
	}
	ask, err := s.askTextures(r, st.State)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, struct {
		textures.Status
		Ask bool `json:"ask,omitempty"`
	}{st, ask})
	return nil
}

func (s *Server) textureFile(w http.ResponseWriter, r *http.Request) error {
	if s.Textures == nil {
		return fault.NotFound("esa textura no está disponible")
	}
	data, at, err := s.Textures.Open(r.PathValue("name"))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "", at, bytes.NewReader(data))
	return nil
}

func (s *Server) putTextures(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Enabled    *bool `json:"enabled"`
		AcceptEULA bool  `json:"accept_eula"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Enabled == nil {
		return badRequest("enabled", "es obligatorio")
	}
	if s.Textures == nil {
		return fault.Unavailable("las texturas originales no están disponibles en este equipo")
	}
	what := "borradas"
	if s.Textures.Status().State == textures.Off {
		what = "sin usarlas"
	}
	if *in.Enabled {
		if !in.AcceptEULA {
			return badRequest("accept_eula", "tienes que aceptar las condiciones de Mojang")
		}
		what = "pedidas a Mojang, aceptando su EULA"
		ctx := s.Context
		if ctx == nil {
			ctx = context.Background()
		}
		s.Textures.Enable(ctx)
	}
	var err error
	if !*in.Enabled {
		err = s.Textures.Disable()
	}
	s.audited(r, "settings.textures", "", what, err)
	if err != nil {
		return err
	}
	if err := s.Store.SetSetting(r.Context(), settingTexturesDecided, "true"); err != nil {
		return err
	}
	return s.texturesStatus(w, r)
}
