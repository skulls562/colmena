package playit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// La API es la que usa el propio programa de Playit (github.com/playit-cloud/playit-agent, BSD-2-Clause).
const apiBase = "https://api.playit.gg"

const maxResponse = 1 << 20

// apiFail es una respuesta de la API que no es un éxito. Su texto nunca lleva la clave.
type apiFail struct{ status, data string }

func (e *apiFail) Error() string { return "playit respondió " + e.status + ": " + e.data }

func (m *Manager) call(ctx context.Context, path, secret string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.o.API+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", m.o.UserAgent)
	if secret != "" {
		req.Header.Set("Authorization", "Agent-Key "+secret)
	}
	resp, err := m.o.Client.Do(req)
	if err != nil {
		return fmt.Errorf("hablar con playit: %w", err)
	}
	defer resp.Body.Close()
	var answer struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(&answer); err != nil {
		return fmt.Errorf("playit respondió %s sin un formato conocido: %w", resp.Status, err)
	}
	if answer.Status != "success" {
		return &apiFail{answer.Status, string(answer.Data[:min(len(answer.Data), 200)])}
	}
	return json.Unmarshal(answer.Data, out)
}

// revoked indica que la clave ya no vale: se borró el agente en la cuenta.
func revoked(err error) bool {
	var f *apiFail
	return errors.As(err, &f) && f.status == "error" && bytes.Contains([]byte(f.data), []byte(`"auth"`))
}

type tunnel struct {
	Name           string `json:"name"`
	DisplayAddress string `json:"display_address"`
	PortType       string `json:"port_type"`
	TunnelType     string `json:"tunnel_type"`
	DisabledReason string `json:"disabled_reason"`
	AgentConfig    struct {
		Fields []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"fields"`
	} `json:"agent_config"`
}

func (t tunnel) localPort() string {
	for _, f := range t.AgentConfig.Fields {
		if f.Name == "local_port" {
			return f.Value
		}
	}
	return ""
}

// pick elige el túnel que se enseña: el de Minecraft Java y, si no hay, el primero encendido.
func pick(tunnels []tunnel) (tunnel, bool) {
	var first *tunnel
	for i, t := range tunnels {
		if t.DisabledReason != "" || t.DisplayAddress == "" {
			continue
		}
		if t.TunnelType == "minecraft-java" {
			return t, true
		}
		if first == nil {
			first = &tunnels[i]
		}
	}
	if first == nil {
		return tunnel{}, false
	}
	return *first, true
}
