// Package api expone Colmena por HTTP: REST, WebSocket de consola y la interfaz web.
// El contrato está en docs/API.md.
package api

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/host"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/loan"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/heads"
	"github.com/skulls562/colmena/internal/mc/items"
	"github.com/skulls562/colmena/internal/mc/library"
	"github.com/skulls562/colmena/internal/mc/planner"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/preflight"
	"github.com/skulls562/colmena/internal/mc/restart"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/sets"
	"github.com/skulls562/colmena/internal/mc/textures"
	"github.com/skulls562/colmena/internal/mc/tick"
	"github.com/skulls562/colmena/internal/mc/worlds"
	"github.com/skulls562/colmena/internal/mc/worlds/mapa"
	"github.com/skulls562/colmena/internal/playit"
	"github.com/skulls562/colmena/internal/push"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/tandem"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
)

// Options reúne lo que necesita el servidor.
type Options struct {
	Manager *instance.Manager
	Auth    *auth.Service
	Store   *store.Store
	Catalog *template.Catalog
	// Tasks son los trabajos largos; Backups y Schedules los usan también.
	Tasks   *task.Runner
	Backups *backup.Service
	// Cloud sube las copias a la nube y las trae.
	Cloud *cloud.Service
	// Sync mantiene un servidor igual en varios equipos de la misma cuenta.
	Sync *tandem.Service
	// Loans presta servidores a otras personas y guarda aparte lo que ellas mandan.
	Loans     *loan.Service
	Schedules *schedule.Engine
	// Minecraft sabe de versiones y del estado de sus servidores.
	Minecraft *server.Module
	// Doctor vigila los servidores de Minecraft y Tracker lleva el historial de sus jugadores; si
	// faltan, se crean aquí (sin vigilar hasta que alguien llame a Doctor.Start).
	Doctor  *doctor.Doctor
	Tracker *players.Tracker
	// Library son las tiendas de plugins, mods y modpacks.
	Library *library.Library
	// Sets son los conjuntos de mods y plugins de cada cuenta; si falta, se crea aquí.
	Sets *sets.Service
	// Planner arma los planes de «Ayúdame a armarlo»; si falta, se crea aquí con las demás piezas.
	Planner *planner.Service
	// Access son la portería y el túnel.
	Access *AccessPieces
	// Push manda avisos a los navegadores de quien los active.
	Push *push.Service
	// Restarts apaga y reinicia avisando a quien juega; si falta, se crea aquí.
	Restarts *restart.Service
	// MaxUpload es el tamaño máximo de una subida o de una descarga desde Internet; 0 usa el
	// normal.
	MaxUpload int64
	UI        fs.FS
	Log       *slog.Logger
	Version   string
	// PublicURL es la dirección externa si hay un proxy delante. Puede ser nil.
	PublicURL *url.URL
	// TrustProxy usa el X-Forwarded-For de un proxy de este mismo equipo.
	TrustProxy bool
	// ShowTestTemplate enseña la plantilla del servidor de prueba, para desarrollar Colmena.
	ShowTestTemplate bool
	// Firewall abre el paso a los jugadores de la red; nil fuera de Windows.
	Firewall Firewall
	// TLS indica que cifra la propia Colmena, sin proxy delante.
	TLS bool
	// Warning es un problema del equipo que solo ve su dueña; vacío si no hay ninguno.
	Warning string
	// Confinement dice hasta dónde se confina a los juegos, y RequireConfined, si se exige; nil empieza sin exigirlo.
	Confinement     isolate.Confinement
	RequireConfined *atomic.Bool
	// Textures son las texturas originales de Minecraft. Puede ser nil.
	Textures *textures.Service
	// Heads saca las cabezas de los jugadores de sus skins. Puede ser nil.
	Heads *heads.Service
	// DataDir es la carpeta de datos, para medir su disco.
	DataDir string
	// Items son las listas de objetos de Minecraft. Puede ser nil.
	Items *items.Service
	// Playit enlaza instancias con Playit.gg. Puede ser nil.
	Playit *playit.Manager
	// Folders enseña y abre carpetas de este equipo; nil si no se pueden elegir.
	Folders Folders
	// Updates dice si hay una versión nueva de Colmena. Puede ser nil.
	Updates Updates
	// Discord es el bot de Discord. Puede ser nil: sus rutas contestan que no está.
	Discord *DiscordService
	// Context se cancela al apagar Colmena y corta los WebSocket abiertos.
	Context context.Context
}

