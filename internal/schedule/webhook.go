package schedule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/netguard"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

const (
	maxWebhooks   = 50
	maxURL        = 2000
	notifyTimeout = 15 * time.Second
	// sealedSetting queda guardado cuando ya no hay direcciones en claro, ni restos en el archivo.
	sealedSetting = "webhooks.sealed"
)

// Sealer cifra secretos. Es auth.Service.
type Sealer interface {
	SealSecret(name, secret string) string
	OpenSecret(name, sealed string) (string, error)
}

// Webhook es un destino de avisos. La dirección suele llevar una clave dentro, así que nunca
// se devuelve: solo su servidor.
type Webhook struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Host         string    `json:"host"`
	AllowPrivate bool      `json:"allow_private"`
	CreatedAt    time.Time `json:"created_at"`
}

type storedWebhook struct {
	Webhook
	// Owner es la cuenta que lo creó: nadie más lo ve ni lo usa.
	Owner string `json:"owner"`
	// Sealed es la dirección cifrada.
	Sealed string `json:"sealed,omitempty"`
	// URL es la dirección en claro de lo que guardó una versión anterior, hasta que Load la cifre.
	URL string `json:"url,omitempty"`
}

func sealName(id string) string { return "webhook:" + id }

func (w storedWebhook) address(s Sealer) (string, error) {
	if w.Sealed == "" {
		return w.URL, nil
	}
	return s.OpenSecret(sealName(w.ID), w.Sealed)
}

// WebhookInput son los datos de un aviso nuevo.
type WebhookInput struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// AllowPrivate permite un servidor de este equipo o de la red local.
	AllowPrivate bool `json:"allow_private"`
}

func (e *Engine) webhooks(ctx context.Context) ([]storedWebhook, error) {
	docs, err := e.Store.Docs(ctx, store.Webhooks, "")
	if err != nil {
		return nil, err
	}
	out := make([]storedWebhook, 0, len(docs))
	for _, d := range docs {
		var w storedWebhook
		if err := json.Unmarshal(d.Data, &w); err != nil {
			return nil, fmt.Errorf("el aviso %s está dañado", d.ID)
		}
		out = append(out, w)
	}
	return out, nil
}

// sealWebhooks cifra las direcciones que una versión anterior guardó en claro y quita sus restos del
// archivo de la base de datos. Si algo falla, lo que quede en claro sigue sirviendo y se vuelve a
// intentar en el próximo arranque.
func (e *Engine) sealWebhooks(ctx context.Context) error {
	list, err := e.webhooks(ctx)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(w storedWebhook) bool { return w.Sealed != "" })
	done, err := e.Store.Setting(ctx, sealedSetting)
	if err != nil || done != "" && len(list) == 0 {
		return err
	}
	if err := e.Store.SetSetting(ctx, sealedSetting, ""); err != nil {
		return err
	}
	for _, w := range list {
		sealed := w
		sealed.Sealed, sealed.URL = e.Sealer.SealSecret(sealName(w.ID), w.URL), ""
		// Antes de perder la original se comprueba que la cifrada se puede leer.
		if got, err := sealed.address(e.Sealer); err != nil || got != w.URL {
			return fmt.Errorf("la dirección del aviso %s no se pudo cifrar", w.ID)
		}
		if err := e.Store.UpdateDoc(ctx, store.Webhooks, w.ID, toJSON(sealed)); err != nil {
			return err
		}
	}
	if err := e.Store.Compact(ctx); err != nil {
		return err
	}
	return e.Store.SetSetting(ctx, sealedSetting, "1")
}

// webhooksOf son los avisos de una cuenta.
func (e *Engine) webhooksOf(ctx context.Context, owner string) ([]storedWebhook, error) {
	list, err := e.webhooks(ctx)
	return slices.DeleteFunc(list, func(w storedWebhook) bool { return w.Owner != owner }), err
}

func (e *Engine) webhookIDs(ctx context.Context, owner string) (map[string]bool, error) {
	list, err := e.webhooksOf(ctx, owner)
	ids := map[string]bool{}
	for _, w := range list {
		ids[w.ID] = true
	}
	return ids, err
}

// Webhooks devuelve los avisos de una cuenta.
func (e *Engine) Webhooks(ctx context.Context, owner string) ([]Webhook, error) {
	list, err := e.webhooksOf(ctx, owner)
	out := make([]Webhook, 0, len(list))
	for _, w := range list {
		out = append(out, w.Webhook)
	}
	return out, err
}

