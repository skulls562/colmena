package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// API REST de Discord: https://docs.discord.com/developers/reference

const (
	attempts = 3
	// maxRetryWait es lo más que se espera un límite antes de dar la petición por perdida.
	maxRetryWait = 30 * time.Second
	maxBody      = 1 << 20
)

// request hace una petición. Los errores nombran label y nunca la ruta ni la respuesta: la ruta de una orden lleva
// su token. auth manda el token del bot; las respuestas a órdenes se autentican con el de la propia orden.
func (b *Bot) request(ctx context.Context, method, path, label string, auth bool, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return fmt.Errorf("preparar «%s»: %w", label, err)
		}
	}
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, b.api+path, bytes.NewReader(payload))
		if err != nil {
			return fmt.Errorf("preparar «%s»", label)
		}
		req.Header.Set("User-Agent", b.agent)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if auth {
			req.Header.Set("Authorization", "Bot "+b.token.reveal())
		}
		res, err := b.client.Do(req)
		if err != nil {
			var withURL *url.Error
			if errors.As(err, &withURL) {
				err = withURL.Err
			}
			return fmt.Errorf("no se pudo %s en Discord: %w", label, err)
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
		_ = res.Body.Close()
		switch {
		case res.StatusCode == http.StatusTooManyRequests:
			wait := retryAfter(res.Header, data)
			if attempt < attempts && wait <= maxRetryWait && sleep(ctx, wait) {
				continue
			}
			return fmt.Errorf("Discord pide esperar %s antes de %s", wait, label)
		case res.StatusCode == http.StatusUnauthorized && auth:
			return ErrToken
		case res.StatusCode < 200 || res.StatusCode > 299:
			return fmt.Errorf("Discord respondió %d al %s", res.StatusCode, label)
		case out == nil:
			return nil
		case err != nil || json.Unmarshal(data, out) != nil:
			return fmt.Errorf("Discord respondió algo que no se entiende al %s", label)
		}
		return nil
	}
}

// retryAfter es cuánto pide Discord esperar, en la cabecera o en el cuerpo, en segundos.
func retryAfter(h http.Header, body []byte) time.Duration {
	var in struct {
		RetryAfter float64 `json:"retry_after"`
	}
	_ = json.Unmarshal(body, &in)
	bodySec := in.RetryAfter
	if math.IsNaN(bodySec) || bodySec <= 0 {
		bodySec = 0
	} else if math.IsInf(bodySec, 1) {
		bodySec = 86400
	}
	headerSec := parseRetrySeconds(h.Get("Retry-After"))
	seconds := max(bodySec, headerSec)
	if seconds <= 0 {
		seconds = 1
	}
	return time.Duration(min(seconds, 86400) * float64(time.Second))
}

func parseRetrySeconds(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || v <= 0 {
		return 0
	}
	if math.IsInf(v, 1) {
		return 86400
	}
	return v
}
