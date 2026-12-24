package props

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/versions"
)

func TestParseJavaFormat(t *testing.T) {
	src := "#Minecraft\r\n\r\n! otra nota\nmotd=\\u00a7aHola\\: caf\\u00e9 \\ud83d\\ude00\n" +
		"  con espacios : valor \nsinvalor\nvacio=\nlargo=uno,\\\n   dos\nruta=C\\:\\\\juegos\nmotd2=a\\nb\ndoble=1\ndoble=2\nnormal=año"
	f := Parse([]byte(src))
	want := map[string]string{
		"motd": "§aHola: café 😀", "con": "espacios : valor ", "sinvalor": "", "vacio": "", "largo": "uno,dos",
		"ruta": `C:\juegos`, "motd2": "a\nb", "doble": "2", "normal": "año",
	}
	if got := f.Map(); !maps.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if v, ok := f.Get("doble"); !ok || v != "2" {
		t.Errorf("repetida: %q", v)
	}
	if _, ok := f.Get(""); ok {
		t.Error("los comentarios no son ajustes")
	}
	if latin := Parse([]byte("motd=a\xf1o")); latin.Map()["motd"] != "año" {
		t.Errorf("Latin-1: %q", latin.Map())
	}
	if f := Parse(nil); len(f.Map()) != 0 || len(f.Bytes()) != 0 {
		t.Error("vacío")
	}
	// Restos raros no hacen fallar la lectura.
	for _, odd := range []string{"=x", `a=\u12`, `a=\uzzzz`, `a\`, "\ufeffa=1", `a=b\`} {
		Parse([]byte(odd)).Bytes()
	}
}

func TestWithKeepsEverythingElse(t *testing.T) {
	src := "#Minecraft server properties\n#Thu Dec 24\nmotd=Hola\n\n# mi nota\npvp=true\nraro\\ key = x\nmotd=Otra\nlevel-type=minecraft\\:normal\n"
	f := Parse([]byte(src))
	if got := string(f.With(nil).Bytes()); got != src {
		t.Errorf("sin cambios: %q", got)
	}
	got := string(f.With(map[string]string{"motd": "§aCafé: 1=1 😀\n#2", "z": "1", "b": " x"}).Bytes())
	want := "#Minecraft server properties\n#Thu Dec 24\n\n# mi nota\npvp=true\nraro\\ key = x\n" +
		`motd=\u00a7aCaf\u00e9\: 1\=1 \ud83d\ude00\n\#2` + "\nlevel-type=minecraft\\:normal\nb=\\ x\nz=1\n"
	if got != want {
		t.Errorf("\n%q\n%q", got, want)
	}
	if string(f.Bytes()) != src {
		t.Error("With no debe tocar el original")
	}
	// Lo escrito se vuelve a leer igual.
	for _, value := range []string{"", " a ", `a\b`, "a=b:c#d!e", "ñ §", "\t", "😀"} {
		if back := Parse(Parse(nil).With(map[string]string{"k": value}).Bytes()).Map()["k"]; back != value {
			t.Errorf("%q volvió como %q", value, back)
		}
	}
}

// Los archivos de testdata los escribieron servidores oficiales de verdad.
func TestCatalogCoversRealFiles(t *testing.T) {
	names, _ := filepath.Glob("testdata/*.properties")
	if len(names) < 5 {
		t.Fatal("faltan los archivos reales")
	}
	for _, name := range names {
		mc := strings.TrimSuffix(filepath.Base(name), ".properties")
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f := Parse(data)
		if string(f.Bytes()) != string(data) {
			t.Errorf("%s: no se conserva igual", mc)
		}
		for key, value := range f.Map() {
			s, ok := Known(key)
			if !ok {
				if key != "snooper-enabled" && key != "max-build-height" { // retirados hace años
					t.Errorf("%s: el catálogo no tiene %s", mc, key)
				}
				continue
			}
			if !s.applies(mc) {
				t.Errorf("%s: %s dice que no es de esta versión", mc, key)
			}
			if s.Locked == "" {
				if err := check(f, key, value); err != nil {
					t.Errorf("%s: el valor de fábrica de %s no vale: %v", mc, key, err)
				}
			}
			if def := s.DefaultFor(mc); value != def && !s.Secret && key != "level-type" && key != "generator-settings" {
				t.Errorf("%s: %s viene como %q y el catálogo dice %q", mc, key, value, def)
			}
		}
		for _, s := range Settings(mc, Parse(nil)) {
			if _, ok := f.Get(s.Key); !ok {
				t.Errorf("%s: el catálogo ofrece %s, que no existe", mc, s.Key)
			}
		}
	}
}

func TestCatalogIsWellFormed(t *testing.T) {
	seen, simple := map[string]bool{}, 0
	for _, s := range catalog {
		if seen[s.Key] || s.Label == "" || !keyPattern.MatchString(s.Key) {
			t.Errorf("%+v", s)
		}
		seen[s.Key] = true
		if s.Simple {
			simple++
		}
		if (s.Type == TypeInt) != (s.Max != 0) || (s.Type == TypeEnum) != (len(s.Options) > 0) {
			t.Errorf("%s: tipo %s mal descrito", s.Key, s.Type)
		}
	}
	if simple != 12 {
		t.Errorf("el modo sencillo tiene %d ajustes", simple)
	}
}

func TestSettingsByVersion(t *testing.T) {
	has := func(mc, key string) bool {
		return slices.ContainsFunc(Settings(mc, File{}), func(s Setting) bool { return s.Key == key })
	}
	if !has("1.21.8", "pvp") || has("1.21.9", "pvp") || has("1.17", "simulation-distance") || !has("26.4.1", "enable-legacy-status") {
		t.Error("cada versión tiene sus ajustes")
	}
	f := Parse([]byte("pvp=true\nmi-mod=1\nmi-token=x\n"))
	list := Settings("26.3", f)
	if n := len(list); list[n-2].Key != "mi-mod" || list[n-1].Key != "mi-token" || !list[n-1].Secret {
		t.Errorf("los desconocidos van al final: %+v", list[n-2:])
	}
	if !slices.ContainsFunc(list, func(s Setting) bool { return s.Key == "pvp" }) {
		t.Error("lo que está en el archivo se enseña siempre")
	}
}

func TestChange(t *testing.T) {
	f := Parse([]byte("motd=Hola\nmax-players=20\nserver-port=25570\ndifficulty=easy\nmi-mod=1\n"))
	next, changed, err := Change("26.3", f, map[string]string{
		"motd": "Línea\n§bdos", "max-players": "20", "server-port": "25570", "difficulty": "hard", "mi-mod": "2", "white-list": "false",
	})
	if err != nil || !slices.Equal(changed, []string{"difficulty", "mi-mod", "motd", "white-list"}) {
		t.Fatalf("%v, %v", changed, err)
	}
	if next.Value("26.3", "motd") != "Línea\n§bdos" || next.Value("26.3", "difficulty") != "hard" {
		t.Errorf("%s", next.Bytes())
	}
	// Apagar el PvP en el archivo no hace nada desde 1.21.9: mejor decirlo que fingir.
	if _, _, err := Change("1.21.9", f, map[string]string{"pvp": "false"}); !fault.Is(err, fault.KindInvalid) || !strings.Contains(err.Error(), "1.21.9") {
		t.Errorf("%v", err)
	}
	if _, changed, err := Change("1.21.8", f, map[string]string{"pvp": "false"}); err != nil || len(changed) != 1 {
		t.Errorf("%v, %v", changed, err)
	}
	// Un valor raro que ya estaba no impide guardar lo demás, y lo que falta no se rellena.
	odd := Parse([]byte("max-players=0\nlevel-name=a/b\n"))
	all := Public("26.3", odd)
	all["motd"] = "Otro"
	if next, changed, err = Change("26.3", odd, all); err != nil || !slices.Equal(changed, []string{"motd"}) || string(next.Bytes()) != "max-players=0\nlevel-name=a/b\nmotd=Otro\n" {
		t.Errorf("conjunto entero: %q %v %v", next.Bytes(), changed, err)
	}
	for key, bad := range map[string][]string{
		"motd":               {"a\nb\nc", "a\x00", "a\tb", `barra\`, strings.Repeat("a", maxValue+1), "\xff", "a\u2028b"},
		"max-players":        {"", "0", "x", "1e3", "-5", "+5", "05", " 5", "999999999999999999999"},
		"online-mode":        {"", "TRUE", "1", "sí"},
		"difficulty":         {"", "extreme", "2"},
		"level-name":         {"", "../otro", "a/b", "/abs", `C:\x`, "nul", "."},
		"resource-pack-sha1": {"abc"},
		"server-port":        {"25571"},
		"no-existe":          {"x"},
		"":                   {"x"},
		"a\nb":               {"x"},
	} {
		for _, value := range bad {
			_, _, err := Change("26.3", f, map[string]string{key: value})
			fe, ok := fault.As(err)
			if !ok || fe.Kind != fault.KindInvalid || fe.Field != "properties."+key {
				t.Errorf("%s=%.20q: %v", key, value, err)
			}
		}
	}
}

func TestOldVersionsUseNumbers(t *testing.T) {
	f := Parse([]byte("difficulty=1\ngamemode=0\n"))
	if f.Value("1.12.2", "difficulty") != "easy" || f.Value("1.12.2", "gamemode") != "survival" {
		t.Error("los números antiguos se leen como nombres")
	}
	next, changed, err := Change("1.12.2", f, map[string]string{"difficulty": "hard", "gamemode": "survival"})
	if err != nil || !slices.Equal(changed, []string{"difficulty"}) || string(next.Bytes()) != "difficulty=3\ngamemode=0\n" {
		t.Errorf("%q %v %v", next.Bytes(), changed, err)
	}
	if Encode("1.14", "difficulty", "hard") != "hard" || Encode("1.8", "motd", "hard") != "hard" {
		t.Error("solo cambian esos dos ajustes y antes de 1.14")
	}
	if got := (File{}).Value("26.3", "white-list") + (File{}).Value(versions.Latest, "white-list"); got != "truefalse" {
		t.Errorf("lista blanca por defecto: %s", got)
	}
}

func TestSecrets(t *testing.T) {
	src := "motd=Hola\nrcon.password=clave1\nmanagement-server-secret=clave2\nmi-token=clave3\nmanagement-server-tls-keystore-password=\n"
	shown := HideSecrets(src)
	if strings.Contains(shown, "clave") || !strings.Contains(shown, "motd=Hola") || strings.Count(shown, hidden) != 3 {
		t.Errorf("%s", shown)
	}
	if HideSecrets("motd=Hola") != "motd=Hola" {
		t.Error("sin claves no cambia nada")
	}
	public := Public("26.3", Parse([]byte(src)))
	for key, value := range public {
		if strings.Contains(value, "clave") || isSecret(key) {
			t.Errorf("%s=%s", key, value)
		}
	}
	if public["motd"] != "Hola" || public["max-players"] != "20" {
		t.Errorf("%v", public)
	}
}

func TestSecretsHideEveryCopy(t *testing.T) {
	shown := HideSecrets("rcon.password=clave1\nrcon.password=\n#rcon.password=clave2\n  ! mi-token : clave3\n# una nota\nrcon\\.password=clave4\n")
	if strings.Contains(shown, "clave") || !strings.Contains(shown, "# una nota\n") {
		t.Errorf("%s", shown)
	}
}

// El archivo está al alcance del juego: uno hecho a mala idea no puede costar minutos.
func TestHostileFilesAreCheap(t *testing.T) {
	start := time.Now()
	Parse([]byte(strings.Repeat("\\\n", 500_000))).Bytes()
	Parse([]byte(strings.Repeat("a\\\n", 300_000))).Bytes()
	var many strings.Builder
	for i := range 150_000 {
		fmt.Fprintf(&many, "k%d=1\n", i)
	}
	f := Parse([]byte(many.String()))
	if n := len(Settings("26.3", f)); n > 300 {
		t.Errorf("enseña %d ajustes", n)
	}
	Public("26.3", f)
	HideSecrets(many.String())
	if spent := time.Since(start); spent > 10*time.Second {
		t.Errorf("tardó %s", spent)
	}
}
