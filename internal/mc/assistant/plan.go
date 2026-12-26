package assistant

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/versions"
)

// CodedText acompaña a un texto fijo o con variables para traducirlo por identificador en la interfaz.
type CodedText struct {
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

const (
	draftLife = 2 * time.Hour
	maxDrafts = 50
	// maxAdds son los contenidos que se piden como mucho al armar un servidor, sin contar dependencias.
	maxAdds = 16
	// recent son las versiones de Minecraft entre las que se elige sola.
	recent = 12
	// modpackKind es lo que elige quien quiere un modpack; no es una clase de software.
	modpackKind = "modpack"
)

var (
	difficulties = []string{"peaceful", "easy", "normal", "hard"}
	gamemodes    = []string{"survival", "creative", "adventure", "spectator"}
	styles       = []string{StyleSurvival, StyleCreative, StyleMinigames, StyleTechnical, StyleAdventure}
)

// Option es una respuesta posible de la guía.
type Option struct {
	Value  string `json:"value"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

// Step es una pregunta de la guía. Sin opciones se contesta con un número o un texto.
type Step struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Type    string   `json:"type"` // choice, number o text
	Options []Option `json:"options,omitempty"`
	Min     int      `json:"min,omitempty"`
	Max     int      `json:"max,omitempty"`
}

// Steps son las preguntas para armar un servidor. Las claves son los campos de Answers.
func Steps() []Step {
	return []Step{
		{Key: "kind", Label: "¿Cómo quieres jugar?", Type: "choice", Options: []Option{
			{versions.KindPlugins, "Con plugins", "Tus amigos entran con el Minecraft normal. Lo más fácil."},
			{versions.KindMods, "Con mods", "Cosas nuevas en el juego. Con muchos mods, tus amigos también tienen que instalarlos."},
			{modpackKind, "Un modpack", "Un paquete de mods ya preparado y probado."},
			{versions.KindVanilla, "Tal como es", "El Minecraft de siempre, sin añadir nada."},
			{"", "No lo sé", "Colmena te propone lo más sencillo."},
		}},
		{Key: "style", Label: "¿Qué vais a hacer?", Type: "choice", Options: []Option{
			{StyleSurvival, "Supervivencia", "Explorar, construir y sobrevivir juntos."},
			{StyleCreative, "Construir", "Modo creativo, a lo grande."},
			{StyleMinigames, "Minijuegos", "Varios mundos y zonas protegidas."},
			{StyleTechnical, "Granjas y redstone", "Máquinas y automatización."},
			{StyleAdventure, "Aventura", "Pueblos, mazmorras y paisajes."},
		}},
		{Key: "players", Label: "¿Cuántos jugaréis a la vez?", Type: "number", Min: 1, Max: 500},
		{Key: "mc_version", Label: "¿Qué versión de Minecraft? (vacía: Colmena elige)", Type: "text"},
		{Key: "text", Label: "Cuéntalo con tus palabras (opcional)", Type: "text"},
	}
}

// Answers es lo que contestó quien quiere un servidor.
type Answers struct {
	Kind      string `json:"kind"`
	Style     string `json:"style"`
	Players   int    `json:"players"`
	MCVersion string `json:"mc_version"`
	Text      string `json:"text"`
	// Previous es el borrador que se quiere cambiar con Text.
	Previous string `json:"previous"`
	// Lang es el idioma de la interfaz ("es" o "en") para las respuestas del modelo.
	Lang string `json:"lang,omitempty"`
}

// Draft es un plan para crear un servidor. No crea nada: hay que aprobarlo.
type Draft struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Software     string `json:"software"`
	SoftwareName string `json:"software_name"`
	MCVersion    string `json:"mc_version"`
	JavaMajor    int    `json:"java_major"`
	RAMMB        int    `json:"ram_mb"`
	Players      int    `json:"players"`
	MaxPlayers   int    `json:"max_players"`
	Difficulty   string `json:"difficulty"`
	Gamemode     string `json:"gamemode"`
	// Items son los plugins o mods, comprobados en Modrinth para ese servidor.
	Items []DraftItem `json:"items"`
	// Dropped es lo que se pensó en poner y no se puede, con su motivo.
	Dropped []DraftDrop `json:"dropped"`
	// Modpacks son sugerencias; se instalan por su propio camino.
	Modpacks []ContentRef `json:"modpacks"`
	Reply    string       `json:"reply"`
	// Notes son avisos y consejos de Colmena, y Questions, dudas que cambiarían el plan.
	Notes     []string    `json:"notes"`
	NoteCodes []CodedText `json:"note_codes,omitempty"`
	Questions []string    `json:"questions"`
	UsedAI    bool        `json:"used_ai"`
	Model     string      `json:"model,omitempty"`
	Usage     Usage       `json:"usage"`
	// Summary cuenta en una frase lo que se crearía.
	Summary string    `json:"summary"`
	Expires time.Time `json:"expires_at"`

	user    string
	answers Answers
}

func (d *Draft) addNote(text, code string, params map[string]string) {
	if code != "" {
		for len(d.NoteCodes) < len(d.Notes) {
			d.NoteCodes = append(d.NoteCodes, CodedText{})
		}
		d.NoteCodes = append(d.NoteCodes, CodedText{Code: code, Params: params})
	} else if len(d.NoteCodes) > 0 {
		d.NoteCodes = append(d.NoteCodes, CodedText{})
	}
	d.Notes = append(d.Notes, text)
}

// DraftItem es un plugin o mod de un borrador.
type DraftItem struct {
	ContentRef
	// Requested es false si solo viene porque otro lo necesita.
	Requested bool   `json:"requested"`
	Why       string `json:"why"`
	WhyCode   string `json:"why_code,omitempty"`
	// Origin dice quién lo propone: «colmena» o «ia».
	Origin        string            `json:"origin"`
	Warning       string            `json:"warning,omitempty"`
	WarningCode   string            `json:"warning_code,omitempty"`
	WarningParams map[string]string `json:"warning_params,omitempty"`
}

// DraftDrop es algo que se quedó fuera.
type DraftDrop struct {
	Name   string            `json:"name"`
	Reason string            `json:"reason"`
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

func (a Answers) clean() (Answers, error) {
	a.MCVersion = strings.TrimSpace(a.MCVersion)
	if a.Text = strings.TrimSpace(a.Text); !utf8.ValidString(a.Text) || utf8.RuneCountInString(a.Text) > maxQuestion {
		return a, fault.Invalid("text", "cuéntalo en menos de %d letras", maxQuestion)
	}
	a.Text = tidyText(a.Text, maxQuestion)
	switch {
	case a.Kind != "" && !slices.Contains([]string{versions.KindVanilla, versions.KindPlugins, versions.KindMods, modpackKind}, a.Kind):
		return a, fault.Invalid("kind", "elige una opción de la lista")
	case a.Style != "" && !slices.Contains(styles, a.Style):
		return a, fault.Invalid("style", "elige una opción de la lista")
	case a.Players < 0 || a.Players > 500:
		return a, fault.Invalid("players", "un número entre 1 y 500")
	case a.MCVersion != "" && !versions.IsRelease(a.MCVersion):
		return a, fault.Invalid("mc_version", "una versión como 1.21.11, o vacía para que elija Colmena")
	}
	return a, nil
}

// idea es lo que se quiere, antes de comprobar nada.
type idea struct {
	software, mc         string
	players              int
	difficulty, gamemode string
	adds                 []wish
	modpack              string
	reply                string
	questions            []string
}

// wish es un contenido que se quiere. slug es exacto (sale de Colmena o de un borrador anterior); name lo
// escribió un modelo y hay que buscarlo.
type wish struct{ slug, name, why, whyCode, origin string }

// byRules decide sin ningún modelo.
func byRules(a Answers) idea {
	software := map[string]string{versions.KindVanilla: versions.Vanilla, versions.KindMods: versions.Fabric, modpackKind: versions.Fabric}[a.Kind]
	i := idea{software: cmp.Or(software, versions.Paper), mc: a.MCVersion, players: cmp.Or(a.Players, 10), difficulty: "normal", gamemode: "survival"}
	if a.Style == StyleCreative {
		i.gamemode, i.difficulty = "creative", "peaceful"
	}
	if a.Kind == modpackKind {
		i.modpack = a.Text
		return i
	}
	i.adds = recipeWishes(i.software, a.Style)
	return i
}

func recipeWishes(software, style string) []wish {
	var out []wish
	for _, p := range recipeFor(software, style) {
		out = append(out, wish{slug: p.slug, why: p.why, whyCode: p.code, origin: "colmena"})
	}
	return out
}

// Plan arma un borrador. Con las respuestas de la lista basta con reglas; el modelo solo entra si la
// persona escribió algo con sus palabras y el asistente está encendido. El modelo dice nombres; qué
// existe, qué versión sirve y qué más hace falta lo dice Modrinth.
func (s *Service) Plan(ctx context.Context, user string, a Answers) (Draft, error) {
	a, err := a.clean()
	if err != nil {
		return Draft{}, err
	}
	var before *Draft
	if a.Previous != "" {
		d, err := s.Draft(user, a.Previous)
		if err != nil {
			return Draft{}, err
		}
		before = &d
		// Lo que no se conteste otra vez sigue como estaba.
		a.Kind, a.Style = cmp.Or(a.Kind, d.answers.Kind), cmp.Or(a.Style, d.answers.Style)
		a.Players, a.MCVersion = cmp.Or(a.Players, d.answers.Players), cmp.Or(a.MCVersion, d.answers.MCVersion)
	}
	d := Draft{Items: []DraftItem{}, Dropped: []DraftDrop{}, Modpacks: []ContentRef{}, Notes: []string{}, Questions: []string{}, user: user, answers: a}
	i := byRules(a)
	if before != nil && before.Kind != "" {
		i.software, i.adds = before.Software, wishesOf(*before)
	}
	if a.Text != "" {
		if err := s.consult(ctx, user, a, &i, &d); err != nil {
			return Draft{}, err
		}
	}
	if err := s.settle(ctx, i, &d); err != nil {
		return Draft{}, err
	}
	d.ID, d.Expires = newID()+newID(), s.o.Now().Add(draftLife).UTC().Truncate(time.Second)
	s.keep(d)
	return d, nil
}

// wishesOf son los deseos de un borrador, para partir de él.
func wishesOf(d Draft) []wish {
	var out []wish
	for _, x := range d.Items {
		if x.Requested {
			out = append(out, wish{slug: x.ID, name: x.Name, why: x.Why, whyCode: x.WhyCode, origin: x.Origin})
		}
	}
	return out
}

// consult pregunta al modelo y mezcla lo que dice con lo que ya decidían las reglas. Si no hay asistente o
// falla, el borrador sale igual y lo dice.
func (s *Service) consult(ctx context.Context, user string, a Answers, i *idea, d *Draft) error {
	ctx, done, err := s.Admit(ctx, user, "guia|"+user)
	if err != nil {
		return s.without(err, d)
	}
	defer done()
	red := newRedactor(nil, nil)
	var b strings.Builder
	fmt.Fprintf(&b, "Lo que eligió la persona: tipo=%s, estilo=%s, jugadores=%d, versión=%s.\n", cmp.Or(a.Kind, "no sabe"), cmp.Or(a.Style, "no dijo"), a.Players, cmp.Or(a.MCVersion, "la que convenga"))
	var have []string
	for _, w := range i.adds {
		have = append(have, cmp.Or(w.name, w.slug))
	}
	fmt.Fprintf(&b, "Lista de Colmena (software %s): %s.\n", i.software, cmp.Or(strings.Join(have, ", "), "vacía"))
	fmt.Fprintf(&b, "Memoria del equipo: %s.\n\nLO QUE PIDE LA PERSONA:\n%s", megabytes(s.o.HostRAMMB()), red.hide(a.Text))
	r, err := s.chat(ctx, Request{System: planPrompt(langOf(ctx, a.Lang)), Turns: []Turn{{User, b.String()}}, Schema: planSchema})
	d.Usage = r.Usage
	if err != nil {
		return s.without(err, d)
	}
	d.UsedAI, d.Model = true, r.Model
	out, ok := readPlan(r)
	if !ok {
		d.addNote("El modelo no contestó con el formato acordado: este plan sale de las reglas de Colmena.", "plan.bad_format", nil)
		return nil
	}
	i.merge(a, out)
	return nil
}

// without anota que el plan se hizo sin modelo. Cancelar sí es un error: ya no hay nadie esperando.
func (s *Service) without(err error, d *Draft) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	reason := strings.TrimSuffix(reasonOf(err), ".")
	d.addNote("No se usó la IA y el plan sale de las reglas de Colmena: "+reason+".", "plan.no_ai", map[string]string{"reason": reason})
	return nil
}

// merge aplica a una idea lo que dijo el modelo, sin dejarle contradecir lo que eligió la persona.
func (i *idea) merge(a Answers, m planAnswer) {
	sw, ok := versions.Find(m.Software)
	fits := a.Kind == "" || a.Kind == sw.Kind || a.Kind == modpackKind && sw.Kind == versions.KindMods
	if ok && fits && sw.Kind != versions.KindProxy && sw.ID != i.software {
		old, _ := versions.Find(i.software)
		i.software = sw.ID
		if old.Kind != sw.Kind { // la lista era de otra clase de servidor
			i.adds = recipeWishes(sw.ID, a.Style)
		}
	}
	if a.MCVersion == "" && versions.IsRelease(m.MCVersion) && strings.Contains(a.Text, m.MCVersion) {
		i.mc = m.MCVersion // solo si la persona la escribió: los modelos se inventan versiones
	}
	if a.Players == 0 && m.Players >= 1 && m.Players <= 500 {
		i.players = m.Players
	}
	if slices.Contains(difficulties, m.Difficulty) {
		i.difficulty = m.Difficulty
	}
	if slices.Contains(gamemodes, m.Gamemode) {
		i.gamemode = m.Gamemode
	}
	i.adds = slices.DeleteFunc(i.adds, func(w wish) bool {
		return slices.ContainsFunc(m.Drop, func(name string) bool { return content.Same(name, w.slug) || content.Same(name, w.name) })
	})
	for _, x := range m.Add {
		name := players.Sanitize(x.Name, 60)
		repeated := slices.ContainsFunc(i.adds, func(w wish) bool { return content.Same(name, w.slug) || content.Same(name, w.name) })
		if name == "" || repeated || len(i.adds) >= maxAdds {
			continue
		}
		why, _ := unlink(tidyText(x.Reason, 200))
		i.adds = append(i.adds, wish{name: name, why: players.Sanitize(why, 200), origin: "ia"})
	}
	if sw, _ := versions.Find(i.software); sw.Kind == versions.KindMods {
		i.modpack = cmp.Or(players.Sanitize(m.Modpack, 60), i.modpack)
	}
	i.reply, _ = unlink(tidyText(m.Reply, maxAnswer))
	for _, q := range m.Questions[:min(len(m.Questions), 3)] {
		if q, _ = unlink(players.Sanitize(q, 200)); q != "" {
			i.questions = append(i.questions, q)
		}
	}
}

// settle comprueba una idea contra las fuentes y completa el borrador.
func (s *Service) settle(ctx context.Context, i idea, d *Draft) error {
	sw, _ := versions.Find(i.software)
	d.Kind, d.Software, d.SoftwareName = sw.Kind, sw.ID, sw.Name
	d.Players, d.MaxPlayers, d.Difficulty, d.Gamemode = i.players, max(10, i.players+2), i.difficulty, i.gamemode
	d.Reply, d.Questions = i.reply, append(d.Questions, i.questions...)

	found, err := s.lookup(ctx, sw, i, d)
	if err != nil {
		return err
	}
	if d.MCVersion, err = s.pickVersion(ctx, sw, i.mc, found, d); err != nil {
		return err
	}
	if len(found) > 0 {
		if err := s.fill(ctx, sw, found, d); err != nil {
			return err
		}
	}
	if i.modpack != "" {
		s.modpacks(ctx, i.modpack, d)
	}
	d.JavaMajor = versions.JavaFor(d.MCVersion)
	var wantRAM, roomRAM int
	var note string
	if d.RAMMB, wantRAM, roomRAM, note = ramPlan(sw.Kind, d.Players, len(d.Items), s.o.HostRAMMB()); note != "" {
		d.addNote(note, "plan.ram_capped", map[string]string{"want": strconv.Itoa(wantRAM), "room": strconv.Itoa(roomRAM)})
	}
	switch {
	case sw.Kind == versions.KindMods && len(d.Items) > 0:
		d.addNote("Si algún mod añade bloques, objetos o criaturas, cada jugador tiene que instalarlo también en su juego, con la misma versión.", "plan.mods_client", nil)
	case sw.Kind == versions.KindPlugins:
		d.addNote("Tus amigos entran con el Minecraft normal, sin instalar nada, si tienen la versión "+d.MCVersion+".", "plan.plugins_vanilla", map[string]string{"mc": d.MCVersion})
	}
	if sw.Experimental {
		d.addNote(sw.Name+" es experimental: puede dar más problemas.", "plan.experimental", map[string]string{"software": sw.Name})
	}
	if d.Reply == "" {
		d.Reply = fmt.Sprintf("Un servidor %s %s para %d jugadores.", sw.Name, d.MCVersion, d.Players)
	}
	d.Summary = d.summary()
	return nil
}

func (d Draft) summary() string {
	var list []string
	for _, x := range d.Items {
		list = append(list, x.Name+" "+x.Version)
	}
	text := fmt.Sprintf("crear un servidor %s %s con %d MB para %d jugadores", d.SoftwareName, d.MCVersion, d.RAMMB, d.MaxPlayers)
	if len(list) > 0 {
		text += " e instalar " + strings.Join(list, ", ")
	}
	return text
}

// chosen es un deseo que existe.
type chosen struct {
	wish
	project content.Project
}

// lookup busca lo que se quiere. Lo que dicen las reglas se pide por su nombre exacto, y lo del modelo se
// busca. Si no hay red, el plan sale sin plugins ni mods.
func (s *Service) lookup(ctx context.Context, sw versions.Software, i idea, d *Draft) ([]chosen, error) {
	t, err := content.TargetFor(sw.ID, "")
	if err != nil {
		return nil, nil // vanilla no admite nada
	}
	var slugs []string
	for _, w := range i.adds {
		if w.slug != "" {
			slugs = append(slugs, w.slug)
		}
	}
	exact, err := s.o.Content.Lookup(ctx, modrinth.ID, slugs)
	if err != nil {
		return nil, s.offline(ctx, err, d)
	}
	var out []chosen
	for _, w := range i.adds {
		var p content.Project
		ok := false
		if w.slug != "" {
			n := slices.IndexFunc(exact, func(x content.Project) bool { return x.ID == w.slug || strings.EqualFold(x.Slug, w.slug) })
			if ok = n >= 0; ok {
				p = exact[n]
			}
		} else if p, ok, err = s.find(ctx, t, w.name); err != nil {
			return nil, s.offline(ctx, err, d)
		}
		switch {
		case !ok:
			d.Dropped = append(d.Dropped, DraftDrop{Name: cmp.Or(w.name, w.slug), Reason: "No se encontró en Modrinth para " + sw.Name + ".", Code: "drop.not_found", Params: map[string]string{"software": sw.Name}})
		case !slices.ContainsFunc(out, func(c chosen) bool { return c.project.ID == p.ID }):
			out = append(out, chosen{w, p})
		}
	}
	return out, nil
}

func (s *Service) offline(ctx context.Context, err error, d *Draft) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	reason := strings.TrimSuffix(reasonOf(err), ".")
	d.addNote("No se pudo consultar Modrinth ("+reason+"): el plan va sin plugins ni mods. Podrás añadirlos después desde la tienda.", "plan.modrinth_offline", map[string]string{"reason": reason})
	return nil
}

// pickVersion elige la versión de Minecraft: la que pidió la persona o, si no dijo, la más nueva entre las
// que sirven a más cosas de la lista.
func (s *Service) pickVersion(ctx context.Context, sw versions.Software, wanted string, list []chosen, d *Draft) (string, error) {
	all, err := s.o.Releases.Versions(ctx, sw.ID)
	if err != nil {
		return "", err
	}
	stable := []string{}
	for _, v := range all.Versions {
		if v.Stable {
			stable = append(stable, v.ID)
		}
	}
	if len(stable) == 0 {
		return "", fault.Unavailable("no se sabe qué versiones de %s hay; prueba más tarde", sw.Name)
	}
	if wanted != "" {
		if slices.Contains(stable, wanted) {
			return wanted, nil
		}
		return "", fault.Invalid("mc_version", "%s no tiene una versión estable para Minecraft %s; la más nueva es %s", sw.Name, wanted, stable[0])
	}
	// Con mods, lo que se pide (un mod de magia, por ejemplo) pesa más que lo que añade Colmena, y a menudo
	// solo existe para versiones de hace años; con plugins basta con las últimas.
	candidates, asked := stable[:min(len(stable), recent)], 1
	if sw.Kind == versions.KindMods {
		candidates, asked = stable, 5
	}
	best, score := stable[0], -1
	for _, v := range candidates {
		t, err := content.TargetFor(sw.ID, v)
		if err != nil {
			break
		}
		n := 0
		for _, c := range list {
			switch {
			case !t.Matches(c.project.MCVersions):
			case c.origin == "ia":
				n += asked
			default:
				n++
			}
		}
		if n > score {
			best, score = v, n
		}
	}
	if best != stable[0] {
		d.addNote("Se eligió Minecraft "+best+" y no "+stable[0]+" porque todavía no todo lo de la lista funciona en la más nueva.", "plan.older_mc", map[string]string{"best": best, "latest": stable[0]})
	}
	return best, nil
}

// fill comprueba la lista para la versión elegida, con sus dependencias.
func (s *Service) fill(ctx context.Context, sw versions.Software, list []chosen, d *Draft) error {
	t, err := content.TargetFor(sw.ID, d.MCVersion)
	if err != nil {
		return err
	}
	var ids []string
	for _, c := range list {
		ids = append(ids, c.project.ID)
	}
	plan, err := s.o.Content.Forecast(ctx, modrinth.ID, t, nil, ids)
	if err != nil {
		return s.offline(ctx, err, d)
	}
	for _, p := range plan.Picks {
		item := DraftItem{ContentRef: refOf(p, ""), Requested: p.Requested, Why: "Lo necesita otro de la lista.", WhyCode: "dependency", Origin: "colmena"}
		if n := slices.IndexFunc(list, func(c chosen) bool { return c.project.ID == p.Project.ID }); n >= 0 {
			c := list[n]
			item.Why, item.WhyCode, item.Origin, item.Author = c.why, c.whyCode, c.origin, cmp.Or(item.Author, players.Sanitize(c.project.Author, 40))
			if c.name != "" && c.origin == "ia" {
				item.Warning, item.WarningCode, item.WarningParams = doubtCode(t, c.name, item.ContentRef)
			}
		}
		for _, dep := range p.Version.Dependencies {
			if dep.Kind == content.Required {
				item.Needs = append(item.Needs, players.Sanitize(dep.Name, 60))
			}
		}
		d.Items = append(d.Items, item)
	}
	for _, x := range plan.Skipped {
		d.Dropped = append(d.Dropped, DraftDrop{Name: players.Sanitize(x.Name, 60), Reason: players.Sanitize(x.Reason, 200)})
	}
	for _, w := range plan.Warnings {
		d.addNote(players.Sanitize(w, 300), "", nil)
	}
	return nil
}

// modpacks busca modpacks para enseñarlos. Es una ayuda: si falla, el plan vale igual.
func (s *Service) modpacks(ctx context.Context, query string, d *Draft) {
	letters := []rune(players.Sanitize(query, 100))
	got, err := s.o.Content.Search(ctx, modrinth.ID, content.Query{Kind: content.Modpack, Text: string(letters)})
	if err != nil {
		d.addNote("No se pudieron buscar modpacks ahora; hay un buscador al crear el servidor.", "plan.modpacks_failed", nil)
		return
	}
	for _, h := range got.Hits[:min(len(got.Hits), 5)] {
		d.Modpacks = append(d.Modpacks, refOf(content.Foreseen{Project: h.Project, Version: h.Latest}, h.Author))
	}
	d.addNote("Un modpack trae su propio servidor, su versión y sus mods: si eliges uno, se instala en lugar de este plan.", "plan.modpack_replaces", nil)
}

// ---- borradores guardados ----

// keep guarda un borrador en memoria: caduca solo y no sobrevive a un reinicio.
func (s *Service) keep(d Draft) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	for id, x := range s.drafts {
		if now.After(x.Expires) {
			delete(s.drafts, id)
		}
	}
	for len(s.drafts) >= maxDrafts {
		oldest := ""
		for id, x := range s.drafts {
			if oldest == "" || x.Expires.Before(s.drafts[oldest].Expires) {
				oldest = id
			}
		}
		delete(s.drafts, oldest)
	}
	s.drafts[d.ID] = d
}

// Draft busca un borrador de una persona.
func (s *Service) Draft(user, id string) (Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[id]
	if !ok || d.user != user || s.o.Now().After(d.Expires) {
		return Draft{}, fault.NotFound("ese plan ya no existe; vuelve a armarlo")
	}
	return d, nil
}

// Take saca un borrador para crear su servidor: no se crea dos veces con el mismo. Si luego no se pudo,
// Return lo devuelve.
func (s *Service) Take(user, id string) (Draft, error) {
	d, err := s.Draft(user, id)
	if err != nil {
		return Draft{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.drafts[id]; !ok {
		return Draft{}, fault.Conflict("ese plan ya se está creando")
	}
	delete(s.drafts, id)
	return d, nil
}

// Return devuelve un borrador que no se llegó a crear.
func (s *Service) Return(d Draft) { s.keep(d) }

// Only deja en un borrador solo los contenidos elegidos. nil los deja todos.
func (d Draft) Only(ids []string) ([]DraftItem, error) {
	var out []DraftItem
	for _, x := range d.Items {
		if ids == nil && x.Requested || slices.Contains(ids, x.ID) {
			out = append(out, x)
		}
	}
	for _, id := range ids {
		if !slices.ContainsFunc(d.Items, func(x DraftItem) bool { return x.ID == id }) {
			return nil, fault.Invalid("items", "eso no está en el plan")
		}
	}
	return out, nil
}
