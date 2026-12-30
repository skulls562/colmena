// Colmena es un gestor de servidores de juegos en un solo ejecutable.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	_ "time/tzdata" // Windows no trae la base de zonas horarias

	"golang.org/x/term"

	"github.com/skulls562/colmena/internal/app"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/testgame"
	"github.com/skulls562/colmena/internal/update"
)

// version se fija al compilar con -ldflags "-X main.version=...".
var version = "0.1.0-dev"

const usage = `Colmena, gestor de servidores de juegos

Uso:
  colmena [serve] [opciones]   Abre Colmena en este equipo (por defecto)
  colmena init [opciones]      Crea la primera cuenta, la dueña del equipo (con Colmena cerrada)
                             (--reset cambia la contraseña de un usuario existente)
  colmena folder --set <ruta>  Elige la carpeta de los servidores nuevos (solo en Windows y con Colmena cerrada)
  colmena update               Pone la última versión publicada, si su firma es correcta
  colmena version              Muestra la versión

Usa «colmena <orden> -h» para ver sus opciones.
`

var errUsage = errors.New("uso incorrecto")

func main() {
	isolate.MaybeRunHelper()
	testgame.MaybeRun()
	stops := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // con nohup se pidió seguir vivo
		stops = append(stops, syscall.SIGHUP) // cerrar la terminal también guarda los mundos
	}
	ctx, cancel := signal.NotifyContext(context.Background(), stops...)
	err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	cancel()
	switch {
	case err == nil || errors.Is(err, flag.ErrHelp):
	case errors.Is(err, errUsage):
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	switch command {
	case "serve":
		return serve(ctx, args, out, errOut)
	case "init":
		return initAdmin(ctx, args, in, out, errOut)
	case "folder":
		return setFolder(ctx, args, out, errOut)
	case "update":
		return updateSelf(ctx, args, out, errOut)
	case "database":
		return copyDatabase(ctx, args, out, errOut)
	case "version":
		return showVersion(ctx, args, out, errOut)
	case "help":
		fmt.Fprint(out, usage)
		return nil
	}
	fmt.Fprintf(errOut, "orden desconocida: %s\n\n%s", command, usage)
	return errUsage
}

// parse lee las opciones; el propio FlagSet ya explica los errores.
func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(fs.Output(), "argumento de más:", fs.Arg(0))
		return errUsage
	}
	return nil
}

func dataFlag(fs *flag.FlagSet) (*string, error) {
	dir, err := app.DefaultDataDir()
	return fs.String("data", dir, "carpeta de datos"), err
}

func dataDir(flagValue string, defaultErr error) (string, error) {
	if flagValue == "" {
		return "", defaultErr
	}
	return flagValue, nil
}

func serve(ctx context.Context, args []string, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(errOut)
	data, defaultErr := dataFlag(fs)
	listen := fs.String("listen", app.DefaultListen, "dirección y puerto donde escuchar; 0.0.0.0:8420 abre a toda la red")
	public := fs.String("public-url", "", "dirección externa si hay un proxy delante, p. ej. https://juegos.ejemplo.com")
	trust := fs.Bool("trust-proxy", false, "cree el X-Forwarded-For que añade un proxy de este mismo equipo")
	https := fs.Bool("https", false, "cifra con un certificado propio, que se crea y se renueva solo en la carpeta de datos")
	cert := fs.String("tls-cert", "", "certificado tuyo (PEM, con la cadena) para HTTPS; va con --tls-key")
	key := fs.String("tls-key", "", "clave del certificado de --tls-cert (PEM)")
	noConfine := fs.Bool("no-confine", false, "deja que los juegos vean el resto del equipo; solo si alguno no funciona confinado (Linux)")
	debug := fs.Bool("debug", false, "registro detallado")
	if err := parse(fs, args); err != nil {
		return err
	}
	dir, err := dataDir(*data, defaultErr)
	if err != nil {
		return err
	}
	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	return app.Run(ctx, app.Config{
		DataDir: dir, Listen: *listen, PublicURL: *public, TrustProxy: *trust, Version: version,
		HTTPS: *https, TLSCert: *cert, TLSKey: *key, NoConfine: *noConfine,
		Log: slog.New(slog.NewTextHandler(errOut, &slog.HandlerOptions{Level: level})),
		Ready: func(addr net.Addr, needsAdmin bool, fingerprint string) {
			if err := update.MarkReady(version); err != nil {
				fmt.Fprintln(errOut, "no se pudo avisar de que ya atiende; actualizar desde el panel no funcionará:", err)
			}
			scheme := "http"
			if fingerprint != "" {
				scheme = "https"
			}
			fmt.Fprintf(out, "Colmena %s está lista en %s://%s\nDatos: %s\nPulsa Ctrl+C para apagarla.\n", version, scheme, addr, dir)
			if fingerprint != "" {
				fmt.Fprintf(out, "\nHuella SHA-256 del certificado: %s\n"+
					"Si el navegador avisa de que no lo conoce, acéptalo solo si enseña esta misma huella.\n", fingerprint)
			}
			if needsAdmin {
				fmt.Fprintf(out, "\nTodavía no hay ningún usuario: abre la página y crea tu cuenta, o cierra Colmena y usa «colmena init» en este equipo.\n"+
					"Hazlo ya: hasta entonces, el primero que llegue a la página se queda con el panel.\n")
			}
		},
	})
}

