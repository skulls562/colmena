// Package assistant es el asistente de IA de los servidores de Minecraft: explica errores que ninguna
// regla explica, contesta preguntas sobre una instancia y ayuda a armar un servidor nuevo.
//
// El modelo no es de fiar, ni lo que lee ni lo que dice. La consola, los informes de fallo, los nombres
// de jugadores, plugins y mods los escribe gente de fuera: van al modelo tapados, recortados y entre
// marcas que dicen que son datos. Un modelo puede obedecerlos igualmente, así que la defensa no es
// pedirle que no lo haga: lo que contesta solo puede ser texto y propuestas de un catálogo cerrado, que
// aquí se validan de nuevo contra las fuentes de verdad. Nada se ejecuta desde este paquete: una
// propuesta es una tarjeta con su efecto exacto, y solo una persona puede aplicarla.
package assistant

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/netguard"
)

// Proveedores.
const (
	Ollama    = "ollama"
	OpenAI    = "openai"
	Anthropic = "anthropic"
)

const (
	defaultOllama = "http://127.0.0.1:11434"
	defaultOpenAI = "https://api.openai.com/v1"
	anthropicURL  = "https://api.anthropic.com"

	defaultMaxTokens = 4000
	defaultTimeoutS  = 300
	defaultDaily     = 500_000

	settingsKey = "assistant.settings"
	usageKey    = "assistant.usage"
)

// Settings es cómo se usa el asistente.
type Settings struct {
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider"`
	// URL es la dirección del servicio. La de Anthropic es fija.
	URL   string `json:"url"`
	Model string `json:"model"`
	// AllowLAN deja usar un servicio de este equipo o de la red local. Ollama en este mismo equipo no lo
	// necesita.
	AllowLAN bool `json:"allow_lan"`
	// MaxTokens es lo más que puede escribir el modelo en una respuesta.
	MaxTokens int `json:"max_tokens"`
	TimeoutS  int `json:"timeout_s"`
	// DailyTokens es lo más que se gasta en un día entre todos; 0 no pone tope.
	DailyTokens int `json:"daily_tokens"`
}

// Change es un cambio de ajustes. Lo que va en nil toma su valor normal, salvo Key: nil conserva la
// clave guardada y vacía la borra.
type Change struct {
	Enabled     bool    `json:"enabled"`
	Provider    string  `json:"provider"`
	URL         string  `json:"url"`
	Model       string  `json:"model"`
	AllowLAN    bool    `json:"allow_lan"`
	MaxTokens   *int    `json:"max_tokens"`
	TimeoutS    *int    `json:"timeout_s"`
	DailyTokens *int    `json:"daily_tokens"`
	Key         *string `json:"key"`
}

// SettingsView son los ajustes tal como se enseñan. La clave no está: solo si la hay.
type SettingsView struct {
	Settings
	KeySet bool `json:"key_set"`
	// Ready indica que se puede preguntar; si no, Missing dice por qué.
	Ready       bool   `json:"ready"`
	Missing     string `json:"missing,omitempty"`
	MissingCode string `json:"missing_code,omitempty"`
	UsedToday   Usage  `json:"used_today"`
}

// saved es lo que se guarda. Sealed es la clave cifrada.
type saved struct {
	Settings
	Sealed string `json:"sealed_key,omitempty"`
}