// Server atiende las peticiones.
type Server struct {
	Options
	handler http.Handler
	// sessionCheck es cada cuánto se revalida la sesión de un WebSocket abierto.
	sessionCheck time.Duration

	worlds    *worlds.Service
	ticks     *tick.Sampler
	preflight *preflight.Checker
	maps      *mapa.Service
	host      host.Sampler
	upkeep    upkeep
	// sources limita lo que cada usuario puede pedir a las tiendas de Internet.
	sources perUserLimit
	// pushTests limita los avisos de prueba.
	pushTests perUserLimit
	// untrustedProxy indica que hay un proxy delante y falta --trust-proxy.
	untrustedProxy atomic.Bool
	// relayed indica que algo de este equipo trajo peticiones de fuera; ver noticeRelay.
	relayed atomic.Bool
	// icons limita los iconos de mods y plugins que pide cada usuario.
	icons perUserLimit
	// iconLookups limita los que obligan a preguntar antes a la tienda.
	iconLookups perUserLimit
	// preflights limita las comprobaciones completas, que preguntan a Internet.
	preflights perUserLimit
	// shareTries limita cuántas veces se comparte.
	shareTries perUserLimit
	// avatarUploads limita las fotos que se suben: decodificarlas gasta memoria.
	avatarUploads perUserLimit
	// discordCodes limita los códigos de enlace a Discord por cuenta.
	discordCodes perUserLimit
	// cloudLists limita los listados contra la nube por cuenta.
	cloudLists perUserLimit
	// transfers limita cuántos servidores enteros descarga o importa cada cuenta.
	transfers perUserLimit
	// imageDecode limita las decodificaciones simultáneas de imágenes (hasta ~192 MB cada una).
	imageDecode chan struct{}
	// accounts avisa a los WebSocket abiertos de que alguna cuenta cambió.
	accountsMu sync.Mutex
	accounts   chan struct{}
}

// accountsChanged devuelve el canal que se cierra con el próximo cambio de una cuenta.
func (s *Server) accountsChanged() <-chan struct{} {
	s.accountsMu.Lock()
	defer s.accountsMu.Unlock()
	return s.accounts
}

// recheckAccounts hace que las conexiones abiertas vuelvan a mirar sus permisos ya.
func (s *Server) recheckAccounts() {
	s.accountsMu.Lock()
	defer s.accountsMu.Unlock()
	close(s.accounts)
	s.accounts = make(chan struct{})
}

// access es quién puede usar una ruta.
type access int

const (
	public     access = iota // sin sesión
	anySession               // cualquier usuario con sesión, aunque le falte el segundo factor
	viewer                   // quien ve ese servidor; en lo general, cualquier cuenta

	// Solo en un servidor.
	operator     // a quien se lo comparten para usarlo
	editor       // además, puede instalar contenido y cambiar archivos (store.Grant.Modify)
	owner        // su dueño
	ownerMachine // su dueño, si además es la dueña del equipo: elige carpetas del disco o llega a la red local

	// Solo en lo general.
	machine // la cuenta dueña del equipo: ajustes de la máquina y quitar cuentas
)

// minReach es hasta dónde hay que llegar en un servidor para usar cada clase de ruta.
var minReach = map[access]store.Reach{
	viewer: store.ReachView, operator: store.ReachOperate, editor: store.ReachModify, owner: store.ReachOwner, ownerMachine: store.ReachOwner,
}

type route struct {
	method, path string
	access       access
	area         area
	handler      func(*Server, http.ResponseWriter, *http.Request) error
}