func initAdmin(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(errOut)
	data, defaultErr := dataFlag(fs)
	username := fs.String("username", "", "nombre de la cuenta (si falta, se pregunta)")
	reset := fs.Bool("reset", false, "cambia la contraseña de un usuario que ya existe")
	noFactor := fs.Bool("disable-2fa", false, "con --reset, quita además su verificación en dos pasos")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *noFactor && !*reset {
		fmt.Fprintln(errOut, "--disable-2fa solo se usa junto con --reset")
		return errUsage
	}
	dir, err := dataDir(*data, defaultErr)
	if err != nil {
		return err
	}
	ask := &prompter{in: bufio.NewReader(in), out: out}
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		ask.terminal = f
	}
	name := *username
	if name == "" {
		if name, err = ask.line("Usuario: "); err != nil {
			return err
		}
	}
	// La contraseña nunca va como opción: quedaría en el historial y en la lista de procesos.
	password, err := ask.password("Contraseña (mínimo 10 caracteres): ")
	if err != nil {
		return err
	}
	if ask.terminal != nil {
		again, err := ask.password("Repítela: ")
		if err != nil {
			return err
		}
		if again != password {
			return errors.New("las contraseñas no coinciden")
		}
	}
	if *reset {
		changed, err := app.ResetPassword(ctx, dir, name, password, *noFactor)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Contraseña de «%s» cambiada; sus sesiones se cerraron.\n", changed)
		if *noFactor {
			fmt.Fprintln(out, "Su verificación en dos pasos quedó desactivada.")
		}
		return nil
	}
	created, err := app.CreateAdmin(ctx, dir, name, password)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Cuenta «%s» creada: es la dueña de este equipo. Ahora ejecuta: colmena serve\n", created)
	return nil
}

func setFolder(ctx context.Context, args []string, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("folder", flag.ContinueOnError)
	fs.SetOutput(errOut)
	data, defaultErr := dataFlag(fs)
	folder := fs.String("set", "", "carpeta para los servidores nuevos; «default» vuelve a la de siempre")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *folder == "" {
		fmt.Fprintln(errOut, "falta --set con la carpeta")
		return errUsage
	}
	dir, err := dataDir(*data, defaultErr)
	if err != nil {
		return err
	}
	if *folder == "default" {
		*folder = ""
	}
	if dir, err = app.SetServersDir(ctx, dir, *folder, version); err != nil {
		return err
	}
	fmt.Fprintf(out, "Los servidores nuevos se guardarán en %s\n", dir)
	return nil
}

func updateSelf(ctx context.Context, args []string, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(errOut)
	service := fs.Bool("service", false, "lo usa colmena-update.service: actualiza, reinicia el servicio y vuelve atrás si falla")
	data := fs.String("data", "/var/lib/colmena", "con --service, la carpeta de datos del servicio")
	if err := parse(fs, args); err != nil {
		return err
	}
	u := update.New(version)
	u.Out = out
	if *service {
		return u.RunService(ctx, *data)
	}
	return u.Run(ctx)
}

// copyDatabase lo usa la actualización con reinicio, siempre con la cuenta del servicio. No sale en la ayuda.
func copyDatabase(ctx context.Context, args []string, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("database", flag.ContinueOnError)
	fs.SetOutput(errOut)
	data, defaultErr := dataFlag(fs)
	save := fs.Bool("save", false, "guarda la base de datos antes de instalar otra versión")
	restore := fs.Bool("restore", false, "devuelve la que se guardó")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *save == *restore {
		fmt.Fprintln(errOut, "falta --save o --restore (solo uno)")
		return errUsage
	}
	dir, err := dataDir(*data, defaultErr)
	if err != nil {
		return err
	}
	act, done := app.SaveDatabase, "Base de datos guardada."
	if *restore {
		act, done = app.RestoreDatabase, "Base de datos devuelta a como estaba."
	}
	if err := act(ctx, dir); err != nil {
		return err
	}
	fmt.Fprintln(out, done)
	return nil
}

// showVersion escribe la versión. Una «colmena update» anterior depende de --check y de lo que escribe: no cambies ni lo
// uno ni lo otro.
func showVersion(ctx context.Context, args []string, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(errOut)
	check := fs.Bool("check", false, "antes comprueba que esta versión arranca, con una carpeta de datos temporal")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *check {
		if err := selfCheck(ctx); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, update.VersionLine(version))
	return nil
}

// selfCheck enciende una Colmena vacía en un puerto libre de este equipo y la apaga en cuanto está lista.
func selfCheck(ctx context.Context) error {
	dir, err := os.MkdirTemp("", "colmena-prueba-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	ready := false
	err = app.Run(ctx, app.Config{
		DataDir: dir, Listen: "127.0.0.1:0", Closed: true, Version: version, Log: slog.New(slog.DiscardHandler),
		Ready: func(net.Addr, bool, string) { ready = true; stop() },
	})
	if err == nil && !ready {
		err = errors.New("no llegó a encenderse")
	}
	return err
}

// prompter pregunta por la terminal o, si no la hay, lee líneas de la entrada estándar.
type prompter struct {
	in       *bufio.Reader
	out      io.Writer
	terminal *os.File
}

func (p *prompter) line(label string) (string, error) {
	fmt.Fprint(p.out, label)
	text, err := p.in.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || text == "") {
		return "", fmt.Errorf("leer la respuesta: %w", err)
	}
	return strings.TrimRight(text, "\r\n"), nil
}

func (p *prompter) password(label string) (string, error) {
	if p.terminal == nil {
		return p.line(label)
	}
	fmt.Fprint(p.out, label)
	secret, err := term.ReadPassword(int(p.terminal.Fd()))
	fmt.Fprintln(p.out)
	if err != nil {
		return "", fmt.Errorf("leer la contraseña: %w", err)
	}
	return string(secret), nil
}
