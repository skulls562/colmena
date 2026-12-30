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
	"github.com/skulls562/colmena/internal/google"
	"github.com/skulls562/colmena/internal/store"
)

const maxBody = 64 << 10

// apiError es un error con su código HTTP. Su JSON está documentado en docs/API.md.
// Message queda siempre en español como respaldo; MessageCode y MessageParams permiten traducirlo en la interfaz.
type apiError struct {
	Status        int               `json:"-"`
	Code          string            `json:"code"`
	Message       string            `json:"message"`
	Field         string            `json:"field,omitempty"`
	MessageCode   string            `json:"message_code,omitempty"`
	MessageParams map[string]string `json:"message_params,omitempty"`
}

func (e *apiError) Error() string { return e.Message }

var (
	errForbidden = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "tu rol no permite hacer esto", MessageCode: "api.forbidden"}
	// errNoModify mantiene el código forbidden: es otro permiso que falta, no otro tipo de fallo.
	errNoModify = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "tu cuenta no tiene permiso para instalar contenido ni cambiar archivos en este servidor; su dueño puede dártelo", MessageCode: "api.no_modify"}
	// errNoAccess es la respuesta de las páginas generales a una cuenta que ni tiene servidores ni puede crearlos.
	errNoAccess = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "tu cuenta no tiene ningún servidor ni puede crearlos; pide permiso a quien administra este equipo", MessageCode: "api.no_access"}
	errNoCreate = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "tu cuenta no puede crear servidores; pide permiso a quien administra este equipo", MessageCode: "api.no_create"}
	errInternal = &apiError{Status: http.StatusInternalServerError, Code: "internal", Message: "algo falló en el servidor; revisa su registro", MessageCode: "api.internal"}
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
	return &apiError{Status: http.StatusBadRequest, Code: "invalid_request", Message: message, Field: field}
}

func badRequestCoded(field, message, msgCode string) error {
	return &apiError{Status: http.StatusBadRequest, Code: "invalid_request", Message: message, Field: field, MessageCode: msgCode}
}

