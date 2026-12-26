// Package api expone Colmena por HTTP: REST, WebSocket de consola y la interfaz web.
// El contrato está en docs/API.md.
package api

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/host"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/assistant"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/items"
	"github.com/skulls562/colmena/internal/mc/library"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/preflight"
	"github.com/skulls562/colmena/internal/mc/restart"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/textures"
	"github.com/skulls562/colmena/internal/mc/tick"
	"github.com/skulls562/colmena/internal/mc/worlds"
	"github.com/skulls562/colmena/internal/mc/worlds/mapa"
	"github.com/skulls562/colmena/internal/playit"
	"github.com/skulls562/colmena/internal/push"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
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
	Tasks     *task.Runner
	Backups   *backup.Service
	Schedules *schedule.Engine
	// Minecraft sabe de versiones y del estado de sus servidores.
	Minecraft *server.Module
	// Doctor vigila los servidores de Minecraft y Tracker lleva el historial de sus jugadores; si
	// faltan, se crean aquí (sin vigilar hasta que alguien llame a Doctor.Start).
	Doctor  *doctor.Doctor
	Tracker *players.Tracker
	// Library son las tiendas de plugins, mods y modpacks.
	Library *library.Library
	// Assistant es el asistente de IA; si falta, se crea aquí con las demás piezas.
	Assistant *assistant.Service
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
	// Warning es un problema del equipo que solo ven los administradores; vacío si no hay ninguno.
	Warning string
	// Confinement dice hasta dónde se confina a los juegos, y RequireConfined, si se exige; nil empieza sin exigirlo.
	Confinement     isolate.Confinement
	RequireConfined *atomic.Bool
	// Textures son las texturas originales de Minecraft. Puede ser nil.
	Textures *textures.Service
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
	// OnSetup se llama cuando se crea el primer administrador. Puede ser nil.
	OnSetup func()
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
}

// access es quién puede usar una ruta.
type access int

const (
	public     access = iota // sin sesión
	anySession               // cualquier usuario con sesión, aunque le falte el segundo factor
	viewer
	operator
	editor // un operador con permiso para instalar contenido y cambiar archivos (store.User.CanModify)
	admin
)

var requiredRole = map[access]store.Role{
	anySession: store.RoleViewer, viewer: store.RoleViewer, operator: store.RoleOperator, editor: store.RoleOperator, admin: store.RoleAdmin,
}

type route struct {
	method, path string
	access       access
	handler      func(*Server, http.ResponseWriter, *http.Request) error
}

