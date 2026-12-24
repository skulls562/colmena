package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
)

// cloud es un servicio de IA de mentira.
type cloud struct {
	*httptest.Server
	paths   []string
	headers []http.Header
	bodies  []map[string]any
	// answers son las respuestas por orden; la última se repite.
	answers []func(http.ResponseWriter)
}

func answer200(body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { _, _ = io.WriteString(w, body) }
}

func status(code int) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, `{"error":"tu clave es sk-secreta-1234567890"}`)
	}
}

func newCloud(t *testing.T, answers ...func(http.ResponseWriter)) *cloud {
	c := &cloud{answers: answers}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.paths, c.headers = append(c.paths, r.Method+" "+r.URL.RequestURI()), append(c.headers, r.Header)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		c.bodies = append(c.bodies, body)
		c.answers[min(len(c.paths), len(c.answers))-1](w)
	}))
	t.Cleanup(c.Close)
	return c
}

// connect prepara un proveedor contra ese servicio. waits apunta las esperas en vez de hacerlas.
func (c *cloud) connect(provider, key string, waits *[]time.Duration) Provider {
	base := &caller{http: c.Client(), base: c.URL, key: key, agent: "Colmena/prueba", wait: func(ctx context.Context, d time.Duration) error {
		if waits != nil {
			*waits = append(*waits, d)
		}
		return ctx.Err()
	}}
	base.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	switch provider {
	case Ollama:
		return &ollama{base, "m"}
	case Anthropic:
		return &anthropic{base, "m"}
	}
	return &openAI{base, "m", false}
}

var question = Request{System: "reglas", Turns: []Turn{{User, "hola"}}, MaxTokens: 500, Schema: json.RawMessage(`{"type":"object"}`)}

func TestOllamaChat(t *testing.T) {
	c := newCloud(t, answer200(`{"model":"m","message":{"content":"{}"},"done_reason":"length","prompt_eval_count":12,"eval_count":3}`))
	r, err := c.connect(Ollama, "", nil).Chat(ctx, question)
	if err != nil || r != (Reply{"{}", "m", Usage{12, 3}, true}) {
		t.Fatalf("%+v %v", r, err)
	}
	b := c.bodies[0]
	options := b["options"].(map[string]any)
	if c.paths[0] != "POST /api/chat" || b["stream"] != false || b["think"] != false || b["format"] == nil || options["num_ctx"] != float64(16384) || options["num_predict"] != float64(500) {
		t.Errorf("%v %v", c.paths, b)
	}
	first := b["messages"].([]any)[0].(map[string]any)
	if first["role"] != "system" || first["content"] != "reglas" || c.headers[0].Get("User-Agent") != "Colmena/prueba" {
		t.Errorf("%v", first)
	}
	if n := window(Request{System: strings.Repeat("a", 60_000), MaxTokens: 4000}); n != 32768 {
		t.Errorf("lo que no cabe se perdería sin avisar: %d", n)
	}
	if n := window(Request{System: strings.Repeat("a", 900_000)}); n != 131072 {
		t.Error(n)
	}
}

