package api

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strings"

	"github.com/skulls562/colmena/internal/auth"
)

const cookieName = "colmena_session"

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			s.Log.Error("fallo interno", "path", r.URL.Path, "panic", v, "stack", string(debug.Stack()))
			s.writeError(w, errInternal)
		}()
		next.ServeHTTP(w, r)
	})
}

// secure pone los encabezados de seguridad y filtra Host y Origin antes de nada.
func (s *Server) secure(csp string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		if !s.hostAllowed(r.Host) {
			s.writeError(w, &apiError{http.StatusMisdirectedRequest, "bad_host",
				"este nombre no está permitido; usa la dirección IP o arranca Colmena con --public-url", ""})
			return
		}
		if changesState(r) && !s.originAllowed(r) {
			s.writeError(w, &apiError{http.StatusForbidden, "bad_origin", "la petición viene de otro sitio", ""})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// changesState incluye la apertura de WebSocket: el navegador la permite entre sitios.
func changesState(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return r.Header.Get("Upgrade") != "" || strings.HasSuffix(r.URL.Path, "/console")
	}
	return true
}

// hostAllowed evita el DNS rebinding: un sitio ajeno puede apuntar su dominio a
// 127.0.0.1, pero no puede hacer que el navegador envíe una IP o «localhost» como Host.
func (s *Server) hostAllowed(host string) bool {
	if s.PublicURL != nil && strings.EqualFold(host, s.PublicURL.Host) {
		return true
	}
	name := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		name = h
	}
	name = strings.TrimSuffix(strings.TrimPrefix(name, "["), "]")
	if strings.EqualFold(name, "localhost") {
		return true
	}
	_, err := netip.ParseAddr(name)
	return err == nil
}

// originAllowed exige un Origin igual a la dirección por la que se entró.
func (s *Server) originAllowed(r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin.Host == "" || (origin.Scheme != "http" && origin.Scheme != "https") {
		return false
	}
	if s.PublicURL != nil && strings.EqualFold(origin.Host, s.PublicURL.Host) {
		return origin.Scheme == s.PublicURL.Scheme
	}
	return strings.EqualFold(origin.Host, r.Host)
}

// clientIP identifica al cliente para el límite de intentos y la auditoría. Solo cree a un
// proxy de este equipo, y solo la última entrada: las anteriores las puede inventar quien llama.
func (s *Server) clientIP(r *http.Request) string {
	direct := remoteIP(r)
	if addr, err := netip.ParseAddr(direct); !s.TrustProxy || err != nil || !addr.Unmap().IsLoopback() {
		return direct
	}
	entries := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	if addr, err := netip.ParseAddr(strings.TrimSpace(entries[len(entries)-1])); err == nil {
		return addr.String()
	}
	return direct
}

// remoteIP es la dirección de la conexión.
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	secure := r.TLS != nil || (s.PublicURL != nil && s.PublicURL.Scheme == "https")
	return &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: secure,
	}
}

func (s *Server) setSession(w http.ResponseWriter, r *http.Request, value string) {
	http.SetCookie(w, s.sessionCookie(r, value, int(auth.SessionLifetime.Seconds())))
}
