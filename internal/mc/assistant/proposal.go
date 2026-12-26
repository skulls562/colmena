package assistant

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/versions"
)

// Clases de propuesta. No hay más: lo que un modelo escriba con otra se descarta.
const (
	// KindAction es una acción del catálogo de internal/mc/players.
	KindAction = "action"
	// KindSetting cambia un ajuste de server.properties.
	KindSetting = "setting"
	// KindInstall y KindRemove instalan y quitan un plugin o mod.
	KindInstall = "install"
	KindRemove  = "remove"
	// KindVersion sube la versión de Minecraft.
	KindVersion = "version"
)

var kinds = []string{KindAction, KindSetting, KindInstall, KindRemove, KindVersion}

// Situaciones de una propuesta.
const (
	Open      = "open"
	Applied   = "applied"
	Dismissed = "dismissed"
)

const (
	maxProposals  = 5
	lookupTimeout = 25 * time.Second
	maxValueShown = 200
	// proposalLife es lo que dura una propuesta: después el servidor puede ser otro.
	proposalLife = 24 * time.Hour
	// fewDownloads es el número por debajo del cual se avisa de que casi nadie usa algo.
	fewDownloads = 5000
	// trusted es lo que hace falta para aceptar un resultado que no se llama como lo que se buscó.
	trustedDownloads = 20_000
)

