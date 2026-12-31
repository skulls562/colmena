// colmena-bot es la central de un bot de Discord compartido: tiene el token y reparte cada orden a la Colmena de quien la
// escribió. Cada Colmena se conecta hacia fuera a esta. Solo escucha en este equipo.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/discord/hub"
)

// version se fija al compilar con -ldflags "-X main.version=...".
var version = "0.1.0-dev"

const (
	usage = `colmena-bot: la central de un bot de Discord compartido por varias Colmena

Uso:
  colmena-bot init --address wss://equipo.red.ts.net/colmena   Crea la clave y la configuración
  colmena-bot info                                             Enseña la dirección y la clave pública
  colmena-bot serve [--token-file ARCHIVO]                     Atiende a Discord y a las Colmena
  colmena-bot accounts                                         Enseña las Colmena vinculadas
  colmena-bot accounts disable|enable|remove ID                Suspende, admite u olvida una Colmena
  colmena-bot unlink PERSONA                                   Desvincula a alguien, por su id de Discord
  colmena-bot block|unblock PERSONA                            Deja de atender a alguien, o vuelve a hacerlo
  colmena-bot version                                          Muestra la versión

Todas aceptan --data CARPETA (o la variable COLMENA_BOT_DATA).
El token del bot solo se lee de un archivo: nunca como opción ni en una variable.
`
	dataEnv = "COLMENA_BOT_DATA"
	dayTime = "2006-01-02 15:04"

	// exitConfig dice a systemd que no sirve volver a arrancar hasta que alguien cambie algo (EX_CONFIG): insistir con
	// un token que no vale hace que Discord bloquee el equipo.
	exitConfig = 78
)

var errUsage = errors.New("uso incorrecto")

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	cancel()
	if err != nil && !errors.Is(err, flag.ErrHelp) && !errors.Is(err, errUsage) {
		fmt.Fprintln(os.Stderr, "Error:", err)
	}
	os.Exit(exitCode(err))
}

func exitCode(err error) int {
	switch {
	case err == nil || errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errUsage):
		return 2
	case errors.Is(err, discord.ErrToken) || errors.Is(err, discord.ErrRefused):
		return exitConfig
	}
	return 1
}

// command es una orden con sus opciones ya preparadas.
type command struct {
	*flag.FlagSet
	data *string
}

func newCommand(name string, errOut io.Writer) command {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(errOut)
	return command{fs, fs.String("data", defaultDir(), "carpeta de datos de la central")}
}

func defaultDir() string {
	if dir := os.Getenv(dataEnv); dir != "" {
		return dir
	}
	if runtime.GOOS == "linux" {
		return "/var/lib/colmena-bot"
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "colmena-bot"
	}
	return filepath.Join(dir, "colmena-bot")
}

// parse lee las opciones; el propio FlagSet ya explica los errores.
func (c command) parse(args []string) error {
	if err := c.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errUsage
	}
	if c.NArg() > 0 {
		fmt.Fprintln(c.Output(), "argumento de más:", c.Arg(0))
		return errUsage
	}
	return nil
}

func (c command) open() (*hub.Hub, error) {
	if err := checkOwner(*c.data); err != nil {
		return nil, err
	}
	return hub.Open(*c.data)
}

func run(ctx context.Context, args []string, out, errOut io.Writer) error {
	name := ""
	if len(args) > 0 {
		name, args = args[0], args[1:]
	}
	switch name {
	case "init":
		return initialize(args, out, errOut)
	case "info":
		return manage(name, args, errOut, func(h *hub.Hub) error { return info(h, out) })
	case "serve":
		return serve(ctx, args, out, errOut)
	case "accounts":
		action := "list"
		if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			action, args = args[0], args[1:]
		}
		switch action {
		case "list":
			return manage("accounts", args, errOut, func(h *hub.Hub) error { return list(ctx, h, out) })
		case "disable", "enable":
			return manageOne("accounts "+action, args, out, errOut, func(h *hub.Hub, id string) error { return h.Disable(ctx, id, action == "disable") })
		case "remove":
			return manageOne("accounts remove", args, out, errOut, func(h *hub.Hub, id string) error { return h.Remove(ctx, id) })
		}
	case "unlink":
		return manageOne(name, args, out, errOut, func(h *hub.Hub, id string) error { return h.Unlink(ctx, id) })
	case "block":
		return manageOne(name, args, out, errOut, func(h *hub.Hub, id string) error { return h.Block(ctx, id) })
	case "unblock":
		return manageOne(name, args, out, errOut, func(h *hub.Hub, id string) error { return h.Unblock(ctx, id) })
	case "version":
		fmt.Fprintf(out, "colmena-bot %s %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return nil
	}
	fmt.Fprint(errOut, usage)
	return errUsage
}

