package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

func TestToAPIErrorCarriesMessageCodes(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantMsgKey string
		wantParam  string
	}{
		{"fault coded", fault.WithCode(fault.Invalid("port", "puerto malo"), "port.bad", map[string]string{"port": "80"}), http.StatusBadRequest, "invalid_request", "port.bad", "80"},
		{"credentials", auth.ErrCredentials, http.StatusUnauthorized, "unauthorized", "auth.credentials", ""},
		{"totp required", auth.ErrCodeRequired, http.StatusUnauthorized, "totp_required", "auth.code_required", ""},
		{"totp invalid", auth.ErrBadCode, http.StatusUnauthorized, "totp_invalid", "auth.bad_code", ""},
		{"totp setup", auth.ErrFactorSetup, http.StatusForbidden, "totp_setup_required", "auth.factor_setup", ""},
		{"setup code", auth.ErrSetupCode, http.StatusForbidden, "setup_code_invalid", "auth.setup_code", ""},
		{"no session", auth.ErrNoSession, http.StatusUnauthorized, "unauthorized", "auth.no_session", ""},
		{"throttled", &auth.ThrottledError{RetryAfter: 90 * time.Second}, http.StatusTooManyRequests, "too_many_requests", "auth.throttled", "2"},
		{"not found", store.ErrNotFound, http.StatusNotFound, "not_found", "store.not_found", ""},
		{"duplicate", store.ErrDuplicate, http.StatusConflict, "conflict", "store.duplicate_user", ""},
		{"last admin", store.ErrLastAdmin, http.StatusConflict, "conflict", "store.last_admin", ""},
		{"already setup", store.ErrAlreadySetup, http.StatusConflict, "conflict", "store.already_setup", ""},
		{"internal", errors.New("secreto"), http.StatusInternalServerError, "internal", "api.internal", ""},
	}
	for _, tc := range cases {
		got := toAPIError(tc.err)
		if got.Status != tc.wantStatus || got.Code != tc.wantCode || got.MessageCode != tc.wantMsgKey {
			t.Errorf("%s: %+v", tc.name, got)
		}
		if tc.wantParam != "" {
			if got.MessageParams["port"] != tc.wantParam && got.MessageParams["minutes"] != tc.wantParam {
				t.Errorf("%s: params=%v", tc.name, got.MessageParams)
			}
		}
	}
}

func TestWriteErrorSerializesMessageCode(t *testing.T) {
	s := &Server{Options: Options{Log: slog.New(slog.DiscardHandler)}}
	w := httptest.NewRecorder()
	s.writeError(w, fault.WithCode(fault.Conflict("puerto %d ocupado", 25565), "port.busy", map[string]string{"port": "25565"}))
	if w.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var out struct {
		Error apiError `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Error.Code != "conflict" || out.Error.MessageCode != "port.busy" || out.Error.MessageParams["port"] != "25565" || !strings.Contains(out.Error.Message, "25565") {
		t.Errorf("JSON inesperado: %+v", out.Error)
	}
}
