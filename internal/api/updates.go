package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/update"
)

const (
	settingUpdateCheck = "update_check"
	applyTimeout       = 10 * time.Minute
)

// Updates dice si hay una versión nueva de Colmena.
type Updates interface {
	// Latest es la versión nueva, o "" si no hay.
	Latest(ctx context.Context) (string, error)
	// Refresh es como Latest, pero pregunta ahora.
	Refresh(ctx context.Context) (string, error)
	// Command es la orden que la instala, o "" si no se puede con una orden.
	Command() string
	// CanApply indica si se puede instalar desde el panel; Apply lo hace y Installed dice lo que espera un reinicio.
	CanApply() bool
	Apply(ctx context.Context) (string, error)
	Installed() string
	// HandsOver indica que instala el ayudante del sistema, que reinicia Colmena solo; Progress es cómo va, o nil.
	HandsOver() bool
	Progress() *update.Progress
}

type updatesView struct {
	Check   bool   `json:"check"`
	Current string `json:"current"`
	Latest  string `json:"latest"`
	URL     string `json:"url,omitempty"`
	Command string `json:"command,omitempty"`
	Failed  bool   `json:"failed"`
	// Apply: se puede instalar desde el panel. Installed: versión ya puesta que espera un reinicio.
	Apply     bool   `json:"apply,omitempty"`
	Installed string `json:"installed,omitempty"`
	// Restarts: al instalarla, Colmena se reinicia sola. Progress: cómo va o cómo acabó lo último que se pidió así.
	Restarts bool            `json:"restarts,omitempty"`
	Progress *updateProgress `json:"progress,omitempty"`
	// OthersRunning es cuántos servidores de otras cuentas se apagarían al reiniciar Colmena; nunca cuáles.
	OthersRunning int `json:"others_running,omitempty"`
}

// updateProgress es lo que se cuenta: State es uno de los update.State*.
type updateProgress struct {
	State   string `json:"state"`
	Version string `json:"version,omitempty"`
}

func (s *Server) updateProgress() *updateProgress {
	p := s.Updates.Progress()
	if p == nil {
		return nil
	}
	return &updateProgress{p.State, p.Version}
}

// getUpdates pregunta a GitHub solo si alguien mira esta página y el aviso está encendido. Con ask=no no pregunta
// (el menú solo quiere la versión) y con ask=now pregunta aunque esté apagado: alguien pulsó «Buscar».
func (s *Server) getUpdates(w http.ResponseWriter, r *http.Request) error {
	text, err := s.Store.Setting(r.Context(), settingUpdateCheck)
	if err != nil {
		return err
	}
	v := updatesView{Check: text != "false", Current: s.Version, OthersRunning: s.othersRunning(currentUser(r))}
	if s.Updates != nil {
		v.Installed, v.Restarts, v.Progress = s.Updates.Installed(), s.Updates.HandsOver(), s.updateProgress()
		ask, latest := r.URL.Query().Get("ask"), ""
		switch {
		case ask == "now":
			latest, err = s.Updates.Refresh(r.Context())
		case ask != "no" && v.Check:
			latest, err = s.Updates.Latest(r.Context())
		}
		if err != nil && !errors.Is(err, update.ErrNotReleased) {
			s.Log.Warn("no se pudo saber si hay una versión nueva", "error", err)
			v.Failed = true
		}
		if latest != "" {
			v.Latest, v.URL, v.Command, v.Apply = latest, update.PageURL(latest), s.Updates.Command(), s.Updates.CanApply()
		}
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

// othersRunning cuenta los servidores encendidos que no son de la cuenta.
func (s *Server) othersRunning(u store.User) int {
	n := 0
	for _, v := range s.Manager.List() {
		if !u.Owns(v.ID) && v.State != instance.StateStopped && v.State != instance.StateCrashed {
			n++
		}
	}
	return n
}

// applyUpdate cambia el programa por la versión nueva, o se lo encarga al ayudante del sistema. Pide la contraseña de
// quien actúa.
func (s *Server) applyUpdate(w http.ResponseWriter, r *http.Request) error {
	var in adminProof
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.confirmActor(r, in, "update.apply", ""); err != nil {
		return err
	}
	if s.Updates == nil || !s.Updates.CanApply() {
		return fault.WithCode(fault.Conflict("esta Colmena no se puede actualizar desde el panel"), "api.update_manual", nil)
	}
	// Descargar y probar tarda más que el plazo normal; cerrar la página no corta la actualización, pero apagar Colmena sí.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(applyTimeout + time.Minute)) // falla solo si no hay plazos
	base := s.Context
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(base, applyTimeout)
	defer cancel()
	version, err := s.Updates.Apply(ctx)
	if err == nil && version == "" {
		err = fault.WithCode(fault.Conflict("ya tienes la última versión"), "api.update_none", nil)
	}
	s.audited(r, "update.apply", version, "actualizar Colmena desde el panel", err)
	if err != nil {
		switch {
		case errors.Is(err, update.ErrBusy):
			return fault.WithCode(fault.Conflict("ya hay una actualización en marcha"), "api.update_busy", nil)
		case errors.Is(err, update.ErrNoHelper):
			s.Log.Error("no se pudo actualizar Colmena", "error", err)
			return fault.WithCode(fault.Conflict("el actualizador del sistema no respondió y no se cambió nada; usa la orden en el equipo"), "api.update_no_helper", nil)
		case errors.Is(err, update.ErrRestoreFailed):
			s.Log.Error("no se pudo actualizar Colmena ni volver atrás", "error", err)
			return fault.WithCode(fault.Conflict("falló la actualización y no se pudo devolver el programa anterior a su sitio; revisa el registro antes de cerrar Colmena"), "api.update_restore_failed", nil)
		case fault.Is(err, fault.KindConflict):
			return err
		default:
			s.Log.Error("no se pudo actualizar Colmena", "error", err)
			return fault.WithCode(fault.Conflict("no se pudo actualizar y no se cambió nada; revisa el registro o descarga la versión a mano"), "api.update_failed", nil)
		}
	}
	v := updatesView{Current: s.Version, Restarts: s.Updates.HandsOver()}
	if v.Restarts {
		v.Progress = &updateProgress{update.StateRunning, version}
	} else {
		v.Installed = version
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) putUpdates(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Check *bool `json:"check"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Check == nil {
		return badRequest("check", "es obligatorio")
	}
	text, detail := "true", "avisar de versiones nuevas: sí"
	if !*in.Check {
		text, detail = "false", "avisar de versiones nuevas: no"
	}
	if err := s.Store.SetSetting(r.Context(), settingUpdateCheck, text); err != nil {
		return err
	}
	s.audited(r, "settings.updates", "", detail, nil)
	return s.getUpdates(w, r)
}
