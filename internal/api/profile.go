package api

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

// El perfil es adorno: la auditoría, la entrada y las confirmaciones usan siempre el nombre de usuario.

const (
	avatarsDir       = "avatars"
	avatarSide       = 256
	avatarsPerMinute = 5
	maxDisplayName   = 40
	homePrefix       = "instance:"
)

var accents = []string{"", "cesped", "agua", "lava", "amatista"}

type profileView struct {
	DisplayName string `json:"display_name"`
	Accent      string `json:"accent"`
	Lang        string `json:"lang"`
	Home        string `json:"home"`
	// Avatar es cuándo se subió la foto, para saber si hay y volver a pedirla; 0, sin foto.
	Avatar int64 `json:"avatar"`
}

// displayName limpia un nombre visible. Sin controles, marcas de dirección ni rellenos invisibles,
// que pueden dejar el nombre en blanco o hacer pasar uno por otro.
func displayName(name string) (string, error) {
	name = strings.TrimSpace(name)
	odd := func(r rune) bool {
		if !unicode.IsPrint(r) {
			return true
		}
		switch r {
		case '\u034f', '\u115f', '\u1160', '\u17b4', '\u17b5', '\u2800', '\u3164', '\uffa0':
			return true
		}
		return false
	}
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxDisplayName || strings.ContainsFunc(name, odd) {
		return "", badRequest("display_name", "el nombre visible admite hasta 40 caracteres, sin símbolos invisibles")
	}
	return name, nil
}

func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		DisplayName *string `json:"display_name"`
		Accent      *string `json:"accent"`
		Lang        *string `json:"lang"`
		Home        *string `json:"home"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	u := currentUser(r)
	p, err := s.Store.Profile(r.Context(), u.ID)
	if err != nil {
		return err
	}
	if in.DisplayName != nil {
		if p.DisplayName, err = displayName(*in.DisplayName); err != nil {
			return err
		}
	}
	if in.Accent != nil {
		if !slices.Contains(accents, *in.Accent) {
			return badRequest("accent", "ese color no existe")
		}
		p.Accent = *in.Accent
	}
	if in.Lang != nil {
		if *in.Lang != "" && *in.Lang != "es" && *in.Lang != "en" {
			return badRequest("lang", "ese idioma no existe")
		}
		p.Lang = *in.Lang
	}
	if in.Home != nil {
		if strings.HasPrefix(*in.Home, homePrefix) {
			// Sin completar el segundo factor obligatorio no se puede consultar qué servidores existen.
			if err := s.Auth.Enforce(r.Context(), u); err != nil {
				return err
			}
		}
		if !s.validHome(r.Context(), u, *in.Home) {
			return badRequest("home", "esa pantalla de inicio no existe")
		}
		p.Home = *in.Home
	}
	if err := s.Store.SaveProfile(r.Context(), u.ID, p); err != nil {
		return err
	}
	return s.writeSelf(w, r, http.StatusOK, u)
}

// validHome: un servidor que la cuenta no ve contesta como uno que no existe.
func (s *Server) validHome(ctx context.Context, u store.User, home string) bool {
	id, ok := strings.CutPrefix(home, homePrefix)
	if !ok {
		return home == "" || home == "library" || home == "today"
	}
	if s.Auth.Enforce(ctx, u) != nil {
		return false
	}
	_, err := s.Manager.Get(id)
	return err == nil && s.sees(u, id, store.CapView)
}

// avatars abre la carpeta de fotos. id es siempre el de una cuenta que existe.
func (s *Server) avatars(id string) (*os.Root, string, error) {
	if s.DataDir == "" {
		return nil, "", fault.NotFound("no hay ninguna imagen")
	}
	dir := filepath.Join(s.DataDir, avatarsDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(dir)
	return root, id + ".png", err
}

func (s *Server) sendAvatar(w http.ResponseWriter, r *http.Request, id string) error {
	root, name, err := s.avatars(id)
	if err != nil {
		return err
	}
	defer root.Close()
	data, at, err := smallPNG(root, name)
	if err != nil {
		return err
	}
	sendPNG(w, r, data, at)
	return nil
}

func (s *Server) getAvatar(w http.ResponseWriter, r *http.Request) error {
	return s.sendAvatar(w, r, currentUser(r).ID)
}

func (s *Server) getUserAvatar(w http.ResponseWriter, r *http.Request) error {
	u, err := s.Store.UserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return s.sendAvatar(w, r, u.ID)
}

func (s *Server) putAvatar(w http.ResponseWriter, r *http.Request) error {
	id := currentUser(r).ID
	// Decodificar una imagen gasta memoria y esto lo puede hacer hasta un lector.
	if ok, wait := s.avatarUploads.allow(id); !ok {
		secs := int(wait/time.Second) + 1
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		return &apiError{Status: http.StatusTooManyRequests, Code: "too_many_requests", Message: "has cambiado la foto demasiadas veces; espera un minuto",
			MessageCode: "api.avatar_rate_limit"}
	}
	data, err := s.readImage(w, r, avatarSide, avatarSide)
	if err != nil {
		return err
	}
	root, name, err := s.avatars(id)
	if err != nil {
		return err
	}
	defer root.Close()
	// Se quita primero: si fuera un enlace dentro de la carpeta, no se escribe a través de él.
	if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := root.WriteFile(name, data, 0o640); err != nil {
		return err
	}
	if err := s.Store.SetAvatar(r.Context(), id, time.Now().UnixMilli()); err != nil {
		return errors.Join(err, root.Remove(name)) // la cuenta se borró mientras subía
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) deleteAvatar(w http.ResponseWriter, r *http.Request) error {
	id := currentUser(r).ID
	if err := s.removeAvatar(id); err != nil {
		return err
	}
	if err := s.Store.SetAvatar(r.Context(), id, 0); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) removeAvatar(id string) error {
	if s.DataDir == "" {
		return nil
	}
	root, err := os.OpenRoot(filepath.Join(s.DataDir, avatarsDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if err = root.Remove(id + ".png"); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// profile es el perfil de una cuenta en la API.
func (s *Server) profile(ctx context.Context, id string) (profileView, error) {
	p, err := s.Store.Profile(ctx, id)
	return profileView{p.DisplayName, p.Accent, p.Lang, p.Home, p.AvatarAt}, err
}
