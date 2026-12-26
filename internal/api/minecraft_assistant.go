package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/assistant"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// assistantPatience es lo que se espera a una respuesta: el tiempo máximo que admiten los ajustes y un
// margen para comprobar lo que propone.
const assistantPatience = 35 * time.Minute

// assistantDefaults monta el asistente con las demás piezas, si no vino uno, y lo enchufa al doctor.
func (s *Server) assistantDefaults() {
	if s.Assistant == nil && s.Library != nil && s.Minecraft != nil {
		s.Assistant = assistant.New(assistant.Options{
			Store: s.Store, Chats: s.Store, Sealer: s.Auth, Content: s.Library.Content, Releases: s.Minecraft.Releases, Log: s.Log,
			UserAgent: "Colmena/" + s.Version + " (+https://github.com/skulls562/colmena)",
			Get: func(id string) (assistant.Instance, error) {
				inst, err := s.Manager.Get(id)
				if err != nil {
					return nil, err
				}
				return inst, nil
			},
			Incidents: func(id string) []doctor.Incident { return s.Doctor.Incidents(id) },
		})
	}
	if s.Assistant != nil {
		s.Doctor.SetExplainer(s.Assistant)
	}
}

// assistantError da su código a los problemas que la interfaz trata de una forma especial.
func assistantError(w http.ResponseWriter, err error) error {
	var off *assistant.ErrOff
	var limit *assistant.ErrLimit
	switch {
	case errors.As(err, &off):
		return &apiError{http.StatusConflict, "assistant_off", off.Reason, ""}
	case errors.As(err, &limit):
		if limit.After > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(limit.After/time.Second)+1))
		}
		return &apiError{http.StatusTooManyRequests, "too_many_requests", limit.Reason, ""}
	case errors.Is(err, context.Canceled):
		return &apiError{http.StatusConflict, "canceled", "se canceló; no se guardó nada", ""}
	case errors.Is(err, doctor.ErrNoIncident):
		return fault.NotFound("ese aviso ya no existe")
	}
	return contentError(err)
}

// ---- ajustes ----

func (s *Server) getAssistant(w http.ResponseWriter, r *http.Request) error {
	v, err := s.Assistant.Settings(r.Context())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) putAssistant(w http.ResponseWriter, r *http.Request) error {
	var in assistant.Change
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	v, err := s.Assistant.SetSettings(r.Context(), in)
	detail := "no se cambió"
	if err == nil {
		// La dirección y el modelo se anotan: dicen a dónde van los datos. La clave, nunca.
		detail = fmt.Sprintf("%s, %s, %s", v.Provider, v.URL, v.Model)
		if !v.Enabled {
			detail = "apagado; " + detail
		}
		if in.Key != nil {
			detail += "; clave cambiada"
		}
	}
	s.audited(r, "settings.assistant", "", shorten(detail), err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) testAssistant(w http.ResponseWriter, r *http.Request) error {
	models, err := s.Assistant.Test(r.Context())
	if err != nil {
		return assistantError(w, err)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"models": models})
	return nil
}

// ---- conversación ----

func (s *Server) getConversation(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	c, err := s.Assistant.Conversation(r.Context(), inst.ID())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, c)
	return nil
}

func (s *Server) deleteConversation(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	err = s.Assistant.Forget(r.Context(), inst.ID())
	s.audited(r, "minecraft.assistant.forget", inst.ID(), "", err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) cancelAssistant(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"canceled": s.Assistant.Cancel(inst.ID())})
	return nil
}

// requestLang lee el idioma de la interfaz desde Accept-Language (es por defecto).
func requestLang(r *http.Request) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Accept-Language"))), "en") {
		return "en"
	}
	return "es"
}

