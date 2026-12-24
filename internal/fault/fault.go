// Package fault define los errores que se pueden mostrar al usuario. Todo lo demás es un
// fallo interno y no sale del servidor.
package fault

import (
	"errors"
	"fmt"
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

// Error es un error que se puede mostrar al usuario.
type Error struct {
	Kind    Kind
	Field   string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Invalid es un dato incorrecto de un campo.
func Invalid(field, format string, args ...any) error {
	return &Error{KindInvalid, field, fmt.Sprintf(format, args...)}
}

// NotFound es algo que no existe.
func NotFound(format string, args ...any) error {
	return &Error{KindNotFound, "", fmt.Sprintf(format, args...)}
}

// Conflict es una orden incompatible con la situación actual.
func Conflict(format string, args ...any) error {
	return &Error{KindConflict, "", fmt.Sprintf(format, args...)}
}

// Forbidden es algo que el rol no permite.
func Forbidden(format string, args ...any) error {
	return &Error{KindForbidden, "", fmt.Sprintf(format, args...)}
}

// TooLarge es un contenido que supera un límite.
func TooLarge(format string, args ...any) error {
	return &Error{KindTooLarge, "", fmt.Sprintf(format, args...)}
}

// NoSpace indica que no cabe en el disco.
func NoSpace(format string, args ...any) error {
	return &Error{KindNoSpace, "", fmt.Sprintf(format, args...)}
}

// Unavailable indica que falla un servicio de Internet del que se depende.
func Unavailable(format string, args ...any) error {
	return &Error{KindUnavailable, "", fmt.Sprintf(format, args...)}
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
