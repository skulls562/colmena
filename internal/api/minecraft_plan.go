package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/planner"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/task"
)

// ---- guía para armar un servidor ----

func (s *Server) planGuide(w http.ResponseWriter, _ *http.Request) error {
	s.writeJSON(w, http.StatusOK, map[string]any{"questions": planner.Steps()})
	return nil
}

func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) error {
	var in planner.Answers
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	patient(w, contentTimeout)
	d, err := s.Planner.Plan(r.Context(), currentUser(r).Username, in)
	s.audited(r, "minecraft.plan", "", shorten(d.Summary), err)
	if err != nil {
		return contentError(err)
	}
	d.RAMMB = affordable(currentUser(r), d.RAMMB)
	s.writeJSON(w, http.StatusCreated, d)
	return nil
}

func (s *Server) getPlan(w http.ResponseWriter, r *http.Request) error {
	d, err := s.Planner.Draft(currentUser(r).Username, r.PathValue("plan"))
	if err != nil {
		return err
	}
	d.RAMMB = affordable(currentUser(r), d.RAMMB)
	s.writeJSON(w, http.StatusOK, d)
	return nil
}

// buildPlan crea el servidor de un borrador aprobado y, cuando está listo, instala lo elegido. Responde en
// cuanto la instancia existe; lo demás es una tarea suya.
func (s *Server) buildPlan(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
		EULA bool   `json:"eula_accepted"`
		// Items son los ids de lo que se instala; sin él, todo lo del plan.
		Items *[]string `json:"items"`
		RAMMB *int      `json:"ram_mb"`
		Port  *int      `json:"port"`
		// Whitelist, si falta, queda como venga el juego.
		Whitelist *bool `json:"whitelist"`
		// ViewDistance solo llega si el equipo va corto: vale para la vista y la simulación.
		ViewDistance *int `json:"view_distance"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if !in.EULA {
		return badRequest("eula_accepted", "para usar un servidor de Minecraft tienes que aceptar el EULA de Mojang: https://aka.ms/MinecraftEULA")
	}
	user := currentUser(r).Username
	d, err := s.Planner.Take(user, r.PathValue("plan"))
	if err != nil {
		return err
	}
	var ids []string
	if in.Items != nil {
		ids = append([]string{}, *in.Items...)
	}
	view, t, err := s.startPlan(r, user, d, in.Name, ids, in.RAMMB, in.Port, in.Whitelist, in.ViewDistance)
	if err != nil {
		s.Planner.Return(d)
		return err
	}
	w.Header().Set("Location", "/api/instances/"+view.ID)
	s.writeJSON(w, http.StatusAccepted, map[string]any{"instance": created(r, view), "task": t})
	return nil
}

func (s *Server) startPlan(r *http.Request, user string, d planner.Draft, name string, ids []string, ram, port *int, whitelist *bool, distance *int) (instance.View, *task.Task, error) {
	items, err := d.Only(ids)
	if err != nil {
		return instance.View{}, nil, err
	}
	vars := map[string]any{
		"eula_accepted": true, "software": d.Software, "mc_version": d.MCVersion, "ram_mb": float64(affordable(currentUser(r), d.RAMMB)),
		"max_players": float64(d.MaxPlayers), "difficulty": d.Difficulty, "gamemode": d.Gamemode,
	}
	if ram != nil {
		vars["ram_mb"] = float64(*ram)
	}
	if whitelist != nil {
		vars["whitelist"] = *whitelist
	}
	if distance != nil {
		vars["view_distance"], vars["simulation_distance"] = float64(*distance), float64(*distance)
	}
	id := minecraftID
	input := instance.Input{Owner: currentUser(r).ID, Name: &name, Template: &id, Variables: vars}
	if port != nil {
		input.Ports = map[string]int{"game": *port}
	}
	view, err := s.Manager.Create(r.Context(), input)
	if err != nil {
		return instance.View{}, nil, err
	}
	s.record(r, user, "instance.create", view.ID, view.Name+" ("+minecraftID+")", nil)
	s.record(r, user, "instance.accept", view.ID, "EULA de Minecraft", nil)
	if len(items) == 0 {
		return view, nil, nil
	}
	t, err := s.Tasks.Start(task.Spec{Instance: view.ID, Kind: "minecraft.plan", User: user, Network: true,
		Run: func(ctx context.Context, p *task.Progress) error { return s.runPlan(ctx, view.ID, user, items, p) },
		After: func(err error) {
			detail := d.Summary
			if err != nil {
				detail = fault.Text(err)
			}
			s.recordAsync(user, "minecraft.plan.build", view.ID, shorten(detail), err)
		}})
	if err != nil {
		// El servidor ya existe y se puede usar: lo que falte se instala desde la tienda.
		s.Log.Warn("no se pudo empezar a instalar el plan", "instance", view.ID, "error", err)
		return view, nil, nil
	}
	return view, &t, nil
}

// runPlan instala lo de un plan. Lo que falle no deshace lo demás: se cuenta al final.
func (s *Server) runPlan(ctx context.Context, id, user string, items []planner.DraftItem, p *task.Progress) error {
	ctx, cancel := context.WithTimeout(ctx, 2*contentTimeout)
	defer cancel()
	inst, err := s.Manager.Get(id)
	if err != nil {
		return err
	}
	p.Step("Instalando el servidor", 0)
	if err := awaitInstall(ctx, inst); err != nil {
		return err
	}
	release, err := inst.Seize("se están instalando los plugins o mods de su plan")
	if err != nil {
		return err
	}
	defer release()
	place := content.Place{Dir: inst.Dir(), Online: inst.Online(), User: user}
	done := []content.Item{}
	var failed []string
	for _, x := range items {
		if slices.ContainsFunc(done, func(i content.Item) bool { return i.ID == x.ID }) {
			continue // vino con otro que lo necesita
		}
		out, err := s.Library.Content.Install(ctx, place, content.Install{Source: x.Source, ID: x.ID, VersionID: x.VersionID}, p)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			failed = append(failed, x.Name+" ("+fault.Text(err)+")")
			continue
		}
		done = append(done, out.Installed...)
	}
	message := fmt.Sprintf("Instalado: %s.", names(done))
	if len(done) == 0 {
		message = "El servidor está listo, pero sin plugins ni mods."
	}
	if len(failed) > 0 {
		message += " No se pudo con: " + strings.Join(failed, "; ") + "."
	}
	p.Message(players.Sanitize(message, 600))
	return nil
}
