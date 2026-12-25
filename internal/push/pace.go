package push

import "time"

const (
	minGap = time.Minute
	maxGap = time.Hour
)

// pace espacia los avisos repetidos de lo mismo: un servidor que se cae en bucle, o un extraño que insiste en entrar, no
// puede hacer sonar el teléfono sin parar. El primero sale enseguida; mientras siga, cada vez más espaciados. No se
// pierde el último: espera su turno.
type pace struct {
	last    time.Time
	gap     time.Duration
	waiting *time.Timer
	latest  Notice
}

// take dice cuánto falta para poder avisar; con 0, cuenta como avisado.
func (p *pace) take(now time.Time) time.Duration {
	since := now.Sub(p.last)
	if p.gap > 0 && since < p.gap {
		return p.gap - since
	}
	if p.gap == 0 || since > 2*p.gap {
		p.gap = minGap
	} else {
		p.gap = min(2*p.gap, maxGap)
	}
	p.last = now
	return 0
}
