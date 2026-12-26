// Package planner arma planes para crear servidores de Minecraft a partir de unas pocas preguntas: elige
// software, versión, memoria y los plugins o mods de unas recetas propias, comprobados en Modrinth. Un plan
// no crea nada: hay que aprobarlo.
package planner

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/versions"
)

// Releases dice qué versiones hay de cada software. Es versions.Service.
type Releases interface {
	Versions(ctx context.Context, software string) (versions.List, error)
}

// Options configura el planificador.
type Options struct {
	Content  *content.Service
	Releases Releases

	// Lo que sigue solo se cambia en pruebas.
	HostRAMMB func() int
	Now       func() time.Time
}

// Service arma planes y guarda los que esperan aprobación.
type Service struct {
	o Options

	mu     sync.Mutex
	drafts map[string]Draft
}

// New crea el planificador.
func New(o Options) *Service {
	if o.HostRAMMB == nil {
		o.HostRAMMB = isolate.TotalRAMMB
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o, drafts: map[string]Draft{}}
}

// CodedText acompaña a un texto fijo o con variables para traducirlo por identificador en la interfaz.
type CodedText struct {
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

const (
	draftLife = 2 * time.Hour
	maxDrafts = 50
	// recent son las versiones de Minecraft entre las que se elige sola.
	recent = 12
)

var styles = []string{StyleSurvival, StyleCreative, StyleMinigames, StyleTechnical, StyleAdventure}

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
	}
}

// Answers es lo que contestó quien quiere un servidor.
type Answers struct {
	Kind      string `json:"kind"`
	Style     string `json:"style"`
	Players   int    `json:"players"`
	MCVersion string `json:"mc_version"`
}

// ContentRef es un plugin o mod de una tienda, con la versión exacta que se vio.
type ContentRef struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	VersionID string `json:"version_id,omitempty"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Summary   string `json:"summary,omitempty"`
	Author    string `json:"author,omitempty"`
	URL       string `json:"url,omitempty"`
	Downloads int64  `json:"downloads,omitempty"`
	// Needs son las dependencias que se instalarían también.
	Needs []string `json:"needs,omitempty"`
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
	// Notes son avisos y consejos de Colmena.
	Notes     []string    `json:"notes"`
	NoteCodes []CodedText `json:"note_codes,omitempty"`
	// Summary cuenta en una frase lo que se crearía.
	Summary string    `json:"summary"`
	Expires time.Time `json:"expires_at"`

	user string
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
	switch {
	case a.Kind != "" && !slices.Contains([]string{versions.KindVanilla, versions.KindPlugins, versions.KindMods}, a.Kind):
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
	adds                 []pick
}

// byRules decide con las respuestas y las recetas.
func byRules(a Answers) idea {
	software := map[string]string{versions.KindVanilla: versions.Vanilla, versions.KindMods: versions.Fabric}[a.Kind]
	i := idea{software: cmp.Or(software, versions.Paper), mc: a.MCVersion, players: cmp.Or(a.Players, 10), difficulty: "normal", gamemode: "survival"}
	if a.Style == StyleCreative {
		i.gamemode, i.difficulty = "creative", "peaceful"
	}
	i.adds = recipeFor(i.software, a.Style)
	return i
}

// Plan arma un borrador: las recetas dicen qué se quiere; qué existe, qué versión sirve y qué más hace
// falta lo dice Modrinth.
func (s *Service) Plan(ctx context.Context, user string, a Answers) (Draft, error) {
	a, err := a.clean()
	if err != nil {
		return Draft{}, err
	}
	d := Draft{Items: []DraftItem{}, Dropped: []DraftDrop{}, Notes: []string{}, user: user}
	if err := s.settle(ctx, byRules(a), &d); err != nil {
		return Draft{}, err
	}
	d.ID, d.Expires = strings.ToLower(rand.Text()[:24]), s.o.Now().Add(draftLife).UTC().Truncate(time.Second)
	s.keep(d)
	return d, nil
}

// settle comprueba una idea contra las fuentes y completa el borrador.
func (s *Service) settle(ctx context.Context, i idea, d *Draft) error {
	sw, _ := versions.Find(i.software)
	d.Kind, d.Software, d.SoftwareName = sw.Kind, sw.ID, sw.Name
	d.Players, d.MaxPlayers, d.Difficulty, d.Gamemode = i.players, max(10, i.players+2), i.difficulty, i.gamemode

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

// chosen es algo de una receta que existe.
type chosen struct {
	pick
	project content.Project
}

// lookup busca lo que dicen las recetas por su nombre exacto. Si no hay red, el plan sale sin plugins ni mods.
func (s *Service) lookup(ctx context.Context, sw versions.Software, i idea, d *Draft) ([]chosen, error) {
	if _, err := content.TargetFor(sw.ID, ""); err != nil {
		return nil, nil // vanilla no admite nada
	}
	var slugs []string
	for _, w := range i.adds {
		slugs = append(slugs, w.slug)
	}
	exact, err := s.o.Content.Lookup(ctx, modrinth.ID, slugs)
	if err != nil {
		return nil, s.offline(ctx, err, d)
	}
	var out []chosen
	for _, w := range i.adds {
		n := slices.IndexFunc(exact, func(x content.Project) bool { return x.ID == w.slug || strings.EqualFold(x.Slug, w.slug) })
		switch {
		case n < 0:
			d.Dropped = append(d.Dropped, DraftDrop{Name: w.slug, Reason: "No se encontró en Modrinth para " + sw.Name + ".", Code: "drop.not_found", Params: map[string]string{"software": sw.Name}})
		case !slices.ContainsFunc(out, func(c chosen) bool { return c.project.ID == exact[n].ID }):
			out = append(out, chosen{w, exact[n]})
		}
	}
	return out, nil
}

func (s *Service) offline(ctx context.Context, err error, d *Draft) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	reason := strings.TrimSuffix(fault.Text(err), ".")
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
	// Los mods a menudo solo existen para versiones de hace tiempo; con plugins basta con las últimas.
	candidates := stable[:min(len(stable), recent)]
	if sw.Kind == versions.KindMods {
		candidates = stable
	}
	best, score := stable[0], -1
	for _, v := range candidates {
		t, err := content.TargetFor(sw.ID, v)
		if err != nil {
			break
		}
		n := 0
		for _, c := range list {
			if t.Matches(c.project.MCVersions) {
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
		item := DraftItem{ContentRef: refOf(p), Requested: p.Requested, Why: "Lo necesita otro de la lista.", WhyCode: "dependency"}
		if n := slices.IndexFunc(list, func(c chosen) bool { return c.project.ID == p.Project.ID }); n >= 0 {
			c := list[n]
			item.Why, item.WhyCode, item.Author = c.why, c.code, cmp.Or(item.Author, players.Sanitize(c.project.Author, 40))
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

func refOf(f content.Foreseen) ContentRef {
	p := f.Project
	return ContentRef{
		Source: modrinth.ID, ID: p.ID, VersionID: f.Version.ID, Name: players.Sanitize(p.Name, 60), Version: players.Sanitize(f.Version.Number, 40),
		Summary: players.Sanitize(p.Summary, 200), Author: players.Sanitize(p.Author, 40), URL: p.URL, Downloads: p.Downloads,
	}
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
