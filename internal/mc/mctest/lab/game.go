// Package lab monta un Colmena de mentira para las pruebas de lo que cambia servidores de Minecraft: base de
// datos, copias, tareas y doctor de verdad, con las fuentes de Internet simuladas y un «java» que es el propio
// ejecutable de pruebas.
package lab

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Marcas que un plugin o mod de mentira puede llevar en su ficha para estropear el arranque.
const (
	// Breaks hace que el servidor no lo pueda cargar: arranca, pero con un error grave.
	Breaks = "# rompe"
	// Kills hace que el servidor se cierre antes de estar listo.
	Kills = "# mata"
	// Fades hace que el servidor se cierre un poco después de estar listo.
	Fades = "# apaga"
)

// MaybeRunGame convierte el ejecutable de pruebas en el «java» que lanza Colmena: finge ser el instalador de
// Fabric o un servidor. Hay que llamarla en TestMain.
func MaybeRunGame() {
	switch {
	case slices.Contains(os.Args, "-mcversion"):
		if err := os.WriteFile("fabric-server-launch.jar", nil, 0o600); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	case slices.Contains(os.Args, "-jar"):
		runServer()
	}
}

// marks junta las fichas de los jar de una carpeta, por nombre de archivo.
func marks() map[string]string {
	out := map[string]string{}
	for _, pattern := range []string{"plugins/*.jar", "mods/*.jar"} {
		names, _ := filepath.Glob(pattern)
		for _, name := range names {
			z, err := zip.OpenReader(name)
			if err != nil {
				continue
			}
			for _, f := range z.File {
				r, err := f.Open()
				if err != nil {
					continue
				}
				data, _ := io.ReadAll(io.LimitReader(r, 1<<20))
				r.Close()
				out[filepath.Base(name)] += string(data)
			}
			z.Close()
		}
	}
	return out
}

func runServer() {
	say := func(level, text string) { fmt.Printf("[10:00:00 %s]: %s\n", level, text) }
	// Abrir el mundo lo cambia, como haría el juego.
	if err := os.MkdirAll("world", 0o755); err != nil {
		os.Exit(1)
	}
	if world, err := os.OpenFile("world/level.dat", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_, _ = world.WriteString("abierto\n")
		world.Close()
	}
	fades := false
	for name, text := range marks() {
		switch {
		case strings.Contains(text, Kills):
			say("ERROR", "Encountered an unexpected exception")
			os.Exit(1)
		case strings.Contains(text, Breaks):
			say("ERROR", "Could not load '"+name+"' in folder 'plugins'")
		case strings.Contains(text, Fades):
			fades = true
		}
	}
	say("INFO", `Done (1.234s)! For help, type "help"`)
	if fades {
		time.Sleep(50 * time.Millisecond)
		os.Exit(3)
	}
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		switch in.Text() {
		case "stop":
			os.Exit(0)
		case "save-off", "save-on":
		case "save-all flush":
			say("INFO", "Saved the game")
		case "entra ana":
			say("INFO", "ana joined the game")
		default:
			reply, err := os.ReadFile("respuestas/" + strings.ReplaceAll(in.Text(), " ", "_") + ".txt")
			if err != nil {
				say("INFO", "Unknown or incomplete command. See below for error")
				reply = []byte(in.Text() + "<--[HERE]\n")
			}
			_, _ = os.Stdout.Write(reply)
		}
	}
	os.Exit(1)
}
