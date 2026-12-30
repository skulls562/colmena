package heads

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
)

// Los tres servicios de Mojang (https://minecraft.wiki/w/Mojang_API): nombre → UUID → perfil → skin.
const (
	nameURL     = "https://api.mojang.com/minecraft/profile/lookup/name/"
	profileURL  = "https://sessionserver.mojang.com/session/minecraft/profile/"
	textureHost = "textures.minecraft.net"

	maxJSON = 32 << 10
	maxSkin = 128 << 10
)

var (
	// errNone es que no hay cabeza que enseñar; errLimited, que Mojang pide que se pare.
	errNone    = errors.New("sin skin")
	errLimited = errors.New("Mojang limita las consultas")

	validID      = regexp.MustCompile(`^[0-9a-f]{32}$`)
	texturesPath = regexp.MustCompile(`^/texture/[0-9a-f]{32,128}$`)
)

// fetch recorre los tres pasos y compone la cabeza.
func (s *Service) fetch(ctx context.Context, name string) ([]byte, error) {
	if !ValidName(name) {
		return nil, errNone
	}
	var player struct {
		ID string `json:"id"`
	}
	if err := s.getJSON(ctx, nameURL+name, &player); err != nil {
		return nil, err
	}
	if !validID.MatchString(player.ID) {
		return nil, errors.New("Mojang devolvió un identificador que no vale")
	}
	skin, err := s.skinURL(ctx, player.ID)
	if err != nil {
		return nil, err
	}
	data, err := s.get(ctx, skin, maxSkin)
	if err != nil {
		return nil, err
	}
	return compose(data)
}

// skinURL saca la dirección de la skin del perfil. La dirección viene de fuera: solo se admite la del servidor de
// texturas, y se pide siempre por HTTPS aunque Mojang la anuncie por http.
func (s *Service) skinURL(ctx context.Context, id string) (string, error) {
	var profile struct {
		Properties []struct{ Name, Value string } `json:"properties"`
	}
	if err := s.getJSON(ctx, profileURL+id, &profile); err != nil {
		return "", err
	}
	for _, p := range profile.Properties {
		if p.Name != "textures" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(p.Value)
		if err != nil {
			return "", err
		}
		var v struct {
			Textures struct {
				Skin struct {
					URL string `json:"url"`
				} `json:"SKIN"`
			} `json:"textures"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return "", err
		}
		if v.Textures.Skin.URL == "" {
			return "", errNone
		}
		u, err := url.Parse(v.Textures.Skin.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host != textureHost || u.User != nil ||
			u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" ||
			u.Path != u.EscapedPath() || !texturesPath.MatchString(u.Path) {
			return "", errors.New("la skin no está en el servidor de texturas de Mojang")
		}
		return "https://" + textureHost + u.Path, nil
	}
	return "", errNone
}

func (s *Service) getJSON(ctx context.Context, address string, out any) error {
	data, err := s.get(ctx, address, maxJSON)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// get pide una dirección y lee como mucho max bytes. Un 204 o un 404 es que no existe.
func (s *Service) get(ctx context.Context, address string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.o.UserAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNoContent, http.StatusNotFound:
		return nil, errNone
	case http.StatusTooManyRequests:
		return nil, errLimited
	default:
		return nil, fmt.Errorf("Mojang contestó %d", resp.StatusCode)
	}
	if resp.ContentLength > max {
		return nil, errors.New("la respuesta de Mojang es demasiado grande")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err == nil && int64(len(data)) > max {
		err = errors.New("la respuesta de Mojang es demasiado grande")
	}
	return data, err
}
