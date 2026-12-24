// colmena-relay es el relay que cada persona instala en su propio servidor (opcional) para que sus amigos lleguen a los
// servidores de Minecraft de su Colmena sin abrir puertos en casa. La guía está en docs/RELAY.md.
package main

import (
	"cmp"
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
	"time"

	"github.com/skulls562/colmena/internal/tunnel/link"
	"github.com/skulls562/colmena/internal/tunnel/relay"
)

// version se fija al compilar con -ldflags "-X main.version=...".
var version = "0.1.0-dev"

const (
	usage = `colmena-relay: el relay propio de Colmena para Minecraft Java

Uso:
  colmena-relay init --domain juegos.ejemplo.com   Crea la clave y la configuración
  colmena-relay serve                              Atiende a las Colmena y a los jugadores
  colmena-relay code create [--label ...]          Crea un código para emparejar una Colmena
  colmena-relay accounts                           Enseña las cuentas y su consumo
  colmena-relay accounts disable|enable|remove ID  Suspende, admite o borra una cuenta
  colmena-relay accounts set ID [--conns ...]      Cambia los límites de una cuenta
  colmena-relay version                            Muestra la versión

Todas aceptan --data CARPETA (o la variable COLMENA_RELAY_DATA).
Usa «colmena-relay <orden> -h» para ver sus opciones.
`
	dataEnv  = "COLMENA_RELAY_DATA"
	labelMax = 60
	dayTime  = "2006-01-02 15:04"
)

var errUsage = errors.New("uso incorrecto")

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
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

// command es una orden con sus opciones ya preparadas.
type command struct {
	*flag.FlagSet
	data *string
	out  io.Writer
}

func newCommand(name string, out, errOut io.Writer) command {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(errOut)
	return command{fs, fs.String("data", defaultDir(), "carpeta de datos del relay"), out}
}

func defaultDir() string {
	if dir := os.Getenv(dataEnv); dir != "" {
		return dir
	}
	if runtime.GOOS == "linux" {
		return "/var/lib/colmena-relay"
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "colmena-relay"
	}
	return filepath.Join(dir, "colmena-relay")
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

func (c command) open() (*relay.Relay, error) {
	if err := checkOwner(*c.data); err != nil {
		return nil, err
	}
	return relay.Open(*c.data)
}

func run(ctx context.Context, args []string, out, errOut io.Writer) error {
	name := ""
	if len(args) > 0 {
		name, args = args[0], args[1:]
	}
	switch name {
	case "init":
		return initialize(args, out, errOut)
	case "serve":
		return serve(ctx, args, out, errOut)
	case "code":
		if len(args) > 0 && args[0] == "create" {
			return createCode(ctx, args[1:], out, errOut)
		}
	case "accounts":
		return accounts(ctx, args, out, errOut)
	case "version":
		fmt.Fprintf(out, "colmena-relay %s %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return nil
	}
	fmt.Fprint(errOut, usage)
	return errUsage
}

func initialize(args []string, out, errOut io.Writer) error {
	c := newCommand("init", out, errOut)
	defaults := relay.Defaults("")
	domain := c.String("domain", "", "dominio con comodín para los jugadores, p. ej. juegos.ejemplo.com (obligatorio)")
	public := c.String("public", "", "dirección a la que se conecta Colmena (por defecto relay.<dominio>:7443)")
	control := c.String("control", defaults.Control, "dónde escuchar a las Colmena")
	game := c.String("game", defaults.Game, "dónde escuchar a los jugadores")
	if err := c.parse(args); err != nil {
		return err
	}
	if *domain == "" {
		fmt.Fprintln(errOut, "falta --domain")
		return errUsage
	}
	cfg := relay.Defaults(strings.ToLower(strings.TrimSuffix(*domain, ".")))
	cfg.Public, cfg.Control, cfg.Game = cmp.Or(*public, cfg.Public), *control, *game
	if err := relay.Init(*c.data, cfg); err != nil {
		return err
	}
	fmt.Fprintf(out, "Relay creado en %s\n  Jugadores: <nombre>.%s\n  Colmena se conecta a: %s\n"+
		"Guarda una copia de esa carpeta: si se pierde su clave, hay que emparejar otra vez todas las cuentas.\n", *c.data, cfg.Domain, cfg.Public)
	return nil
}

func serve(ctx context.Context, args []string, out, errOut io.Writer) error {
	c := newCommand("serve", out, errOut)
	if err := c.parse(args); err != nil {
		return err
	}
	r, err := c.open()
	if err != nil {
		return err
	}
	defer r.Close()
	return r.Serve(ctx, relay.Options{
		Log: slog.New(slog.NewTextHandler(errOut, nil)),
		Ready: func(control, game net.Addr) {
			fmt.Fprintf(out, "colmena-relay %s listo: Colmena en %s, jugadores en %s, dominio *.%s\n", version, control, game, r.Domain)
		},
	})
}

// limitFlags añade las opciones de límites, con los valores de from.
func limitFlags(c command, from relay.Limits) *relay.Limits {
	l := from
	c.IntVar(&l.Tunnels, "tunnels", from.Tunnels, "túneles (nombres) de la cuenta")
	c.IntVar(&l.Conns, "conns", from.Conns, "jugadores a la vez entre todos sus túneles")
	c.IntVar(&l.PerIP, "per-ip", from.PerIP, "conexiones a la vez desde una misma dirección")
	c.IntVar(&l.KBps, "kbps", from.KBps, "ancho de banda en KB/s, sumando los dos sentidos")
	return &l
}

// configured abre el relay para leer algo antes de preparar las opciones.
func configured(args []string) (dir string) {
	for i, a := range args {
		name, value, has := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if name != "data" || !strings.HasPrefix(a, "-") {
			continue
		}
		if has {
			return value
		}
		if i+1 < len(args) {
			return args[i+1]
		}
	}
	return defaultDir()
}

func createCode(ctx context.Context, args []string, out, errOut io.Writer) error {
	limits := relay.Defaults("").Account
	if cfg, err := relay.ReadConfig(configured(args)); err == nil {
		limits = cfg.Account
	}
	c := newCommand("code create", out, errOut)
	label := c.String("label", "", "para quién es, solo para reconocer la cuenta")
	lasts := c.Duration("expires", time.Hour, "cuánto dura el código, de 1m a 168h")
	l := limitFlags(c, limits)
	if err := c.parse(args); err != nil {
		return err
	}
	if len(*label) > labelMax || strings.ContainsAny(*label, "\n\r\t") {
		return fmt.Errorf("la etiqueta debe caber en una línea de %d caracteres", labelMax)
	}
	r, err := c.open()
	if err != nil {
		return err
	}
	defer r.Close()
	code, err := r.NewCode(ctx, *label, *l, *lasts)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Código de emparejamiento (sirve una vez, vence en %s). Pégalo entero en Colmena:\n\n%s\n\n"+
		"Quien lo tenga puede usar tu relay: mándalo por un canal privado.\n", *lasts, code)
	return nil
}

func accounts(ctx context.Context, args []string, out, errOut io.Writer) error {
	action, id := "list", ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action, args = args[0], args[1:]
		if action != "list" {
			if len(args) == 0 || strings.HasPrefix(args[0], "-") {
				fmt.Fprintln(errOut, "falta el identificador de la cuenta")
				return errUsage
			}
			id, args = args[0], args[1:]
		}
	}
	c := newCommand("accounts "+action, out, errOut)
	var do func(*relay.Relay) error
	switch action {
	case "list":
		do = func(r *relay.Relay) error { return list(ctx, r, out) }
	case "disable", "enable":
		do = func(r *relay.Relay) error { return r.Disable(ctx, id, action == "disable") }
	case "remove":
		do = func(r *relay.Relay) error { return r.Remove(ctx, id) }
	case "set":
		return setLimits(ctx, c, id, args)
	default:
		fmt.Fprint(errOut, usage)
		return errUsage
	}
	if err := c.parse(args); err != nil {
		return err
	}
	r, err := c.open()
	if err != nil {
		return err
	}
	defer r.Close()
	if err := do(r); err != nil || action == "list" {
		return err
	}
	fmt.Fprintln(out, "Hecho. Si el relay está en marcha, lo aplica en unos segundos.")
	return nil
}