// routes es la única lista de rutas; una prueba comprueba que docs/API.md las cubra y
// que cada una exija el rol indicado.
var routes = []route{
	{"GET", "/api/health", public, (*Server).health},
	{"POST", "/api/setup", public, (*Server).setup},
	{"POST", "/api/login", public, (*Server).login},
	{"POST", "/api/logout", anySession, (*Server).logout},
	{"GET", "/api/me", anySession, (*Server).me},
	{"POST", "/api/me/password", anySession, (*Server).changePassword},
	{"POST", "/api/me/totp", anySession, (*Server).beginTOTP},
	{"POST", "/api/me/totp/confirm", anySession, (*Server).confirmTOTP},
	{"POST", "/api/me/totp/disable", anySession, (*Server).disableTOTP},
	{"POST", "/api/me/totp/recovery-codes", anySession, (*Server).renewCodes},
	{"GET", "/api/me/push", anySession, (*Server).getPush},
	{"PUT", "/api/me/push", anySession, (*Server).putPush},
	{"DELETE", "/api/me/push", anySession, (*Server).deletePush},
	{"POST", "/api/me/push/test", anySession, (*Server).testPush},
	{"GET", "/api/templates", viewer, (*Server).templates},
	{"GET", "/api/instances", viewer, (*Server).listInstances},
	{"POST", "/api/instances", admin, (*Server).createInstance},
	{"GET", "/api/instances/{id}", viewer, (*Server).getInstance},
	{"PATCH", "/api/instances/{id}", admin, (*Server).updateInstance},
	{"DELETE", "/api/instances/{id}", admin, (*Server).deleteInstance},
	{"POST", "/api/instances/{id}/start", operator, action("start", (*instance.Manager).Start)},
	{"POST", "/api/instances/{id}/stop", operator, action("stop", (*instance.Manager).Stop)},
	{"POST", "/api/instances/{id}/restart", operator, action("restart", (*instance.Manager).Restart)},
	{"POST", "/api/instances/{id}/sleep", operator, action("sleep", (*instance.Manager).Sleep)},
	{"POST", "/api/instances/{id}/kill", operator, action("kill", (*instance.Manager).Kill)},
	{"POST", "/api/instances/{id}/install", admin, action("install", (*instance.Manager).Reinstall)},
	{"POST", "/api/instances/{id}/folder/move", admin, (*Server).moveInstance},
	{"POST", "/api/instances/{id}/folder/open", admin, (*Server).openFolder},
	{"GET", "/api/instances/{id}/metrics", viewer, (*Server).metrics},
	{"GET", "/api/host", viewer, (*Server).hostUsage},
	{"GET", "/api/host/firewall", admin, (*Server).getFirewall},
	{"POST", "/api/host/firewall", admin, (*Server).allowFirewall},
	{"GET", "/api/instances/{id}/host", viewer, (*Server).instanceHost},
	{"GET", "/api/instances/{id}/playit", admin, (*Server).getPlayit},
	{"POST", "/api/instances/{id}/playit", admin, (*Server).connectPlayit},
	{"DELETE", "/api/instances/{id}/playit", admin, (*Server).disconnectPlayit},
	{"GET", "/api/instances/{id}/cover", viewer, (*Server).getCover},
	{"PUT", "/api/instances/{id}/cover", admin, (*Server).putCover},
	{"DELETE", "/api/instances/{id}/cover", admin, (*Server).deleteCover},
	{"GET", "/api/instances/{id}/console", viewer, (*Server).console},
	{"GET", "/api/instances/{id}/files", viewer, (*Server).listFiles},
	{"DELETE", "/api/instances/{id}/files", editor, (*Server).deleteFile},
	{"GET", "/api/instances/{id}/files/content", viewer, (*Server).readFile},
	{"PUT", "/api/instances/{id}/files/content", editor, (*Server).writeFile},
	{"GET", "/api/instances/{id}/files/download", viewer, (*Server).downloadFile},
	{"POST", "/api/instances/{id}/files/upload", editor, (*Server).uploadFiles},
	{"POST", "/api/instances/{id}/files/mkdir", editor, (*Server).makeDir},
	{"POST", "/api/instances/{id}/files/move", editor, (*Server).moveFile},
	{"POST", "/api/instances/{id}/files/copy", editor, (*Server).copyFile},
	{"POST", "/api/instances/{id}/files/compress", editor, (*Server).compressFiles},
	{"POST", "/api/instances/{id}/files/extract", editor, (*Server).extractFile},
	{"POST", "/api/instances/{id}/files/fetch", editor, (*Server).fetchFile},
	{"GET", "/api/instances/{id}/trash", viewer, (*Server).listTrash},
	{"POST", "/api/instances/{id}/trash/{item}/restore", editor, (*Server).restoreTrash},
	{"DELETE", "/api/instances/{id}/trash", admin, (*Server).emptyTrash},
	{"GET", "/api/instances/{id}/tasks", viewer, (*Server).listTasks},
	{"GET", "/api/instances/{id}/tasks/{task}", viewer, (*Server).getTask},
	{"POST", "/api/instances/{id}/tasks/{task}/cancel", operator, (*Server).cancelTask},
	{"GET", "/api/instances/{id}/backups", viewer, (*Server).listBackups},
	{"POST", "/api/instances/{id}/backups", operator, (*Server).createBackup},
	{"GET", "/api/instances/{id}/backups/settings", admin, (*Server).getBackupSettings},
	{"PUT", "/api/instances/{id}/backups/settings", admin, (*Server).putBackupSettings},
	{"GET", "/api/instances/{id}/backups/{backup}", viewer, (*Server).getBackup},
	{"PATCH", "/api/instances/{id}/backups/{backup}", operator, (*Server).updateBackup},
	{"DELETE", "/api/instances/{id}/backups/{backup}", admin, (*Server).deleteBackup},
	{"POST", "/api/instances/{id}/backups/{backup}/verify", operator, (*Server).verifyBackup},
	{"POST", "/api/instances/{id}/backups/{backup}/restore", admin, (*Server).restoreBackup},
	{"GET", "/api/instances/{id}/backups/{backup}/download", operator, (*Server).downloadBackup},
	{"GET", "/api/instances/{id}/schedules", viewer, (*Server).listSchedules},
	{"POST", "/api/instances/{id}/schedules", admin, (*Server).createSchedule},
	{"GET", "/api/instances/{id}/schedules/{schedule}", viewer, (*Server).getSchedule},
	{"PATCH", "/api/instances/{id}/schedules/{schedule}", admin, (*Server).updateSchedule},
	{"DELETE", "/api/instances/{id}/schedules/{schedule}", admin, (*Server).deleteSchedule},
	{"POST", "/api/instances/{id}/schedules/{schedule}/run", operator, (*Server).runSchedule},
	{"GET", "/api/instances/{id}/schedules/{schedule}/runs", viewer, (*Server).scheduleRuns},
	{"GET", "/api/minecraft/software", viewer, (*Server).minecraftSoftware},
	{"GET", "/api/minecraft/versions", viewer, (*Server).minecraftVersions},
	{"GET", "/api/instances/{id}/minecraft/overview", viewer, (*Server).minecraftOverview},
	{"GET", "/api/instances/{id}/minecraft/properties", viewer, (*Server).getProperties},
	{"PUT", "/api/instances/{id}/minecraft/properties", operator, (*Server).putProperties},
	{"POST", "/api/instances/{id}/minecraft/preflight", viewer, (*Server).minecraftPreflight},
	{"GET", "/api/instances/{id}/minecraft/map", viewer, (*Server).minecraftMap},
	{"GET", "/api/instances/{id}/minecraft/items", viewer, (*Server).minecraftItems},
	{"GET", "/api/instances/{id}/minecraft/icon", viewer, (*Server).getIcon},
	{"PUT", "/api/instances/{id}/minecraft/icon", operator, (*Server).putIcon},
	{"DELETE", "/api/instances/{id}/minecraft/icon", operator, (*Server).deleteIcon},
	{"GET", "/api/instances/{id}/minecraft/worlds", viewer, (*Server).listWorlds},
	{"POST", "/api/instances/{id}/minecraft/worlds/reset", admin, (*Server).resetWorld},
	{"POST", "/api/instances/{id}/minecraft/worlds/upload", admin, (*Server).uploadWorld},
	{"PUT", "/api/instances/{id}/minecraft/worlds/seed", operator, (*Server).putSeed},
	{"GET", "/api/instances/{id}/minecraft/worlds/{world}/download", operator, (*Server).downloadWorld},
	{"POST", "/api/instances/{id}/minecraft/worlds/{world}/datapacks", editor, (*Server).addDatapack},
	{"DELETE", "/api/instances/{id}/minecraft/worlds/{world}/datapacks/{pack}", editor, (*Server).removeDatapack},
	{"GET", "/api/instances/{id}/minecraft/restart", viewer, (*Server).getRestart},
	{"POST", "/api/instances/{id}/minecraft/restart", operator, (*Server).beginRestart},
	{"DELETE", "/api/instances/{id}/minecraft/restart", operator, (*Server).cancelRestart},
	{"PUT", "/api/instances/{id}/minecraft/playit", admin, (*Server).putPlayit},
	{"GET", "/api/instances/{id}/minecraft/invite", viewer, (*Server).getInvite},
	{"POST", "/api/instances/{id}/minecraft/invite", operator, (*Server).makeInvite},
	{"GET", "/api/instances/{id}/minecraft/updates", viewer, (*Server).listUpdates},
	{"POST", "/api/instances/{id}/minecraft/updates", editor, (*Server).startUpdate},
	{"GET", "/api/instances/{id}/minecraft/updates/{update}", viewer, (*Server).getUpdate},
	{"POST", "/api/instances/{id}/minecraft/updates/{update}/revert", admin, (*Server).revertUpdate},
	{"GET", "/api/instances/{id}/minecraft/staging", viewer, (*Server).listStaging},
	{"POST", "/api/instances/{id}/minecraft/staging", admin, (*Server).createStaging},
	{"POST", "/api/instances/{id}/minecraft/staging/{copy}/promote", admin, (*Server).promoteStaging},
	{"DELETE", "/api/instances/{id}/minecraft/staging/{copy}", admin, (*Server).discardStaging},
	{"GET", "/api/minecraft/recipes", viewer, (*Server).listRecipes},
	{"POST", "/api/instances/{id}/minecraft/recipes/{recipe}/preview", editor, (*Server).previewRecipe},
	{"POST", "/api/instances/{id}/minecraft/recipes/{recipe}/apply", editor, (*Server).applyRecipe},
	{"GET", "/api/instances/{id}/minecraft/performance", viewer, (*Server).getPerformance},
	{"POST", "/api/instances/{id}/minecraft/performance/install", editor, (*Server).installSpark},
	{"POST", "/api/instances/{id}/minecraft/performance/profile", operator, (*Server).startProfile},
	{"GET", "/api/instances/{id}/minecraft/players", viewer, (*Server).minecraftPlayers},
	{"GET", "/api/instances/{id}/minecraft/actions", viewer, (*Server).minecraftActions},
	{"POST", "/api/instances/{id}/minecraft/actions/preview", viewer, (*Server).minecraftPreview},
	{"POST", "/api/instances/{id}/minecraft/actions/run", operator, (*Server).minecraftRun},
	{"PUT", "/api/instances/{id}/minecraft/actions/preferences", operator, (*Server).putActionPrefs},
	{"GET", "/api/instances/{id}/minecraft/incidents", viewer, (*Server).minecraftIncidents},
	{"POST", "/api/instances/{id}/minecraft/incidents/{incident}/dismiss", operator, (*Server).dismissIncident},
	{"PUT", "/api/instances/{id}/minecraft/autorestart", admin, (*Server).putAutoRestart},
	{"POST", "/api/instances/{id}/minecraft/incidents/{incident}/explain", operator, (*Server).explainIncident},
	{"GET", "/api/instances/{id}/minecraft/assistant/conversation", viewer, (*Server).getConversation},
	{"DELETE", "/api/instances/{id}/minecraft/assistant/conversation", operator, (*Server).deleteConversation},
	{"POST", "/api/instances/{id}/minecraft/assistant/messages", operator, (*Server).askAssistant},
	{"POST", "/api/instances/{id}/minecraft/assistant/cancel", operator, (*Server).cancelAssistant},
	{"POST", "/api/instances/{id}/minecraft/assistant/proposals/{proposal}/apply", operator, (*Server).applyProposal},
	{"POST", "/api/instances/{id}/minecraft/assistant/proposals/{proposal}/dismiss", operator, (*Server).dismissProposal},
	{"GET", "/api/minecraft/assistant/guide", viewer, (*Server).assistantGuide},
	{"POST", "/api/minecraft/assistant/plans", admin, (*Server).createPlan},
	{"GET", "/api/minecraft/assistant/plans/{plan}", admin, (*Server).getPlan},
	{"POST", "/api/minecraft/assistant/plans/{plan}/create", admin, (*Server).buildPlan},
	{"GET", "/api/settings/assistant", admin, (*Server).getAssistant},
	{"PUT", "/api/settings/assistant", admin, (*Server).putAssistant},
	{"POST", "/api/settings/assistant/test", admin, (*Server).testAssistant},
	{"GET", "/api/minecraft/content/sources", viewer, (*Server).contentSources},
	{"GET", "/api/minecraft/content/search", viewer, (*Server).searchContent},
	{"GET", "/api/minecraft/content/{source}/{content}", viewer, (*Server).contentDetail},
	{"GET", "/api/minecraft/modpacks/search", viewer, (*Server).searchModpacks},
	{"GET", "/api/minecraft/ports/suggest", admin, (*Server).suggestPort},
	{"POST", "/api/minecraft/modpacks/preview", admin, (*Server).previewModpack},
	{"POST", "/api/minecraft/modpacks/upload", admin, (*Server).uploadModpack},
	{"POST", "/api/minecraft/modpacks/install", admin, (*Server).installModpack},
	{"GET", "/api/instances/{id}/content", viewer, (*Server).listContent},
	{"POST", "/api/instances/{id}/content", editor, (*Server).installContent},
	{"DELETE", "/api/instances/{id}/content/{content}", editor, (*Server).removeContent},
	{"POST", "/api/instances/{id}/content/upload", editor, (*Server).uploadContent},
	{"POST", "/api/instances/{id}/content/update", editor, (*Server).updateContent},
	{"POST", "/api/instances/{id}/content/update-all", editor, (*Server).updateAllContent},
	{"POST", "/api/instances/{id}/content/rollback", editor, (*Server).rollbackContent},
	{"GET", "/api/instances/{id}/content/audit", viewer, (*Server).auditContent},
	{"GET", "/api/settings/minecraft/curseforge", admin, (*Server).getCurseForge},
	{"PUT", "/api/settings/minecraft/curseforge", admin, (*Server).putCurseForge},
	{"GET", "/api/instances/{id}/access", viewer, (*Server).getAccess},
	{"PUT", "/api/instances/{id}/access", admin, (*Server).putAccess},
	{"PUT", "/api/instances/{id}/access/wake", admin, (*Server).putWake},
	{"GET", "/api/instances/{id}/access/requests", viewer, (*Server).accessRequests},
	{"POST", "/api/instances/{id}/access/requests/{request}/approve", operator, (*Server).approveAccess},
	{"POST", "/api/instances/{id}/access/requests/{request}/reject", operator, (*Server).rejectAccess},
	{"GET", "/api/instances/{id}/access/allowed", viewer, (*Server).accessAllowed},
	{"DELETE", "/api/instances/{id}/access/allowed/{name}", operator, (*Server).revokeAccess},
	{"DELETE", "/api/instances/{id}/access/denied/{name}", operator, (*Server).forgiveAccess},
	{"GET", "/api/instances/{id}/access/sessions", viewer, (*Server).accessSessions},
	{"POST", "/api/instances/{id}/access/invites", operator, (*Server).createInvite},
	{"PUT", "/api/instances/{id}/tunnel", admin, (*Server).publishInstance},
	{"GET", "/api/tunnel", admin, (*Server).getTunnel},
	{"POST", "/api/tunnel", admin, (*Server).pairTunnel},
	{"PUT", "/api/tunnel", admin, (*Server).pauseTunnel},
	{"DELETE", "/api/tunnel", admin, (*Server).unpairTunnel},
	{"GET", "/api/webhooks", admin, (*Server).listWebhooks},
	{"POST", "/api/webhooks", admin, (*Server).createWebhook},
	{"DELETE", "/api/webhooks/{webhook}", admin, (*Server).deleteWebhook},
	{"GET", "/api/settings/security", admin, (*Server).getSecurity},
	{"PUT", "/api/settings/security", admin, (*Server).putSecurity},
	{"GET", "/api/settings/folders", admin, (*Server).getFolders},
	{"PUT", "/api/settings/folders", admin, (*Server).putFolders},
	{"GET", "/api/folders", admin, (*Server).browseFolders},
	{"GET", "/api/settings/updates", admin, (*Server).getUpdates},
	{"PUT", "/api/settings/updates", admin, (*Server).putUpdates},
	{"GET", "/api/textures", viewer, (*Server).texturesStatus},
	{"GET", "/api/textures/{name}", viewer, (*Server).textureFile},
	{"PUT", "/api/settings/textures", admin, (*Server).putTextures},
	{"GET", "/api/users", admin, (*Server).listUsers},
	{"POST", "/api/users", admin, (*Server).createUser},
	{"PATCH", "/api/users/{id}", admin, (*Server).updateUser},
	{"DELETE", "/api/users/{id}", admin, (*Server).deleteUser},
	{"DELETE", "/api/users/{id}/totp", admin, (*Server).resetTOTP},
	{"GET", "/api/audit", admin, (*Server).audit},
}

