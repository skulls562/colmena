// Package throttle espacia los avisos repetidos de lo mismo: un servidor que se cae en bucle, o un extraño que insiste en
// entrar, no puede hacer sonar el teléfono sin parar. El primero sale enseguida; mientras siga, cada vez más espaciados.
// No se pierde el último: espera su turno.
package throttle

import (
	"sync"
	"time"
)

type pace struct {
	last    time.Time
	gap     time.Duration
	waiting *time.Timer
	latest  func()
}

// Throttle lleva un ritmo por clave.
type Throttle struct {
	min, max time.Duration

	mu     sync.Mutex
	paces  map[string]*pace
	closed bool
}

// New espacia desde min, doblando hasta max.
func New(min, max time.Duration) *Throttle {
	if min < 0 {
		min = 0
	}
	if max < min {
		max = min
	}
	return &Throttle{min: min, max: max, paces: map[string]*pace{}}
}

// Do llama a fn ya o cuando le toque a key; si llegan varias mientras espera, solo la última. fn se llama con el cerrojo
// cogido: debe volver enseguida y no llamar al Throttle.
func (t *Throttle) Do(key string, fn func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	now := time.Now()
	t.prune(now)
	p := t.paces[key]
	if p == nil {
		p = &pace{}
		t.paces[key] = p
	}
	p.latest = fn
	if p.waiting != nil {
		return
	}
	wait := t.take(p, now)
	if wait == 0 {
		p.latest = nil
		if fn != nil {
			fn()
		}
		return
	}
	t.arm(p, wait)
}

func (t *Throttle) arm(p *pace, wait time.Duration) {
	p.waiting = time.AfterFunc(wait, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		p.waiting = nil
		if t.closed {
			p.latest = nil
			return
		}
		if rem := t.take(p, time.Now()); rem > 0 {
			t.arm(p, rem)
			return
		}
		fn := p.latest
		p.latest = nil
		if fn != nil {
			fn()
		}
	})
}

// prune olvida las claves que ya volvieron al ritmo inicial para no crecer sin límite.
func (t *Throttle) prune(now time.Time) {
	for k, p := range t.paces {
		if p.waiting == nil && (p.gap == 0 || now.Sub(p.last) > 2*p.gap) {
			delete(t.paces, k)
		}
	}
}

// Stop descarta lo que espera: después no se llama a nada más.
func (t *Throttle) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	for _, p := range t.paces {
		if p.waiting != nil {
			p.waiting.Stop()
			p.waiting = nil
		}
		p.latest = nil
	}
	clear(t.paces)
}

// take dice cuánto falta para poder avisar; con 0, cuenta como avisado.
func (t *Throttle) take(p *pace, now time.Time) time.Duration {
	if t.min == 0 {
		p.last = now
		return 0
	}
	since := now.Sub(p.last)
	if p.gap > 0 && since < p.gap {
		return p.gap - since
	}
	if p.gap == 0 || since > 2*p.gap {
		p.gap = t.min
	} else if p.gap > t.max/2 {
		p.gap = t.max
	} else {
		p.gap = 2 * p.gap
	}
	p.last = now
	return 0
}
