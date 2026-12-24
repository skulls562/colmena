package players

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/skulls562/colmena/internal/fault"
)

// Settings es donde se guardan las preferencias: la tabla de ajustes de Colmena.
type Settings interface {
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Prefs es cómo ordena una persona las acciones de una instancia.
type Prefs struct {
	// Order lleva todas las acciones, en el orden elegido.
	Order  []string `json:"order"`
	Pinned []string `json:"pinned"`
	Hidden []string `json:"hidden"`
}

func prefsKey(instance string) string { return "mc.actions." + instance }

// validIDs indica si todos son acciones del catálogo y ninguna se repite.
func validIDs(ids []string) bool {
	seen := map[string]bool{}
	for _, id := range ids {
		if _, ok := Find(id); !ok || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// Normalize completa el orden con las acciones que falten, para que las nuevas del catálogo
// aparezcan solas, y descarta lo que ya no existe.
func (p Prefs) Normalize() Prefs {
	keep := func(ids []string) []string {
		out := []string{}
		for _, id := range ids {
			if _, ok := Find(id); ok && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return out
	}
	p.Order, p.Pinned, p.Hidden = keep(p.Order), keep(p.Pinned), keep(p.Hidden)
	for _, id := range IDs() {
		if !slices.Contains(p.Order, id) {
			p.Order = append(p.Order, id)
		}
	}
	return p
}

// LoadPrefs lee las preferencias de una instancia; sin nada guardado, el orden del catálogo.
func LoadPrefs(ctx context.Context, st Settings, instance string) (Prefs, error) {
	text, err := st.Setting(ctx, prefsKey(instance))
	if err != nil {
		return Prefs{}, err
	}
	var p Prefs
	if text != "" {
		// Un valor dañado no debe impedir usar las acciones: se parte del orden normal.
		_ = json.Unmarshal([]byte(text), &p)
	}
	return p.Normalize(), nil
}

// SavePrefs valida y guarda las preferencias. Las listas deben tener solo acciones del catálogo y
// sin repetir.
func SavePrefs(ctx context.Context, st Settings, instance string, p Prefs) (Prefs, error) {
	for name, ids := range map[string][]string{"order": p.Order, "pinned": p.Pinned, "hidden": p.Hidden} {
		if !validIDs(ids) {
			return Prefs{}, invalidList(name)
		}
	}
	p = p.Normalize()
	data, err := json.Marshal(p)
	if err != nil {
		return Prefs{}, err
	}
	if err := st.SetSetting(ctx, prefsKey(instance), string(data)); err != nil {
		return Prefs{}, fmt.Errorf("guardar las preferencias: %w", err)
	}
	return p, nil
}

func invalidList(name string) error {
	return fault.Invalid(name, "solo se admiten acciones del catálogo, sin repetir")
}