func (s *Server) askAssistant(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Text string `json:"text"`
		// Incident es el aviso del doctor por el que se pregunta, si es por uno.
		Incident string `json:"incident"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	lang := requestLang(r)
	q := assistant.Question{User: currentUser(r).Username, Instance: inst.ID(), Text: in.Text, Lang: lang}
	if in.Incident != "" {
		ev, err := s.Doctor.Evidence(inst.ID(), in.Incident)
		if err != nil {
			return assistantError(w, err)
		}
		q.Evidence = &ev
	}
	patient(w, assistantPatience)
	messages, err := s.Assistant.Ask(assistant.WithLang(r.Context(), lang), q)
	// Quién preguntó y cuánto gastó, sin lo que dijo.
	detail := ""
	if n := len(messages); err == nil && n > 0 {
		last := messages[n-1]
		detail = fmt.Sprintf("%s, %d tokens, %d propuestas", last.Model, last.Usage.Input+last.Usage.Output, len(last.Proposals))
	}
	s.audited(r, "minecraft.assistant.ask", inst.ID(), shorten(detail), err)
	if err != nil {
		return assistantError(w, err)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"messages": messages})
	return nil
}

// explainIncident pide al modelo que explique un aviso del doctor. Lo que diga se queda en el aviso.
func (s *Server) explainIncident(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	incident := r.PathValue("incident")
	if r.URL.Query().Get("refresh") != "true" {
		for _, i := range s.Doctor.Incidents(inst.ID()) {
			if i.ID == incident && i.Explanation != nil {
				s.writeJSON(w, http.StatusOK, i.Explanation)
				return nil
			}
		}
	}
	ctx, done, err := s.Assistant.Admit(r.Context(), currentUser(r).Username, inst.ID())
	if err != nil {
		return assistantError(w, err)
	}
	defer done()
	patient(w, assistantPatience)
	x, err := s.Doctor.Explain(assistant.WithLang(ctx, requestLang(r)), inst.ID(), incident)
	s.audited(r, "minecraft.assistant.explain", inst.ID(), shorten(x.Model), err)
	if err != nil {
		return assistantError(w, err)
	}
	s.writeJSON(w, http.StatusOK, x)
	return nil
}

// ---- propuestas ----

type applyView struct {
	Message assistant.Message `json:"message"`
	Output  []string          `json:"output"`
	// Change es lo que hizo una instalación.
	Change *changeView `json:"change,omitempty"`
	// Task es la tarea en segundo plano que arrancó, si la propuesta continúa al responder.
	Task *task.Task `json:"task,omitempty"`
}

func (s *Server) dismissProposal(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if err := s.Assistant.Dismiss(r.Context(), inst.ID(), r.PathValue("proposal")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// applyProposal hace lo que dice una propuesta guardada, por el mismo camino que si la persona lo hubiera
// hecho a mano: se vuelve a comprobar todo, y hay que confirmar el efecto exacto que se enseñó.
func (s *Server) applyProposal(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Command string `json:"command"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	inst, now, err := s.minecraft(r)
	if err != nil {
		return err
	}
	p, err := s.Assistant.Claim(r.Context(), inst.ID(), r.PathValue("proposal"))
	if err != nil {
		return err
	}
	user := currentUser(r).Username
	settle := func(applied bool) (assistant.Message, error) {
		return s.Assistant.Settle(context.WithoutCancel(r.Context()), inst.ID(), user, p, applied)
	}
	applied := false
	defer func() {
		if !applied { // también si algo entra en pánico: la propuesta no puede quedarse reservada
			_, _ = settle(false)
		}
	}()
	view := applyView{Output: []string{}}
	if in.Command != p.Command {
		err = errMismatch(fmt.Errorf("%w: %q", players.ErrMismatch, p.Command))
	} else {
		err = s.carryOut(w, r, inst, now, p, &view)
	}
	s.record(r, user, "minecraft.assistant.apply", inst.ID(), shorten(p.Command), err)
	if err != nil {
		return err
	}
	applied = true
	if view.Message, err = settle(true); err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) carryOut(w http.ResponseWriter, r *http.Request, inst *instance.Instance, now server.Situation, p assistant.Proposal, view *applyView) error {
	if p.AdminOnly && !currentUser(r).Role.AtLeast(store.RoleAdmin) {
		return errForbidden
	}
	if (p.Kind == assistant.KindInstall || p.Kind == assistant.KindRemove) && !currentUser(r).CanModify() {
		return errNoModify
	}
	switch p.Kind {
	case assistant.KindAction:
		return s.applyAction(r, inst, p, view)
	case assistant.KindSetting:
		if inst.View().Install.Status != instance.InstallReady {
			return fault.Conflict("espera a que termine la instalación")
		}
		err := s.setProperty(r, p.Key, p.Value)
		s.audited(r, "minecraft.properties", inst.ID(), p.Key, err)
		return err
	case assistant.KindInstall:
		var out content.Result
		detail := p.Content.Name
		err := s.changeContent(w, r, "content.install", &detail, func(ctx context.Context, place content.Place, t *task.Progress) (err error) {
			out, err = s.Library.Content.Install(ctx, place, content.Install{Source: p.Content.Source, ID: p.Content.ID, VersionID: p.Content.VersionID}, t)
			detail = names(out.Installed)
			return err
		})
		if err != nil {
			return err
		}
		change := viewChange(out)
		view.Change = &change
		return nil
	case assistant.KindRemove:
		detail := p.Content.Name
		return s.changeContent(w, r, "content.remove", &detail, func(ctx context.Context, place content.Place, _ *task.Progress) error {
			// Lo que se quita es lo que se enseñó: si mientras tanto se actualizó, ya no lo es.
			items, _, _, err := s.Library.Content.List(ctx, place.Dir, false)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(items, func(i content.Item) bool {
				return i.Source == p.Content.Source && i.ID == p.Content.ID && players.Sanitize(i.Version, 40) == p.Content.Version
			}) {
				return fault.Conflict("eso ya no está instalado, o cambió de versión desde que se propuso; vuelve a preguntar")
			}
			_, err = s.Library.Content.Remove(ctx, place, p.Content.Source, p.Content.ID, false)
			return err
		})
	case assistant.KindVersion:
		return s.upgradeMinecraft(r, inst, now, p, view)
	}
	return fault.Conflict("esa propuesta es de una versión anterior de Colmena")
}

