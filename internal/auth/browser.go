package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/google"
)

// Elegir la cuenta de Google sin código: código de autorización con PKCE y vuelta a una dirección de este mismo equipo.
// La vuelta solo deja la identidad en el intento; después sigue el mismo camino que con código, con sus mismas
// protecciones (navegador conocido, dos pasos, «Entrar con Google» nunca crea cuentas).

const (
	// BrowserStartPath y BrowserCallbackPath son las dos direcciones del viaje.
	BrowserStartPath    = "/api/google/go"
	BrowserCallbackPath = "/api/google/callback"

	googleBrowserLife     = 5 * time.Minute
	googleBrowserInterval = time.Second
)

type browserFlow struct {
	redirect string
	verifier string
	state    string
	// ticket deja pasar una sola vez hacia Google; binder ata la vuelta al navegador que pasó.
	ticket string
	binder [sha256.Size]byte
	app    bool
	// failed o err dicen en qué acabó mal la vuelta.
	failed string
	err    error
}

func newBrowserFlow(o GoogleOptions) *browserFlow {
	// Dos textos de 26 letras: PKCE pide al menos 43.
	return &browserFlow{redirect: o.Redirect, verifier: rand.Text() + rand.Text(), state: rand.Text(), ticket: rand.Text(), app: o.App}
}

func same(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// find devuelve, con su candado tomado, el intento de navegador que cumple match.
func (p *googleAttempts) find(match func(*browserFlow) bool) (string, *googleAttempt) {
	p.mu.Lock()
	all := make(map[string]*googleAttempt, len(p.m))
	for id, a := range p.m {
		if a.browser != nil {
			all[id] = a
		}
	}
	p.mu.Unlock() // drop toma este candado con el del intento tomado: aquí no se pueden anidar
	for id, a := range all {
		a.mu.Lock()
		if !a.gone.Load() && match(a.browser) {
			return id, a
		}
		a.mu.Unlock()
	}
	return "", nil
}

// GoogleRedirect es el paso hacia Google: a dónde ir y la cookie que ata la vuelta a ese navegador.
type GoogleRedirect struct {
	URL    string
	Binder string
}

// OpenGoogleBrowser gasta el pase de un intento. attempt es la cookie del intento que trae el navegador: tiene que ser
// la suya, salvo desde la aplicación, que abre otro navegador. redirect debe coincidir con el del intento.
func (s *Service) OpenGoogleBrowser(ticket, attempt, redirect string) (GoogleRedirect, error) {
	id, a := s.pending.find(func(b *browserFlow) bool { return same(ticket, b.ticket) })
	if a == nil {
		return GoogleRedirect{}, ErrGoogleAttempt
	}
	defer a.mu.Unlock()
	if s.Google.Now().After(a.expires) || !strings.EqualFold(redirect, a.browser.redirect) || (!a.browser.app && !same(attempt, id)) {
		return GoogleRedirect{}, ErrGoogleAttempt
	}
	binder := rand.Text()
	a.browser.ticket, a.browser.binder = "", sha256.Sum256([]byte(binder))
	address := s.Google.AuthAddress(a.cred, google.Authorization{Redirect: a.browser.redirect, State: a.browser.state, Verifier: a.browser.verifier, Drive: a.drive})
	return GoogleRedirect{URL: address, Binder: binder}, nil
}

// GoogleReturn es en qué intento acabó la vuelta, para saber a dónde llevar el navegador.
type GoogleReturn struct {
	Link, Signup, First, Drive, App bool
}

// GoogleCallback recibe la vuelta de Google: cambia el código y deja la identidad en el intento. Cada intento la admite
// una sola vez y solo del navegador y dirección que salieron hacia Google. denied es el campo «error» de Google.
func (s *Service) GoogleCallback(ctx context.Context, state, binder, redirect, code, denied string) (GoogleReturn, error) {
	given := sha256.Sum256([]byte(binder))
	_, a := s.pending.find(func(b *browserFlow) bool {
		return same(state, b.state) && b.ticket == "" && binder != "" && strings.EqualFold(redirect, b.redirect) && subtle.ConstantTimeCompare(given[:], b.binder[:]) == 1
	})
	if a == nil {
		return GoogleReturn{}, ErrGoogleAttempt
	}
	defer a.mu.Unlock()
	if s.Google.Now().After(a.expires) {
		return GoogleReturn{}, ErrGoogleAttempt
	}
	a.browser.state = "" // un solo uso, salga como salga
	out := GoogleReturn{Link: a.link, Signup: a.signup, First: a.first, Drive: a.drive, App: a.browser.app}
	if denied != "" || code == "" {
		a.browser.failed = GoogleDenied
		return out, nil
	}
	tokens, err := s.Google.Exchange(ctx, a.cred, code, google.Authorization{Redirect: a.browser.redirect, Verifier: a.browser.verifier})
	switch {
	case errors.Is(err, google.ErrExpired):
		a.browser.failed = GoogleExpired
		return out, nil
	case err != nil:
		a.browser.err = fmt.Errorf("%w: %w", ErrGoogleUnreachable, err)
	default:
		a.browser.err = s.approve(ctx, a, tokens)
	}
	return out, a.browser.err
}
