// Package fault define los errores que se pueden mostrar al usuario. Todo lo demás es un
// fallo interno y no sale del servidor.
package fault

import (
	"errors"
	"fmt"
	"maps"
)

// Kind clasifica un error para que la API elija el código HTTP.
type Kind int

// Clases de error.
const (
	KindInvalid Kind = iota + 1
	KindNotFound
	KindConflict
	KindForbidden
	KindTooLarge
	KindNotText
	KindNoSpace
	KindUnavailable
)

// Error es un error que se puede mostrar al usuario. Code y Params son opcionales para traducirlo
// en la interfaz; Message queda siempre en español como respaldo.
type Error struct {
	Kind    Kind
	Field   string
	Message string
	Code    string
	Params  map[string]string
}

func (e *Error) Error() string { return e.Message }

// WithCode añade una clave de traducción y parámetros opcionales a un error de esta capa.
func WithCode(err error, code string, params map[string]string) error {
	e, ok := As(err)
	if !ok {
		return err
	}
	cp := *e
	cp.Code = code
	cp.Params = maps.Clone(params)
	return &cp
}

// Invalid es un dato incorrecto de un campo.
func Invalid(field, format string, args ...any) error {
	return &Error{Kind: KindInvalid, Field: field, Message: fmt.Sprintf(format, args...)}
}

// NotFound es algo que no existe.
func NotFound(format string, args ...any) error {
	return &Error{Kind: KindNotFound, Message: fmt.Sprintf(format, args...)}
}

// Conflict es una orden incompatible con la situación actual.
func Conflict(format string, args ...any) error {
	return &Error{Kind: KindConflict, Message: fmt.Sprintf(format, args...)}
}

// Forbidden es algo que el rol no permite.
func Forbidden(format string, args ...any) error {
	return &Error{Kind: KindForbidden, Message: fmt.Sprintf(format, args...)}
}

// TooLarge es un contenido que supera un límite.
func TooLarge(format string, args ...any) error {
	return &Error{Kind: KindTooLarge, Message: fmt.Sprintf(format, args...)}
}

// NoSpace indica que no cabe en el disco.
func NoSpace(format string, args ...any) error {
	return &Error{Kind: KindNoSpace, Message: fmt.Sprintf(format, args...)}
}

// Unavailable indica que falla un servicio de Internet del que se depende.
func Unavailable(format string, args ...any) error {
	return &Error{Kind: KindUnavailable, Message: fmt.Sprintf(format, args...)}
}

// As extrae un Error.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// Is indica si err es de una clase.
func Is(err error, kind Kind) bool {
	e, ok := As(err)
	return ok && e.Kind == kind
}

// Text devuelve lo que se puede enseñar de un error: su mensaje si es de esta capa o uno
// genérico si es interno.
func Text(err error) string {
	if e, ok := As(err); ok {
		return e.Message
	}
	return "algo falló en el servidor; revisa su registro"
}