func setLimits(ctx context.Context, c command, id string, args []string) error {
	dir := configured(args)
	if err := checkOwner(dir); err != nil {
		return err
	}
	r, err := relay.Open(dir)
	if err != nil {
		return err
	}
	defer r.Close()
	all, err := r.Accounts(ctx)
	if err != nil {
		return err
	}
	var now relay.Limits
	for _, a := range all {
		if a.ID == id {
			now = a.Limits
		}
	}
	l := limitFlags(c, now)
	if err := c.parse(args); err != nil {
		return err
	}
	if err := r.SetLimits(ctx, id, *l); err != nil {
		return err
	}
	fmt.Fprintln(c.out, "Hecho. Si el relay está en marcha, lo aplica en unos segundos.")
	return nil
}

func list(ctx context.Context, r *relay.Relay, out io.Writer) error {
	all, err := r.Accounts(ctx)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Fprintln(out, "Todavía no hay cuentas. Crea un código con «colmena-relay code create».")
		return nil
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "CUENTA\tETIQUETA\tESTADO\tTÚNELES\tLÍMITES\tCONEXIONES (%d DÍAS)\tMB\tÚLTIMA VEZ\n", r.KeepDays)
	for _, a := range all {
		state := "activa"
		if a.Disabled {
			state = "suspendida"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d túneles, %d jugadores, %d por IP, %d KB/s\t%d\t%.1f\t%s\n", a.ID, cmp.Or(a.Label, "-"), state, cmp.Or(strings.Join(a.Names, ","), "-"),
			a.Limits.Tunnels, a.Limits.Conns, a.Limits.PerIP, a.Limits.KBps, a.Players, float64(a.In+a.Out)/(1<<20), a.LastSeen.Local().Format(dayTime))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nLos jugadores escriben: %s\n", link.PlayerAddress("<nombre>", r.Domain, r.PlayerPort()))
	return nil
}
