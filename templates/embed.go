// Package templates incrusta las plantillas oficiales en el ejecutable.
package templates

import "embed"

// FS contiene las plantillas *.yaml de esta carpeta.
//
//go:embed *.yaml
var FS embed.FS
