package api

import (
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/auth"
)

// Las dos direcciones del viaje a Google cuando el navegador está en este equipo (internal/auth/browser.go).

// binderCookie ata la vuelta de Google al navegador que salió hacia allí. Va en Lax: la vuelta es una navegación que
// viene de otro sitio y con Strict no llegaría.
const binderCookie = "colmena_google_cb"

// loopbackRedirect es la dirección de vuelta si la petición viene de un navegador de este mismo equipo, o "". Se decide
// por la conexión, el puerto donde escucha Colmena, el Host y el Origin, que la página no puede falsear. Las cabeceras
// de reenvío nunca lo conceden; solo lo niegan, porque delatan un proxy o túnel delante. Google no admite volver a
// localhost con HTTPS.
func (s *Server) loopbackRedirect(r *http.Request) string {
	if r.TLS != nil || !loopback(remoteIP(r)) || hasProxyHeader(r) {
		return ""
	}
	if s.https() && strings.EqualFold(r.Host, s.PublicURL.Host) {
		return ""
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		return ""
	}
	p, ok := validPort(port)
	if !ok || !matchesLocalPort(r, p) {
		return ""
	}
	if !strings.EqualFold(host, "localhost") {
		addr, err := netip.ParseAddr(host)
		if err != nil || addr.Zone() != "" || addr.Is4In6() || !addr.IsLoopback() {
			return ""
		}
		host = addr.String()
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		if u, err := url.Parse(origin); err != nil || u.Scheme != "http" || !strings.EqualFold(u.Host, r.Host) {
			return ""
		}
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(p)) + auth.BrowserCallbackPath
}

// topNavigation comprueba, si el navegador manda Fetch Metadata, que es una navegación de página principal y no un
// recurso incrustado ni un fetch.
func topNavigation(r *http.Request) bool {
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" && mode != "navigate" {
		return false
	}
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" {
		return false
	}
	return true
}

// googleGo gasta el pase del intento, deja la cookie de la vuelta en este navegador y lo manda a Google.
func (s *Server) googleGo(w http.ResponseWriter, r *http.Request) error {
	// Un enlace puesto en otra web no puede empezar el viaje.
	redirect := s.loopbackRedirect(r)
	site := r.Header.Get("Sec-Fetch-Site")
	if redirect == "" || !topNavigation(r) || (site != "" && site != "same-origin" && site != "none") {
		return s.backToUI(w, r, "/login?google=invalid")
	}
	to, err := s.Auth.OpenGoogleBrowser(r.URL.Query().Get("k"), s.googleAttemptID(r), redirect)
	if err != nil {
		return s.backToUI(w, r, "/login?google=invalid")
	}
	c := s.cookie(r, binderCookie, to.Binder, int(10*time.Minute/time.Second))
	c.Path = auth.BrowserCallbackPath
	c.SameSite = http.SameSiteLaxMode
	http.SetCookie(w, c)
	http.Redirect(w, r, to.URL, http.StatusSeeOther)
	return nil
}

func (s *Server) backToUI(w http.ResponseWriter, r *http.Request, path string) error {
	http.Redirect(w, r, path, http.StatusSeeOther)
	return nil
}

// googleCallback es a donde Google devuelve el navegador. No abre sesión: la interfaz pregunta después como con el código.
func (s *Server) googleCallback(w http.ResponseWriter, r *http.Request) error {
	redirect := s.loopbackRedirect(r)
	if redirect == "" || !topNavigation(r) {
		return s.backToUI(w, r, "/login?google=invalid")
	}
	binder := ""
	if c, err := r.Cookie(binderCookie); err == nil {
		binder = c.Value
	}
	q := r.URL.Query()
	back, err := s.Auth.GoogleCallback(r.Context(), q.Get("state"), binder, redirect, q.Get("code"), q.Get("error"))
	if back == (auth.GoogleReturn{}) && err != nil {
		return s.backToUI(w, r, "/login?google=invalid")
	}
	clear := s.cookie(r, binderCookie, "", -1)
	clear.Path = auth.BrowserCallbackPath
	clear.SameSite = http.SameSiteLaxMode
	http.SetCookie(w, clear)
	// Si falló, el motivo lo cuenta la siguiente pregunta de la interfaz.
	_ = s.googleFailure(err)
	if back.App {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><html lang="es"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">`+
			`<title>Colmena</title><h1>Listo</h1><p>Vuelve a la ventana de Colmena. Ya puedes cerrar esta pestaña.</p>`+
			`<p lang="en">Done. Go back to the Colmena window. You can close this tab.</p></html>`)
		return nil
	}
	path := "/login?google=back"
	switch {
	case back.First:
		path = "/setup?google=back"
	case back.Signup:
		path = "/registro?google=back"
	case back.Link && back.Drive:
		path = "/cuenta?google=drive"
	case back.Link:
		path = "/cuenta?google=link"
	}
	return s.backToUI(w, r, path)
}
