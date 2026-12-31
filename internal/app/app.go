// Package app une todas las piezas de Colmena y las mantiene en marcha.
package app

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/skulls562/colmena/internal/api"
	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/firewall"
	"github.com/skulls562/colmena/internal/gate"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/listen"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/heads"
	"github.com/skulls562/colmena/internal/mc/items"
	"github.com/skulls562/colmena/internal/mc/library"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/restart"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/textures"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/netguard"
	"github.com/skulls562/colmena/internal/playit"
	"github.com/skulls562/colmena/internal/push"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/internal/tunnel"
	"github.com/skulls562/colmena/internal/update"
	"github.com/skulls562/colmena/templates"
	"github.com/skulls562/colmena/web"
)

const (
	// DefaultListen solo acepta conexiones de este equipo.
	DefaultListen = "127.0.0.1:8420"

	dataDirPerm     = 0o700
	auditRetention  = 90 * 24 * time.Hour
	cleanEvery      = time.Hour
	shutdownTimeout = 60 * time.Second
	httpDrain       = 5 * time.Second
	// httpGrace es lo que se espera, ya cortadas, a las peticiones que no se dejan cortar.
	httpGrace = 15 * time.Second
)

// Config es lo que se decide al arrancar.
type Config struct {
	DataDir   string
	Listen    string
	PublicURL string
	// TrustProxy usa el X-Forwarded-For de un proxy de este equipo.
	TrustProxy bool
	// HTTPS cifra con un certificado propio; TLSCert y TLSKey usan el del dueño y ya lo activan.
	HTTPS           bool
	TLSCert, TLSKey string
	// NoConfine deja a los juegos ver el resto del equipo, como antes de tener Landlock.
	NoConfine bool
	// Closed arranca sin atender a nadie. Es para probar que una versión enciende: sin cuentas todavía, el primero que
	// llegara a esa Colmena de un momento se quedaría con ella, y con los permisos de quien la prueba.
	Closed  bool
	Version string
	Log     *slog.Logger
	// Ready se llama con la dirección real cuando ya se aceptan conexiones. needsAdmin avisa de que todavía no hay
	// ningún usuario y fingerprint es la huella del certificado propio, vacía sin HTTPS.
	Ready func(addr net.Addr, needsAdmin bool, fingerprint string)
}

// DefaultDataDir es la carpeta de datos habitual del sistema.
func DefaultDataDir() (string, error) {
	if runtime.GOOS == "windows" {
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			return filepath.Join(dir, "Colmena"), nil
		}
	} else if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "colmena"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no se pudo decidir la carpeta de datos; usa --data: %w", err)
	}
	return filepath.Join(home, ".local", "share", "colmena"), nil
}

// core son las piezas que comparten «serve» e «init».
type core struct {
	dir   string
	store *store.Store
	auth  *auth.Service
	// warning avisa al dueño de que otras cuentas del equipo pueden entrar en la carpeta de datos.
	warning string
	unlock  func()
}

func (c *core) close() {
	c.store.Close()
	c.unlock()
}

// open abre la carpeta de datos después de tomar su candado, siempre: abrir la base ya la migra, y no se puede migrar ni
// cambiar bajo los pies de otro Colmena.
func open(dataDir string, log *slog.Logger) (_ *core, err error) {
	dir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, dataDirPerm); err != nil {
		return nil, fmt.Errorf("crear la carpeta de datos: %w", err)
	}
	// Versiones anteriores dejaban aquí un código de configuración; ya no existe y, sin borrarlo, la carpeta
	// parecería tener cosas ajenas.
	_ = os.Remove(filepath.Join(dir, "codigo-inicial.txt"))
	// Antes de crear nada dentro: los archivos nuevos heredan los permisos de la carpeta.
	warning, reason := protectDataDir(dir)
	unlock, err := lockDir(dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			unlock()
		}
	}()
	key, err := auth.LoadKey(filepath.Join(dir, "session.key"))
	if err != nil {
		return nil, err
	}
	db, err := store.Open(filepath.Join(dir, "colmena.db"))
	if err != nil {
		return nil, err
	}
	if n, err := db.Ownerless(context.Background()); err != nil {
		log.Warn("no se pudo comprobar de quién es cada servidor", "error", err)
	} else if n > 0 {
		log.Warn("hay servidores sin dueño: no los ve nadie hasta que se cree la primera cuenta", "servidores", n)
	}
	accounts, err := auth.New(db, key, auth.DefaultParams)
	if err != nil {
		db.Close()
		return nil, err
	}
	fileWarning, fileReason := protectDataFiles(dir)
	if warning = cmp.Or(warning, fileWarning); warning != "" {
		log.Warn(warning, "folder", dir, "error", cmp.Or(reason, fileReason))
	}
	return &core{dir, db, accounts, warning, unlock}, nil
}

