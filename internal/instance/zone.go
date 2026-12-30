package instance

import (
	"fmt"
	"sync"
	"time"
)

// zoneName dice con qué zona corren las tareas de quien tiene puesta name: si no hay ninguna, o no sirve, la del equipo.
func zoneName(name string) string {
	if loc, err := loadZone(name); err == nil && loc != time.Local {
		return name
	}
	return systemZone()
}

var systemZone = sync.OnceValue(func() string { return nameZone(time.Local, zoneCandidates(), time.Now()) })

// nameZone busca el nombre IANA de local, que Go no dice. Solo vale un candidato que dé la misma hora; sin ninguno,
// se nombra por su diferencia con UTC, que cualquier navegador entiende.
func nameZone(local *time.Location, candidates []string, now time.Time) string {
	for _, name := range candidates {
		if name == "" || name == "Local" {
			continue
		}
		if loc, err := time.LoadLocation(name); err == nil && sameClock(local, loc, now) {
			return name
		}
	}
	_, offset := now.In(local).Zone()
	switch sign := "+"; {
	case offset == 0:
		return "UTC"
	case offset%3600 == 0:
		return fmt.Sprintf("Etc/GMT%+d", -offset/3600) // en estos nombres el signo va al revés
	default:
		if offset < 0 {
			sign, offset = "-", -offset
		}
		return fmt.Sprintf("%s%02d:%02d", sign, offset/3600, offset%3600/60)
	}
}

// sameClock compara las dos zonas semana a semana durante un año, para pillar también el cambio de hora.
func sameClock(a, b *time.Location, now time.Time) bool {
	for week := range 53 {
		at := now.AddDate(0, 0, 7*week)
		_, x := at.In(a).Zone()
		_, y := at.In(b).Zone()
		if x != y {
			return false
		}
	}
	return true
}
