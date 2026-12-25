package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
)

const maxBody = 64 << 10

// apiError es un error con su código HTTP. Su JSON está documentado en docs/API.md.
type apiError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func (e *apiError) Error() string { return e.Message }

var (
	errForbidden = &apiError{http.StatusForbidden, "forbidden", "tu rol no permite hacer esto", ""}
	// errNoModify mantiene el código forbidden: es otro permiso que falta, no otro tipo de fallo.
	errNoModify = &apiError{http.StatusForbidden, "forbidden", "tu cuenta no tiene permiso para instalar contenido ni cambiar archivos; un administrador puede dártelo en «Usuarios»", ""}
	errInternal = &apiError{http.StatusInternalServerError, "internal", "algo falló en el servidor; revisa su registro", ""}
)

var sha256Pattern = regexp.MustCompile(`^[A-Fa-f0-9]{64}$`)

var faultCodes = map[fault.Kind]struct {
	status int
	code   string
}{
	fault.KindInvalid:     {http.StatusBadRequest, "invalid_request"},
	fault.KindNotFound:    {http.StatusNotFound, "not_found"},
	fault.KindConflict:    {http.StatusConflict, "conflict"},
	fault.KindForbidden:   {http.StatusForbidden, "forbidden"},
	fault.KindTooLarge:    {http.StatusRequestEntityTooLarge, "too_large"},
	fault.KindNotText:     {http.StatusUnsupportedMediaType, "not_text"},
	fault.KindNoSpace:     {http.StatusInsufficientStorage, "no_space"},
	fault.KindUnavailable: {http.StatusServiceUnavailable, "unavailable"},
}

func badRequest(field, message string) error {
	return &apiError{http.StatusBadRequest, "invalid_request", message, field}
}

// toAPIError traduce los errores de cada capa. Lo desconocido no se muestra al cliente.
func toAPIError(err error) *apiError {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae
	}
	if fe, ok := fault.As(err); ok {
		as := faultCodes[fe.Kind]
		return &apiError{as.status, as.code, fe.Message, fe.Field}
	}
	var input *auth.InputError
	var throttled *auth.ThrottledError
	switch {
	case errors.As(err, &input):
		return &apiError{http.StatusBadRequest, "invalid_request", input.Message, input.Field}
	case errors.As(err, &throttled):
		return &apiError{http.StatusTooManyRequests, "too_many_requests", throttled.Error(), ""}
	case errors.Is(err, auth.ErrCredentials):
		return &apiError{http.StatusUnauthorized, "unauthorized", auth.ErrCredentials.Error(), ""}
	case errors.Is(err, auth.ErrCodeRequired):
		return &apiError{http.StatusUnauthorized, "totp_required", auth.ErrCodeRequired.Error(), "code"}
	case errors.Is(err, auth.ErrBadCode):
		return &apiError{http.StatusUnauthorized, "totp_invalid", auth.ErrBadCode.Error(), "code"}
	case errors.Is(err, auth.ErrFactorSetup):
		return &apiError{http.StatusForbidden, "totp_setup_required", auth.ErrFactorSetup.Error(), ""}
	case errors.Is(err, auth.ErrSetupCode):
		return &apiError{http.StatusForbidden, "setup_code_invalid", auth.ErrSetupCode.Error(), "setup_code"}
	case errors.Is(err, auth.ErrNoSession):
		return &apiError{http.StatusUnauthorized, "unauthorized", auth.ErrNoSession.Error(), ""}
	case errors.Is(err, store.ErrNotFound):
		return &apiError{http.StatusNotFound, "not_found", "no existe", ""}
	case errors.Is(err, store.ErrDuplicate):
		return &apiError{http.StatusConflict, "conflict", "ya existe un usuario con ese nombre", "username"}
	case errors.Is(err, store.ErrLastAdmin), errors.Is(err, store.ErrAlreadySetup):
		return &apiError{http.StatusConflict, "conflict", err.Error(), ""}
	}
	return errInternal
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	var re *risksError
	if errors.As(err, &re) {
		s.writeJSON(w, re.Status, map[string]any{"error": re})
		return
	}
	e := toAPIError(err)
	if e == errInternal && !errors.Is(err, errInternal) {
		s.Log.Error("error interno", "error", err)
	}
	var throttled *auth.ThrottledError
	if errors.As(err, &throttled) {
		w.Header().Set("Retry-After", strconv.Itoa(int(throttled.RetryAfter/time.Second)+1))
	}
	s.writeJSON(w, e.Status, map[string]*apiError{"error": e})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		s.Log.Error("convertir la respuesta a JSON", "error", err)
		http.Error(w, `{"error":{"code":"internal","message":"error interno"}}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n')) // si falla, el cliente ya se fue
}

// readJSON lee un cuerpo pequeño y estricto.
func readJSON(w http.ResponseWriter, r *http.Request, into any) error {
	return readJSONLimit(w, r, into, maxBody)
}

func readJSONLimit(w http.ResponseWriter, r *http.Request, into any, limit int64) error {
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		return &apiError{http.StatusUnsupportedMediaType, "unsupported_media_type", "envía JSON con Content-Type: application/json", ""}
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return decodeError(err)
	}
	if err := dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return badRequest("", "el cuerpo debe tener un solo objeto JSON")
	}
	return nil
}

func decodeError(err error) error {
	var tooLarge *http.MaxBytesError
	var wrongType *json.UnmarshalTypeError
	switch {
	case errors.As(err, &tooLarge):
		return &apiError{http.StatusRequestEntityTooLarge, "too_large", "el cuerpo es demasiado grande", ""}
	case errors.As(err, &wrongType):
		return badRequest(wrongType.Field, "tipo de dato incorrecto")
	}
	if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return badRequest(strings.Trim(name, `"`), "campo desconocido")
	}
	return badRequest("", "el JSON no es válido")
}