// CreateAdmin crea la primera cuenta, la dueña del equipo («colmena init»), con Colmena cerrada.
func CreateAdmin(ctx context.Context, dataDir, username, password string) (string, error) {
	c, err := open(dataDir, slog.Default())
	if err != nil {
		return "", err
	}
	defer c.close()
	u, err := c.auth.Setup(ctx, username, password)
	return u.Username, err
}

// ResetPassword cambia, con Colmena cerrada, la contraseña de una cuenta y cierra sus sesiones; con dropFactor
// también quita su verificación en dos pasos. Solo se ofrece desde la terminal: quien puede
// escribir en la carpeta de datos ya es el dueño.
func ResetPassword(ctx context.Context, dataDir, username, password string, dropFactor bool) (string, error) {
	c, err := open(dataDir, slog.Default())
	if err != nil {
		return "", err
	}
	defer c.close()
	u, err := c.store.UserByName(ctx, strings.ToLower(strings.TrimSpace(username)))
	if errors.Is(err, store.ErrNotFound) {
		return "", errors.New("no hay ningún usuario con ese nombre")
	}
	if err != nil {
		return "", err
	}
	if u, err = c.auth.SetPassword(ctx, u.ID, password); err != nil {
		return "", err
	}
	if err := discord.UnlinkAll(context.WithoutCancel(ctx), c.store, u.ID); err != nil {
		return "", err
	}
	if dropFactor {
		if _, err := c.auth.ResetTOTP(ctx, u.ID); err != nil && !fault.Is(err, fault.KindConflict) {
			return "", err // Conflict: no tenía, que es lo que se pide
		}
	}
	return u.Username, nil
}

// SetServersDir elige la carpeta de los servidores nuevos con Colmena cerrada («colmena folder»), con las mismas
// comprobaciones que el panel. Lo usan los instaladores. Devuelve la que queda.
func SetServersDir(ctx context.Context, dataDir, folder, version string) (string, error) {
	log := slog.New(slog.DiscardHandler)
	c, err := open(dataDir, log)
	if err != nil {
		return "", err
	}
	defer c.close()
	games, err := newGames(ctx, c, Config{Version: version, Log: log}, 0)
	if err != nil {
		return "", err
	}
	if err := games.manager.SetServersDir(ctx, folder); err != nil {
		return "", err
	}
	api.Audit(c.store, log, "", "(terminal)", "settings.folders", "", folder, nil)
	dir, _ := games.manager.ServersDir()
	return dir, nil
}