// routes es la única lista de rutas; una prueba comprueba que docs/API.md las cubra y
// que cada una exija el alcance y el área indicados.
var routes = []route{
	{"GET", "/api/health", public, global, (*Server).health},
	{"POST", "/api/setup", public, global, (*Server).setup},
	{"POST", "/api/login", public, global, (*Server).login},
	{"POST", "/api/register", public, global, (*Server).register},
	{"POST", "/api/register/code", public, global, (*Server).registerCode},
	{"POST", "/api/recover/code", public, global, (*Server).recoverCode},
	{"POST", "/api/recover", public, global, (*Server).recoverPassword},
	{"POST", "/api/register/google", public, global, (*Server).startGoogleSignup},
	{"POST", "/api/register/google/poll", public, global, (*Server).pollGoogleSignup},
	{"POST", "/api/register/google/finish", public, global, (*Server).finishGoogleSignup},
	{"POST", "/api/logout", anySession, global, (*Server).logout},
	{"POST", "/api/login/google", public, global, (*Server).startGoogleLogin},
	{"POST", "/api/login/google/poll", public, global, (*Server).pollGoogleLogin},
	{"POST", "/api/login/google/finish", public, global, (*Server).finishGoogleLogin},
	{"GET", "/api/google/go", public, global, (*Server).googleGo},
	{"GET", "/api/google/callback", public, global, (*Server).googleCallback},
	{"GET", "/api/me/google", anySession, global, (*Server).getGoogleAccount},
	{"POST", "/api/me/google", anySession, global, (*Server).startGoogleLink},
	{"POST", "/api/me/google/poll", anySession, global, (*Server).pollGoogleLink},
	{"POST", "/api/me/google/confirm", anySession, global, (*Server).confirmGoogleLink},
	{"DELETE", "/api/me/google", anySession, global, (*Server).unlinkGoogle},
	{"GET", "/api/me", anySession, global, (*Server).me},
	{"POST", "/api/me/password", anySession, global, (*Server).changePassword},
	{"POST", "/api/me/totp", anySession, global, (*Server).beginTOTP},
	{"POST", "/api/me/totp/confirm", anySession, global, (*Server).confirmTOTP},
	{"POST", "/api/me/totp/disable", anySession, global, (*Server).disableTOTP},
	{"POST", "/api/me/totp/recovery-codes", anySession, global, (*Server).renewCodes},
	{"GET", "/api/me/push", anySession, global, (*Server).getPush},
	{"PUT", "/api/me/push", anySession, global, (*Server).putPush},
	{"DELETE", "/api/me/push", anySession, global, (*Server).deletePush},
	{"POST", "/api/me/push/test", anySession, global, (*Server).testPush},
	{"PATCH", "/api/me/profile", anySession, global, (*Server).updateProfile},
	{"GET", "/api/me/avatar", anySession, global, (*Server).getAvatar},
	{"PUT", "/api/me/avatar", anySession, global, (*Server).putAvatar},
	{"DELETE", "/api/me/avatar", anySession, global, (*Server).deleteAvatar},
	{"GET", "/api/templates", viewer, global, (*Server).templates},
	{"GET", "/api/instances", viewer, filtered, (*Server).listInstances},
	{"POST", "/api/instances", viewer, global, (*Server).createInstance},
	{"GET", "/api/instances/{id}", viewer, inView, (*Server).getInstance},
	{"POST", "/api/instances/import", viewer, global, (*Server).importServer},
	{"GET", "/api/instances/{id}/export", owner, inFiles | inBackups, (*Server).exportServer},
	{"PATCH", "/api/instances/{id}", owner, inView, (*Server).updateInstance},
	{"DELETE", "/api/instances/{id}", owner, inView, (*Server).deleteInstance},
	{"POST", "/api/instances/{id}/start", operator, inPower, action("start", (*instance.Manager).Start)},
	{"POST", "/api/instances/{id}/stop", operator, inPower, action("stop", (*instance.Manager).Stop)},
	{"POST", "/api/instances/{id}/restart", operator, inPower, action("restart", (*instance.Manager).Restart)},
	{"POST", "/api/instances/{id}/sleep", operator, inPower, (*Server).sleepInstance},
	{"POST", "/api/instances/{id}/kill", operator, inPower, action("kill", (*instance.Manager).Kill)},
	{"POST", "/api/instances/{id}/install", owner, inFiles, action("install", (*instance.Manager).Reinstall)},
	{"POST", "/api/instances/{id}/folder/move", ownerMachine, inFiles, (*Server).moveInstance},
	{"POST", "/api/instances/{id}/folder/open", ownerMachine, inFiles, (*Server).openFolder},
	{"GET", "/api/instances/{id}/audit", owner, inView, (*Server).instanceAudit},
	{"GET", "/api/instances/{id}/shares", owner, inView, (*Server).listShares},
	{"PUT", "/api/instances/{id}/shares", owner, inView, (*Server).putShare},
	{"DELETE", "/api/instances/{id}/shares/me", viewer, inView, (*Server).leaveShare},
	{"DELETE", "/api/instances/{id}/shares/{user}", owner, inView, (*Server).deleteShare},
	{"POST", "/api/me/shares/reviewed", anySession, global, (*Server).reviewShares},
	{"GET", "/api/instances/{id}/metrics", viewer, inView, (*Server).metrics},
	{"GET", "/api/host", viewer, global, (*Server).hostUsage},
	{"GET", "/api/host/firewall", machine, global, (*Server).getFirewall},
	{"POST", "/api/host/firewall", machine, global, (*Server).allowFirewall},
	{"GET", "/api/instances/{id}/host", viewer, inView, (*Server).instanceHost},
	{"GET", "/api/instances/{id}/playit", owner, inPlayers, (*Server).getPlayit},
	{"POST", "/api/instances/{id}/playit", owner, inPlayers, (*Server).connectPlayit},
	{"DELETE", "/api/instances/{id}/playit", owner, inPlayers, (*Server).disconnectPlayit},
	{"GET", "/api/instances/{id}/cover", viewer, inView, (*Server).getCover},
	{"PUT", "/api/instances/{id}/cover", owner, inView, (*Server).putCover},
	{"DELETE", "/api/instances/{id}/cover", owner, inView, (*Server).deleteCover},
	{"GET", "/api/instances/{id}/console", viewer, inView, (*Server).console},
	{"GET", "/api/instances/{id}/files", viewer, inFiles, (*Server).listFiles},
	{"DELETE", "/api/instances/{id}/files", editor, inFiles, (*Server).deleteFile},
	{"GET", "/api/instances/{id}/files/content", viewer, inFiles, (*Server).readFile},
	{"PUT", "/api/instances/{id}/files/content", editor, inFiles, (*Server).writeFile},
	{"GET", "/api/instances/{id}/files/download", viewer, inFiles, (*Server).downloadFile},
	{"POST", "/api/instances/{id}/files/upload", editor, inFiles, (*Server).uploadFiles},
	{"POST", "/api/instances/{id}/files/mkdir", editor, inFiles, (*Server).makeDir},
	{"POST", "/api/instances/{id}/files/move", editor, inFiles, (*Server).moveFile},
	{"POST", "/api/instances/{id}/files/copy", editor, inFiles, (*Server).copyFile},
	{"POST", "/api/instances/{id}/files/compress", editor, inFiles, (*Server).compressFiles},
	{"POST", "/api/instances/{id}/files/extract", editor, inFiles, (*Server).extractFile},
	{"POST", "/api/instances/{id}/files/fetch", editor, inFiles, (*Server).fetchFile},
	{"GET", "/api/instances/{id}/trash", viewer, inFiles, (*Server).listTrash},
	{"POST", "/api/instances/{id}/trash/{item}/restore", editor, inFiles, (*Server).restoreTrash},
	{"DELETE", "/api/instances/{id}/trash", owner, inFiles, (*Server).emptyTrash},
	{"GET", "/api/instances/{id}/tasks", viewer, inView, (*Server).listTasks},
	{"GET", "/api/instances/{id}/tasks/{task}", viewer, inView, (*Server).getTask},
	{"POST", "/api/instances/{id}/tasks/{task}/cancel", operator, inView, (*Server).cancelTask},
	{"GET", "/api/instances/{id}/backups", viewer, inBackups, (*Server).listBackups},
	{"POST", "/api/instances/{id}/backups", operator, inBackups, (*Server).createBackup},
	{"GET", "/api/instances/{id}/backups/settings", owner, inBackups, (*Server).getBackupSettings},
	{"PUT", "/api/instances/{id}/backups/settings", owner, inBackups, (*Server).putBackupSettings},
	{"GET", "/api/instances/{id}/backups/{backup}", viewer, inBackups, (*Server).getBackup},
	{"PATCH", "/api/instances/{id}/backups/{backup}", operator, inBackups, (*Server).updateBackup},
	{"DELETE", "/api/instances/{id}/backups/{backup}", owner, inBackups, (*Server).deleteBackup},
	{"POST", "/api/instances/{id}/backups/{backup}/verify", operator, inBackups, (*Server).verifyBackup},
	{"POST", "/api/instances/{id}/backups/{backup}/restore", owner, inBackups, (*Server).restoreBackup},
	{"GET", "/api/instances/{id}/backups/{backup}/download", operator, inBackups | inFiles, (*Server).downloadBackup},
	{"POST", "/api/instances/{id}/backups/{backup}/upload", operator, inBackups, (*Server).uploadBackup},
	{"GET", "/api/instances/{id}/cloud", viewer, inBackups, (*Server).listServerCloud},
	{"POST", "/api/instances/{id}/cloud/{copy}/fetch", owner, inBackups, (*Server).fetchCloud},
	{"GET", "/api/instances/{id}/sync", viewer, inView, (*Server).getSync},
	{"PUT", "/api/instances/{id}/sync", owner, inBackups, (*Server).enableSync},
	{"DELETE", "/api/instances/{id}/sync", owner, inBackups, (*Server).disableSync},
	{"POST", "/api/instances/{id}/sync/start", owner, inPower, (*Server).startSync},
	{"GET", "/api/sync", viewer, global, (*Server).listSync},
	{"GET", "/api/loans", viewer, global, (*Server).listLoans},
	{"POST", "/api/loans/receive", viewer, global, (*Server).receiveLoan},
	{"GET", "/api/friends", viewer, global, (*Server).listFriends},
	{"POST", "/api/friends", viewer, global, (*Server).addFriend},
	{"DELETE", "/api/friends/{friend}", viewer, global, (*Server).removeFriend},
	{"GET", "/api/instances/{id}/loan", viewer, inView, (*Server).getLoan},
	{"POST", "/api/instances/{id}/loan", owner, inFiles | inBackups, (*Server).lendServer},
	{"GET", "/api/instances/{id}/loan/file", owner, inFiles | inBackups, (*Server).downloadLoan},
	{"POST", "/api/instances/{id}/loan/return", owner, inFiles | inBackups, (*Server).returnServer},
	{"POST", "/api/instances/{id}/loan/recover", owner, inFiles | inBackups, (*Server).recoverServer},
	{"POST", "/api/instances/{id}/loan/review", owner, inFiles, (*Server).reviewLoan},
	{"GET", "/api/cloud", viewer, global, (*Server).getCloud},
	{"POST", "/api/cloud/key", viewer, global, (*Server).createCloudKey},
	{"PUT", "/api/cloud/key", viewer, global, (*Server).importCloudKey},
	{"POST", "/api/cloud/key/show", viewer, global, (*Server).showCloudKey},
	{"DELETE", "/api/cloud/drive", viewer, global, (*Server).disconnectDrive},
	{"POST", "/api/cloud/connect/{provider}", viewer, global, (*Server).startCloudLink},
	{"POST", "/api/cloud/connect/{provider}/finish", viewer, global, (*Server).finishCloudLink},
	{"POST", "/api/cloud/connect/{provider}/poll", viewer, global, (*Server).pollCloudLink},
	{"GET", "/api/cloud/device", viewer, global, (*Server).getDevice},
	{"PUT", "/api/cloud/device", viewer, global, (*Server).putDevice},
	{"GET", "/api/cloud/servers", viewer, global, (*Server).listCloudServers},
	{"POST", "/api/cloud/servers/{server}/use", viewer, global, (*Server).useCloudServer},
	{"DELETE", "/api/cloud/servers/{server}", viewer, global, (*Server).deleteCloudServer},
	{"GET", "/api/cloud/backups", viewer, global, (*Server).listCloud},
	{"POST", "/api/cloud/backups/{server}/{copy}/recover", viewer, global, (*Server).recoverCloud},
	{"GET", "/api/instances/{id}/schedules", viewer, inPower, (*Server).listSchedules},
	{"POST", "/api/instances/{id}/schedules", owner, inPower, (*Server).createSchedule},
	{"GET", "/api/instances/{id}/schedules/{schedule}", viewer, inPower, (*Server).getSchedule},
	{"PATCH", "/api/instances/{id}/schedules/{schedule}", owner, inPower, (*Server).updateSchedule},
	{"DELETE", "/api/instances/{id}/schedules/{schedule}", owner, inPower, (*Server).deleteSchedule},
	{"POST", "/api/instances/{id}/schedules/{schedule}/run", operator, inPower, (*Server).runSchedule},
	{"GET", "/api/instances/{id}/schedules/{schedule}/runs", viewer, inPower, (*Server).scheduleRuns},
	{"GET", "/api/minecraft/software", viewer, global, (*Server).minecraftSoftware},
	{"GET", "/api/minecraft/versions", viewer, global, (*Server).minecraftVersions},
	{"GET", "/api/minecraft/heads/{name}", viewer, global, (*Server).playerHead},
	{"GET", "/api/instances/{id}/minecraft/overview", viewer, inView, (*Server).minecraftOverview},
	{"GET", "/api/instances/{id}/minecraft/properties", viewer, inFiles, (*Server).getProperties},
	{"PUT", "/api/instances/{id}/minecraft/properties", operator, inFiles, (*Server).putProperties},
	{"POST", "/api/instances/{id}/minecraft/preflight", viewer, inView, (*Server).minecraftPreflight},
	{"GET", "/api/instances/{id}/minecraft/map", viewer, inView, (*Server).minecraftMap},
	{"GET", "/api/instances/{id}/minecraft/items", viewer, inView, (*Server).minecraftItems},
	{"GET", "/api/instances/{id}/minecraft/icon", viewer, inView, (*Server).getIcon},
	{"PUT", "/api/instances/{id}/minecraft/icon", operator, inFiles, (*Server).putIcon},
	{"DELETE", "/api/instances/{id}/minecraft/icon", operator, inFiles, (*Server).deleteIcon},
	{"GET", "/api/instances/{id}/minecraft/worlds", viewer, inFiles, (*Server).listWorlds},
	{"POST", "/api/instances/{id}/minecraft/worlds/reset", owner, inFiles, (*Server).resetWorld},
	{"POST", "/api/instances/{id}/minecraft/worlds/upload", owner, inFiles, (*Server).uploadWorld},
	{"PUT", "/api/instances/{id}/minecraft/worlds/seed", operator, inFiles, (*Server).putSeed},
	{"GET", "/api/instances/{id}/minecraft/worlds/{world}/download", operator, inFiles, (*Server).downloadWorld},
	{"POST", "/api/instances/{id}/minecraft/worlds/{world}/datapacks", editor, inFiles, (*Server).addDatapack},
	{"DELETE", "/api/instances/{id}/minecraft/worlds/{world}/datapacks/{pack}", editor, inFiles, (*Server).removeDatapack},
	{"GET", "/api/instances/{id}/minecraft/restart", viewer, inView, (*Server).getRestart},
	{"POST", "/api/instances/{id}/minecraft/restart", operator, inPower, (*Server).beginRestart},
	{"DELETE", "/api/instances/{id}/minecraft/restart", operator, inPower, (*Server).cancelRestart},
	{"PUT", "/api/instances/{id}/minecraft/playit", owner, inPlayers, (*Server).putPlayit},
	{"GET", "/api/instances/{id}/minecraft/invite", viewer, inPlayers, (*Server).getInvite},
	{"POST", "/api/instances/{id}/minecraft/invite", operator, inPlayers, (*Server).makeInvite},
	{"GET", "/api/instances/{id}/minecraft/updates", viewer, inFiles, (*Server).listUpdates},
	{"POST", "/api/instances/{id}/minecraft/updates", editor, inFiles, (*Server).startUpdate},
	{"GET", "/api/instances/{id}/minecraft/updates/{update}", viewer, inFiles, (*Server).getUpdate},
	{"POST", "/api/instances/{id}/minecraft/updates/{update}/revert", owner, inFiles, (*Server).revertUpdate},
	{"GET", "/api/instances/{id}/minecraft/staging", viewer, inFiles, (*Server).listStaging},
	{"POST", "/api/instances/{id}/minecraft/staging", owner, inFiles, (*Server).createStaging},
	{"POST", "/api/instances/{id}/minecraft/staging/{copy}/promote", owner, inFiles, (*Server).promoteStaging},
	{"DELETE", "/api/instances/{id}/minecraft/staging/{copy}", owner, inFiles, (*Server).discardStaging},
	{"GET", "/api/minecraft/recipes", viewer, global, (*Server).listRecipes},
	{"POST", "/api/instances/{id}/minecraft/recipes/{recipe}/preview", editor, inFiles, (*Server).previewRecipe},
	{"POST", "/api/instances/{id}/minecraft/recipes/{recipe}/apply", editor, inFiles, (*Server).applyRecipe},
	{"GET", "/api/instances/{id}/minecraft/performance", viewer, inView, (*Server).getPerformance},
	{"POST", "/api/instances/{id}/minecraft/performance/install", editor, inFiles, (*Server).installSpark},
	{"POST", "/api/instances/{id}/minecraft/performance/profile", operator, inConsole, (*Server).startProfile},
	{"GET", "/api/instances/{id}/minecraft/players", viewer, inPlayers, (*Server).minecraftPlayers},
	{"GET", "/api/instances/{id}/minecraft/actions", viewer, inView, (*Server).minecraftActions},
	{"POST", "/api/instances/{id}/minecraft/actions/preview", viewer, inView, (*Server).minecraftPreview},
	{"POST", "/api/instances/{id}/minecraft/actions/run", operator, inView, (*Server).minecraftRun},
	{"PUT", "/api/instances/{id}/minecraft/actions/preferences", operator, inPlayers, (*Server).putActionPrefs},
	{"GET", "/api/instances/{id}/minecraft/incidents", viewer, inView, (*Server).minecraftIncidents},
	{"POST", "/api/instances/{id}/minecraft/incidents/{incident}/dismiss", operator, inPower, (*Server).dismissIncident},
	{"PUT", "/api/instances/{id}/minecraft/autorestart", owner, inPower, (*Server).putAutoRestart},
	{"GET", "/api/minecraft/guide", viewer, global, (*Server).planGuide},
	{"POST", "/api/minecraft/plans", viewer, global, (*Server).createPlan},
	{"GET", "/api/minecraft/plans/{plan}", viewer, global, (*Server).getPlan},
	{"POST", "/api/minecraft/plans/{plan}/create", viewer, global, (*Server).buildPlan},
	{"GET", "/api/minecraft/content/sources", viewer, global, (*Server).contentSources},
	{"GET", "/api/minecraft/content/search", viewer, global, (*Server).searchContent},
	{"GET", "/api/minecraft/content/{source}/{content}", viewer, filtered, (*Server).contentDetail},
	{"GET", "/api/minecraft/content/{source}/{content}/icon", viewer, global, (*Server).contentIcon},
	{"GET", "/api/minecraft/sets", viewer, global, (*Server).listSets},
	{"POST", "/api/minecraft/sets", viewer, global, (*Server).createSet},
	{"POST", "/api/minecraft/sets/import", viewer, global, (*Server).importSet},
	{"GET", "/api/minecraft/sets/{set}", viewer, global, (*Server).getSet},
	{"GET", "/api/minecraft/sets/{set}/export", viewer, global, (*Server).exportSet},
	{"PATCH", "/api/minecraft/sets/{set}", viewer, global, (*Server).editSet},
	{"DELETE", "/api/minecraft/sets/{set}", viewer, global, (*Server).deleteSet},
	{"POST", "/api/minecraft/sets/{set}/items", viewer, global, (*Server).addToSet},
	{"GET", "/api/minecraft/modpacks/search", viewer, global, (*Server).searchModpacks},
	{"GET", "/api/minecraft/ports/suggest", viewer, global, (*Server).suggestPort},
	{"POST", "/api/minecraft/modpacks/preview", viewer, global, (*Server).previewModpack},
	{"POST", "/api/minecraft/modpacks/upload", viewer, global, (*Server).uploadModpack},
	{"POST", "/api/minecraft/modpacks/install", viewer, global, (*Server).installModpack},
	{"GET", "/api/instances/{id}/content", viewer, inFiles, (*Server).listContent},
	{"POST", "/api/instances/{id}/content", editor, inFiles, (*Server).installContent},
	{"GET", "/api/instances/{id}/content/{content}/icon", viewer, inFiles, (*Server).jarIcon},
	{"DELETE", "/api/instances/{id}/content/{content}", editor, inFiles, (*Server).removeContent},
	{"POST", "/api/instances/{id}/content/upload", editor, inFiles, (*Server).uploadContent},
	{"POST", "/api/instances/{id}/content/update", editor, inFiles, (*Server).updateContent},
	{"POST", "/api/instances/{id}/content/update-all", editor, inFiles, (*Server).updateAllContent},
	{"POST", "/api/instances/{id}/content/toggle", editor, inFiles, (*Server).toggleContent},
	{"POST", "/api/instances/{id}/content/rollback", editor, inFiles, (*Server).rollbackContent},
	{"POST", "/api/instances/{id}/content/save-set", viewer, inFiles, (*Server).saveSet},
	{"POST", "/api/instances/{id}/content/apply-set", editor, inFiles, (*Server).applySet},
	{"GET", "/api/instances/{id}/content/audit", viewer, inFiles, (*Server).auditContent},
	{"GET", "/api/settings/minecraft/curseforge", machine, global, (*Server).getCurseForge},
	{"PUT", "/api/settings/minecraft/curseforge", machine, global, (*Server).putCurseForge},
	{"GET", "/api/instances/{id}/access", viewer, inPlayers, (*Server).getAccess},
	{"PUT", "/api/instances/{id}/access", owner, inPlayers, (*Server).putAccess},
	{"PUT", "/api/instances/{id}/access/wake", owner, inPower, (*Server).putWake},
	{"GET", "/api/instances/{id}/access/requests", viewer, inPlayers, (*Server).accessRequests},
	{"POST", "/api/instances/{id}/access/requests/{request}/approve", operator, inPlayers, (*Server).approveAccess},
	{"POST", "/api/instances/{id}/access/requests/{request}/reject", operator, inPlayers, (*Server).rejectAccess},
	{"GET", "/api/instances/{id}/access/allowed", viewer, inPlayers, (*Server).accessAllowed},
	{"DELETE", "/api/instances/{id}/access/allowed/{name}", operator, inPlayers, (*Server).revokeAccess},
	{"DELETE", "/api/instances/{id}/access/denied/{name}", operator, inPlayers, (*Server).forgiveAccess},
	{"GET", "/api/instances/{id}/access/sessions", viewer, inPlayers, (*Server).accessSessions},
	{"POST", "/api/instances/{id}/access/invites", operator, inPlayers, (*Server).createInvite},
	{"PUT", "/api/instances/{id}/tunnel", owner, inPlayers, (*Server).publishInstance},
	{"GET", "/api/tunnel", machine, global, (*Server).getTunnel},
	{"POST", "/api/tunnel", machine, global, (*Server).pairTunnel},
	{"PUT", "/api/tunnel", machine, global, (*Server).pauseTunnel},
	{"DELETE", "/api/tunnel", machine, global, (*Server).unpairTunnel},
	{"GET", "/api/webhooks", viewer, global, (*Server).listWebhooks},
	{"POST", "/api/webhooks", viewer, global, (*Server).createWebhook},
	{"DELETE", "/api/webhooks/{webhook}", viewer, global, (*Server).deleteWebhook},
	{"GET", "/api/settings/security", machine, global, (*Server).getSecurity},
	{"PUT", "/api/settings/security", machine, global, (*Server).putSecurity},
	{"GET", "/api/settings/folders", machine, global, (*Server).getFolders},
	{"PUT", "/api/settings/folders", machine, global, (*Server).putFolders},
	{"GET", "/api/folders", machine, global, (*Server).browseFolders},
	{"GET", "/api/settings/loans", machine, global, (*Server).getLoansSetting},
	{"PUT", "/api/settings/loans", machine, global, (*Server).putLoansSetting},
	{"GET", "/api/settings/updates", machine, global, (*Server).getUpdates},
	{"PUT", "/api/settings/updates", machine, global, (*Server).putUpdates},
	{"POST", "/api/settings/updates/apply", machine, global, (*Server).applyUpdate},
	{"GET", "/api/settings/discord", machine, global, discordRoute((*DiscordService).getSettings)},
	{"PUT", "/api/settings/discord", machine, global, discordRoute((*DiscordService).putSettings)},
	{"DELETE", "/api/settings/discord", machine, global, discordRoute((*DiscordService).deleteSettings)},
	{"PUT", "/api/settings/discord/hub", machine, global, discordRoute((*DiscordService).putHub)},
	{"DELETE", "/api/settings/discord/hub", machine, global, discordRoute((*DiscordService).deleteHub)},
	{"GET", "/api/me/discord", anySession, global, discordRoute((*DiscordService).getAccount)},
	{"POST", "/api/me/discord/code", viewer, global, discordRoute((*DiscordService).newCode)},
	{"DELETE", "/api/me/discord", anySession, global, discordRoute((*DiscordService).unlinkAccount)},
	{"GET", "/api/textures", viewer, global, (*Server).texturesStatus},
	{"GET", "/api/textures/{name}", viewer, global, (*Server).textureFile},
	{"PUT", "/api/settings/textures", machine, global, (*Server).putTextures},
	{"GET", "/api/settings/heads", machine, global, (*Server).getHeads},
	{"PUT", "/api/settings/heads", machine, global, (*Server).putHeads},
	{"GET", "/api/settings/cloud/{provider}", machine, global, (*Server).getCloudApp},
	{"PUT", "/api/settings/cloud/{provider}", machine, global, (*Server).putCloudApp},
	{"DELETE", "/api/settings/cloud/{provider}", machine, global, (*Server).deleteCloudApp},
	{"GET", "/api/settings/google", machine, global, (*Server).getGoogleSettings},
	{"PUT", "/api/settings/google", machine, global, (*Server).putGoogleSettings},
	{"DELETE", "/api/settings/google", machine, global, (*Server).deleteGoogleSettings},
	{"GET", "/api/settings/smtp", machine, global, (*Server).getSMTP},
	{"PUT", "/api/settings/smtp", machine, global, (*Server).putSMTP},
	{"DELETE", "/api/settings/smtp", machine, global, (*Server).deleteSMTP},
	{"GET", "/api/users", machine, global, (*Server).listUsers},
	{"DELETE", "/api/users/{id}", machine, global, (*Server).deleteUser},
	{"GET", "/api/users/{id}/avatar", machine, global, (*Server).getUserAvatar},
	{"GET", "/api/audit", machine, global, (*Server).audit},
}

