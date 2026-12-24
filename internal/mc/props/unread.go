package props

import "slices"

// Unread son los ajustes del archivo que Minecraft tuvo y que esa versión ya no lee: cambiarlos no hace
// nada. Los que Colmena no conoce no cuentan, porque pueden ser de un mod.
func Unread(mc string, f File) []Setting {
	var out []Setting
	for _, s := range catalog {
		if _, ok := f.Get(s.Key); ok && !s.applies(mc) {
			out = append(out, s)
		}
	}
	return out
}

// Without devuelve una copia sin esas claves. Lo demás queda igual, también los comentarios.
func (f File) Without(keys ...string) File {
	out := File{lines: make([]line, 0, len(f.lines))}
	for _, l := range f.lines {
		if l.key == "" || !slices.Contains(keys, l.key) {
			out.lines = append(out.lines, l)
		}
	}
	return out.indexed()
}
