package api

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/skulls562/colmena/internal/auth"
)

const (
	// cookieName es la de la sesión. Con HTTPS lleva el prefijo __Host-: el navegador solo la acepta de este mismo
	// nombre y otro subdominio no puede poner la suya encima.
	cookieName     = "colmena_session"
	hostCookieName = "__Host-" + cookieName

	proxyWarning = "Colmena está detrás de un proxy y no se arrancó con --trust-proxy: para ella todo el mundo entra desde la misma dirección, " +
		"así que 20 contraseñas malas de cualquiera dejan a todos sin poder iniciar sesión durante 15 minutos, y la auditoría no sabe de dónde viene cada uno. " +
		"Arráncala con --trust-proxy (docs/INSTALACION.md, «Detrás de un proxy con HTTPS»)."
)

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
		s.noticeRelay(r) // también si se rechaza: lo que cuenta es que alguien lo trajo hasta aquí
		if !s.hostAllowed(r.Host) {
			s.writeError(w, &apiError{
				Status:      http.StatusMisdirectedRequest,
				Code:        "bad_host",
				Message:     "este nombre no está permitido; usa la dirección IP o arranca Colmena con --public-url",
				MessageCode: "api.bad_host",
			})
			return
		}
		if changesState(r) && !s.originAllowed(r) {
			s.writeError(w, &apiError{Status: http.StatusForbidden, Code: "bad_origin", Message: "la petición viene de otro sitio", MessageCode: "api.bad_origin"})
			return
		}
		s.noticeProxy(r)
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
	if h, port, err := net.SplitHostPort(host); err == nil {
		if _, ok := validPort(port); !ok {
			return false
		}
		name = h
	}
	name = strings.TrimSuffix(strings.TrimPrefix(name, "["), "]")
	if strings.EqualFold(name, "localhost") {
		return true
	}
	_, err := netip.ParseAddr(name)
	return err == nil
}

// validPort comprueba un número de puerto TCP estricto (sin ceros a la izquierda ni caracteres extra).
func validPort(port string) (int, bool) {
	if len(port) == 0 || len(port) > 5 || port[0] == '0' {
		return 0, false
	}
	for i := range len(port) {
		if port[i] < '0' || port[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(port)
	return n, err == nil && n >= 1 && n <= 65535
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
	if r.TLS != nil && origin.Scheme != "https" {
		return false // una página sin cifrar del mismo equipo la puede cambiar cualquiera de la red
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

// noticeProxy detecta un proxy de este equipo cuando falta --trust-proxy. Lo anota una vez; el aviso
// queda para la dueña del equipo hasta que se reinicie Colmena.
func (s *Server) noticeProxy(r *http.Request) {
	if s.TrustProxy || len(r.Header.Values("X-Forwarded-For")) == 0 || s.untrustedProxy.Load() {
		return
	}
	if addr, err := netip.ParseAddr(remoteIP(r)); err != nil || !addr.Unmap().IsLoopback() {
		return
	}
	s.warnProxy()
}

func (s *Server) warnProxy() {
	if !s.untrustedProxy.Swap(true) {
		s.Log.Warn(proxyWarning)
	}
}

// warnings son los problemas del equipo que se enseñan a la dueña del equipo, en un solo texto.
func (s *Server) warnings() string {
	switch {
	case !s.untrustedProxy.Load():
		return s.Warning
	case s.Warning == "":
		return proxyWarning
	}
	return strings.TrimSuffix(s.Warning, ".") + ". " + proxyWarning
}

// remoteIP es la dirección de la conexión.
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// https indica que la dirección externa es HTTPS: lo pone un proxy o la propia Colmena (Options.TLS).
func (s *Server) https() bool { return s.PublicURL != nil && s.PublicURL.Scheme == "https" }

// knownCookiePrefix, seguido del id de la cuenta, recuerda un navegador que ya entró con su contraseña.
const knownCookiePrefix = "colmena_known_"

func (s *Server) secureRequest(r *http.Request) bool {
	return r.TLS != nil || (s.https() && strings.EqualFold(r.Host, s.PublicURL.Host))
}

// cookieNameFor depende de por dónde se entra: por la IP de este equipo, sin HTTPS, el navegador
// rechazaría una cookie con el prefijo.
func (s *Server) cookieNameFor(r *http.Request, base string) string {
	if s.secureRequest(r) {
		return "__Host-" + base
	}
	return base
}

func (s *Server) sessionCookieName(r *http.Request) string { return s.cookieNameFor(r, cookieName) }

func (s *Server) cookie(r *http.Request, name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: s.secureRequest(r),
	}
}

func (s *Server) sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return s.cookie(r, s.sessionCookieName(r), value, maxAge)
}

func (s *Server) setSession(w http.ResponseWriter, r *http.Request, value string) {
	http.SetCookie(w, s.sessionCookie(r, value, int(auth.SessionLifetime.Seconds())))
}