// New prepara el servidor.
func New(o Options) (*Server, error) {
	o.Tracker, o.Doctor = minecraftDefaults(o)
	s := &Server{Options: o, sessionCheck: 30 * time.Second, sources: perUserLimit{max: sourceRequestsPerMinute, window: sourceWindow},
		pushTests: perUserLimit{max: pushTestsPerMinute, window: time.Minute}}
	if s.https() && !s.TLS && !s.TrustProxy {
		s.warnProxy()
	}
	s.assistantDefaults()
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
	mux := http.NewServeMux()
	for _, r := range routes {
		mux.Handle(r.method+" "+r.path, s.endpoint(r))
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		s.writeError(w, &apiError{http.StatusNotFound, "not_found", "esa ruta no existe", ""})
	})
	mux.Handle("/", ui)
	s.handler = s.recoverPanics(s.secure(ui.csp, mux))
	return s, nil
}

// ServeHTTP implementa http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

type userKey struct{}

// endpoint aplica sesión y rol antes de llegar a la función de la ruta.
func (s *Server) endpoint(rt route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if rt.access != public {
			user, err := s.authorize(r, rt.access)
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

// authorize comprueba la sesión, el rol y el segundo factor si el rol lo exige. Las rutas
// anySession se libran de lo último: son las que sirven para activarlo.
func (s *Server) authorize(r *http.Request, need access) (store.User, error) {
	user, err := s.authenticate(r)
	if err != nil {
		return store.User{}, err
	}
	return user, permit(r.Context(), s.Auth, user, need)
}

func permit(ctx context.Context, accounts *auth.Service, user store.User, need access) error {
	if !user.Role.AtLeast(requiredRole[need]) {
		return errForbidden
	}
	if need == editor && !user.CanModify() {
		return errNoModify
	}
	if need == anySession {
		return nil
	}
	return accounts.Enforce(ctx, user)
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
