package safepath

import (
	"strings"
	"testing"
)

func TestCleanAcceptsRelativePaths(t *testing.T) {
	cases := map[string]string{
		"a.txt": "a.txt", "mods/a.jar": "mods/a.jar", `mods\a.jar`: "mods/a.jar",
		"./a//b": "a/b", ".": ".", "año/ñandú.cfg": "año/ñandú.cfg", ".env": ".env", "consola.txt": "consola.txt",
	}
	for in, want := range cases {
		if got, err := Clean(in); err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; quería %q", in, got, err, want)
		}
	}
}

func TestCleanRejectsUnsafePaths(t *testing.T) {
	cases := []string{
		"", "..", "../a", "a/../../b", `..\a`, `a\..\..\b`, "a/..", "/etc/passwd", `\\srv\x`, `\a`,
		"C:/x", `C:\x`, "C:x", "a.txt:oculto", "a\x00b", "a\nb", "a/b.", "a /b", "nul", "NUL.txt", "x/com1.log",
		"con", "aux .txt", "a|b", "a?", "\xff\xfe", strings.Repeat("a", 201), strings.Repeat("a/", 300), ". ./a", ".../a",
	}
	for _, in := range cases {
		if got, err := Clean(in); err == nil {
			t.Errorf("Clean(%q) = %q; quería error", in, got)
		}
	}
}

func FuzzCleanNeverEscapes(f *testing.F) {
	for _, s := range []string{"a/b", "../a", `a\..\b`, "C:/", "a/./b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out, err := Clean(in)
		if err != nil {
			return
		}
		if strings.HasPrefix(out, "/") || strings.Contains(out, `\`) || strings.Contains(out, ":") ||
			out == ".." || strings.HasPrefix(out, "../") || strings.Contains(out, "/../") {
			t.Fatalf("Clean(%q) = %q se escapa", in, out)
		}
	})
}
