package tandem

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/cloud"
)

const (
	cleanEvery = time.Hour
	keepLast   = 3
	keepDays   = 7
	keepApart  = 30 * 24 * time.Hour // los de un equipo que perdió el turno
	youngPack  = 24 * time.Hour      // puede ser de un punto que todavía no se ve
	oldBeat    = 30 * 24 * time.Hour
	keepClaims = 3
)

// clean borra de la nube lo que ya no hace falta, como mucho una vez por hora. Solo lo hace quien tiene el turno, después
// de comprobarlo y con un punto recién subido. Que falle no importa: se intentará otra vez.
func (j *job) clean(ctx context.Context, a *account, remote cloud.Remote) {
	s, sv := j.s, j.sv
	s.mu.Lock()
	due := s.Now().Sub(sv.cleanedAt) >= cleanEvery
	now, st := a.mine.At, a.state
	if due {
		sv.cleanedAt = s.Now()
	}
	s.mu.Unlock()
	if !due || now.IsZero() {
		return // sin fechas de la nube no se sabe qué es viejo
	}
	if err := j.cleanState(ctx, remote, st, now); err != nil {
		s.Log.Info("limpiar el estado de la nube", "instance", sv.id, "error", err)
	}
	if err := j.cleanData(ctx, remote, now); err != nil {
		s.Log.Info("limpiar los puntos de la nube; no se borró nada que haga falta", "instance", sv.id, "error", err)
	}
}

func (j *job) cleanState(ctx context.Context, remote cloud.Remote, st state, now time.Time) error {
	held := j.s.read(j.sv).Held
	if held == nil {
		return errLost
	}
	var drop []string
	old := func(server string, epoch int) bool { return server == held.Server && epoch <= held.Epoch-keepClaims }
	for _, c := range st.claims {
		if old(c.Server, c.Epoch) {
			drop = append(drop, c.name(), c.stopName())
		}
	}
	for _, f := range st.frees {
		if old(f.Server, f.Epoch) {
			drop = append(drop, f.name())
		}
	}
	for _, b := range st.beats {
		if !b.At.IsZero() && now.Sub(b.At) > oldBeat {
			drop = append(drop, b.name())
		}
	}
	for _, l := range st.labels {
		if l.Kind == "server" && l.ID == held.Server && l.Text != st.label(l.Kind, l.ID) {
			drop = append(drop, l.name())
		}
	}
	if len(drop) == 0 {
		return nil
	}
	for i, name := range drop {
		drop[i] = path.Join(stateDir, name)
	}
	return remote.Delete(ctx, drop, false)
}

// cleanData conserva los tres últimos puntos, uno por día de los últimos siete, y un mes los de quien perdió el turno. Los
// paquetes se borran solo si ningún punto conservado los nombra; si uno no se puede leer, no se borra nada.
func (j *job) cleanData(ctx context.Context, remote cloud.Remote, now time.Time) error {
	s, sv := j.s, j.sv
	entries, err := remote.Folder(ctx, path.Join(dataDir, s.read(sv).Server))
	if err != nil {
		return err
	}
	data := parseData(entries)
	table := readTable(s.Sealer, s.work(sv.id))
	if !slices.ContainsFunc(data, func(x stored) bool { return x.point == table.Point }) {
		return errNewState // hasta que se vea el punto nuevo no se toca lo viejo
	}
	held := s.read(sv).Held
	if held == nil {
		return errLost
	}
	keep, drop := retain(data, table, held.Base, now)
	named, names := map[string]bool{}, map[string]bool{}
	for _, r := range keep {
		p, err := s.fetchPoint(ctx, remote, sv, r)
		if err != nil {
			return err
		}
		for id := range p.Packs {
			named[id] = true
		}
		names[r.String()+".json.gz"] = true
	}
	server := held.Server
	var points, packs []string
	for _, r := range drop {
		points = append(points, pointName(server, r))
	}
	for _, x := range data {
		if x.pack != "" && !named[x.pack] && !x.at.IsZero() && now.Sub(x.at) > youngPack {
			packs = append(packs, packName(server, x.pack))
		}
	}
	if err := j.mineStill(ctx, remote); err != nil {
		return err
	}
	s.forgetPoints(sv, names)
	// Primero los puntos: un corte a la mitad deja paquetes de más, nunca un punto al que le falten.
	for _, list := range [][]string{points, packs} {
		if len(list) == 0 {
			continue
		}
		if err := remote.Delete(ctx, list, false); err != nil {
			return err
		}
	}
	return nil
}

// retain reparte los puntos entre los que se conservan y los que se borran.
func retain(data []stored, t table, base ref, now time.Time) (keep, drop []ref) {
	days := map[string]bool{}
	recent := 0
	for _, x := range slices.Backward(data) {
		if x.point.none() {
			continue
		}
		age := now.Sub(x.at)
		day := x.at.UTC().Format(time.DateOnly)
		switch {
		case x.at.IsZero():
			keep = append(keep, x.point) // no se sabe si es viejo, y no quita el sitio a los que sí se sabe
			continue
		case x.point == t.Point || x.point == base:
			keep = append(keep, x.point)
		case !follows(t.Point, t.Lineage, x.point):
			if age <= keepApart {
				keep = append(keep, x.point)
			} else {
				drop = append(drop, x.point)
			}
			continue
		case recent < keepLast, age <= keepDays*24*time.Hour && !days[day]:
			keep = append(keep, x.point)
		default:
			drop = append(drop, x.point)
			continue
		}
		recent++
		days[day] = true
	}
	return keep, drop
}

// forgetPoints borra de este disco los puntos leídos que ya no se conservan.
func (s *Service) forgetPoints(sv *server, keep map[string]bool) {
	dir := filepath.Join(s.work(sv.id), pointsDir)
	list, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range list {
		if strings.HasSuffix(e.Name(), ".json.gz") && !keep[e.Name()] {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				s.Log.Debug("borrar un punto de este disco", "error", err)
			}
		}
	}
}