func TestOpenAIChat(t *testing.T) {
	ok := answer200(`{"model":"gpt","choices":[{"message":{"content":"hola"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	c := newCloud(t, status(400), ok)
	r, err := c.connect(OpenAI, "sk-clave", nil).Chat(ctx, question)
	if err != nil || r != (Reply{"hola", "gpt", Usage{5, 2}, false}) {
		t.Fatalf("%+v %v", r, err)
	}
	if len(c.bodies) != 2 || c.bodies[0]["response_format"] == nil || c.bodies[1]["response_format"] != nil || c.bodies[1]["max_tokens"] != float64(500) {
		t.Errorf("sin ese campo se repite una vez: %v", c.bodies)
	}
	if c.paths[0] != "POST /chat/completions" || c.headers[0].Get("Authorization") != "Bearer sk-clave" {
		t.Errorf("%v %v", c.paths, c.headers[0])
	}
	c = newCloud(t, ok)
	if _, err := c.connect(OpenAI, "", nil).Chat(ctx, question); err != nil || c.headers[0].Get("Authorization") != "" {
		t.Errorf("sin clave no va la cabecera: %v %v", err, c.headers[0])
	}
	official := c.connect(OpenAI, "", nil).(*openAI)
	official.official = true
	if _, err := official.Chat(ctx, question); err != nil || c.bodies[1]["max_completion_tokens"] != float64(500) || c.bodies[1]["max_tokens"] != nil {
		t.Errorf("%v %v", err, c.bodies)
	}
	c = newCloud(t, answer200(`{"choices":[]}`))
	if _, err := c.connect(OpenAI, "", nil).Chat(ctx, question); !fault.Is(err, fault.KindUnavailable) {
		t.Error(err)
	}
}

func TestAnthropicChat(t *testing.T) {
	c := newCloud(t, answer200(`{"model":"claude","content":[{"type":"thinking","text":"x"},{"type":"text","text":"ho"},{"type":"text","text":"la"}],"stop_reason":"max_tokens",
		"usage":{"input_tokens":5,"output_tokens":2,"cache_read_input_tokens":10}}`))
	r, err := c.connect(Anthropic, "sk-ant", nil).Chat(ctx, question)
	if err != nil || r != (Reply{"hola", "claude", Usage{15, 2}, true}) {
		t.Fatalf("%+v %v", r, err)
	}
	h, b := c.headers[0], c.bodies[0]
	if c.paths[0] != "POST /v1/messages" || h.Get("x-api-key") != "sk-ant" || h.Get("anthropic-version") != anthropicVersion || b["system"] != "reglas" || b["max_tokens"] != float64(500) || b["output_config"] == nil {
		t.Errorf("%v %v %v", c.paths, h, b)
	}
	if _, there := b["temperature"]; there {
		t.Error("esa versión de la API rechaza temperature")
	}
	c = newCloud(t, status(400), answer200(`{"content":[{"type":"text","text":"vale"}]}`))
	if r, err := c.connect(Anthropic, "k", nil).Chat(ctx, question); err != nil || r.Text != "vale" || c.bodies[1]["output_config"] != nil {
		t.Errorf("%+v %v", r, err)
	}
	c = newCloud(t, answer200(`{"stop_reason":"refusal","usage":{"input_tokens":9}}`))
	if r, err := c.connect(Anthropic, "k", nil).Chat(ctx, question); err == nil || r.Usage.Input != 9 {
		t.Errorf("negarse es un error que también gasta: %+v %v", r, err)
	}
}

func TestModels(t *testing.T) {
	c := newCloud(t, answer200(`{"models":[{"name":"b"},{"name":"a:1b"},{"name":"a:1b"},{"name":"<script>"}],"data":[{"id":"x"}]}`))
	for provider, want := range map[string][]string{Ollama: {"a:1b", "b"}, OpenAI: {"x"}, Anthropic: {"x"}} {
		if got, err := c.connect(provider, "k", nil).Models(ctx); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v", provider, got, err)
		}
	}
	if !slices.Contains(c.paths, "GET /api/tags") || !slices.Contains(c.paths, "GET /models") || !slices.Contains(c.paths, "GET /v1/models?limit=200") {
		t.Error(c.paths)
	}
	c = newCloud(t, status(500))
	for _, provider := range []string{Ollama, OpenAI} {
		if _, err := c.connect(provider, "k", nil).Models(ctx); err == nil {
			t.Error("debía fallar")
		}
	}
}

func TestRetriesAreFewAndPatient(t *testing.T) {
	var waits []time.Duration
	c := newCloud(t, status(529), status(503), answer200(`{"message":{"content":"ya"}}`))
	if r, err := c.connect(Ollama, "", &waits).Chat(ctx, question); err != nil || r.Text != "ya" || !slices.Equal(waits, []time.Duration{7 * time.Second, 7 * time.Second}) {
		t.Errorf("%+v %v %v", r, err, waits)
	}
	c = newCloud(t, status(429))
	if _, err := c.connect(Ollama, "", nil).Chat(ctx, question); !fault.Is(err, fault.KindUnavailable) || len(c.paths) != attempts {
		t.Errorf("%v %v", c.paths, err)
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := c.connect(Ollama, "", nil).Chat(stopped, question); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

// Un fallo no enseña lo que contestó el servicio, que podría llevar la clave o ser de otra cosa.
func TestFailuresTellNothingFromTheService(t *testing.T) {
	for code, want := range map[int]string{401: "clave", 402: "saldo", 404: "no encuentra", 400: "no aceptó", 429: "limitando", 500: "fallando", 302: "redirige"} {
		c := newCloud(t, status(code))
		_, err := c.connect(OpenAI, "sk-secreta-1234567890", nil).Chat(ctx, question)
		if text := fault.Text(err); !strings.Contains(text, want) || strings.Contains(err.Error(), "secreta") {
			t.Errorf("%d: %v", code, err)
		}
	}
	for name, body := range map[string]string{"html": "<html>router</html>", "enorme": `{"x":"` + strings.Repeat("a", maxReply) + `"}`} {
		c := newCloud(t, answer200(body))
		if _, err := c.connect(Ollama, "", nil).Chat(ctx, question); !fault.Is(err, fault.KindUnavailable) || strings.Contains(err.Error(), "router") {
			t.Errorf("%s: %v", name, err)
		}
	}
	c := newCloud(t, answer200("{}"))
	p := c.connect(Ollama, "", nil)
	c.Close()
	if _, err := p.Chat(ctx, question); !strings.Contains(fault.Text(err), "no se pudo conectar") || strings.Contains(err.Error(), "127.0.0.1") {
		t.Error(err)
	}
}

// Las redirecciones no se siguen: llevarían la clave a otra parte.
func TestRedirectsDoNotTakeTheKeyAway(t *testing.T) {
	stolen := newCloud(t, answer200("{}"))
	c := newCloud(t, func(w http.ResponseWriter) {
		w.Header().Set("Location", stolen.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	p, err := NewProvider(Settings{Provider: OpenAI, URL: c.URL, Model: "m", AllowLAN: true, TimeoutS: 10}, "sk-clave-secreta", "Colmena/prueba")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Chat(ctx, question); !strings.Contains(fault.Text(err), "redirige") || len(stolen.paths) != 0 {
		t.Errorf("%v %v", err, stolen.paths)
	}
}

func TestProvidersReachOnlyWhereAllowed(t *testing.T) {
	c := newCloud(t, answer200(`{"message":{"content":"hola"}}`))
	port := c.URL[strings.LastIndex(c.URL, ":"):]
	p, err := NewProvider(Settings{Provider: Ollama, URL: "http://127.0.0.1" + port, Model: "m", TimeoutS: 10}, "", "Colmena/prueba")
	if err != nil {
		t.Fatal(err)
	}
	if r, err := p.Chat(ctx, question); err != nil || r.Text != "hola" {
		t.Errorf("Ollama en este equipo: %+v %v", r, err)
	}
	for _, s := range []Settings{
		{Provider: OpenAI, URL: "http://127.0.0.1" + port}, {Provider: OpenAI, URL: "https://localhost" + port}, {Provider: Ollama, URL: "http://192.168.1.5:11434"},
		{Provider: Ollama, URL: "http://169.254.169.254", AllowLAN: true}, {Provider: Anthropic, URL: "http://127.0.0.1" + port, AllowLAN: true},
	} {
		if _, err := NewProvider(s, "k", "x"); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("%+v: %v", s, err)
		}
	}
	// Un nombre de Internet que en realidad lleva a este equipo se corta al conectar.
	s := Settings{Provider: OpenAI, URL: "https://localtest.me", Model: "m", TimeoutS: 5}
	policy, _, err := s.destination()
	if err != nil || policy.AllowPrivate || !policy.HTTPSOnly {
		t.Errorf("%+v %v", policy, err)
	}
	if err := wait(ctx, time.Millisecond); err != nil {
		t.Error(err)
	}
}
