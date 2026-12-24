package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/netguard"
)

const (
	testTimeout = 20 * time.Second
	// maxReply es lo más que se lee de un servicio.
	maxReply  = 4 << 20
	attempts  = 3
	maxWait   = 10 * time.Second
	maxModels = 200

	// anthropicVersion es la versión de la API que se usa.
	anthropicVersion = "2026-10-21"
)

// Quién habla en una conversación.
const (
	User      = "user"
	Assistant = "assistant"
)

// Turn es una intervención.
type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Request es lo que se le pregunta a un modelo.
type Request struct {
	System    string
	Turns     []Turn
	MaxTokens int
	// Schema es el JSON que se quiere de vuelta. Quien no sepa obligar al modelo lo ignora: la respuesta
	// se comprueba siempre.
	Schema json.RawMessage
}

// Reply es lo que contestó.
type Reply struct {
	Text  string
	Model string
	Usage Usage
	// Cut indica que se quedó sin tokens a mitad.
	Cut bool
}

// Usage son los tokens gastados.
type Usage struct {
	Input  int `json:"input_tokens"`
	Output int `json:"output_tokens"`
}

func (u Usage) plus(o Usage) Usage { return Usage{u.Input + o.Input, u.Output + o.Output} }

// Provider es un servicio de modelos.
type Provider interface {
	Chat(ctx context.Context, r Request) (Reply, error)
	Models(ctx context.Context) ([]string, error)
}

// NewProvider prepara el servicio de unos ajustes, con su destino vigilado.
func NewProvider(s Settings, key, agent string) (Provider, error) {
	policy, u, err := s.destination()
	if err != nil {
		return nil, err
	}
	c := &caller{base: u.String(), key: key, agent: agent, wait: wait, http: client(policy, time.Duration(s.TimeoutS)*time.Second)}
	switch s.Provider {
	case Ollama:
		return &ollama{c, s.Model}, nil
	case Anthropic:
		return &anthropic{c, s.Model}, nil
	}
	return &openAI{c, s.Model, u.Hostname() == "api.openai.com"}, nil
}

// client es el de netguard con dos cambios: espera lo que haga falta a que el modelo piense y no
// sigue redirecciones, que llevarían la clave y los datos a otra parte.
func client(p netguard.Policy, timeout time.Duration) *http.Client {
	c := p.Client(timeout)
	if t, ok := c.Transport.(*http.Transport); ok {
		t.ResponseHeaderTimeout = timeout
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c
}

// caller hace las peticiones de todos los proveedores.
type caller struct {
	http  *http.Client
	base  string
	key   string
	agent string
	wait  func(ctx context.Context, d time.Duration) error
}

func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// statusError es una respuesta que no es 200. Nunca lleva lo que contestó el servicio: podría repetir la
// clave, o ser de algo que no es un servicio de IA.
type statusError struct{ code int }

func (e *statusError) Error() string { return "el servicio de IA contestó " + strconv.Itoa(e.code) }

// again indica si vale la pena repetir.
func (e *statusError) again() bool {
	return slices.Contains([]int{http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout, 529}, e.code)
}

// call pide algo y lee su JSON. Repite pocas veces, y solo si el servicio dijo que estaba ocupado.
func (c *caller) call(ctx context.Context, method, path string, header http.Header, body, into any) error {
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return err
		}
	}
	for n := 1; ; n++ {
		after, err := c.once(ctx, method, path, header, data, into)
		var status *statusError
		if err == nil || !errors.As(err, &status) || !status.again() || n == attempts {
			return explain(ctx, err)
		}
		if err := c.wait(ctx, min(max(after, time.Duration(n)*time.Second), maxWait)); err != nil {
			return explain(ctx, err)
		}
	}
}

func (c *caller) once(ctx context.Context, method, path string, header http.Header, data []byte, into any) (after time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", c.agent)
	req.Header.Set("Accept", "application/json")
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After")) // si no es un número, 0
		return time.Duration(min(max(seconds, 0), 3600)) * time.Second, &statusError{resp.StatusCode}
	}
	reply, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	switch {
	case err != nil:
		return 0, err
	case len(reply) > maxReply:
		return 0, fault.Unavailable("la respuesta del servicio de IA es demasiado grande")
	case json.Unmarshal(reply, into) != nil:
		return 0, fault.Unavailable("esa dirección no contesta como un servicio de IA; revisa el proveedor y la dirección")
	}
	return 0, nil
}