// New prepara el servidor.
func New(o Options) (*Server, error) {
	o.Tracker, o.Doctor = minecraftDefaults(o)
	s := &Server{Options: o, sessionCheck: 30 * time.Second, sources: perUserLimit{max: sourceRequestsPerMinute, window: sourceWindow},
		pushTests:     perUserLimit{max: pushTestsPerMinute, window: time.Minute},
		icons:         perUserLimit{max: iconsPerMinute, window: time.Minute},
		iconLookups:   perUserLimit{max: iconLookupsPerMinute, window: time.Minute},
		preflights:    perUserLimit{max: preflightsPerMinute, window: time.Minute},
		shareTries:    perUserLimit{max: sharesPerMinute, window: time.Minute},
		avatarUploads: perUserLimit{max: avatarsPerMinute, window: time.Minute},
		discordCodes:  perUserLimit{max: discordCodesPerMinute, window: time.Minute},
		cloudLists:    perUserLimit{max: cloudListsPerMinute, window: time.Minute},
		transfers:     perUserLimit{max: transfersPerMinute, window: time.Minute},
		imageDecode:   make(chan struct{}, 1), accounts: make(chan struct{})}
	if s.https() && !s.TLS && !s.TrustProxy {
		s.warnProxy()
	}
	if s.Planner == nil && s.Library != nil && s.Minecraft != nil {
		s.Planner = planner.New(planner.Options{Content: s.Library.Content, Releases: s.Minecraft.Releases})
	}
	if s.Sets == nil && s.Library != nil {
		s.Sets = sets.New(s.Store, s.Library.Content)
	}
	s.useDiscord(s.Discord)
	s.worldDefaults()
	s.upkeepDefaults()
	if s.RequireConfined == nil {
		s.RequireConfined = new(atomic.Bool)
	}
	if s.MaxUpload == 0 {
		s.MaxUpload = defaultMaxUpload
	}
	ui, err := newUI(o.UI)
	if err != nil {
		return nil, err
	}
	if err := checkRoutes(routes); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	for _, r := range routes {
		mux.Handle(r.method+" "+r.path, s.endpoint(r))
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		s.writeError(w, &apiError{Status: http.StatusNotFound, Code: "not_found", Message: "esa ruta no existe", MessageCode: "api.route_not_found"})
	})
	mux.Handle("/", ui)
	s.handler = s.recoverPanics(s.secure(ui.csp, mux))
	return s, nil
}