func (s *Server) applyAction(r *http.Request, inst *instance.Instance, p assistant.Proposal, view *applyView) error {
	env, err := s.actionEnv(r, inst)
	if err != nil {
		return err
	}
	ready, err := players.Prepare(p.Action, p.Params, env)
	if err != nil {
		return err
	}
	output, err := s.checkAndExecute(r, inst, ready, env, p.Command)
	s.audited(r, "minecraft.action", inst.ID(), shorten(inst.Redact(ready.Command)), err)
	view.Output = append(view.Output, output...)
	return err
}

// upgradeMinecraft sube la versión, si la propuesta sigue valiendo para la que hay.
func (s *Server) upgradeMinecraft(r *http.Request, inst *instance.Instance, now server.Situation, p assistant.Proposal, view *applyView) error {
	current := now.Version
	if err := s.use(r, false, func(_ *instance.Instance, folder *files.Folder) error {
		current = server.VersionOf(folder.Root(), now.Version)
		return nil
	}); err != nil {
		return err
	}
	if assistant.VersionCommand(current, p.Value) != p.Command {
		return fault.Conflict("la versión del servidor cambió desde que se propuso esto; vuelve a preguntar")
	}
	t, err := s.upgradeSafely(r, inst, p.Value, p.Risks)
	if err != nil {
		return err
	}
	view.Task = &t
	return nil
}

// ---- guía para armar un servidor ----

func (s *Server) assistantGuide(w http.ResponseWriter, r *http.Request) error {
	v, err := s.Assistant.Settings(r.Context())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"questions": assistant.Steps(), "ai_ready": v.Ready})
	return nil
}

func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) error {
	var in assistant.Answers
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	in.Lang = cmp.Or(in.Lang, requestLang(r))
	patient(w, assistantPatience)
	d, err := s.Assistant.Plan(assistant.WithLang(r.Context(), in.Lang), currentUser(r).Username, in)
	detail := ""
	if err == nil && d.UsedAI {
		detail = fmt.Sprintf("%s, %d tokens", d.Model, d.Usage.Input+d.Usage.Output)
	}
	s.audited(r, "minecraft.assistant.plan", "", shorten(detail), err)
	if err != nil {
		return assistantError(w, err)
	}
	s.writeJSON(w, http.StatusCreated, d)
	return nil
}

func (s *Server) getPlan(w http.ResponseWriter, r *http.Request) error {
	d, err := s.Assistant.Draft(currentUser(r).Username, r.PathValue("plan"))
	if err != nil {
		return err
	}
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
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if !in.EULA {
		return badRequest("eula_accepted", "para usar un servidor de Minecraft tienes que aceptar el EULA de Mojang: https://aka.ms/MinecraftEULA")
	}
	user := currentUser(r).Username
	d, err := s.Assistant.Take(user, r.PathValue("plan"))
	if err != nil {
		return err
	}
	var ids []string
	if in.Items != nil {
		ids = append([]string{}, *in.Items...)
	}
	view, t, err := s.startPlan(r, user, d, in.Name, ids, in.RAMMB, in.Port, in.Whitelist)
	if err != nil {
		s.Assistant.Return(d)
		return err
	}
	w.Header().Set("Location", "/api/instances/"+view.ID)
	s.writeJSON(w, http.StatusAccepted, map[string]any{"instance": visible(r, view), "task": t})
	return nil
}

func (s *Server) startPlan(r *http.Request, user string, d assistant.Draft, name string, ids []string, ram, port *int, whitelist *bool) (instance.View, *task.Task, error) {
	items, err := d.Only(ids)
	if err != nil {
		return instance.View{}, nil, err
	}
	vars := map[string]any{
		"eula_accepted": true, "software": d.Software, "mc_version": d.MCVersion, "ram_mb": float64(d.RAMMB),
		"max_players": float64(d.MaxPlayers), "difficulty": d.Difficulty, "gamemode": d.Gamemode,
	}
	if ram != nil {
		vars["ram_mb"] = float64(*ram)
	}
	if whitelist != nil {
		vars["whitelist"] = *whitelist
	}
	id := minecraftID
	input := instance.Input{Name: &name, Template: &id, Variables: vars}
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
	t, err := s.Tasks.Start(task.Spec{Instance: view.ID, Kind: "assistant.plan", User: user, Network: true,
		Run: func(ctx context.Context, p *task.Progress) error { return s.runPlan(ctx, view.ID, user, items, p) },
		After: func(err error) {
			detail := d.Summary
			if err != nil {
				detail = fault.Text(err)
			}
			s.recordAsync(user, "minecraft.assistant.build", view.ID, shorten(detail), err)
		}})
	if err != nil {
		// El servidor ya existe y se puede usar: lo que falte se instala desde la tienda.
		s.Log.Warn("no se pudo empezar a instalar el plan", "instance", view.ID, "error", err)
		return view, nil, nil
	}
	return view, &t, nil
}

// runPlan instala lo de un plan. Lo que falle no deshace lo demás: se cuenta al final.
func (s *Server) runPlan(ctx context.Context, id, user string, items []assistant.DraftItem, p *task.Progress) error {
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