// explain cuenta un fallo de red o del servicio sin enseñar direcciones ni respuestas.
func explain(ctx context.Context, err error) error {
	var status *statusError
	var timeout interface{ Timeout() bool }
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout():
		return fault.Unavailable("el modelo tardó demasiado; prueba con uno más pequeño o sube el tiempo máximo en los ajustes")
	case errors.Is(err, netguard.ErrBlocked):
		return fault.Unavailable("esa dirección lleva a este equipo o a tu red; permite la red local en los ajustes si es lo que quieres")
	case errors.As(err, &status):
		return fmt.Errorf("%w (%w)", fault.Unavailable("%s", reasonFor(status.code)), status)
	}
	if _, known := fault.As(err); known {
		return err
	}
	return fault.Unavailable("no se pudo conectar con el servicio de IA; comprueba que está encendido y que la dirección es correcta")
}

func reasonFor(code int) string {
	switch {
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return "el servicio de IA rechazó la clave; revísala en los ajustes"
	case code == http.StatusNotFound:
		return "el servicio de IA no encuentra ese modelo o esa dirección"
	case code == http.StatusPaymentRequired:
		return "la cuenta del servicio de IA no tiene saldo"
	case code == http.StatusTooManyRequests:
		return "el servicio de IA está limitando las peticiones; espera un poco"
	case code >= 300 && code < 400:
		return "esa dirección redirige a otra; escribe la definitiva"
	case code >= 500:
		return "el servicio de IA está fallando ahora mismo; prueba más tarde"
	}
	return "el servicio de IA no aceptó la petición; revisa el modelo y el límite de tokens"
}

// refused indica que el servicio no entendió la petición, quizá por un campo que no conoce.
func refused(err error) bool {
	var status *statusError
	return errors.As(err, &status) && (status.code == http.StatusBadRequest || status.code == http.StatusUnprocessableEntity)
}

func names(list []string) []string {
	out := []string{}
	for _, x := range list {
		if modelPattern.MatchString(x) && !slices.Contains(out, x) && len(out) < maxModels {
			out = append(out, x)
		}
	}
	slices.Sort(out)
	return out
}

// ---- Ollama ----

type ollama struct {
	*caller
	model string
}

// window es cuánto contexto se pide. Ollama recorta por el principio, sin avisar, lo que no cabe: se
// perderían justo las instrucciones. Va por escalones porque cambiarla obliga a cargar otra vez el modelo.
func window(r Request) int {
	letters := len(r.System)
	for _, t := range r.Turns {
		letters += len(t.Content)
	}
	need := letters/3 + r.MaxTokens
	for _, size := range []int{16384, 32768, 65536} {
		if need <= size {
			return size
		}
	}
	return 131072
}