// Run atiende hasta que ctx se cancele; entonces apaga los juegos de forma limpia.
func Run(ctx context.Context, cfg Config) error {
	public, err := parsePublicURL(cfg.PublicURL)
	if err != nil {
		return err
	}
	listener, err := listenTCP(ctx, listen.Addr(cmp.Or(cfg.Listen, DefaultListen)))
	if err != nil {
		return fmt.Errorf("no se pudo escuchar en %s (¿ya hay otro Colmena abierto?): %w", cfg.Listen, err)
	}
	defer listener.Close()
	c, err := open(cfg.DataDir, cfg.Log)
	if err != nil {
		return err
	}
	defer c.close()
	addr, _ := listener.Addr().(*net.TCPAddr)
	certs, err := newCertificates(cfg, c.dir, addr.IP, public)
	if err != nil {
		return err
	}
	if err := checkPublicScheme(public, certs != nil); err != nil {
		return err
	}
	games, err := newGames(ctx, c, cfg, addr.Port)
	if err != nil {
		return err
	}
	manager := games.manager
	notices := push.New(push.Options{Store: c.store, Sealer: c.auth, Log: cfg.Log, Name: manager.Name, Allowed: api.NoticeAllowed(c.auth)})
	// El doctor vigila la consola de los servidores de Minecraft y lleva el historial de jugadores.
	tracker := players.NewTracker(c.store, cfg.Log)
	bot := api.NewDiscord(api.DiscordOptions{Store: c.store, Auth: c.auth, Manager: manager, Players: tracker, Log: cfg.Log, Version: cfg.Version, Hub: discord.CompiledHub()})
	jobs, err := newJobs(ctx, c, cfg.Log, manager, notices, bot.Observe)
	if err != nil {
		return err
	}
	access, err := api.NewAccess(ctx, games.gate, manager, notices, tunnel.Options{Store: c.store, Sealer: c.auth, Log: cfg.Log})
	if err != nil {
		return err
	}
	copies, err := cloud.New(cloud.Options{
		Store: c.store, Sealer: c.auth, Accounts: c.auth, Backups: jobs.backups, Manager: manager, Tasks: jobs.tasks,
		Log: cfg.Log, Dir: filepath.Join(c.dir, "cloud"),
		Audit: func(user, action, target, detail string, err error) {
			api.Audit(c.store, cfg.Log, "", user, action, target, detail, err)
		},
		Connect: (&cloud.Rclone{
			Dir: filepath.Join(c.dir, "cloud", "rclone"), Fetch: games.installer, Backend: cloud.DriveBackend(c.auth.DriveToken),
		}).Connect,
	})
	if err != nil {
		return err
	}
	sync, err := newSync(ctx, c, cfg.Log, manager, jobs, copies, games.minecraft)
	if err != nil {
		return err
	}
	loans, err := newLoans(ctx, c, cfg.Log, manager, jobs, sync)
	if err != nil {
		return err
	}
	ui, err := web.FS()
	if err != nil {
		return err
	}
	live, stopLive := context.WithCancel(context.Background())
	defer stopLive()
	watcher := doctor.New(doctor.Options{
		Host: doctor.FromManager(manager), Settings: c.store, Sinks: []doctor.Sink{tracker}, Log: cfg.Log,
		Audit: func(user, action, target, detail string, err error) {
			api.Audit(c.store, cfg.Log, "", user, action, target, detail, err)
		},
	})
	var wall api.Firewall
	if f := firewall.New(c.dir); f != nil {
		wall = f
	}
	updates := &update.Checker{Updater: update.New(cfg.Version)}
	handler, err := api.New(api.Options{
		Firewall: wall, ShowTestTemplate: os.Getenv("COLMENA_DEV") == "1",
		Doctor: watcher, Tracker: tracker,
		Manager: manager, Auth: c.auth, Store: c.store, Catalog: games.catalog, UI: ui, Log: cfg.Log,
		Version: cfg.Version, PublicURL: public, TrustProxy: cfg.TrustProxy, TLS: certs != nil, Context: live,
		Tasks: jobs.tasks, Backups: jobs.backups, Cloud: copies, Sync: sync, Loans: loans, Schedules: jobs.schedules, Minecraft: games.minecraft, Library: games.library, Access: access, Restarts: jobs.restarts, Push: notices,
		Warning: c.warning, Confinement: games.isolator.Confinement(), RequireConfined: games.requireConfined,
		Updates:  updates,
		Discord:  bot,
		Textures: games.textures,
		Heads:    heads.New(heads.Options{Dir: filepath.Join(c.dir, "cache", "cabezas"), UserAgent: "Colmena/" + cfg.Version + " (+https://github.com/skulls562/colmena)", Context: live, Log: cfg.Log}),
		Items:    games.items, Folders: newFolders(), DataDir: c.dir, Playit: games.playit,
	})
	if err != nil {
		return err
	}
	fingerprint := ""
	if certs != nil {
		listener, fingerprint = tls.NewListener(listener, certs.config()), certs.fingerprint()
	} else if !addr.IP.IsLoopback() {
		cfg.Log.Warn("Colmena acepta conexiones de la red sin cifrar; usa --https en tu red, y desde Internet un proxy con HTTPS", "listen", addr.String())
	}
	inside := &counted{Handler: handler}
	server := &http.Server{
		Handler: inside, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10,
		ErrorLog: slog.NewLogLogger(cfg.Log.Handler(), slog.LevelDebug),
	}
	if cfg.Closed {
		server.Handler = http.NotFoundHandler()
	}
	if open, err := handler.SignupOpen(ctx); err != nil {
		return err
	} else if open && (public != nil || !addr.IP.IsLoopback()) {
		cfg.Log.Warn("cualquiera que llegue a la página puede crear una cuenta y ejecutar servidores en este equipo; se cierra en Administración, Seguridad", "listen", addr.String())
	}
	hasUsers, err := c.store.HasUsers(ctx)
	if err != nil {
		return err
	}
	// Antes de aceptar peticiones y de encender nada: termina o deshace lo que un apagón dejó a medias.
	jobs.backups.Recover(ctx)
	resume := handler.Recover(ctx)
	watcher.Start(live)
	sync.Run()
	manager.Boot()
	if !cfg.Closed {
		bot.Start(ctx)
	}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	go clean(live, c.store, cfg.Log)
	if resume != nil {
		resume()
	}
	access.Tunnel.Start()
	views := manager.List()
	ids := make([]string, len(views))
	for i, v := range views {
		ids[i] = v.ID
	}
	games.playit.Resume(live, ids)
	jobs.schedules.Run()
	if cfg.Ready != nil {
		cfg.Ready(addr, !hasUsers, fingerprint)
	}

	select {
	case err = <-failed:
		err = fmt.Errorf("el servidor web se detuvo: %w", err)
	case <-ctx.Done():
		cfg.Log.Info("apagando: se cierran los servidores de juego")
	}
	down, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	// Primero, que no llegue ninguna orden mientras se apaga: ni por Discord ni por la web. Si no, se podría encender algo
	// que ya nadie apaga o cambiar archivos mientras se sube lo último.
	bot.Shutdown()
	stopLive()
	err = errors.Join(err, closeWeb(server, inside, httpDrain, httpGrace))
	updates.Shutdown()
	watcher.Stop()
	jobs.schedules.Shutdown()
	jobs.restarts.Shutdown()
	sync.Shutdown()
	jobs.tasks.Shutdown()
	access.Tunnel.Stop()
	games.playit.Shutdown()
	manager.Shutdown(down)
	sync.Finish(down) // con lo que quede del minuto; lo que falte se sube al volver a abrir
	games.gate.Shutdown(down)
	notices.Shutdown()
	return err
}

