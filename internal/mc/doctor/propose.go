package doctor

// Propose arma un arreglo del catálogo cerrado para otra pantalla que también explica problemas, como la
// comprobación previa, con el comando exacto que se haría en la situación de ahora.
func Propose(env FixEnv, action, title, detail string, params map[string]string) Fix {
	return propose(env, action, title, detail, params)
}

// LessRAM propone una memoria menor para el juego que quepa en limitMB; false si no hay ninguna.
func LessRAM(currentMB, limitMB int) (int, bool) {
	next := roundDown(limitMB)
	return next, next >= 2*ramStep && next < currentMB
}
