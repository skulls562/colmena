// Package glob decide qué archivos se dejan fuera de una copia.
//
// Un patrón sin «/» se compara con el nombre de cada archivo o carpeta (*.log, cache). Con
// «/» se compara con la ruta desde la carpeta de la instancia, y «**» vale por cualquier
// número de carpetas (mapas/**/tiles). Excluir una carpeta excluye todo lo que contiene.
package glob

import (
	"errors"
	"path"
	"strings"
)

const (
	maxPatterns = 100
	maxLength   = 200
)

// Set es una lista de patrones. El valor cero no coincide con nada.
type Set [][]string

// Parse valida los patrones.
func Parse(patterns []string) (Set, error) {
	if len(patterns) > maxPatterns {
		return nil, errors.New("hay demasiados patrones")
	}
	var set Set
	for _, p := range patterns {
		clean := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(p, "/"), "/**"), "/")
		if clean == "" || len(p) > maxLength || strings.ContainsAny(p, "\\\x00\n\r") {
			return nil, errors.New("patrón no válido: «" + p + "»")
		}
		segments := strings.Split(clean, "/")
		if len(segments) == 1 && !strings.Contains(strings.TrimSuffix(p, "/"), "/") {
			segments = []string{"**", clean}
		}
		wildcards := 0
		for _, s := range segments {
			if s == "**" {
				wildcards++
			}
			if _, err := path.Match(s, ""); err != nil || s == "" || s == ".." || s == "." {
				return nil, errors.New("patrón no válido: «" + p + "»")
			}
		}
		if wildcards > 2 || wildcards == len(segments) {
			return nil, errors.New("patrón no válido: «" + p + "»")
		}
		set = append(set, segments)
	}
	return set, nil
}

// Match indica si una ruta relativa con «/» coincide. Quien recorre un árbol no debe entrar
// en una carpeta que coincide.
func (s Set) Match(name string) bool {
	parts := strings.Split(name, "/")
	for _, pattern := range s {
		if match(pattern, parts) {
			return true
		}
	}
	return false
}

func match(pattern, parts []string) bool {
	for len(pattern) > 0 {
		if pattern[0] == "**" {
			for i := range len(parts) + 1 {
				if match(pattern[1:], parts[i:]) {
					return true
				}
			}
			return false
		}
		if len(parts) == 0 {
			return false
		}
		if ok, _ := path.Match(pattern[0], parts[0]); !ok {
			return false
		}
		pattern, parts = pattern[1:], parts[1:]
	}
	return len(parts) == 0
}