// CreateWebhook valida y guarda un aviso de una cuenta.
func (e *Engine) CreateWebhook(ctx context.Context, owner string, in WebhookInput) (Webhook, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxName || strings.ContainsFunc(name, unicode.IsControl) {
		return Webhook{}, fault.Invalid("name", "el nombre debe tener entre 1 y %d caracteres", maxName)
	}
	policy := netguard.Policy{HTTPSOnly: true, AllowPrivate: in.AllowPrivate}
	if len(in.URL) > maxURL {
		return Webhook{}, fault.Invalid("url", "la dirección es demasiado larga")
	}
	u, err := policy.CheckURL(in.URL)
	if err != nil {
		return Webhook{}, fault.Invalid("url", "%v", err)
	}
	list, err := e.webhooksOf(ctx, owner)
	if err != nil {
		return Webhook{}, err
	}
	if len(list) >= maxWebhooks {
		return Webhook{}, fault.Conflict("ya hay %d avisos; borra alguno", maxWebhooks)
	}
	w := storedWebhook{Webhook: Webhook{task.NewID(), name, u.Host, in.AllowPrivate, e.now()}, Owner: owner}
	w.Sealed = e.Sealer.SealSecret(sealName(w.ID), in.URL)
	return w.Webhook, e.Store.PutDoc(ctx, store.Webhooks, store.Doc{ID: w.ID, Data: toJSON(w), CreatedAt: w.CreatedAt})
}

// DeleteWebhook quita un aviso de una cuenta que ninguna tarea use.
func (e *Engine) DeleteWebhook(ctx context.Context, owner, id string) (Webhook, error) {
	list, err := e.webhooksOf(ctx, owner)
	if err != nil {
		return Webhook{}, err
	}
	i := slices.IndexFunc(list, func(w storedWebhook) bool { return w.ID == id })
	if i < 0 {
		return Webhook{}, fault.NotFound("el aviso no existe")
	}
	if name := e.usedBy(id); name != "" {
		return Webhook{}, fault.Conflict("lo usa la tarea «%s»; cámbiala antes", name)
	}
	return list[i].Webhook, e.Store.DeleteDoc(ctx, store.Webhooks, id)
}

func (e *Engine) usedBy(webhook string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, en := range e.entries {
		if slices.ContainsFunc(en.Steps, func(s Step) bool { return s.Webhook == webhook }) {
			return en.Name
		}
	}
	return ""
}

// Notifier envía avisos a los webhooks guardados.
type Notifier struct {
	Store  *store.Store
	Sealer Sealer
	// client se cambia en pruebas.
	client func(netguard.Policy) *http.Client
}

// Send entrega un aviso. El cuerpo sirve para Discord («content»), Slack («text») o un
// receptor propio (el resto de campos).
func (n Notifier) Send(ctx context.Context, id string, notice Notice) error {
	d, err := n.Store.Doc(ctx, store.Webhooks, id)
	if errors.Is(err, store.ErrNotFound) {
		return fault.Conflict("el aviso ya no existe")
	}
	if err != nil {
		return err
	}
	var w storedWebhook
	if err := json.Unmarshal(d.Data, &w); err != nil {
		return err
	}
	address, err := w.address(n.Sealer)
	if err != nil {
		return fault.Conflict("no se puede leer la dirección del aviso «%s» porque cambió session.key: crea otro y ponlo en sus tareas", w.Name)
	}
	allowPrivate := w.AllowPrivate
	if allowPrivate && w.Owner != "" {
		if u, err := n.Store.UserByID(ctx, w.Owner); err == nil && u.Role != store.RoleAdmin {
			allowPrivate = false
		}
	}
	policy := netguard.Policy{HTTPSOnly: true, AllowPrivate: allowPrivate}
	if _, err := policy.CheckURL(address); err != nil {
		return fault.Conflict("aviso «%s»: %v", w.Name, err)
	}
	body := toJSON(map[string]any{
		"content": notice.Message, "text": notice.Message,
		// Un jugador llamado «@everyone» no debe avisar a todo un servidor de Discord.
		"allowed_mentions": map[string]any{"parse": []string{}},
		"instance":         map[string]string{"id": notice.Instance, "name": notice.InstanceName},
		"schedule":         notice.Schedule, "event": notice.Event,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return fault.Conflict("aviso «%s»: la dirección no es válida", w.Name)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "colmena")
	newClient := n.client
	if newClient == nil {
		newClient = func(p netguard.Policy) *http.Client { return p.Client(notifyTimeout) }
	}
	resp, err := newClient(policy).Do(req)
	if err != nil {
		return fault.Conflict("no se pudo entregar el aviso «%s»: %s", w.Name, withoutURL(err))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fault.Conflict("el servidor del aviso «%s» respondió %d", w.Name, resp.StatusCode)
	}
	return nil
}

// withoutURL describe un fallo de red sin la dirección, que contiene la clave del webhook.
func withoutURL(err error) string {
	var ue *url.Error
	switch {
	case errors.Is(err, netguard.ErrBlocked):
		return netguard.ErrBlocked.Error()
	case errors.As(err, &ue) && ue.Timeout():
		return "el servidor tardó demasiado"
	}
	return "no se pudo conectar"
}