// toAPIError traduce los errores de cada capa. Lo desconocido no se muestra al cliente.
func toAPIError(err error) *apiError {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae
	}
	if fe, ok := fault.As(err); ok {
		as := faultCodes[fe.Kind]
		return &apiError{Status: as.status, Code: as.code, Message: fe.Message, Field: fe.Field, MessageCode: fe.Code, MessageParams: fe.Params}
	}
	var input *auth.InputError
	var throttled *auth.ThrottledError
	switch {
	case errors.As(err, &input):
		return &apiError{Status: http.StatusBadRequest, Code: "invalid_request", Message: input.Message, Field: input.Field}
	case errors.As(err, &throttled):
		mins := strconv.Itoa(int(throttled.RetryAfter.Minutes()) + 1)
		return &apiError{Status: http.StatusTooManyRequests, Code: "too_many_requests", Message: throttled.Error(), MessageCode: "auth.throttled", MessageParams: map[string]string{"minutes": mins}}
	case errors.Is(err, auth.ErrCredentials):
		return &apiError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: auth.ErrCredentials.Error(), MessageCode: "auth.credentials"}
	case errors.Is(err, auth.ErrCodeRequired):
		return &apiError{Status: http.StatusUnauthorized, Code: "totp_required", Message: auth.ErrCodeRequired.Error(), Field: "code", MessageCode: "auth.code_required"}
	case errors.Is(err, auth.ErrBadCode):
		return &apiError{Status: http.StatusUnauthorized, Code: "totp_invalid", Message: auth.ErrBadCode.Error(), Field: "code", MessageCode: "auth.bad_code"}
	case errors.Is(err, auth.ErrFactorSetup):
		return &apiError{Status: http.StatusForbidden, Code: "totp_setup_required", Message: auth.ErrFactorSetup.Error(), MessageCode: "auth.factor_setup"}
	case errors.Is(err, auth.ErrInvite):
		return &apiError{Status: http.StatusNotFound, Code: "invite_invalid", Message: auth.ErrInvite.Error(), MessageCode: "auth.invite_invalid"}
	case errors.Is(err, store.ErrTooManyInvites):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: err.Error(), MessageCode: "store.too_many_invites"}
	case errors.Is(err, auth.ErrGoogleOff):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: auth.ErrGoogleOff.Error(), MessageCode: "google.off"}
	case errors.Is(err, auth.ErrGoogleAttempt):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: auth.ErrGoogleAttempt.Error(), MessageCode: "google.attempt"}
	case errors.Is(err, auth.ErrGoogleTaken):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: auth.ErrGoogleTaken.Error(), MessageCode: "google.taken"}
	case errors.Is(err, auth.ErrGoogleBusy):
		return &apiError{Status: http.StatusTooManyRequests, Code: "too_many_requests", Message: auth.ErrGoogleBusy.Error(), MessageCode: "google.busy"}
	case errors.Is(err, google.ErrClock):
		return &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: google.ErrClock.Error(), MessageCode: "google.clock"}
	case errors.Is(err, google.ErrIDToken):
		return &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: google.ErrIDToken.Error(), MessageCode: "google.identity"}
	case errors.Is(err, auth.ErrGoogleUnreachable):
		return &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: auth.ErrGoogleUnreachable.Error(), MessageCode: "google.unreachable"}
	case errors.Is(err, auth.ErrNoSession):
		return &apiError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: auth.ErrNoSession.Error(), MessageCode: "auth.no_session"}
	case errors.Is(err, store.ErrNotFound):
		return &apiError{Status: http.StatusNotFound, Code: "not_found", Message: "no existe", MessageCode: "store.not_found"}
	case errors.Is(err, auth.ErrNameTaken):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: err.Error(), Field: "username", MessageCode: "auth.name_taken"}
	case errors.Is(err, store.ErrNotSetUp):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: err.Error(), MessageCode: "store.not_set_up"}
	case errors.Is(err, store.ErrTooManyUsers):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: err.Error(), MessageCode: "store.too_many_users"}
	case errors.Is(err, store.ErrDuplicate):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: "ya existe un usuario con ese nombre", Field: "username", MessageCode: "store.duplicate_user"}
	case errors.Is(err, store.ErrLastAdmin):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: err.Error(), MessageCode: "store.last_admin"}
	case errors.Is(err, store.ErrOwnsServers):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: err.Error(), MessageCode: "store.owns_servers"}
	case errors.Is(err, store.ErrSuspendedAdmin):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: err.Error(), MessageCode: "store.suspended_admin"}
	case errors.Is(err, store.ErrDriveTaken):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: err.Error(), MessageCode: "cloud.taken"}
	case errors.Is(err, auth.ErrSuspended):
		return &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: err.Error(), MessageCode: "auth.suspended"}
	case errors.Is(err, store.ErrAlreadySetup):
		return &apiError{Status: http.StatusConflict, Code: "conflict", Message: err.Error(), MessageCode: "store.already_setup"}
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
		http.Error(w, `{"error":{"code":"internal","message":"error interno","message_code":"api.internal"}}`, http.StatusInternalServerError)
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
		return &apiError{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "envía JSON con Content-Type: application/json", MessageCode: "api.json_content_type"}
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return decodeError(err)
	}
	if err := dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return badRequestCoded("", "el cuerpo debe tener un solo objeto JSON", "api.json_single_object")
	}
	return nil
}

func decodeError(err error) error {
	var tooLarge *http.MaxBytesError
	var wrongType *json.UnmarshalTypeError
	switch {
	case errors.As(err, &tooLarge):
		return &apiError{Status: http.StatusRequestEntityTooLarge, Code: "too_large", Message: "el cuerpo es demasiado grande", MessageCode: "api.body_too_large"}
	case errors.As(err, &wrongType):
		return badRequestCoded(wrongType.Field, "tipo de dato incorrecto", "api.wrong_type")
	}
	if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return badRequestCoded(strings.Trim(name, `"`), "campo desconocido", "api.unknown_field")
	}
	return badRequestCoded("", "el JSON no es válido", "api.invalid_json")
}
