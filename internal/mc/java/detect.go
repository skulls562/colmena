// Package java encuentra el Java que necesita cada servidor de Minecraft, lo descarga si falta y
// decide con qué opciones arrancarlo.
package java

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Runtime es un Java instalado.
type Runtime struct {
	// Path es el ejecutable y Home, la carpeta que lo contiene todo.
	Path    string
	Home    string
	Version string
	Major   int
	// Managed indica que lo descargó Colmena.
	Managed bool
}

// Carpetas donde cada sistema suele instalar Java. En cada una hay una carpeta por versión.
func usualPlaces() []string {
	home, _ := os.UserHomeDir() // sin carpeta personal se miran solo las del sistema
	switch runtime.GOOS {
	case "windows":
		var list []string
		for _, vendor := range []string{"Eclipse Adoptium", "Java", "Microsoft", "Zulu", "Amazon Corretto", "BellSoft"} {
			list = append(list, filepath.Join(os.Getenv("ProgramFiles"), vendor))
		}
		return append(list, filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Eclipse Adoptium"))
	case "darwin":
		return []string{"/Library/Java/JavaVirtualMachines", filepath.Join(home, "Library/Java/JavaVirtualMachines")}
	}
	return []string{"/usr/lib/jvm", "/usr/java", "/opt/java", "/opt", filepath.Join(home, ".sdkman/candidates/java")}
}

// systemHomes reúne dónde puede haber un Java: JAVA_HOME, el del PATH y las carpetas habituales.
func systemHomes() []string {
	var homes []string
	if home := os.Getenv("JAVA_HOME"); filepath.IsAbs(home) {
		homes = append(homes, filepath.Clean(home))
	}
	if found, err := exec.LookPath("java"); err == nil {
		// En Linux suele ser un enlace a la instalación de verdad.
		if real, err := filepath.EvalSymlinks(found); err == nil && filepath.IsAbs(real) {
			homes = append(homes, filepath.Dir(filepath.Dir(real)))
		}
	}
	for _, place := range usualPlaces() {
		if !filepath.IsAbs(place) {
			continue
		}
		entries, _ := os.ReadDir(place) // lo normal es que falten casi todas
		for _, e := range entries {
			homes = append(homes, filepath.Join(place, e.Name()))
		}
	}
	return homes
}

// executable es el programa dentro de la carpeta de un Java.
func executable(home string) string {
	name := "java"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(home, "bin", name)
}

// inspect reconoce el Java de una carpeta por su archivo release, sin ejecutarlo. En macOS y en
// las instalaciones antiguas los archivos están en una subcarpeta.
func inspect(dir string) (Runtime, bool) {
	for _, layout := range []struct{ home, release string }{
		{"", ""}, {"Contents/Home", "Contents/Home"}, {"", ".."},
	} {
		home := filepath.Join(dir, layout.home)
		info, err := os.Stat(executable(home))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		fields := readRelease(filepath.Join(dir, layout.release, "release"))
		major := majorOf(fields["JAVA_VERSION"])
		// OpenJ9 no entiende las opciones de arranque recomendadas para Minecraft.
		if major == 0 || !sameArch(fields["OS_ARCH"]) || strings.EqualFold(fields["JVM_VARIANT"], "openj9") {
			continue
		}
		return Runtime{Path: executable(home), Home: home, Version: fields["JAVA_VERSION"], Major: major}, true
	}
	return Runtime{}, false
}

// readRelease lee las líneas CLAVE="valor" del archivo release.
func readRelease(name string) map[string]string {
	f, err := os.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	fields := map[string]string{}
	for lines := bufio.NewScanner(f); lines.Scan(); {
		if key, value, ok := strings.Cut(lines.Text(), "="); ok {
			fields[key] = strings.Trim(value, `"`)
		}
	}
	return fields
}

// majorOf saca la versión principal: 21.0.12.1 → 21, 1.8.0_481 → 8.
func majorOf(version string) int {
	version = strings.TrimPrefix(version, "1.")
	end := strings.IndexFunc(version, func(r rune) bool { return r < '0' || r > '9' })
	if end >= 0 {
		version = version[:end]
	}
	n, _ := strconv.Atoi(version) // si no es un número, 0
	return n
}

// sameArch descarta un Java de otra arquitectura. Importa sobre todo el de 32 bits, que en
// Windows es habitual y no puede dar más de 1 GB a un servidor.
func sameArch(name string) bool {
	switch name {
	case "x86_64", "amd64", "x64":
		return runtime.GOARCH == "amd64"
	case "aarch64", "arm64":
		return runtime.GOARCH == "arm64"
	}
	return false
}
