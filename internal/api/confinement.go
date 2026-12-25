package api

import (
	"context"
	"sync/atomic"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

const settingConfinement = "require_confinement"

// LoadRequireConfined lee si se exige que cada juego corra confinado. El valor lo comparten la API, que lo cambia,
// y el aislador, que lo cumple.
func LoadRequireConfined(ctx context.Context, db *store.Store) (*atomic.Bool, error) {
	text, err := db.Setting(ctx, settingConfinement)
	if err != nil {
		return nil, err
	}
	require := new(atomic.Bool)
	require.Store(text == "true")
	return require, nil
}

// checkRequireConfined se niega a exigir lo que este equipo no puede dar: ningún juego volvería a encender.
func (s *Server) checkRequireConfined(on bool) error {
	if on && !s.RequireConfined.Load() && !s.Confinement.Active() {
		return fault.Conflict("en este equipo los juegos no pueden correr confinados, así que ninguno encendería")
	}
	return nil
}

func (s *Server) setRequireConfined(ctx context.Context, on bool) error {
	text := "false"
	if on {
		text = "true"
	}
	if err := s.Store.SetSetting(ctx, settingConfinement, text); err != nil {
		return err
	}
	s.RequireConfined.Store(on)
	return nil
}
