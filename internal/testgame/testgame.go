// Package testgame es un servidor de juego falso. Imprime líneas con niveles,
// acepta comandos por la entrada estándar, simula jugadores y se cierra limpio con
// "stop". Sirve para probar Colmena de verdad sin descargar ningún juego.
//
// Vive dentro del propio ejecutable como subcomando oculto "testgame".
package testgame

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Subcommand es el primer argumento que activa el juego falso.
const Subcommand = "testgame"

// Códigos de salida.
const (
	exitOK    = 0
	exitUsage = 2
	// ExitCrash es el código con el que termina al simular una caída.
	ExitCrash = 42
)

var botNames = []string{"Ana", "Leo", "Mar", "Nico", "Sol", "Teo", "Uma", "Ivo"}

// MaybeRun ejecuta el juego y termina el proceso si se pidió por argumentos. Debe
// llamarse al principio de main (y de TestMain en las pruebas que lo lanzan).
func MaybeRun() {
	if len(os.Args) > 1 && os.Args[1] == Subcommand {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := Run(ctx, os.Args[2:], os.Stdin, os.Stdout)
		cancel()
		os.Exit(code)
	}
}

type options struct {
	port, maxPlayers, bots int
	motd, token            string
	startup, crashAfter    time.Duration
	saveDelay              time.Duration
	hang, idle             bool
}

func parseOptions(args []string, out io.Writer) (options, error) {
	var o options
	fs := flag.NewFlagSet(Subcommand, flag.ContinueOnError)
	fs.SetOutput(out)
	fs.IntVar(&o.port, "port", 27500, "puerto que anuncia (no lo abre)")
	fs.IntVar(&o.maxPlayers, "max-players", 8, "jugadores máximos")
	fs.IntVar(&o.bots, "bots", 0, "jugadores simulados")
	fs.StringVar(&o.motd, "motd", "Hola", "mensaje de bienvenida")
	fs.StringVar(&o.token, "token", "", "secreto de mentira")
	fs.DurationVar(&o.startup, "startup", 200*time.Millisecond, "lo que tarda en estar listo")
	fs.DurationVar(&o.crashAfter, "crash-after", 0, "se cae solo tras este tiempo")
	fs.DurationVar(&o.saveDelay, "save-delay", 0, "lo que tarda en guardar el mundo")
	fs.BoolVar(&o.hang, "hang", false, "ignora stop y Ctrl+C")
	fs.BoolVar(&o.idle, "idle", false, "no hace nada (proceso hijo)")
	return o, fs.Parse(args)
}

type game struct {
	mu      sync.Mutex
	out     io.Writer
	opts    options
	players []string
	ballast [][]byte
}

// Run ejecuta el juego hasta que reciba "stop", se cancele ctx o se caiga.
func Run(ctx context.Context, args []string, in io.Reader, out io.Writer) int {
	opts, err := parseOptions(args, out)
	if err != nil {
		return exitUsage
	}
	if opts.idle {
		time.Sleep(time.Hour)
		return exitOK
	}
	g := &game{out: out, opts: opts}
	g.log("INFO", "Cargando el mundo de prueba")
	g.log("DEBUG", "Semilla fija para pruebas")
	time.Sleep(opts.startup)
	g.log("WARN", "Esto es un servidor falso")
	g.log("INFO", fmt.Sprintf("%s. Servidor listo en el puerto %d", opts.motd, opts.port))

	lines := make(chan string)
	go readLines(in, lines)
	return g.loop(ctx, lines)
}

func readLines(in io.Reader, lines chan<- string) {
	defer close(lines)
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		lines <- strings.TrimSpace(sc.Text())
	}
}

func (g *game) loop(ctx context.Context, lines <-chan string) int {
	var crash <-chan time.Time
	if g.opts.crashAfter > 0 {
		crash = time.After(g.opts.crashAfter)
	}
	tick := time.NewTicker(1500 * time.Millisecond)
	defer tick.Stop()
	interrupted := ctx.Done()
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				lines = nil // sin consola: sigue vivo, como muchos servidores reales
				continue
			}
			if code, done := g.command(line); done {
				return code
			}
		case <-interrupted:
			if g.opts.hang {
				interrupted = nil
				g.log("WARN", "Ignoro la señal de cierre")
				continue
			}
			g.log("INFO", "Señal de cierre recibida")
			return g.shutdown()
		case <-crash:
			g.log("ERROR", "Fallo simulado")
			return ExitCrash
		case <-tick.C:
			g.bots()
		}
	}
}

