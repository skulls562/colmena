package api

import (
	"net/http"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

func (s *Server) listBackups(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Backups.List(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *Server) getBackup(w http.ResponseWriter, r *http.Request) error {
	b, err := s.Backups.Get(r.Context(), r.PathValue("id"), r.PathValue("backup"))
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, b)
	return nil
}

// accepted responde a una orden que sigue en segundo plano y la anota.
func (s *Server) accepted(w http.ResponseWriter, r *http.Request, action, detail string, t task.Task, err error) error {
	if !fault.Is(err, fault.KindNotFound) { // lo que no existe no es un suceso
		s.audited(r, action, r.PathValue("id"), detail, err)
	}
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusAccepted, t)
	return nil
}

func (s *Server) createBackup(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name   string `json:"name"`
		Pinned bool   `json:"pinned"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	t, err := s.Backups.Create(r.Context(), r.PathValue("id"), backup.Request{
		Name: in.Name, Pinned: in.Pinned, Reason: backup.ReasonManual, User: currentUser(r).Username})
	return s.accepted(w, r, "backup.create", t.Ref, t, err)
}

func (s *Server) updateBackup(w http.ResponseWriter, r *http.Request) error {
	var in backup.Change
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Pinned != nil && !*in.Pinned && reach(r, store.ReachOwner) != nil {
		return fault.Forbidden("solo el dueño del servidor puede quitar la protección de una copia")
	}
	b, err := s.Backups.Update(r.Context(), r.PathValue("id"), r.PathValue("backup"), in)
	if err != nil {
		return err
	}
	s.audited(r, "backup.update", r.PathValue("id"), b.ID, nil)
	s.writeJSON(w, http.StatusOK, b)
	return nil
}

func (s *Server) deleteBackup(w http.ResponseWriter, r *http.Request) error {
	b, err := s.Backups.Delete(r.Context(), r.PathValue("id"), r.PathValue("backup"))
	if b.ID != "" || err == nil {
		s.audited(r, "backup.delete", r.PathValue("id"), b.ID+" "+b.Name, err)
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) verifyBackup(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("backup")
	t, err := s.Backups.Verify(r.Context(), r.PathValue("id"), id, currentUser(r).Username)
	return s.accepted(w, r, "backup.verify", id, t, err)
}

func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		StartAfter bool `json:"start_after"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	id := r.PathValue("backup")
	t, err := s.Backups.Restore(r.Context(), r.PathValue("id"), id, backup.RestoreOptions{StartAfter: in.StartAfter, User: currentUser(r).Username})
	return s.accepted(w, r, "backup.restore", id, t, err)
}

func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) error {
	file, b, name, err := s.Backups.Open(r.Context(), r.PathValue("id"), r.PathValue("backup"))
	if err != nil {
		return err
	}
	defer file.Close()
	if r.Method == http.MethodGet { // también por trozos: lleva dentro las claves del juego
		s.audited(r, "backup.download", r.PathValue("id"), b.ID, nil)
	}
	attach(w, name)
	http.ServeContent(&steadyWriter{ResponseWriter: w, rc: http.NewResponseController(w)}, r, "", b.CreatedAt, file)
	return nil
}

func (s *Server) getBackupSettings(w http.ResponseWriter, r *http.Request) error {
	set, err := s.Backups.Settings(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, set)
	return nil
}

func (s *Server) putBackupSettings(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	set, err := s.Backups.Settings(r.Context(), id) // lo que no venga se queda como está
	if err != nil {
		return err
	}
	dir := set.Dir
	if err := readJSON(w, r, &set); err != nil {
		return err
	}
	if set.Dir != dir && set.Dir != "" { // es una carpeta cualquiera del disco del equipo
		if err := needMachineOwner(r); err != nil {
			return err
		}
	}
	set, err = s.Backups.SetSettings(r.Context(), id, set)
	if err != nil {
		return err
	}
	s.audited(r, "backup.settings", id, "", nil)
	s.writeJSON(w, http.StatusOK, set)
	return nil
}