// counted lleva la cuenta de las peticiones que se están atendiendo: http.Server corta la conexión, pero no espera a que
// termine quien la atendía, que puede seguir usando los juegos y la base de datos.
type counted struct {
	http.Handler
	running atomic.Int64
}

func (c *counted) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.running.Add(1)
	defer c.running.Add(-1)
	c.Handler.ServeHTTP(w, r)
}

// closeWeb deja de atender: espera drain a las peticiones en marcha, corta las que sigan y les da grace para terminar.
func closeWeb(server *http.Server, inside *counted, drain, grace time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), drain)
	defer cancel()
	err := server.Shutdown(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		err = server.Close()
	}
	for end := time.Now().Add(grace); inside.running.Load() > 0 && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	return err
}

// jobs son las piezas que trabajan en segundo plano sobre las instancias.
type jobs struct {
	tasks     *task.Runner
	backups   *backup.Service
	schedules *schedule.Engine
	restarts  *restart.Service
}

func newJobs(ctx context.Context, c *core, log *slog.Logger, manager *instance.Manager, notices *push.Service, also func(instance.Event)) (*jobs, error) {
	audit := func(user, action, target, detail string, err error) {
		api.Audit(c.store, log, "", user, action, target, detail, err)
	}
	tasks := task.NewRunner(log, manager.PublishTask)
	backups, err := backup.New(backup.Options{Store: c.store, Manager: manager, Tasks: tasks, Log: log, Dir: filepath.Join(c.dir, "backups"), Audit: audit, Failed: notices.BackupFailed})
	if err != nil {
		return nil, err
	}
	live := schedule.Live{Manager: manager, Backups: backups, Notifier: schedule.Notifier{Store: c.store, Sealer: c.auth}}
	live.Restarts = api.NewRestarts(manager, live, restart.Config{Log: log, Audit: audit})
	engine := schedule.New(schedule.Options{Store: c.store, Sealer: c.auth, Log: log, Audit: audit, Actions: live})
	if err := engine.Load(ctx); err != nil {
		return nil, err
	}
	manager.Observe(func(e instance.Event) {
		engine.Handle(e)
		notices.Observe(e)
		also(e)
	})
	return &jobs{tasks, backups, engine, live.Restarts}, nil
}

// games son las piezas que instalan y ejecutan los juegos.
type games struct {
	manager   *instance.Manager
	catalog   *template.Catalog
	minecraft *server.Module
	library   *library.Library
	gate      *gate.Service
	isolator  isolate.Isolator
	// requireConfined impide encender un juego que no quede confinado.
	requireConfined *atomic.Bool
	textures        *textures.Service
	playit          *playit.Manager
	items           *items.Service
	installer       *install.Installer
}