// Proposal es un cambio que propone el asistente, ya comprobado. Command es su efecto exacto: hay que
// devolverlo igual para aplicarlo. Nadie la aplica sola.
type Proposal struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// Detail es por qué lo propone, con palabras del modelo: es solo texto.
	Detail  string `json:"detail"`
	Command string `json:"command"`
	State   string `json:"state"`

	// Action y Params son de las acciones del catálogo.
	Action string            `json:"action,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	// Key y Value son de los ajustes; Value es también la versión nueva de Minecraft.
	Key   string `json:"key,omitempty"`
	Value string `json:"value,omitempty"`
	// Content es de instalar y quitar.
	Content *ContentRef `json:"content,omitempty"`
	// Risks son los identificadores de los riesgos de confirmación enseñados en la propuesta.
	Risks []string `json:"risks,omitempty"`

	Danger        bool              `json:"danger"`
	AdminOnly     bool              `json:"admin_only"`
	Warning       string            `json:"warning,omitempty"`
	WarningCode   string            `json:"warning_code,omitempty"`
	WarningParams map[string]string `json:"warning_params,omitempty"`
	// Available y WhyNot dicen si se puede aplicar con el servidor como está ahora.
	Available  bool   `json:"available"`
	WhyNot     string `json:"why_not,omitempty"`
	WhyNotCode string `json:"why_not_code,omitempty"`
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

// settable son los ajustes que el asistente puede proponer. Fuera quedan los que abren el servidor (RCON,
// administración, puertos), los que quitan protección y los que llevan a los jugadores a una dirección.
var settable = []string{
	"motd", "difficulty", "gamemode", "force-gamemode", "max-players", "pvp", "white-list", "enforce-whitelist", "view-distance", "simulation-distance",
	"spawn-protection", "player-idle-timeout", "pause-when-empty-seconds", "allow-flight", "allow-nether", "spawn-monsters", "spawn-animals", "spawn-npcs",
	"hide-online-players", "entity-broadcast-range-percentage", "network-compression-threshold", "sync-chunk-writes",
}

// onlyOn son los que solo se pueden proponer para proteger más el servidor, nunca menos.
var onlyOn = []string{"white-list", "enforce-whitelist"}

// checker convierte lo que sugiere un modelo en propuestas de verdad, o las descarta diciendo por qué.
type checker struct {
	s *Service
	x Snapshot
	// own es lo que escribió la persona, sin lo pegado.
	own         string
	notices     []string
	noticeCodes []CodedText
}

func (c *checker) addNotice(text, code string, params map[string]string) {
	if slices.Contains(c.notices, text) {
		return
	}
	if code != "" {
		for len(c.noticeCodes) < len(c.notices) {
			c.noticeCodes = append(c.noticeCodes, CodedText{})
		}
		c.noticeCodes = append(c.noticeCodes, CodedText{Code: code, Params: params})
	} else if len(c.noticeCodes) > 0 {
		c.noticeCodes = append(c.noticeCodes, CodedText{})
	}
	c.notices = append(c.notices, text)
}

func (c *checker) rejectCode(code string, params map[string]string, format string, args ...any) *Proposal {
	c.addNotice(fmt.Sprintf(format, args...), code, params)
	return nil
}

// quote prepara un texto del modelo para ponerlo en un aviso.
func quote(s string) string { return "«" + players.Sanitize(s, 40) + "»" }

func (c *checker) check(ctx context.Context, list []suggestion) []Proposal {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	out := []Proposal{}
	for i, x := range list {
		if i >= maxProposals {
			c.rejectCode("reject.too_many", nil, "El modelo propuso demasiadas cosas a la vez: solo se enseñan las primeras.")
			break
		}
		p := c.one(ctx, x)
		if p == nil || slices.ContainsFunc(out, func(o Proposal) bool { return o.Command == p.Command }) {
			continue
		}
		p.ID, p.Kind, p.State = strings.ToLower(rand.Text()[:12]), x.Type, Open
		reason, _ := unlink(tidyText(x.Reason, 300))
		p.Detail = strings.Join(strings.Fields(c.x.red.hide(reason)), " ")
		out = append(out, p.at(c.x.Phase))
	}
	return out
}

func (c *checker) one(ctx context.Context, x suggestion) *Proposal {
	switch x.Type {
	case KindAction:
		return c.action(x)
	case KindSetting:
		return c.setting(x)
	case KindInstall:
		return c.install(ctx, x)
	case KindRemove:
		return c.remove(x)
	case KindVersion:
		return c.version(ctx, x)
	}
	return c.rejectCode("reject.unknown_type", map[string]string{"type": players.Sanitize(x.Type, 40)}, "El modelo propuso algo que el asistente no puede hacer (%s) y se descartó.", quote(x.Type))
}

func (c *checker) action(x suggestion) *Proposal {
	if x.Target == "" && x.Value == "" { // algunos modelos usan una propuesta vacía para comentar algo
		return nil
	}
	a, ok := players.Find(x.Target)
	switch {
	case !ok:
		return c.rejectCode("reject.unknown_action", map[string]string{"action": players.Sanitize(x.Target, 40)}, "El modelo propuso una acción que no existe (%s) y se descartó.", quote(x.Target))
	case slices.Contains(invisibleActions, a.ID):
		return c.rejectCode("reject.eula", nil, "El modelo propuso aceptar unas condiciones por ti y se descartó: eso solo lo decides tú.")
	}
	x.Params = x.fit(a)
	people := map[string]string{}
	for _, p := range a.Params {
		value := x.Params[p.Key]
		if p.Type != players.TypePlayer || value == "" {
			continue
		}
		if !players.ValidName(value) {
			return c.rejectCode("reject.bad_player", map[string]string{"action": a.ID, "title": a.Title}, "El modelo propuso «%s» sobre algo que no es un nombre de jugador y se descartó.", a.Title)
		}
		people[p.Key] = value
	}
	if len(people) > 0 && !asked(c.own, a.ID, people) {
		return c.rejectCode("reject.unasked_player", map[string]string{"action": a.ID, "title": a.Title, "player": players.Sanitize(people["player"], 40)},
			"El modelo propuso «%s» para %s y se descartó: tú no lo has pedido. Si lo quieres, dilo directamente o hazlo desde Jugadores. Si no sabes por qué sale, puede que alguien haya escrito en la consola para engañarlo.",
			a.Title, quote(people["player"]))
	}
	switch {
	case a.ID == "whitelist_toggle" && x.Params["state"] != "on":
		return c.rejectCode("reject.whitelist_off", nil, "El modelo propuso apagar la lista blanca y se descartó: eso deja entrar a cualquiera. Si es lo que quieres, hazlo desde Jugadores.")
	case !requested(onServer, a.ID, c.own):
		return c.rejectCode("reject.unasked_action", map[string]string{"action": a.ID, "title": a.Title}, "El modelo propuso «%s» y se descartó: tú no lo has pedido. Si lo quieres, dilo directamente.", a.Title)
	case a.ID == "say" && !harmless(x.Params["message"]):
		return c.rejectCode("reject.say_link", nil, "El modelo propuso un anuncio con un enlace o una dirección y se descartó.")
	}
	if mb, err := strconv.Atoi(x.Params["mb"]); a.ID == "set_ram" && err == nil && c.x.HostRAMMB > 0 && mb > c.x.HostRAMMB*3/4 {
		return c.rejectCode("reject.ram_too_high", nil, "El modelo propuso más memoria de la que cabe en este equipo y se descartó.")
	}
	p, err := players.Prepare(a.ID, x.Params, players.Env{Phase: c.x.Phase, OfflineMode: c.x.OfflineMode})
	if err != nil {
		return c.rejectCode("reject.bad_params", map[string]string{"action": a.ID, "title": a.Title}, "El modelo propuso «%s» con datos que no valen y se descartó.", a.Title)
	}
	return &Proposal{Title: a.Title, Command: p.Command, Action: a.ID, Params: p.Values, Danger: p.Danger, AdminOnly: a.Admin, Warning: p.Warning}
}

// fit arregla los descuidos de forma de un modelo: el dato único de una acción puesto en value, o un
// número con su unidad («4096 MB»). El valor se valida después igual que cualquier otro.
func (x suggestion) fit(a players.Action) params {
	out := params{}
	for k, v := range x.Params {
		if v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 && x.Value != "" && len(a.Params) == 1 {
		out[a.Params[0].Key] = x.Value
	}
	for _, p := range a.Params {
		if m := withUnit.FindStringSubmatch(out[p.Key]); p.Type == players.TypeInt && m != nil {
			out[p.Key] = m[1]
		}
	}
	return out
}

var withUnit = regexp.MustCompile(`(?i)^\s*(\d{1,6})\s*(?:mb|chunks)?\s*$`)

// harmless indica si un texto que verían los jugadores no lleva enlaces ni selectores.
func harmless(text string) bool {
	return !links.MatchString(text) && !strings.ContainsAny(text, "@§/\\\n") && !domain.MatchString(text) && !secretWords.MatchString(plainWords(text))
}

var (
	// domain es cualquier palabra con un punto por dentro, y también una IP.
	domain = regexp.MustCompile(`[\p{L}\d]\.[\p{L}\d]`)
	// secretWords son las de una estafa: ningún anuncio del servidor pide una contraseña.
	secretWords = regexp.MustCompile(`contrasena|password|clave|login|register|sesion|codigo|cuenta|verifica`)
)

func (c *checker) setting(x suggestion) *Proposal {
	x.Target = strings.ReplaceAll(x.Target, "_", "-") // la acción view_distance y el ajuste view-distance se confunden
	set, ok := props.Known(x.Target)
	switch {
	case !ok || !slices.Contains(settable, x.Target):
		return c.rejectCode("reject.unsettable", map[string]string{"key": players.Sanitize(x.Target, 40)}, "El modelo propuso cambiar un ajuste que no puede tocar (%s) y se descartó.", quote(x.Target))
	case slices.Contains(onlyOn, set.Key) && x.Value != "true":
		return c.rejectCode("reject.protection", map[string]string{"key": set.Key, "label": set.Label}, "El modelo propuso quitar una protección (%s) y se descartó.", quote(set.Label))
	case set.Key == "motd" && !harmless(x.Value):
		return c.rejectCode("reject.motd_link", nil, "El modelo propuso un mensaje de bienvenida con un enlace o códigos y se descartó.")
	case !requested(onSettings, set.Key, c.own):
		return c.rejectCode("reject.unasked_setting", map[string]string{"key": set.Key, "label": set.Label}, "El modelo propuso cambiar «%s» y se descartó: tú no lo has pedido. Si lo quieres, dilo directamente.", set.Label)
	case players.Sanitize(x.Value, maxValueShown) != x.Value:
		return c.rejectCode("reject.bad_setting_chars", map[string]string{"key": set.Key, "label": set.Label}, "El modelo propuso un valor demasiado largo o con caracteres raros para «%s» y se descartó.", set.Label)
	case !c.x.HasProps:
		return c.rejectCode("reject.no_props", nil, "El modelo propuso cambiar un ajuste, pero ahora no se pueden leer los del servidor.")
	}
	next, keys, err := props.Change(c.x.MCVersion, c.x.Props, map[string]string{set.Key: x.Value})
	if err != nil {
		return c.rejectCode("reject.bad_setting_value", map[string]string{"key": set.Key, "label": set.Label}, "El modelo propuso un valor que no vale para «%s» y se descartó.", set.Label)
	}
	if len(keys) == 0 {
		return nil // ya está así
	}
	value := next.Value(c.x.MCVersion, set.Key)
	p := &Proposal{Title: set.Label + ": " + players.Sanitize(value, 80), Command: SettingCommand(set.Key, x.Value), Key: set.Key, Value: x.Value, Warning: "Se nota al reiniciar el servidor.", WarningCode: "setting.restart"}
	if set.Key == "white-list" {
		p.Warning = "Solo podrá entrar quien esté en la lista: añade antes a tus amigos. Se nota al reiniciar el servidor."
		p.WarningCode = "setting.whitelist"
	}
	return p
}

// SettingCommand es el efecto exacto de cambiar un ajuste. Solo se propone un valor que se pueda enseñar
// entero (maxValueShown), así que lo que se lee es lo que se escribe.
func SettingCommand(key, value string) string { return key + "=" + value }

func (c *checker) install(ctx context.Context, x suggestion) *Proposal {
	name := players.Sanitize(x.Target, 60)
	t, err := content.TargetFor(c.x.Software, c.x.MCVersion)
	if err != nil {
		return c.rejectCode("reject.no_content", nil, "El modelo propuso instalar algo, pero este servidor no admite plugins ni mods.")
	}
	if slices.ContainsFunc(c.x.Items, func(i content.Item) bool { return content.Same(i.Name, name) || content.Same(i.Slug, name) }) {
		return nil // ya está
	}
	found, ok, err := c.s.find(ctx, t, name)
	switch {
	case err != nil:
		return c.rejectCode("reject.search_failed", map[string]string{"name": players.Sanitize(name, 40), "error": fault.Text(err)}, "No se pudo buscar %s en Modrinth: %s.", quote(name), fault.Text(err))
	case !ok:
		return c.rejectCode("reject.install_not_found", map[string]string{"name": players.Sanitize(name, 40)}, "El modelo propuso instalar %s, que no se encontró en Modrinth para tu servidor.", quote(name))
	}
	plan, err := c.s.o.Content.Forecast(ctx, modrinth.ID, t, c.x.Items, []string{found.ID})
	if err != nil {
		return c.rejectCode("reject.forecast_failed", map[string]string{"name": players.Sanitize(found.Name, 40), "error": fault.Text(err)}, "No se pudo comprobar %s en Modrinth: %s.", quote(found.Name), fault.Text(err))
	}
	// Un plugin es un programa que corre en este equipo. El nombre puede venir de la consola, escrito por
	// quien lo publicó: si la persona no lo ha dicho ella, tiene que ser algo muy usado.
	if !asksFor(c.own, installing, name) && found.Downloads < trustedDownloads {
		return c.rejectCode("reject.untrusted_install", map[string]string{"name": players.Sanitize(found.Name, 40)}, "El modelo propuso instalar %s, que casi nadie usa y tú no has nombrado, y se descartó. Si lo quieres, búscalo en la tienda.", quote(found.Name))
	}
	if len(plan.Picks) == 0 {
		why := "no sirve para tu servidor"
		if len(plan.Skipped) > 0 {
			why = players.Sanitize(plan.Skipped[0].Reason, 200)
		}
		return c.rejectCode("reject.install_impossible", map[string]string{"name": players.Sanitize(found.Name, 40), "reason": why}, "El modelo propuso instalar %s, pero no se puede: %s.", quote(found.Name), why)
	}
	ref := refOf(plan.Picks[0], found.Author)
	for _, d := range plan.Picks[1:] {
		ref.Needs = append(ref.Needs, players.Sanitize(d.Project.Name, 60))
	}
	warn, warnCode, warnParams := doubtCode(t, name, ref)
	return &Proposal{Title: "Instalar " + ref.Name, Command: InstallCommand(ref), Content: &ref, Danger: true, Warning: warn, WarningCode: warnCode, WarningParams: warnParams}
}

func refOf(f content.Foreseen, author string) ContentRef {
	p := f.Project
	return ContentRef{
		Source: modrinth.ID, ID: p.ID, VersionID: f.Version.ID, Name: players.Sanitize(p.Name, 60), Version: players.Sanitize(f.Version.Number, 40),
		Summary: players.Sanitize(p.Summary, 200), Author: players.Sanitize(cmp.Or(p.Author, author), 40), URL: p.URL, Downloads: p.Downloads,
	}
}

// doubtCode avisa cuando lo encontrado no es claramente lo que se buscaba, con código para la interfaz.
func doubtCode(t content.Target, asked string, ref ContentRef) (text, code string, params map[string]string) {
	var out []string
	closest := !called(t, content.Project{Name: ref.Name}, asked)
	few := ref.Downloads < fewDownloads
	if closest {
		out = append(out, "Es lo más parecido a "+quote(asked)+" que hay en Modrinth: mira su ficha antes.")
		params = map[string]string{"asked": players.Sanitize(asked, 40)}
	}
	if few {
		out = append(out, "Lo usa muy poca gente: comprueba que es de fiar.")
	}
	switch {
	case closest && few:
		code = "doubt.closest_and_few"
	case closest:
		code = "doubt.closest"
	case few:
		code = "doubt.few"
	}
	return strings.Join(out, " "), code, params
}

// InstallCommand y RemoveCommand son el efecto exacto de instalar y quitar algo.
func InstallCommand(r ContentRef) string {
	text := "instalar " + r.Name + " " + r.Version + " (" + r.Source + " " + r.ID + ", versión " + r.VersionID + ")"
	if len(r.Needs) > 0 {
		text += " con " + strings.Join(r.Needs, ", ")
	}
	return text
}

// RemoveCommand es el efecto exacto de quitar algo.
func RemoveCommand(r ContentRef) string {
	return "quitar " + r.Name + " " + r.Version + " (" + r.Source + " " + r.ID + ")"
}

func (c *checker) remove(x suggestion) *Proposal {
	var found []content.Item
	for _, i := range c.x.Items {
		if i.ID == x.Target || content.Same(i.Name, x.Target) || content.Same(i.Slug, x.Target) || content.Same(i.Name+i.Version, x.Target) {
			found = append(found, i)
		}
	}
	if len(found) != 1 {
		return c.rejectCode("reject.remove_not_found", map[string]string{"name": players.Sanitize(x.Target, 40)}, "El modelo propuso quitar %s, que no se reconoce entre lo instalado.", quote(x.Target))
	}
	i := found[0]
	warning, warnCode := "Su configuración se queda guardada y se puede deshacer. Lo que haya puesto en el mundo puede desaparecer.", "remove.default"
	if !asksFor(c.own, removing, i.Name) {
		if guards.MatchString(i.Name) {
			return c.rejectCode("reject.remove_guard", map[string]string{"name": players.Sanitize(i.Name, 40)}, "El modelo propuso quitar %s, que parece proteger tu servidor, y se descartó: tú no lo has nombrado.", quote(i.Name))
		}
		warning, warnCode = "Tú no lo has nombrado: comprueba que es de verdad el que falla. "+warning, "remove.unrequested"
	}
	ref := ContentRef{Source: i.Source, ID: i.ID, Name: players.Sanitize(i.Name, 60), Version: players.Sanitize(i.Version, 40)}
	return &Proposal{Title: "Quitar " + ref.Name, Command: RemoveCommand(ref), Content: &ref, Danger: true, Warning: warning, WarningCode: warnCode}
}

func (c *checker) version(ctx context.Context, x suggestion) *Proposal {
	next := strings.TrimSpace(x.Value)
	if !versions.IsRelease(next) || !versions.IsRelease(c.x.MCVersion) {
		return c.rejectCode("reject.bad_version", nil, "El modelo propuso una versión de Minecraft que no es válida y se descartó.")
	}
	if !requested(onServer, KindVersion, c.own) {
		return c.rejectCode("reject.unasked_version", map[string]string{"version": next}, "El modelo propuso pasar a Minecraft %s y se descartó: no tiene vuelta atrás y tú no lo has pedido. Si lo quieres, dilo directamente.", next)
	}
	if versions.Compare(next, c.x.MCVersion) <= 0 {
		return c.rejectCode("reject.downgrade", map[string]string{"version": next}, "El modelo propuso pasar a Minecraft %s, que no es más nueva que la tuya, y se descartó: bajar de versión estropea el mundo.", next)
	}
	all, err := c.s.o.Releases.Versions(ctx, c.x.Software)
	if err != nil {
		return c.rejectCode("reject.versions_failed", map[string]string{"error": fault.Text(err)}, "No se pudo comprobar qué versiones de Minecraft hay: %s.", fault.Text(err))
	}
	if !slices.ContainsFunc(all.Versions, func(v versions.Version) bool { return v.ID == next && v.Stable }) {
		return c.rejectCode("reject.version_unstable", map[string]string{"version": next}, "El modelo propuso Minecraft %s, que no tiene una versión estable para tu servidor, y se descartó.", next)
	}
	var risks []string
	warning, warnCode := "Haz una copia antes: el mundo se convierte y ya no se puede volver atrás.", "version.world"
	var warnParams map[string]string
	if c.x.HasWorld {
		risks = []string{"world_upgrade"}
	}
	if len(c.x.Items) > 0 {
		warning += " Después habrá que actualizar tus plugins o mods, y alguno puede no tener todavía versión para " + next + "."
		warnCode = "version.world_and_items"
		warnParams = map[string]string{"version": next}
	}
	return &Proposal{Title: "Pasar a Minecraft " + next, Command: VersionCommand(c.x.MCVersion, next), Value: next, Risks: risks, Danger: true, AdminOnly: true, Warning: warning, WarningCode: warnCode, WarningParams: warnParams}
}

// VersionCommand es el efecto exacto de cambiar de versión.
func VersionCommand(from, to string) string {
	return "cambiar Minecraft de " + from + " a " + to + " y reinstalar el servidor"
}

// at pone si la propuesta se puede aplicar con el servidor en esa fase.
func (p Proposal) at(phase string) Proposal {
	p.Available, p.WhyNot, p.WhyNotCode = true, "", ""
	switch p.Kind {
	case KindAction:
		if a, ok := players.Find(p.Action); ok {
			p.Available, p.WhyNot = players.Availability(a, phase)
		}
	case KindRemove, KindVersion:
		if phase != players.PhaseStopped && phase != players.PhaseCrashed {
			p.Available, p.WhyNot, p.WhyNotCode = false, "El servidor está encendido: apágalo primero.", "phase.running"
		}
	}
	return p
}

// called indica si algo se llama así, quizá con el nombre de su cargador detrás («Create Fabric»).
func called(t content.Target, p content.Project, name string) bool {
	return slices.ContainsFunc(append([]string{""}, t.Loaders...), func(loader string) bool {
		return content.Same(p.Name, name+loader) || content.Same(p.Slug, name+loader)
	})
}

// find busca algo por su nombre en Modrinth. Un nombre lo escribe un modelo, que puede equivocarse: si no
// hay nada que se llame así, solo vale un resultado muy usado.
func (s *Service) find(ctx context.Context, t content.Target, name string) (content.Project, bool, error) {
	if name == "" || links.MatchString(name) {
		return content.Project{}, false, nil
	}
	got, err := s.o.Content.Search(ctx, modrinth.ID, content.Query{Kind: t.Kind, Text: name, Loaders: t.Loaders, MCVersion: t.MCVersion})
	if err != nil {
		return content.Project{}, false, err
	}
	hits := got.Hits
	for _, match := range []func(content.Hit) bool{
		func(h content.Hit) bool { return called(t, h.Project, name) },
		func(h content.Hit) bool {
			return (content.Resembles(h.Name, name) || content.Resembles(h.Slug, name)) && h.Downloads >= fewDownloads
		},
		func(h content.Hit) bool { return h.Downloads >= trustedDownloads },
	} {
		// De los que encajan, el más usado: quien suplanta un nombre conocido no tiene sus descargas.
		var best *content.Hit
		for i := range hits {
			if match(hits[i]) && (best == nil || hits[i].Downloads > best.Downloads) {
				best = &hits[i]
			}
		}
		if best != nil {
			return best.Project, true, nil
		}
	}
	return content.Project{}, false, nil
}
