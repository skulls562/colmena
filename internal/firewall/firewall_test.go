package firewall

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestPorts(t *testing.T) {
	got := Ports([]int{25566, 27015, 19000, 27015})
	if want := []string{"25565-25600", "19000", "27015"}; !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}

func TestProgramsAndCommand(t *testing.T) {
	dir := t.TempDir()
	java := filepath.Join(dir, "jdk-21", "bin", "java.exe")
	if err := os.MkdirAll(filepath.Dir(java), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(java, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var sent []string
	s := &Service{exe: `C:\O'Brien\colmena.exe`, runtimes: dir, run: func(_ context.Context, encoded string, elevated bool) (string, error) {
		sent = append(sent, encoded)
		if elevated {
			return "", nil
		}
		return "no\r\n", nil
	}}
	if ok, err := s.Allowed(t.Context(), nil); ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := s.Allow(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	// La línea de órdenes de Windows admite 32767 caracteres.
	for _, e := range sent {
		if _, err := base64.StdEncoding.DecodeString(e); err != nil || len(e) > 32000 {
			t.Errorf("%d caracteres, %v", len(e), err)
		}
	}
	t.Logf("la línea de órdenes ocupa %d caracteres", len(sent[0]))
	got := command("CrearReglaJuego", s.programs(), Ports(nil))
	if !strings.Contains(got, `-Programas 'C:\O''Brien\colmena.exe|`+java+`'`) || !strings.HasSuffix(got, "-Puertos '25565-25600'") {
		t.Error(got[len(got)-200:])
	}
	if q := quote("a'\u2018\u2019\u201a\u201bb"); q != "'a''\u2018\u2018\u2019\u2019\u201a\u201a\u201b\u201bb'" {
		t.Errorf("quote no escapó comillas tipográficas: %q", q)
	}
}

// Ejecuta el script de verdad con los cmdlets del Firewall sustituidos por funciones: no toca el del equipo.
func TestScriptLogic(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("solo Windows")
	}
	const fakes = `
$global:reglas = @()
function Get-NetFirewallApplicationFilter($Program) { [pscustomobject]@{ Programa = $Program } }
function Get-NetFirewallRule {
    [CmdletBinding()] param($DisplayName, $AssociatedNetFirewallApplicationFilter)
    $global:reglas | Where-Object { (-not $DisplayName -or $DisplayName -contains $_.DisplayName) -and (-not $AssociatedNetFirewallApplicationFilter -or $_.Program -eq $AssociatedNetFirewallApplicationFilter.Programa) }
}
function Get-NetFirewallPortFilter($AssociatedNetFirewallRule) { $AssociatedNetFirewallRule }
function Remove-NetFirewallRule { process { $fuera = $_; $global:reglas = @($global:reglas | Where-Object { $_ -ne $fuera }) } }
function New-NetFirewallRule($DisplayName, $Direction, $Action, $Program, $Protocol, $LocalPort, $Profile, $RemoteAddress, $Description) {
    if ($Protocol -ne 'TCP' -or $RemoteAddress -ne 'LocalSubnet' -or "$Profile" -ne 'Private Public') { throw 'regla demasiado abierta' }
    $global:reglas += [pscustomobject]@{ DisplayName = $DisplayName; Direction = "$Direction"; Action = "$Action"; Enabled = 'True'; Program = $Program; LocalPort = $LocalPort }
}
$global:reglas += [pscustomobject]@{ DisplayName = 'colmena'; Direction = 'Inbound'; Action = 'Block'; Enabled = 'True'; Program = 'C:\a\colmena.exe'; LocalPort = 'Any' }
`
	programs := []string{`C:\a\colmena.exe`, `C:\a\java.exe`}
	state := command("EstadoJuego", programs, Ports(nil))
	script := fakes + state + "\n" + command("CrearReglaJuego", programs, Ports(nil)) + "\n" + state + "\n" +
		command("EstadoJuego", programs, Ports([]int{30000}))
	// Varias llamadas juntas no caben en la línea de órdenes: van en un archivo, con BOM para PowerShell 5.1.
	file := filepath.Join(t.TempDir(), "prueba.ps1")
	if err := os.WriteFile(file, []byte("\ufeff"+script), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", file).Output()
	if err != nil {
		t.Fatal(err, string(out))
	}
	var answers []string
	for _, f := range strings.Fields(string(out)) {
		if f == "si" || f == "no" {
			answers = append(answers, f)
		}
	}
	// Antes, bloqueado; después de crearla, sí; un puerto nuevo fuera del bloque vuelve a faltar.
	if !slices.Equal(answers, []string{"no", "si", "no"}) {
		t.Errorf("%v\n%s", answers, out)
	}
}