func (s *Server) listSchedules(w http.ResponseWriter, r *http.Request) error {
	inst, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	list := []schedule.Schedule{}
	for _, v := range s.Schedules.List(inst.ID()) {
		list = append(list, s.scheduleFor(currentUser(r), inst.ID(), v))
	}
	s.writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *Server) getSchedule(w http.ResponseWriter, r *http.Request) error {
	v, err := s.Schedules.Get(r.PathValue("id"), r.PathValue("schedule"))
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, s.scheduleFor(currentUser(r), r.PathValue("id"), v))
	return nil
}

func (s *Server) createSchedule(w http.ResponseWriter, r *http.Request) error {
	var in schedule.Input
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	v, err := s.Schedules.Create(r.Context(), r.PathValue("id"), in)
	if err != nil {
		return err
	}
	s.audited(r, "schedule.create", r.PathValue("id"), v.ID+" "+v.Name, nil)
	s.writeJSON(w, http.StatusCreated, v)
	return nil
}

func (s *Server) updateSchedule(w http.ResponseWriter, r *http.Request) error {
	var in schedule.Input
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	v, err := s.Schedules.Update(r.Context(), r.PathValue("id"), r.PathValue("schedule"), in)
	if err != nil {
		return err
	}
	s.audited(r, "schedule.update", r.PathValue("id"), v.ID+" "+v.Name, nil)
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) deleteSchedule(w http.ResponseWriter, r *http.Request) error {
	v, err := s.Schedules.Delete(r.Context(), r.PathValue("id"), r.PathValue("schedule"))
	if err != nil {
		return err
	}
	s.audited(r, "schedule.delete", r.PathValue("id"), v.ID+" "+v.Name, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) runSchedule(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("schedule")
	v, err := s.Schedules.Get(r.PathValue("id"), id)
	if err != nil {
		return err
	}
	// Una tarea apagada puede estar a medio hacer: solo la prueba quien la puede editar.
	if !v.Enabled {
		if err := reach(r, store.ReachOwner); err != nil {
			return err
		}
	}
	// Lanzarla hace lo que dicen sus pasos: hace falta poder hacer cada uno.
	if err := s.require(r, r.PathValue("id"), stepsArea(v.Steps)); err != nil {
		return err
	}
	run, err := s.Schedules.RunNow(r.PathValue("id"), id, currentUser(r).Username)
	if err != nil {
		return err
	}
	s.audited(r, "schedule.run", r.PathValue("id"), id, nil)
	s.writeJSON(w, http.StatusAccepted, run)
	return nil
}

func (s *Server) scheduleRuns(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	v, err := s.Schedules.Get(id, r.PathValue("schedule"))
	if err != nil {
		return err
	}
	runs, err := s.Schedules.Runs(r.Context(), v.ID)
	if err != nil {
		return err
	}
	user := currentUser(r)
	for i := range runs {
		runs[i] = s.scheduleRunFor(user, id, v, runs[i])
	}
	s.writeJSON(w, http.StatusOK, runs)
	return nil
}

func (s *Server) listWebhooks(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Schedules.Webhooks(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *Server) createWebhook(w http.ResponseWriter, r *http.Request) error {
	var in schedule.WebhookInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.AllowPrivate && currentUser(r).Role != store.RoleOwner {
		return fault.Forbidden("solo la cuenta dueña de este equipo puede avisar a este equipo o a la red local")
	}
	v, err := s.Schedules.CreateWebhook(r.Context(), currentUser(r).ID, in)
	if err != nil {
		return err
	}
	s.audited(r, "webhook.create", v.ID, v.Name+" ("+v.Host+")", nil)
	s.writeJSON(w, http.StatusCreated, v)
	return nil
}

func (s *Server) deleteWebhook(w http.ResponseWriter, r *http.Request) error {
	v, err := s.Schedules.DeleteWebhook(r.Context(), currentUser(r).ID, r.PathValue("webhook"))
	if err != nil {
		return err
	}
	s.audited(r, "webhook.delete", v.ID, v.Name, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