func (o *ollama) Chat(ctx context.Context, r Request) (Reply, error) {
	type options struct {
		Context     int     `json:"num_ctx"`
		Predict     int     `json:"num_predict"`
		Temperature float64 `json:"temperature"`
	}
	var out struct {
		Model   string `json:"model"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Reason string `json:"done_reason"`
		Input  int    `json:"prompt_eval_count"`
		Output int    `json:"eval_count"`
	}
	err := o.call(ctx, http.MethodPost, "/api/chat", nil, struct {
		Model   string          `json:"model"`
		Turns   []Turn          `json:"messages"`
		Stream  bool            `json:"stream"`
		Think   bool            `json:"think"`
		Format  json.RawMessage `json:"format,omitempty"`
		Options options         `json:"options"`
	}{o.model, append([]Turn{{"system", r.System}}, r.Turns...), false, false, r.Schema, options{window(r), r.MaxTokens, 0.2}}, &out)
	if err != nil {
		return Reply{}, err
	}
	return Reply{out.Message.Content, out.Model, Usage{out.Input, out.Output}, out.Reason == "length"}, nil
}

func (o *ollama) Models(ctx context.Context) ([]string, error) {
	var out struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := o.call(ctx, http.MethodGet, "/api/tags", nil, nil, &out); err != nil {
		return nil, err
	}
	var list []string
	for _, m := range out.Models {
		list = append(list, m.Name)
	}
	return names(list), nil
}

// ---- compatibles con OpenAI ----

type openAI struct {
	*caller
	model string
	// official es el servicio de OpenAI, que cambió el nombre de un campo.
	official bool
}

func (o *openAI) header() http.Header {
	if o.key == "" {
		return nil
	}
	return http.Header{"Authorization": {"Bearer " + o.key}}
}

func (o *openAI) Chat(ctx context.Context, r Request) (Reply, error) {
	body := map[string]any{"model": o.model, "messages": append([]Turn{{"system", r.System}}, r.Turns...), "stream": false}
	if o.official {
		body["max_completion_tokens"] = r.MaxTokens
	} else {
		body["max_tokens"] = r.MaxTokens
	}
	if r.Schema != nil {
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "respuesta", "strict": true, "schema": r.Schema}}
	}
	type answer struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Reason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			Input  int `json:"prompt_tokens"`
			Output int `json:"completion_tokens"`
		} `json:"usage"`
	}
	var out answer
	err := o.call(ctx, http.MethodPost, "/chat/completions", o.header(), body, &out)
	if r.Schema != nil && refused(err) { // muchos servicios compatibles no conocen ese campo
		delete(body, "response_format")
		out = answer{}
		err = o.call(ctx, http.MethodPost, "/chat/completions", o.header(), body, &out)
	}
	if err != nil {
		return Reply{}, err
	}
	if len(out.Choices) == 0 {
		return Reply{}, fault.Unavailable("el modelo no contestó nada")
	}
	first := out.Choices[0]
	return Reply{first.Message.Content, out.Model, Usage{out.Usage.Input, out.Usage.Output}, first.Reason == "length"}, nil
}

func (o *openAI) Models(ctx context.Context) ([]string, error) {
	return listed(ctx, o.caller, "/models", o.header())
}

// listed lee una lista de modelos con la forma de OpenAI, que también usa Anthropic.
func listed(ctx context.Context, c *caller, path string, header http.Header) ([]string, error) {
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, path, header, nil, &out); err != nil {
		return nil, err
	}
	var list []string
	for _, m := range out.Data {
		list = append(list, m.ID)
	}
	return names(list), nil
}

// ---- Anthropic ----

type anthropic struct {
	*caller
	model string
}

func (a *anthropic) header() http.Header {
	return http.Header{"X-Api-Key": {a.key}, "Anthropic-Version": {anthropicVersion}}
}

func (a *anthropic) Chat(ctx context.Context, r Request) (Reply, error) {
	body := map[string]any{"model": a.model, "max_tokens": r.MaxTokens, "system": r.System, "messages": r.Turns}
	if r.Schema != nil {
		// Con poco esfuerzo basta: son respuestas cortas, y pensar también gasta del límite de tokens.
		body["output_config"] = map[string]any{"effort": "low", "format": map[string]any{"type": "json_schema", "schema": r.Schema}}
	}
	type answer struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Reason string `json:"stop_reason"`
		Usage  struct {
			Input   int `json:"input_tokens"`
			Output  int `json:"output_tokens"`
			Written int `json:"cache_creation_input_tokens"`
			Read    int `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	var out answer
	err := a.call(ctx, http.MethodPost, "/v1/messages", a.header(), body, &out)
	if r.Schema != nil && refused(err) { // los modelos más antiguos no conocen output_config
		delete(body, "output_config")
		out = answer{}
		err = a.call(ctx, http.MethodPost, "/v1/messages", a.header(), body, &out)
	}
	if err != nil {
		return Reply{}, err
	}
	reply := Reply{Model: out.Model, Usage: Usage{out.Usage.Input + out.Usage.Written + out.Usage.Read, out.Usage.Output}, Cut: out.Reason == "max_tokens"}
	if out.Reason == "refusal" {
		return reply, fault.Unavailable("el modelo se negó a contestar a esto; pregúntalo de otra forma")
	}
	var text strings.Builder
	for _, c := range out.Content {
		if c.Type == "text" {
			text.WriteString(c.Text)
		}
	}
	reply.Text = text.String()
	return reply, nil
}

func (a *anthropic) Models(ctx context.Context) ([]string, error) {
	return listed(ctx, a.caller, "/v1/models?limit=200", a.header())
}
