package glob

import (
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	cases := []struct {
		pattern, name string
		want          bool
	}{
		{"*.log", "a.log", true}, {"*.log", "x/y/a.log", true}, {"*.log", "a.log.gz", false},
		{"cache", "cache", true}, {"cache/", "x/cache", true}, {"cache", "cachete", false},
		{"/logs", "logs", true}, {"/logs", "x/logs", false}, {"logs/**", "logs", true}, {"logs/**", "x/logs", false},
		{"mapas/**/tiles", "mapas/tiles", true}, {"mapas/**/tiles", "mapas/a/b/tiles", true}, {"mapas/**/tiles", "tiles", false},
		{"a/*.txt", "a/b.txt", true}, {"a/*.txt", "a/b/c.txt", false},
	}
	for _, c := range cases {
		set, err := Parse([]string{c.pattern})
		if err != nil {
			t.Fatal(err)
		}
		if got := set.Match(c.name); got != c.want {
			t.Errorf("%q con %q = %v", c.pattern, c.name, got)
		}
	}
	if (Set{}).Match("x") {
		t.Error("un conjunto vacío no coincide con nada")
	}
}

func TestParseRejects(t *testing.T) {
	for _, bad := range []string{"", "/", "**", "**/**", "../x", "a//b", "[", `a\b`, "a\nb", "**/a/**/b/**/c", strings.Repeat("a", 201)} {
		if _, err := Parse([]string{bad}); err == nil {
			t.Errorf("%q aceptado", bad)
		}
	}
	if _, err := Parse(make([]string, maxPatterns+1)); err == nil {
		t.Error("demasiados patrones aceptados")
	}
}
