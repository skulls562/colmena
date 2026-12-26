// Package winfiles incrusta el script de integración con Windows para que la aplicación use el mismo que el
// instalador, también en la versión portátil.
package winfiles

import _ "embed"

// Integracion es integracion.ps1.
//
//go:embed integracion.ps1
var Integracion string
