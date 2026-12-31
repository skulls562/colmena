package api

import (
	"bytes"
	"context"
	"image"
	"net/http"
	"net/url"
	"time"

	"github.com/skulls562/colmena/internal/mc/content"
)

// Los iconos se sirven desde Colmena: la política de contenido de la web no deja cargar imágenes de fuera, y así la
// tienda no ve quién mira. Quien pide dice la tienda y el id; la dirección la sabe solo el servidor.

const (
	// iconsPerMinute es por usuario: una página trae 20 y una lista de instalados puede tener cientos.
	iconsPerMinute = 600
	// iconLookupsPerMinute es también por usuario. Lo normal es no necesitarlo, porque las listas preguntan por todos de
	// una vez; sin este tope, inventar ids gastaría el cupo que las tiendas dan al equipo entero.
	iconLookupsPerMinute = 60
	// bigIconPixels es desde cuándo cuesta redibujar el icono de un jar: uno de 1 MB puede dar 4096×4096. Esos gastan
	// también de iconLookupsPerMinute.
	bigIconPixels = 1024 * 1024
	// warmTimeout es lo más que se espera a saber qué iconos hay antes de contestar sin ellos.
	warmTimeout = 5 * time.Second
	// jarIconSide es el lado del icono que trae un jar, ya redibujado.
	jarIconSide = 96
)

// storeIcon es la ruta del icono de algo de una tienda, vacía si se sabe que no tiene.
func (s *Server) storeIcon(source, id string) string {
	if !s.Library.Content.HasIcon(source, id) {
		return ""
	}
	return "/api/minecraft/content/" + url.PathEscape(source) + "/" + url.PathEscape(id) + "/icon"
}

// itemIcon es la ruta del icono de algo instalado: el de su tienda o, si no es de ninguna, el que trae el jar.
func (s *Server) itemIcon(inst string, i content.Item) string {
	if icon := s.storeIcon(i.Source, i.ID); icon != "" {
		return icon
	}
	if i.OwnIcon() == "" || i.Missing {
		return ""
	}
	return "/api/instances/" + url.PathEscape(inst) + "/content/" + url.PathEscape(i.ID) + "/icon?source=" + url.QueryEscape(i.Source)
}

func (s *Server) warmIcons(ctx context.Context, list []content.SetItem) {
	ctx, cancel := context.WithTimeout(ctx, warmTimeout)
	defer cancel()
	refs := make([]content.Ref, 0, len(list))
	for _, i := range list {
		refs = append(refs, content.Ref{Source: i.Source, ID: i.ID})
	}
	s.Library.Content.WarmIcons(ctx, refs)
}

// noIcon contesta 204: la web enseña el dibujo de siempre y el navegador no anota ningún error.
func noIcon(w http.ResponseWriter) error {
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func sendIcon(w http.ResponseWriter, kind string, data []byte) error {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Si alguien la abre suelta, sigue siendo solo una imagen.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data) // si el navegador se fue, no hay a quién avisar
	return nil
}

// contentIcon sirve el icono que publica una tienda para un contenido.
func (s *Server) contentIcon(w http.ResponseWriter, r *http.Request) error {
	user, source, id := currentUser(r).Username, r.PathValue("source"), r.PathValue("content")
	if ok, _ := s.icons.allow(user); !ok {
		return noIcon(w)
	}
	if !s.Library.Content.KnowsIcon(source, id) {
		if ok, _ := s.iconLookups.allow(user); !ok {
			return noIcon(w)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	address, hosts, err := s.Library.Content.Icon(ctx, source, id)
	if err != nil || address == "" {
		return noIcon(w) // sin icono no se pierde nada: que la tienda falle no es cosa de quien mira
	}
	data, kind := s.Library.Icons.Get(ctx, address, hosts)
	if data == nil {
		return noIcon(w)
	}
	return sendIcon(w, kind, data)
}

// jarIcon sirve el icono que trae dentro un jar de la instancia, redibujado: lo escribió un desconocido.
func (s *Server) jarIcon(w http.ResponseWriter, r *http.Request) error {
	inst, _, err := s.minecraft(r)
	if err != nil {
		return err
	}
	if ok, _ := s.icons.allow(currentUser(r).Username); !ok {
		return noIcon(w)
	}
	raw, err := s.Library.Content.JarIcon(r.Context(), inst.Dir(), r.URL.Query().Get("source"), r.PathValue("content"))
	if err != nil {
		return noIcon(w)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return noIcon(w)
	}
	if cfg.Width*cfg.Height > bigIconPixels {
		if ok, _ := s.iconLookups.allow(currentUser(r).Username); !ok {
			return noIcon(w)
		}
	}
	data, err := s.fitPNG(r, raw, jarIconSide, jarIconSide)
	if err != nil {
		return noIcon(w)
	}
	return sendIcon(w, "image/png", data)
}