func (g *game) command(line string) (code int, done bool) {
	name, rest, _ := strings.Cut(line, " ")
	switch name {
	case "":
	case "stop":
		if g.opts.hang {
			g.log("WARN", "Ignoro la orden de cierre")
			return 0, false
		}
		return g.shutdown(), true
	case "crash":
		g.log("ERROR", "Fallo simulado")
		return ExitCrash, true
	case "say":
		g.log("INFO", "<Servidor> "+rest)
	case "save":
		g.save(rest)
	case "join":
		g.join(rest)
	case "leave":
		g.leave(rest)
	case "mem":
		g.allocate(rest)
	case "child":
		g.child()
	case "burn":
		go burn(5 * time.Second)
		g.log("INFO", "Quemando CPU")
	case "token":
		g.log("INFO", "El token es "+g.opts.token)
	default:
		g.log("WARN", "Orden desconocida: "+name)
	}
	return 0, false
}

func (g *game) shutdown() int {
	g.log("INFO", "Guardando el mundo")
	time.Sleep(50 * time.Millisecond)
	g.log("INFO", "Servidor cerrado")
	return exitOK
}

func (g *game) log(level, text string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	fmt.Fprintf(g.out, "[%s] [%s] %s\n", time.Now().Format(time.TimeOnly), level, text)
}

// save escribe la partida en la carpeta de trabajo, como haría un juego de verdad.
func (g *game) save(text string) {
	time.Sleep(g.opts.saveDelay)
	err := os.MkdirAll("mundo", 0o750)
	if err == nil {
		err = os.WriteFile("mundo/partida.txt", []byte(text+"\n"), 0o640)
	}
	if err != nil {
		g.log("ERROR", "No se pudo guardar: "+err.Error())
		return
	}
	g.log("INFO", "Mundo guardado")
}

func (g *game) join(name string) {
	if name == "" || len(g.players) >= g.opts.maxPlayers {
		g.log("WARN", "No cabe nadie más")
		return
	}
	g.players = append(g.players, name)
	g.log("INFO", name+" entró al mundo")
	g.status()
}

func (g *game) leave(name string) {
	for i, p := range g.players {
		if p == name {
			g.players = append(g.players[:i], g.players[i+1:]...)
			g.log("INFO", name+" salió del mundo")
			g.status()
			return
		}
	}
	g.log("WARN", "No está conectado: "+name)
}

func (g *game) status() {
	g.log("INFO", fmt.Sprintf("Jugadores: %d/%d", len(g.players), g.opts.maxPlayers))
}

func (g *game) bots() {
	if g.opts.bots == 0 {
		return
	}
	limit := min(g.opts.bots, g.opts.maxPlayers, len(botNames))
	name := botNames[rand.IntN(limit)]
	for _, p := range g.players {
		if p != name {
			continue
		}
		if rand.IntN(3) == 0 {
			g.leave(name)
		} else {
			g.log("INFO", "<"+name+"> ¿alguien tiene madera?")
		}
		return
	}
	g.join(name)
}

func (g *game) allocate(arg string) {
	mb, err := strconv.Atoi(arg)
	if err != nil || mb < 1 {
		g.log("WARN", "Uso: mem <MB>")
		return
	}
	for range mb {
		block := make([]byte, 1<<20)
		for i := 0; i < len(block); i += 4096 {
			block[i] = 1 // toca la página para que cuente como memoria usada
		}
		g.ballast = append(g.ballast, block)
	}
	g.log("INFO", fmt.Sprintf("Reservados %d MB", mb))
}

// child lanza un subproceso que no hace nada, para comprobar que Colmena cierra el
// árbol completo.
func (g *game) child() {
	exe, err := os.Executable()
	if err != nil {
		g.log("ERROR", err.Error())
		return
	}
	cmd := exec.Command(exe, Subcommand, "--idle")
	if err := cmd.Start(); err != nil {
		g.log("ERROR", err.Error())
		return
	}
	g.log("INFO", fmt.Sprintf("Proceso hijo %d", cmd.Process.Pid))
}

func burn(d time.Duration) {
	end := time.Now().Add(d)
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Go(func() {
			for time.Now().Before(end) {
			}
		})
	}
	wg.Wait()
}