// useDiscord pone el bot, si lo hay, y le da la API para que cuente lo mismo que la web.
func (s *Server) useDiscord(d *DiscordService) {
	s.Discord = d
	if d != nil {
		d.server = s
	}
}

// ServeHTTP implementa http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

type userKey struct{}

// endpoint aplica sesión, rol y área antes de llegar a la función de la ruta.
func (s *Server) endpoint(rt route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if rt.access != public {
			id := ""
			if isInstanceRoute(rt.path) {
				id = r.PathValue("id")
			}
			user, err := s.authorize(r, rt, id)
			if err != nil {
				s.writeError(w, err)
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), userKey{}, user))
		}
		if err := rt.handler(s, w, r); err != nil {
			s.writeError(w, err)
		}
	})
}

// authorize comprueba la sesión y lo que pide la ruta.
func (s *Server) authorize(r *http.Request, rt route, instanceID string) (store.User, error) {
	user, err := s.authenticate(r)
	if err != nil {
		return store.User{}, err
	}
	return user, permit(r.Context(), s.Auth, user, rt, instanceID)
}

func (s *Server) authenticate(r *http.Request) (store.User, error) {
	cookie, err := r.Cookie(s.sessionCookieName(r))
	if err != nil {
		return store.User{}, auth.ErrNoSession
	}
	return s.Auth.Authenticate(r.Context(), cookie.Value)
}

func currentUser(r *http.Request) store.User {
	u, _ := r.Context().Value(userKey{}).(store.User)
	return u
}