func newGames(ctx context.Context, c *core, cfg Config, port int) (*games, error) {
	log := cfg.Log
	own := filepath.Join(c.dir, "templates")
	if err := os.MkdirAll(own, dataDirPerm); err != nil {
		return nil, fmt.Errorf("crear la carpeta de plantillas: %w", err)
	}
	catalog, err := template.LoadCatalog(fs.FS(templates.FS), os.DirFS(own))
	if err != nil {
		log.Warn("hay plantillas que no se cargaron", "error", err)
	}
	require, err := api.LoadRequireConfined(ctx, c.store)
	if err != nil {
		return nil, err
	}
	iso, err := isolate.New(isolateOptions(c.dir, cfg, require))
	if err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("localizar el ejecutable: %w", err)
	}
	level := iso.Confinement()
	log.Info("aislamiento de procesos", "backend", iso.Name(), "confinement", level.Level)
	if level.Level == isolate.LevelMissing {
		log.Warn("los juegos no corren confinados y pueden leer los datos de Colmena", "reason", level.Detail)
	}
	agent := "Colmena/" + cfg.Version + " (+https://github.com/skulls562/colmena)"
	// Las descargas las piden plantillas, que pueden ser de terceros: no alcanzan la red local.
	installer := install.New(netguard.Policy{HTTPSOnly: true}.Client(0), agent)
	minecraft := server.New(server.Options{DataDir: c.dir, UserAgent: agent, Installer: installer, Isolator: iso})
	shop, err := library.New(ctx, library.Options{DataDir: c.dir, UserAgent: agent, Fetcher: installer, Settings: c.store, Sealer: c.auth})
	if shop == nil {
		return nil, err
	}
	if err != nil {
		log.Warn("tiendas de Minecraft", "error", err)
	}
	// Texturas originales de Minecraft: no se baja nada hasta que la dueña del equipo lo pide.
	mojang := versions.New(feed.New(feed.Options{CacheDir: filepath.Join(c.dir, "cache", "mojang"), UserAgent: agent,
		HTTP: netguard.Policy{HTTPSOnly: true}.Client(time.Minute), MaxFiles: 50}))
	originals := textures.New(textures.Options{Dir: filepath.Join(c.dir, "textures"), Client: mojang.Client, Fetch: installer.Fetch, Log: log})
	objects := items.New(items.Options{Dir: filepath.Join(c.dir, "items"), Files: mojang.LangFiles, Fetch: installer.Fetch, Log: log, Context: ctx})
	guard := gate.New(gate.Options{Store: c.store, Log: log})
	m, err := instance.NewManager(ctx, instance.Options{
		Doors: api.Doors(guard), Sleepers: api.Sleepers(guard),
		Store: c.store, Catalog: catalog, Isolator: iso, Installer: installer, Log: log,
		DataDir: c.dir, Exe: exe, ReservedPorts: []int{port}, Places: newPlaces(),
	})
	if err != nil {
		return nil, err
	}
	links := playit.New(playit.Options{Store: c.store, Sealer: c.auth, Fetcher: installer, Isolator: iso,
		Dir: filepath.Join(c.dir, "playit"), UserAgent: agent, Log: log})
	return &games{m, catalog, minecraft, shop, guard, iso, require, originals, links, objects, installer}, nil
}

// isolateOptions dice qué no puede ver ningún juego. La carpeta de datos ya queda fuera de lo permitido salvo que
// esté dentro de una del sistema; la clave del dueño suele estar en /etc, que los juegos sí leen.
func isolateOptions(dir string, cfg Config, require *atomic.Bool) isolate.Options {
	hidden := []string{dir}
	secrets := []string{}
	for _, name := range []string{"session.key", "colmena.db", "colmena.db-wal", "colmena.db-shm", "colmena.db" + store.BeforeUpgrade, "colmena.db" + store.BeforeInstall, httpsKeyFile} {
		secrets = append(secrets, filepath.Join(dir, name))
	}
	if key, err := filepath.Abs(cfg.TLSKey); err == nil && cfg.TLSKey != "" {
		hidden, secrets = append(hidden, key), append(secrets, key)
	}
	return isolate.Options{Confine: !cfg.NoConfine, Hidden: hidden, Secrets: secrets, Require: require}
}

func parsePublicURL(text string) (*url.URL, error) {
	if text == "" {
		return nil, nil
	}
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("--public-url debe ser como https://juegos.ejemplo.com, no %q", text)
	}
	return u, nil
}

// clean borra periódicamente lo que ya venció.
func clean(ctx context.Context, db *store.Store, log *slog.Logger) {
	tick := time.NewTicker(cleanEvery)
	defer tick.Stop()
	for {
		now := time.Now()
		err := db.Purge(ctx, now.Add(-api.MetricsRetention), now.Add(-auditRetention), now.Add(-auth.SessionIdle), now.Add(-auth.SessionLifetime))
		err = errors.Join(err, db.PurgeAccess(ctx, now.Add(-gate.Retention), now))
		if err != nil && ctx.Err() == nil {
			log.Error("limpiar datos vencidos", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