func initialize(args []string, out, errOut io.Writer) error {
	c := newCommand("init", errOut)
	address := c.String("address", "", "dirección pública, como wss://equipo.red.ts.net/colmena (obligatoria)")
	listen := c.String("listen", hub.DefaultListen, "dónde escuchar, siempre en este equipo")
	if err := c.parse(args); err != nil {
		return err
	}
	if *address == "" {
		fmt.Fprintln(errOut, "falta --address")
		return errUsage
	}
	if err := hub.Init(*c.data, hub.Config{Address: *address, Listen: *listen}); err != nil {
		return err
	}
	h, err := c.open()
	if err != nil {
		return err
	}
	defer h.Close()
	fmt.Fprintf(out, "Central creada en %s\n  Dirección:     %s\n  Clave pública: %s\n"+
		"Las Colmena necesitan las dos. Guarda una copia de esa carpeta: si se pierde su clave, hay que cambiarla en todas.\n"+
		"Antes de arrancar, guarda el token del bot en %s, con permisos 600.\n",
		*c.data, h.Address, h.PublicKey(), filepath.Join(*c.data, tokenName))
	return nil
}

// info enseña lo que hay que darle a cada Colmena.
func info(h *hub.Hub, out io.Writer) error {
	_, err := fmt.Fprintf(out, "Dirección:     %s\nClave pública: %s\n", h.Address, h.PublicKey())
	return err
}

func serve(ctx context.Context, args []string, out, errOut io.Writer) error {
	c := newCommand("serve", errOut)
	file := c.String("token-file", "", "archivo con el token del bot (por defecto, "+tokenName+" en la carpeta de datos)")
	if err := c.parse(args); err != nil {
		return err
	}
	h, err := c.open()
	if err != nil {
		return err
	}
	defer h.Close()
	name := *file
	if name == "" {
		name = tokenFile(*c.data)
	}
	token, err := readToken(name)
	if err != nil {
		return err
	}
	return h.Serve(ctx, hub.Options{
		Token: token, Version: version, Log: slog.New(slog.NewTextHandler(errOut, nil)),
		Ready: func(at net.Addr) {
			fmt.Fprintf(out, "colmena-bot %s listo en %s, como %s\n  Clave pública: %s\n", version, at, h.Address, h.PublicKey())
		},
	})
}

func manage(name string, args []string, errOut io.Writer, do func(*hub.Hub) error) error {
	c := newCommand(name, errOut)
	if err := c.parse(args); err != nil {
		return err
	}
	h, err := c.open()
	if err != nil {
		return err
	}
	defer h.Close()
	return do(h)
}

// manageOne es manage para las órdenes que piden un identificador.
func manageOne(name string, args []string, out, errOut io.Writer, do func(*hub.Hub, string) error) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(errOut, "falta el identificador")
		return errUsage
	}
	err := manage(name, args[1:], errOut, func(h *hub.Hub) error { return do(h, args[0]) })
	if err == nil {
		fmt.Fprintln(out, "Hecho. Si la central está en marcha, ya lo aplica.")
	}
	return err
}

func list(ctx context.Context, h *hub.Hub, out io.Writer) error {
	all, err := h.Accounts(ctx)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Fprintln(out, "Todavía no hay ninguna Colmena vinculada.")
		return nil
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "COLMENA\tESTADO\tPERSONAS\tDESDE\tÚLTIMA CONEXIÓN")
	for _, a := range all {
		state := "activa"
		if a.Disabled {
			state = "suspendida"
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\n", a.ID, state, a.People, a.CreatedAt.Format(dayTime), a.LastSeen.Format(dayTime))
	}
	return w.Flush()
}
