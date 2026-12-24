package doctor

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/instance"
)

// AutoRestartStatus es cómo está el autoencendido de una instancia.
type AutoRestartStatus struct {
	// Enabled es lo que eligió la persona; por defecto, apagado.
	Enabled bool `json:"enabled"`
	// Max es cuántas veces se enciende de nuevo dentro de WindowSeconds.
	Max           int `json:"max"`
	WindowSeconds int `json:"window_s"`
	// Attempts son los intentos que cuentan ahora (dentro de la ventana).
	Attempts int `json:"attempts"`
	// GaveUp es true si se llegó al tope y se dejó de intentar.
	GaveUp        bool       `json:"gave_up"`
	LastAttemptAt *time.Time `json:"last_attempt_at"`
}

type autoRestartConfig struct {
	Enabled bool `json:"enabled"`
}

func autoRestartKey(id string) string { return "mc.autorestart." + id }

func (d *Doctor) loadAutoRestart(ctx context.Context, id string) (bool, error) {
	if d.opts.Settings == nil {
		return false, nil
	}
	text, err := d.opts.Settings.Setting(ctx, autoRestartKey(id))
	if err != nil || text == "" {
		return false, err
	}
	var c autoRestartConfig
	_ = json.Unmarshal([]byte(text), &c) // dañado: apagado, que es lo seguro
	return c.Enabled, nil
}

// AutoRestart dice cómo está el autoencendido de una instancia.
func (d *Doctor) AutoRestart(ctx context.Context, id string) (AutoRestartStatus, error) {
	enabled, err := d.loadAutoRestart(ctx, id)
	if err != nil {
		return AutoRestartStatus{}, err
	}
	st := AutoRestartStatus{Enabled: enabled, Max: d.opts.MaxRestarts, WindowSeconds: int(d.opts.RestartWindow / time.Second)}
	if w := d.watcher(id); w != nil {
		w.mu.Lock()
		w.prune(d.opts.Now())
		st.Attempts, st.GaveUp, st.LastAttemptAt = len(w.attempts), w.gaveUp, w.lastAt
		w.mu.Unlock()
	}
	return st, nil
}

// SetAutoRestart enciende o apaga el autoencendido. Activarlo no revive una caída anterior: solo
// actúa con las que pasen después. Al cambiarlo se vuelve a contar de cero.
func (d *Doctor) SetAutoRestart(ctx context.Context, id string, enabled bool) (AutoRestartStatus, error) {
	if d.opts.Settings != nil {
		data, _ := json.Marshal(autoRestartConfig{enabled})
		if err := d.opts.Settings.SetSetting(ctx, autoRestartKey(id), string(data)); err != nil {
			return AutoRestartStatus{}, err
		}
	}
	if w := d.watcher(id); w != nil {
		w.mu.Lock()
		w.attempts, w.gaveUp = nil, false
		w.book.resolve("gave_up", "gave_up")
		w.mu.Unlock()
	}
	return d.AutoRestart(ctx, id)
}

// prune olvida los intentos fuera de la ventana. Llamar con mu.
func (w *watcher) prune(now time.Time) {
	keep := w.attempts[:0]
	for _, at := range w.attempts {
		if now.Sub(at) < w.d.opts.RestartWindow {
			keep = append(keep, at)
		}
	}
	w.attempts = keep
	if len(w.attempts) < w.d.opts.MaxRestarts {
		w.gaveUp = false
	}
}

// scheduleRestart decide qué hacer tras una caída: nada si no está activado; avisar y parar si ya se
// intentó demasiadas veces; o esperar un poco y volver a encender.
func (w *watcher) scheduleRestart(now time.Time) {
	ctx := w.d.context()
	enabled, err := w.d.loadAutoRestart(ctx, w.id)
	if err != nil || !enabled {
		return
	}
	w.mu.Lock()
	w.prune(now)
	if len(w.attempts) >= w.d.opts.MaxRestarts {
		w.gaveUp = true
		w.book.add("gave_up", "gave_up", map[string]string{
			"max": strconv.Itoa(w.d.opts.MaxRestarts), "minutes": strconv.Itoa(int(w.d.opts.RestartWindow / time.Minute)),
		}, "", now, SourceState, false)
		w.mu.Unlock()
		w.d.opts.Audit("colmena", "minecraft.autorestart", w.id, "se dejó de intentar: tope de reintentos", nil)
		return
	}
	w.mu.Unlock()
	w.d.wg.Go(func() { w.restartAfterDelay(ctx) })
}

// restartAfterDelay espera, comprueba que sigue caída y que sigue activado, y la enciende.
func (w *watcher) restartAfterDelay(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(w.d.opts.RestartDelay):
	}
	if enabled, err := w.d.loadAutoRestart(ctx, w.id); err != nil || !enabled {
		return
	}
	// La propia instancia puede haberse reintentado, o alguien haberla encendido: entonces no hace falta.
	if w.inst.View().State != instance.StateCrashed {
		return
	}
	now := w.now()
	w.mu.Lock()
	w.prune(now)
	if len(w.attempts) >= w.d.opts.MaxRestarts || w.restarting {
		w.mu.Unlock()
		return
	}
	w.restarting = true
	defer func() {
		w.mu.Lock()
		w.restarting = false
		w.mu.Unlock()
	}()
	w.attempts = append(w.attempts, now)
	attempt := len(w.attempts)
	w.lastAt = &now
	w.book.add("autorestart", "autorestart", map[string]string{
		"attempt": strconv.Itoa(attempt), "max": strconv.Itoa(w.d.opts.MaxRestarts),
	}, "", now, SourceState, false)
	w.mu.Unlock()
	err := w.d.opts.Host.Start(w.id)
	w.d.opts.Audit("colmena", "minecraft.autorestart", w.id, "intento "+strconv.Itoa(attempt)+" de "+strconv.Itoa(w.d.opts.MaxRestarts), err)
	if err != nil {
		w.d.log.Warn("autoencendido fallido", "instance", w.id, "error", err)
	}
}
