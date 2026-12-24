package assistant

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
)

func ptr[T any](v T) *T { return &v }

func field(err error) string {
	if e, ok := fault.As(err); ok {
		return e.Field
	}
	return ""
}

func TestSettingsStartOff(t *testing.T) {
	r := setup(t)
	delete(r.mem.data, settingsKey)
	v, err := r.Settings(ctx)
	if err != nil || v.Enabled || v.Ready || v.KeySet || v.Provider != Ollama || v.URL != defaultOllama || v.MaxTokens != defaultMaxTokens || v.Missing == "" {
		t.Errorf("%+v %v", v, err)
	}
	var off *ErrOff
	if _, err := r.Ask(ctx, Question{User: "a", Instance: "i1", Text: "hola"}); !errors.As(err, &off) || off.Error() == "" {
		t.Error(err)
	}
	if len(r.brain.got) != 0 {
		t.Error("apagado no se pregunta a nadie")
	}
	r.mem.data[settingsKey] = "{roto"
	if _, err := r.Settings(ctx); err == nil {
		t.Error("unos ajustes dañados no se confunden con ninguno")
	}
}

func TestSettingsAreChecked(t *testing.T) {
	r := setup(t)
	for name, c := range map[string]struct {
		change Change
		field  string
	}{
		"proveedor":            {Change{Provider: "otro"}, "provider"},
		"sin modelo":           {Change{Enabled: true, Provider: Ollama}, "model"},
		"modelo raro":          {Change{Provider: Ollama, Model: "a b\n"}, "model"},
		"tokens":               {Change{Provider: Ollama, MaxTokens: ptr(1)}, "max_tokens"},
		"tiempo":               {Change{Provider: Ollama, TimeoutS: ptr(9999)}, "timeout_s"},
		"al día":               {Change{Provider: Ollama, DailyTokens: ptr(-1)}, "daily_tokens"},
		"clave":                {Change{Provider: OpenAI, Key: ptr("con espacios dentro")}, "key"},
		"archivo":              {Change{Provider: Ollama, URL: "file:///etc/passwd"}, "url"},
		"usuario en la url":    {Change{Provider: OpenAI, URL: "https://a:b@api.example/v1"}, "url"},
		"consulta":             {Change{Provider: OpenAI, URL: "https://api.example/v1?x=1"}, "url"},
		"este equipo":          {Change{Provider: OpenAI, URL: "http://127.0.0.1:8420"}, "url"},
		"este equipo ipv6":     {Change{Provider: OpenAI, URL: "http://[::1]:8420"}, "url"},
		"este equipo mapeado":  {Change{Provider: OpenAI, URL: "http://[::ffff:127.0.0.1]:80"}, "url"},
		"red local":            {Change{Provider: Ollama, URL: "http://192.168.1.20:11434"}, "url"},
		"nombre de casa":       {Change{Provider: Ollama, URL: "http://servidor:11434"}, "url"},
		"metadatos":            {Change{Provider: OpenAI, URL: "http://169.254.169.254/latest", AllowLAN: true}, "url"},
		"sin cifrar afuera":    {Change{Provider: OpenAI, URL: "http://api.example/v1", AllowLAN: true}, "url"},
		"sin cifrar por ip":    {Change{Provider: OpenAI, URL: "http://8.8.8.8/v1", AllowLAN: true}, "url"},
		"anthropic en otra":    {Change{Provider: Anthropic, URL: "https://evil.example"}, "url"},
		"ollama de internet":   {Change{Provider: Ollama, URL: "http://ollama.example.com"}, "url"},
		"gopher":               {Change{Provider: OpenAI, URL: "gopher://x"}, "url"},
		"sin anfitrión":        {Change{Provider: OpenAI, URL: "https://"}, "url"},
		"decimal de localhost": {Change{Provider: OpenAI, URL: "http://2130706433/"}, "url"},
	} {
		if _, err := r.SetSettings(ctx, c.change); field(err) != c.field {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, c := range []Change{
		{Provider: Ollama, URL: "http://localhost:11434/"}, {Provider: Ollama, URL: "http://192.168.1.20:11434", AllowLAN: true}, {Provider: Ollama, URL: "http://servidor:11434", AllowLAN: true},
		{Provider: OpenAI}, {Provider: OpenAI, URL: "http://127.0.0.1:1234/v1", AllowLAN: true}, {Provider: OpenAI, URL: "http://pc.lan:1234/v1", AllowLAN: true},
		{Provider: OpenAI, URL: "https://openrouter.ai/api/v1", AllowLAN: true}, {Provider: Anthropic, Model: "claude-opus-5-6", DailyTokens: ptr(0)},
	} {
		if v, err := r.SetSettings(ctx, c); err != nil || strings.HasSuffix(v.URL, "/") {
			t.Errorf("%+v: %+v %v", c, v, err)
		}
	}
}

// La clave solo vale para el servicio para el que se puso: cambiar la dirección no se la lleva.
func TestKeyStaysWithItsService(t *testing.T) {
	r := setup(t)
	const key = "sk-clave-muy-secreta"
	good := Change{Enabled: true, Provider: OpenAI, URL: "https://api.example/v1", Model: "m", Key: ptr(" " + key + " ")}
	v, err := r.SetSettings(ctx, good)
	if err != nil || !v.KeySet || !v.Ready {
		t.Fatalf("%+v %v", v, err)
	}
	if data, _ := json.Marshal(v); strings.Contains(strings.ToLower(string(data)), "secreta") {
		t.Errorf("la clave no se devuelve: %s", data)
	}
	if strings.Contains(r.mem.data[settingsKey], key) {
		t.Error("la clave no se guarda en claro")
	}
	r.brain.say(proposals("hola"))
	r.ask("hola")
	if used, usedKey := r.lastConnect(); usedKey != key || used.URL != "https://api.example/v1" {
		t.Errorf("%q %+v", usedKey, used)
	}
	good.Key = nil
	good.Model = "otro"
	if v, err := r.SetSettings(ctx, good); err != nil || !v.KeySet {
		t.Errorf("cambiar el modelo conserva la clave: %+v %v", v, err)
	}
	// Alguien con la base de datos en la mano cambia la dirección: la clave ya no se abre.
	saved := r.mem.data[settingsKey]
	r.mem.data[settingsKey] = strings.Replace(saved, "api.example", "evil.example", 1)
	var off *ErrOff
	if _, err := r.Ask(ctx, Question{User: "a", Instance: "i1", Text: "hola"}); !errors.As(err, &off) {
		t.Error(err)
	}
	if _, err := r.Test(ctx); !errors.As(err, &off) {
		t.Error(err)
	}
	r.mem.data[settingsKey] = saved
	good.URL = "https://evil.example/v1"
	if v, err := r.SetSettings(ctx, good); err != nil || v.KeySet {
		t.Errorf("al cambiar de dirección la clave se borra: %+v %v", v, err)
	}
	if v, err := r.SetSettings(ctx, Change{Enabled: true, Provider: Anthropic, Model: "m"}); err != nil || v.Ready || !strings.Contains(v.Missing, "clave") {
		t.Errorf("%+v %v", v, err)
	}
	if v, err := r.SetSettings(ctx, Change{Provider: Anthropic, Model: "m", Key: ptr("")}); err != nil || v.KeySet {
		t.Errorf("%+v %v", v, err)
	}
}

func TestConnectionTest(t *testing.T) {
	r := setup(t)
	r.brain.models = []string{"a"}
	if list, err := r.Test(ctx); err != nil || len(list) != 1 {
		t.Errorf("%v %v", list, err)
	}
	r.mem.fail = errors.New("disco")
	if _, err := r.Test(ctx); err == nil {
		t.Error("debía fallar")
	}
	if _, err := r.SetSettings(ctx, Change{Provider: Ollama}); err == nil {
		t.Error("debía fallar")
	}
}