// Store guarda los ajustes. Es store.Store.
type Store interface {
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Sealer cifra secretos. Es auth.Service.
type Sealer interface {
	SealSecret(name, secret string) string
	OpenSecret(name, sealed string) (string, error)
}

func defaults() Settings {
	return Settings{Provider: Ollama, URL: defaultOllama, MaxTokens: defaultMaxTokens, TimeoutS: defaultTimeoutS, DailyTokens: defaultDaily}
}

var (
	modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}$`)
	keyPattern   = regexp.MustCompile(`^[\x21-\x7e]{8,400}$`)
)

// sealName ata la clave a su servicio: guardada para uno, no se abre para otro aunque alguien cambie
// la dirección en la base de datos.
func (s Settings) sealName() string { return "assistant|" + s.Provider + "|" + s.URL }

// local indica que una dirección es de este mismo equipo.
func local(u *url.URL) bool {
	addr, err := netip.ParseAddr(u.Hostname())
	return strings.EqualFold(u.Hostname(), "localhost") || err == nil && addr.Unmap().IsLoopback()
}

// homemade indica que un nombre es de la red de casa y no de Internet: una IP privada, un nombre sin
// puntos o de una zona local.
func homemade(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().IsPrivate()
	}
	if !strings.Contains(host, ".") {
		return true
	}
	for _, zone := range []string{".local", ".lan", ".home.arpa", ".internal"} {
		if strings.HasSuffix(host, zone) {
			return true
		}
	}
	return false
}

// destination decide a dónde se puede conectar con estos ajustes. Por defecto, solo a Internet y con
// HTTPS; a este equipo, solo Ollama; a la red local, solo si un administrador lo dijo.
func (s Settings) destination() (netguard.Policy, *url.URL, error) {
	bad := func(format string, args ...any) (netguard.Policy, *url.URL, error) {
		return netguard.Policy{}, nil, fault.Invalid("url", format, args...)
	}
	u, err := url.Parse(s.URL)
	if err != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return bad("la dirección no es válida; debe ser como %s", defaultOllama)
	}
	policy := netguard.Policy{HTTPSOnly: true}
	switch {
	case s.Provider == Ollama && local(u):
		policy = netguard.Policy{AllowPrivate: true}
	case s.Provider != Anthropic && s.AllowLAN:
		policy = netguard.Policy{AllowPrivate: true}
		if u.Scheme == "http" && !local(u) && !homemade(u) {
			return bad("fuera de tu red la dirección debe empezar por https://: si no, la clave y los datos viajan sin cifrar")
		}
	case local(u) || homemade(u):
		return bad("esa dirección es de este equipo o de tu red; si es lo que quieres, permite la red local")
	}
	if u, err = policy.CheckURL(s.URL); err != nil {
		return bad("%v", err)
	}
	return policy, u, nil
}

// clean valida unos ajustes nuevos.
func (c Change) clean() (Settings, error) {
	value := func(p *int, def int) int {
		if p == nil {
			return def
		}
		return *p
	}
	s := Settings{
		Enabled: c.Enabled, Provider: c.Provider, URL: strings.TrimRight(strings.TrimSpace(c.URL), "/"), Model: strings.TrimSpace(c.Model), AllowLAN: c.AllowLAN,
		MaxTokens: value(c.MaxTokens, defaultMaxTokens), TimeoutS: value(c.TimeoutS, defaultTimeoutS), DailyTokens: value(c.DailyTokens, defaultDaily),
	}
	switch s.Provider {
	case Ollama:
		s.URL = cmp.Or(s.URL, defaultOllama)
	case OpenAI:
		s.URL = cmp.Or(s.URL, defaultOpenAI)
	case Anthropic:
		if s.URL != "" && s.URL != anthropicURL {
			return s, fault.Invalid("url", "la dirección de Anthropic es fija; déjala vacía")
		}
		s.URL, s.AllowLAN = anthropicURL, false
	default:
		return s, fault.Invalid("provider", "elige ollama, openai o anthropic")
	}
	if _, _, err := s.destination(); err != nil {
		return s, err
	}
	switch {
	case s.Model != "" && !modelPattern.MatchString(s.Model):
		return s, fault.Invalid("model", "ese nombre de modelo no es válido")
	case s.Enabled && s.Model == "":
		return s, fault.Invalid("model", "di qué modelo se usa")
	case s.MaxTokens < 256 || s.MaxTokens > 32000:
		return s, fault.Invalid("max_tokens", "debe estar entre 256 y 32000")
	case s.TimeoutS < 10 || s.TimeoutS > 1800:
		return s, fault.Invalid("timeout_s", "debe estar entre 10 y 1800 segundos")
	case s.DailyTokens < 0 || s.DailyTokens > 1_000_000_000:
		return s, fault.Invalid("daily_tokens", "debe ser 0 (sin tope) o un número razonable")
	}
	return s, nil
}

// load lee los ajustes guardados; sin ninguno, los de fábrica, apagados.
func (s *Service) load(ctx context.Context) (saved, error) {
	text, err := s.o.Store.Setting(ctx, settingsKey)
	if err != nil {
		return saved{}, err
	}
	out := saved{Settings: defaults()}
	if text == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return saved{}, fmt.Errorf("leer los ajustes del asistente: %w", err)
	}
	return out, nil
}

// missing dice qué falta para poder preguntar; vacío si nada.
func (s saved) missing() string {
	why, _ := s.missingWithCode()
	return why
}

func (s saved) missingWithCode() (string, string) {
	switch {
	case !s.Enabled:
		return "El asistente está apagado; un administrador puede encenderlo en Ajustes.", "missing.disabled"
	case s.Model == "":
		return "Falta elegir el modelo en los ajustes del asistente.", "missing.model"
	case s.Provider == Anthropic && s.Sealed == "":
		return "Falta la clave de Anthropic en los ajustes del asistente.", "missing.anthropic_key"
	}
	return "", ""
}

func (s *Service) view(ctx context.Context, x saved) (SettingsView, error) {
	used, err := s.usedToday(ctx)
	why, code := x.missingWithCode()
	return SettingsView{Settings: x.Settings, KeySet: x.Sealed != "", Ready: why == "", Missing: why, MissingCode: code, UsedToday: used}, err
}

// Settings devuelve los ajustes, sin la clave.
func (s *Service) Settings(ctx context.Context) (SettingsView, error) {
	x, err := s.load(ctx)
	if err != nil {
		return SettingsView{}, err
	}
	return s.view(ctx, x)
}

// SetSettings valida y guarda los ajustes. La clave guardada solo vale para el servicio para el que se
// puso: si cambia el proveedor o la dirección y no viene otra, se borra. Así nadie se la puede llevar
// apuntando el asistente a un servidor suyo.
func (s *Service) SetSettings(ctx context.Context, c Change) (SettingsView, error) {
	next, err := c.clean()
	if err != nil {
		return SettingsView{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.load(ctx)
	if err != nil {
		return SettingsView{}, err
	}
	out := saved{Settings: next}
	switch {
	case c.Key == nil && old.Provider == next.Provider && old.URL == next.URL:
		out.Sealed = old.Sealed
	case c.Key != nil && strings.TrimSpace(*c.Key) != "":
		key := strings.TrimSpace(*c.Key)
		if !keyPattern.MatchString(key) {
			return SettingsView{}, fault.Invalid("key", "eso no parece una clave; cópiala entera, sin espacios")
		}
		out.Sealed = s.o.Sealer.SealSecret(next.sealName(), key)
	}
	data, err := json.Marshal(out)
	if err != nil {
		return SettingsView{}, err
	}
	if err := s.o.Store.SetSetting(ctx, settingsKey, string(data)); err != nil {
		return SettingsView{}, err
	}
	return s.view(ctx, out)
}

// ErrOff indica que el asistente no se puede usar; su mensaje dice qué falta.
type ErrOff struct{ Reason string }

func (e *ErrOff) Error() string { return e.Reason }

// ready devuelve los ajustes y el proveedor si se puede preguntar.
func (s *Service) ready(ctx context.Context) (Settings, Provider, error) {
	x, err := s.load(ctx)
	if err != nil {
		return Settings{}, nil, err
	}
	if why := x.missing(); why != "" {
		return Settings{}, nil, &ErrOff{why}
	}
	p, err := s.connect(x)
	return x.Settings, p, err
}

// connect prepara el proveedor de unos ajustes.
func (s *Service) connect(x saved) (Provider, error) {
	key := ""
	if x.Sealed != "" {
		var err error
		if key, err = s.o.Sealer.OpenSecret(x.sealName(), x.Sealed); err != nil {
			return nil, &ErrOff{"La clave guardada no se puede leer; vuelve a ponerla en los ajustes del asistente."}
		}
	}
	return s.o.Connect(x.Settings, key)
}

// Test prueba la conexión con el servicio guardado y devuelve los modelos que ofrece. No gasta tokens.
func (s *Service) Test(ctx context.Context) ([]string, error) {
	x, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.connect(x)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	list, err := p.Models(ctx)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fault.Unavailable("el servicio de IA no contestó a tiempo")
	}
	return list, err
}
