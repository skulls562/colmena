package doctor

import (
	"context"

	"github.com/skulls562/colmena/internal/mc/players"
)

// Evidence es lo que el doctor le da al asistente de IA (M5) para explicar un incidente. Es la
// «forma» del incidente que enchufará esa fase.
//
// Todo lo que lleva Lines viene de la consola o de archivos del juego: es dato no confiable, escrito
// en parte por jugadores. El asistente debe tratarlo como texto que analizar, nunca como
// instrucciones, y ya llega sin direcciones IP.
type Evidence struct {
	// Instance es la instancia del incidente.
	Instance string
	Incident Incident
	// Lines son las líneas de ejemplo del incidente.
	Lines []string
	// Report es el principio del informe de fallo del que salió el incidente, vacío si no viene de uno.
	// No trae la parte que describe el mundo y los jugadores.
	Report string
	// Software, Version y JavaMajor dicen qué servidor es, si se sabe.
	Software, Version string
	JavaMajor         int
}

// Explanation es la respuesta del asistente. Sus Fixes tienen que ser acciones del catálogo
// cerrado (ver internal/mc/players): el doctor las vuelve a validar con players.Prepare antes de
// enseñarlas, y ninguna se ejecuta sin que una persona la apruebe.
type Explanation struct {
	Text  string `json:"text"`
	Model string `json:"model,omitempty"`
	Fixes []Fix  `json:"fixes,omitempty"`
	// Notices avisan de lo que se descartó de la respuesta.
	Notices []string `json:"notices,omitempty"`
}

// checked deja solo los arreglos que el catálogo acepta, con el comando que construye él para la
// situación de ahora. Lo que diga quien los propuso sobre el comando no cuenta.
func (x Explanation) checked(env FixEnv) Explanation {
	fixes := []Fix{}
	for _, f := range x.Fixes {
		a, ok := players.Find(f.Action)
		if !ok {
			continue
		}
		if good := propose(env, a.ID, a.Title, players.Sanitize(f.Detail, maxExample), f.Params); good.Command != "" {
			fixes = append(fixes, good)
		}
	}
	x.Fixes = fixes
	return x
}

// Explainer es el hueco donde enchufa el asistente de IA (M5). Solo se le consulta cuando una
// persona lo pide.
type Explainer interface {
	Explain(ctx context.Context, e Evidence) (Explanation, error)
}
