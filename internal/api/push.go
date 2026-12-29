package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/push"
	"github.com/skulls562/colmena/internal/store"
)

// pushTestsPerMinute es cuántos avisos de prueba puede pedir cada usuario por minuto.
const pushTestsPerMinute = 5

// noticeRoutes es dónde se ve aquello de lo que se avisa: recibe cada aviso quien puede entrar ahí.
var noticeRoutes = map[push.Kind]string{
	push.Crash:  "/api/instances/{id}",
	push.Access: "/api/instances/{id}/access/requests",
	push.Backup: "/api/instances/{id}/backups",
}

// NoticeAllowed dice si una cuenta puede recibir un aviso de un servidor, con las mismas reglas que las rutas.
func NoticeAllowed(accounts *auth.Service) func(context.Context, store.User, push.Kind, string) error {
	return func(ctx context.Context, u store.User, k push.Kind, instanceID string) error {
		for _, r := range routes {
			if r.method == http.MethodGet && r.path == noticeRoutes[k] {
				return permit(ctx, accounts, u, r, instanceID)
			}
		}
		return fmt.Errorf("nadie recibe avisos de tipo %q", k)
	}
}

func (s *Server) getPush(w http.ResponseWriter, r *http.Request) error {
	if !currentUser(r).SeesSomething() {
		return errNoAccess
	}
	key, err := s.Push.PublicKey(r.Context())
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"public_key": key})
	return nil
}

func (s *Server) putPush(w http.ResponseWriter, r *http.Request) error {
	if !currentUser(r).SeesSomething() {
		return errNoAccess
	}
	var in push.Subscription
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	created, host, err := s.Push.Subscribe(r.Context(), currentUser(r).ID, in)
	if err != nil {
		return err
	}
	if created { // la app la repite al abrirse, para que siga al día
		s.audited(r, "push.enable", "", host, nil)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type endpointInput struct {
	Endpoint string `json:"endpoint"`
}

func (s *Server) deletePush(w http.ResponseWriter, r *http.Request) error {
	var in endpointInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	known, err := s.Push.Unsubscribe(r.Context(), currentUser(r).ID, in.Endpoint)
	if err != nil {
		return err
	}
	if known {
		s.audited(r, "push.disable", "", "", nil)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) testPush(w http.ResponseWriter, r *http.Request) error {
	if !currentUser(r).SeesSomething() {
		return errNoAccess
	}
	var in endpointInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if ok, wait := s.pushTests.allow(currentUser(r).ID); !ok {
		secs := int(wait/time.Second) + 1
		sSecs := strconv.Itoa(secs)
		w.Header().Set("Retry-After", sSecs)
		return &apiError{
			Status:        http.StatusTooManyRequests,
			Code:          "too_many_requests",
			Message:       "has pedido demasiados avisos de prueba; espera " + sSecs + " s y vuelve a probar",
			MessageCode:   "api.push_rate_limit",
			MessageParams: map[string]string{"seconds": sSecs},
		}
	}
	if err := s.Push.Test(r.Context(), currentUser(r).ID, in.Endpoint); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
