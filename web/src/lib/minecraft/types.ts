/**
 * Tipos del módulo de Minecraft. Las formas «firmes» son las del backend de M1; el resto es la propuesta que documenta
 * docs/MINECRAFT-UI.md y que simula la maqueta (src/lib/minecraft/mock.ts).
 */

import type { Instance } from '../types';

export const MC_TEMPLATE = 'minecraft-java';

/* ---------- Software y versiones (firme) ---------- */
export type McSoftwareKind = 'vanilla' | 'plugins' | 'mods';
/** Lo que elige la persona al crear: «modpack» no es un software, es un paquete que trae su propio loader. */
export type McCreateKind = McSoftwareKind | 'modpack';

export interface McSoftware {
	id: string;
	kind: McSoftwareKind;
	name: string;
	description: string;
	loader?: string;
	experimental: boolean;
	/** Memoria sugerida en este equipo (MB). */
	recommended_ram_mb?: number;
}
export interface McVersion {
	id: string;
	/** `false`: ese software todavía no la tiene estable; instalarla falla. */
	stable: boolean;
	java_major: number;
	/** Cuándo la publicó Mojang; `null` si no se sabe. */
	released_at: string | null;
}
export interface McVersions {
	versions: McVersion[];
	cached_at: string;
	offline: boolean;
}

/* ---------- Resumen (firme) ---------- */
export type McCheckState = 'ok' | 'warn' | 'bad';
export interface McPreflightItem {
	id: string;
	state: McCheckState;
	title: string;
	detail: string;
	fix?: string;
}
export interface McOverview {
	world: { name: string; size_bytes: number; seed?: string; difficulty: string; gamemode: string };
	address: { java: string };
	health: { ram_mb: number; ram_max_mb: number; tps?: number; mspt?: number };
	last_backup_at: string | null;
	preflight: McPreflightItem[];
	software: { id: string; mc_version: string; build: string };
}

/** `server.properties` como texto (clave → valor), igual que en el archivo. */
export type McProperties = Record<string, string>;
/** Un ajuste tal como lo describe el servidor para la versión instalada (`settings` de `GET …/properties`). */
export interface McSettingDef {
	key: string;
	label: string;
	description: string;
	group: 'simple' | 'advanced';
	type: 'string' | 'int' | 'bool' | 'enum';
	default: string;
	min?: number;
	max?: number;
	options?: string[];
	multiline?: boolean;
	secret?: boolean;
	set?: boolean;
	/** Por qué no se cambia aquí. */
	locked?: string;
}
/** `GET …/properties`: los valores y, con servidor real, la lista de ajustes que esa versión tiene. */
export interface McPropertiesView {
	properties: McProperties;
	settings?: McSettingDef[];
	restart_required?: string[];
}
export interface McPropertiesResult {
	properties: McProperties;
	/** Claves cambiadas que solo se aplican al reiniciar. */
	restart_required?: string[];
}

/* ---------- Contenido: plugins, mods, modpacks (propuesta) ---------- */
export type ContentSourceId = 'modrinth' | 'hangar' | 'curseforge';
export type ContentKind = 'plugin' | 'mod';
/** Estado de la clave personal de CurseForge. La clave nunca vuelve del servidor: solo si existe. */
export interface CurseForgeKey {
	key_set: boolean;
	/** Solo al guardar: CurseForge la aceptó. `false` si no se pudo preguntar (sin conexión). */
	verified?: boolean;
}

export interface ContentSource {
	id: ContentSourceId;
	name: string;
	/** Se puede consultar ahora mismo. */
	available: boolean;
	/** Qué tipos de contenido tiene la tienda. */
	kinds?: ContentKind[];
	needs_key: boolean;
	key_set: boolean;
}
export type SideSupport = 'required' | 'optional' | 'unsupported';
export interface ContentDependency {
	id: string;
	name: string;
	kind: 'required' | 'optional' | 'incompatible';
}
export interface ContentHit {
	id: string;
	source: ContentSourceId;
	name: string;
	summary: string;
	author: string;
	downloads: number;
	kind: ContentKind;
	/** Loaders que soporta (paper, spigot, fabric, forge…). */
	loaders: string[];
	mc_versions: string[];
	side: { client: SideSupport; server: SideSupport };
	latest: { version: string; dependencies: ContentDependency[] };
}
export interface ContentSearchResult {
	hits: ContentHit[];
	total: number;
	offline?: boolean;
}
export interface ContentItem {
	id: string;
	source: ContentSourceId;
	name: string;
	kind: ContentKind;
	version: string;
	file: string;
	loaders: string[];
	mc_versions: string[];
	side: { client: SideSupport; server: SideSupport };
	dependencies: ContentDependency[];
	update_to?: string;
	installed_at: string;
	/** Solo con servidor real. */
	version_id?: string;
	size?: number;
	/** `false`: un jar que alguien copió a mano (`source: "local"`). */
	managed?: boolean;
	/** Estaba anotado pero su archivo ya no está. */
	missing?: boolean;
	/** `false`: se instaló solo porque otro lo necesita. */
	requested?: boolean;
	installed_by?: string;
}
/** Lo que se puede deshacer con `rollback`. */
export interface ContentUndo {
	id: string;
	action: 'install' | 'update' | 'remove';
	names: string[];
	user: string;
	at: string;
}
export interface ContentList {
	items: ContentItem[];
	undo: ContentUndo | null;
	offline?: boolean;
}
export interface ContentInstallResult {
	installed: ContentItem[];
	warnings?: string[];
	optional?: { id: string; name: string; kind: string }[];
	restart_required?: boolean;
}
export interface ContentSearchParams {
	source: ContentSourceId;
	q: string;
	kind: ContentKind;
	mc_version?: string;
	loader?: string;
	page?: number;
}
export interface ModpackHit {
	id: string;
	source?: string;
	url?: string;
	version?: string;
	name: string;
	summary: string;
	author: string;
	downloads: number;
	loader: string;
	mc_version: string;
	mods: number;
}

export type AuditSeverity = 'warn' | 'bad';
export interface AuditFinding {
	id: string;
	severity: AuditSeverity;
	/** Los de `auditContent` y, con servidor real, también `incompatible`, `not_recognized`, `missing_file`, `changed_file`, `wrong_folder` y `manual_download`. */
	code: string;
	title: string;
	detail: string;
	fix?: string;
	/** Un arreglo con botón (solo del servidor). */
	action?: { action: 'install' | 'update' | 'remove'; source: string; id: string };
	items: string[];
}

/** Lo que dice `POST /api/minecraft/modpacks/preview` de un paquete antes de instalarlo. */
export interface ModpackScript {
	path: string;
	size: number;
	text: string;
	truncated: boolean;
}
export interface ModpackPreview {
	token: string;
	format: 'modrinth' | 'curseforge' | 'files';
	name: string;
	version: string;
	software: string;
	mc_version: string;
	loader_version?: string;
	files: number;
	size: number;
	client_only: number;
	recommended_ram_mb: number;
	ignored: string[];
	warnings: string[];
	manual: unknown[];
	scripts: ModpackScript[];
}

/* ---------- Jugadores, acciones y doctor (M4, contrato firme: docs/API.md) ---------- */
export interface McPlayerOnline {
	name: string;
	/** Hora de la línea de la consola que anunció la entrada; `null` si no se sabe. No hay `ping_ms`: el servidor no lo da por jugador. */
	since: string | null;
}
export interface McPlayerCount {
	online: number;
	max: number;
	/** De dónde sale la cuenta: el aviso del propio servidor o la consola. */
	source: 'ping' | 'console';
	latency_ms?: number;
}
export interface McSession {
	joined: string;
	left?: string;
	/** `server_stopped`: la visita terminó porque el servidor se cerró. */
	ended_by?: string;
}
export interface McPlayers {
	online: McPlayerOnline[];
	count: McPlayerCount;
	ops: string[];
	op_levels: { name: string; level: number }[];
	whitelist: string[];
	whitelist_enabled: boolean;
	banned: { name: string; reason: string; at: string | null }[];
	known: string[];
	history: { name: string; sessions: McSession[] }[];
	/** `online-mode=false`: cualquiera entra con el nombre que quiera. */
	offline_mode: boolean;
	/** Archivos de jugadores que existen pero no se entienden. */
	problems: string[];
}

export type McParamType = 'player' | 'enum' | 'text' | 'int';
/** De qué lista sale la sugerencia de un jugador. */
export type McParamSource = 'online' | 'known' | 'ops' | 'banned' | 'whitelist';
export interface McParamDef {
	key: string;
	label: string;
	type: McParamType;
	optional?: boolean;
	options?: string[];
	/** Nombre en español de cada opción de un `enum`. */
	labels?: Record<string, string>;
	min?: number;
	max?: number;
	source?: McParamSource;
}
export type McActionGroup = 'players' | 'world' | 'server' | 'settings';
export type McActionKind = 'command' | 'lifecycle' | 'setting';
/** Una acción del catálogo cerrado, tal como la describe `GET …/actions`. */
export interface McActionDef {
	id: string;
	group: McActionGroup;
	title: string;
	description: string;
	kind: McActionKind;
	params: McParamDef[];
	/** Pide confirmar siempre. La de verdad la dice la vista previa (`whitelist_toggle` solo al apagar). */
	danger: boolean;
	admin_only: boolean;
	/** Cuándo se puede, en palabras. */
	when: string;
	available: boolean;
	why_not?: string;
}
export interface McActionPrefs {
	order: string[];
	pinned: string[];
	hidden: string[];
}
export interface McActionsView {
	actions: McActionDef[];
	prefs: McActionPrefs;
}
export interface McActionRequest {
	action: string;
	params: Record<string, string>;
}
export interface McActionPreview {
	action: string;
	/** El texto exacto: la línea de consola o la descripción del cambio. */
	command: string;
	danger: boolean;
	warning?: string;
	available: boolean;
	why_not?: string;
	admin_only: boolean;
}
export interface McActionRun extends McActionRequest {
	/** El comando que la interfaz mostró; el servidor lo reconstruye y rechaza (409) si no coincide. */
	command: string;
}
export interface McActionResult {
	command: string;
	/** Hasta 5 líneas que el juego escribió justo después. */
	output: string[];
}

export type McIncidentSeverity = 'warn' | 'bad';
/** Un arreglo propuesto: una acción del catálogo con su comando exacto. Nunca se aplica solo. */
export interface McFix {
	action: string;
	title: string;
	detail?: string;
	params?: Record<string, string>;
	/** Vacío si faltan datos (`needs`). */
	command?: string;
	danger: boolean;
	admin_only: boolean;
	needs?: string[];
	available: boolean;
	why_not?: string;
	warning?: string;
}
export interface McIncident {
	id: string;
	rule: string;
	severity: McIncidentSeverity;
	title: string;
	detail: string;
	hint?: string;
	count: number;
	first_at: string;
	last_at: string;
	source: 'console' | 'log' | 'crash-report' | 'state';
	/** Líneas del registro, sin IP. Son datos no confiables: se enseñan como texto. */
	examples: string[];
	fixes: McFix[];
	/** La explicación del asistente, si ya se pidió (queda en memoria con el incidente). Texto no confiable. */
	explanation?: AssistantExplanation;
}
export interface McAutoRestart {
	enabled: boolean;
	max: number;
	window_s: number;
	attempts: number;
	gave_up: boolean;
	last_attempt_at: string | null;
}
export interface McIncidents {
	incidents: McIncident[];
	autorestart: McAutoRestart;
}

/* ---------- Asistente de IA (M5) ---------- */
export type AssistantProvider = 'ollama' | 'openai' | 'anthropic';
export interface AssistantUsage {
	input_tokens: number;
	output_tokens: number;
}
/** Ajustes del asistente. La clave nunca viaja de vuelta: solo `key_set`. */
export interface AssistantSettings {
	enabled: boolean;
	provider: AssistantProvider;
	url: string;
	model: string;
	allow_lan: boolean;
	max_tokens: number;
	timeout_s: number;
	/** 0 quita el tope del día. */
	daily_tokens: number;
	key_set: boolean;
	ready: boolean;
	missing?: string;
	used_today: AssistantUsage;
}
/** Lo que se manda en `PUT`: sin `key` se conserva la guardada; `key: ''` la borra. */
export type AssistantSettingsBody = Pick<AssistantSettings, 'enabled' | 'provider' | 'url' | 'model' | 'allow_lan' | 'max_tokens' | 'timeout_s' | 'daily_tokens'> & { key?: string };

export type AssistantProposalKind = 'action' | 'setting' | 'install' | 'remove' | 'version';
/** Un plugin o mod de una tienda con la versión exacta que se vio. Todo texto es dato no confiable. */
export interface AssistantContent {
	source: string;
	id: string;
	version_id?: string;
	name: string;
	version: string;
	summary?: string;
	author?: string;
	url?: string;
	downloads?: number;
	needs?: string[];
}
/** Una propuesta ya validada por el servidor. Nunca se aplica sola: solo con un clic en «Aplicar» que manda `command` tal cual. */
export interface AssistantProposal {
	id: string;
	kind: AssistantProposalKind;
	title: string;
	detail: string;
	command: string;
	state: 'open' | 'applied' | 'dismissed';
	action?: string;
	params?: Record<string, string>;
	key?: string;
	value?: string;
	content?: AssistantContent;
	danger: boolean;
	admin_only: boolean;
	warning?: string;
	available: boolean;
	why_not?: string;
}
export interface AssistantMessage {
	id: string;
	role: 'user' | 'assistant';
	/** Lo escribió el modelo (o la persona): texto plano no confiable. Si `system`, lo escribió Colmena. */
	text: string;
	at: string;
	user?: string;
	incident?: string;
	proposals?: AssistantProposal[];
	notices?: string[];
	model?: string;
	usage?: AssistantUsage;
	system?: boolean;
}
export interface AssistantConversation {
	messages: AssistantMessage[];
	usage: AssistantUsage;
	busy: boolean;
	ready: boolean;
	missing?: string;
}
export interface AssistantApplied {
	message: string;
	output: string[];
	change?: ContentInstallResult;
}
export interface AssistantExplanation {
	text: string;
	model?: string;
	fixes?: McFix[];
	notices?: string[];
}

/** Guía para armar un servidor («Ayúdame a armarlo»). */
export interface PlanOption {
	value: string;
	label: string;
	detail?: string;
}
export interface PlanStep {
	key: 'kind' | 'style' | 'players' | 'mc_version' | 'text' | string;
	label: string;
	type: 'choice' | 'number' | 'text';
	options?: PlanOption[];
	min?: number;
	max?: number;
}
export interface PlanGuide {
	questions: PlanStep[];
	ai_ready: boolean;
}
export interface PlanAnswers {
	kind?: string;
	style?: string;
	players?: number;
	mc_version?: string;
	text?: string;
	previous?: string;
}
export interface PlanItem extends AssistantContent {
	requested: boolean;
	why: string;
	origin: 'colmena' | 'ia';
	warning?: string;
}
export interface PlanDraft {
	id: string;
	kind: string;
	software: string;
	software_name: string;
	mc_version: string;
	java_major: number;
	ram_mb: number;
	players: number;
	max_players: number;
	difficulty: string;
	gamemode: string;
	items: PlanItem[];
	dropped: { name: string; reason: string }[];
	modpacks: AssistantContent[];
	reply: string;
	notes: string[];
	questions: string[];
	used_ai: boolean;
	model?: string;
	usage: AssistantUsage;
	summary: string;
	expires_at: string;
}
export interface PlanCreateBody {
	name: string;
	eula_accepted: boolean;
	items?: string[];
	ram_mb?: number;
	port?: number;
}

/* ---------- Acceso y túnel (M6; contrato en docs/API.md) ---------- */
/** `open`: cualquiera con la dirección. `whitelist`: la lista blanca de Minecraft. `gate`: la portería (aprobar a mano). */
export type McAccessMode = 'open' | 'whitelist' | 'gate';
/** `off` sin relay | `paused` | `connecting` | `connected`. */
export type McTunnelPhase = 'off' | 'paused' | 'connecting' | 'connected';
export interface McPublished {
	enabled: boolean;
	name: string;
	/** Lo que escriben los amigos; `null` sin relay. */
	address: string | null;
	/** Si ahora mismo se llega por ahí. */
	open: boolean;
	phase: McTunnelPhase;
	error: string;
}
export interface McInviteSummary {
	id: string;
	label: string;
	expires_at: string;
}
export interface McAccess {
	mode: McAccessMode;
	/** El modo está guardado pero vale al reiniciar el servidor. */
	restart_required: boolean;
	/** Con `true` el nombre se puede falsificar y lo que decide es la dirección. */
	offline_mode: boolean;
	port: number;
	pending: number;
	allowed: number;
	/** Los que pasan ahora por la portería o el túnel. */
	inside: number;
	invites: McInviteSummary[];
	tunnel: McPublished;
	/** Avisos para enseñar tal cual. */
	warnings: string[];
}
export interface AccessRequest {
	id: string;
	name: string;
	/** Un *viewer* la recibe recortada (`203.0.113.x`); en IPv6, la red de su casa (`…/64`). */
	ip: string;
	via: 'direct' | 'tunnel';
	at: string;
	last_at: string;
	attempts: number;
	/** Ese nombre ya está aprobado desde otra dirección: puede ser el mismo amigo o alguien que se hace pasar por él. */
	name_known: boolean;
	invited: boolean;
	invite: string;
}
export interface AccessAllowed {
	name: string;
	addresses: string[];
	approved_by: string;
	since: string;
	online: boolean;
}
export interface AccessDenied {
	name: string;
	ip: string;
	at: string;
}
export interface AccessList {
	allowed: AccessAllowed[];
	denied: AccessDenied[];
}
export interface AccessSession {
	name: string;
	ip: string;
	via: 'direct' | 'tunnel';
	started_at: string;
	/** `null` mientras sigue dentro (`online`) o si Colmena se cerró de golpe. */
	ended_at: string | null;
	online: boolean;
}
export interface McInvite {
	id: string;
	label: string;
	expires_at: string;
	/** Solo se ve al crearla. */
	code: string;
	/** Dirección con el código delante; `null` sin túnel ni dominio propio con comodín. */
	address: string | null;
}
export interface McTunnel {
	phase: McTunnelPhase;
	relay: string;
	domain: string;
	account: string;
	max_tunnels: number;
	since: string | null;
	latency_ms: number | null;
	players: number;
	bytes_in: number;
	bytes_out: number;
	error: string;
}
/** Lo que llega por el WebSocket de la instancia cuando entra una solicitud nueva (sin la dirección). */
export interface AccessEvent {
	request: string;
	name: string;
	invited: boolean;
	pending: number;
}

/* ---------- Mundos (propuesta) ---------- */
export interface McWorld {
	name: string;
	size_bytes: number;
	seed?: string;
	active: boolean;
	datapacks: string[];
}

/** Cuerpo de `POST /api/minecraft/modpacks/install` (el resto es como `POST /api/instances`). */
export interface ModpackInstallBody {
	token: string;
	name: string;
	variables: Record<string, unknown>;
	ports?: Record<string, number>;
	limits?: { ram_mb: number };
	restart?: { enabled: boolean; max_attempts: number; delay_s: number };
	tags?: string[];
	/** Guiones del pack que se conservan; sin esto, ninguno. */
	keep_scripts?: string[];
}

/** Lo que la interfaz usa del servidor para Minecraft. Se mezcla en `Backend` (types.ts). */
export interface MinecraftBackend {
	mcSoftware(): Promise<McSoftware[]>;
	mcVersions(software: string): Promise<McVersions>;
	mcOverview(id: string): Promise<McOverview>;
	mcPreflight(id: string): Promise<McPreflightItem[]>;
	mcGetProperties(id: string): Promise<McPropertiesView>;
	mcPutProperties(id: string, properties: McProperties): Promise<McPropertiesResult>;
	mcContentSources(): Promise<ContentSource[]>;
	mcCurseforge(): Promise<CurseForgeKey>;
	/** Con una cadena vacía borra la clave. */
	mcCurseforgeSave(key: string): Promise<CurseForgeKey>;
	mcContentSearch(p: ContentSearchParams): Promise<ContentSearchResult>;
	mcModpacks(q: string): Promise<ModpackHit[]>;
	mcContentList(id: string): Promise<ContentList>;
	mcContentAudit(id: string): Promise<AuditFinding[]>;
	mcContentRollback(id: string): Promise<ContentList>;
	mcModpackPreview(b: { source?: string; id: string; version_id?: string }): Promise<ModpackPreview>;
	mcModpackInstall(b: ModpackInstallBody): Promise<{ instance: Instance }>;
	mcContentInstall(id: string, b: { source: ContentSourceId; content_id: string; version_id?: string; force?: boolean }): Promise<ContentInstallResult>;
	mcContentRemove(id: string, contentId: string, source: string, force?: boolean): Promise<void>;
	mcContentUpdate(id: string, ids: string[]): Promise<ContentInstallResult>;
	mcPlayers(id: string): Promise<McPlayers>;
	mcActions(id: string): Promise<McActionsView>;
	mcActionPreview(id: string, b: McActionRequest): Promise<McActionPreview>;
	mcRunAction(id: string, b: McActionRun): Promise<McActionResult>;
	mcActionPrefs(id: string, prefs: McActionPrefs): Promise<McActionPrefs>;
	mcIncidents(id: string): Promise<McIncidents>;
	mcIncidentDismiss(id: string, incident: string): Promise<void>;
	mcAutoRestart(id: string, enabled: boolean): Promise<McAutoRestart>;
	mcAssistantSettings(): Promise<AssistantSettings>;
	mcAssistantSave(b: AssistantSettingsBody): Promise<AssistantSettings>;
	mcAssistantTest(): Promise<{ models: string[] }>;
	mcAssistant(id: string): Promise<AssistantConversation>;
	mcAssistantAsk(id: string, text: string, incident?: string, signal?: AbortSignal): Promise<AssistantMessage[]>;
	mcAssistantCancel(id: string): Promise<boolean>;
	mcAssistantForget(id: string): Promise<void>;
	mcAssistantApply(id: string, proposal: string, command: string): Promise<AssistantApplied>;
	mcAssistantDismiss(id: string, proposal: string): Promise<void>;
	mcIncidentExplain(id: string, incident: string, refresh?: boolean, signal?: AbortSignal): Promise<AssistantExplanation>;
	mcPlanGuide(): Promise<PlanGuide>;
	mcPlanDraft(a: PlanAnswers): Promise<PlanDraft>;
	mcPlanCreate(plan: string, b: PlanCreateBody): Promise<{ instance: Instance; task: { id: string } | null }>;
	mcAccess(id: string): Promise<McAccess>;
	mcAccessMode(id: string, mode: McAccessMode): Promise<McAccess>;
	mcAccessRequests(id: string): Promise<AccessRequest[]>;
	/** Devuelve la lista de solicitudes que quedan. */
	mcAccessDecide(id: string, request: string, allow: boolean): Promise<AccessRequest[]>;
	mcAccessAllowed(id: string): Promise<AccessList>;
	mcAccessRevoke(id: string, name: string): Promise<void>;
	mcAccessForgive(id: string, name: string): Promise<void>;
	mcAccessSessions(id: string, limit?: number): Promise<AccessSession[]>;
	mcAccessInvite(id: string, b: { label?: string; hours?: number }): Promise<McInvite>;
	mcTunnelPublish(id: string, b: { enabled: boolean; name?: string }): Promise<McPublished>;
	mcTunnel(): Promise<McTunnel>;
	mcTunnelPair(code: string): Promise<McTunnel>;
	mcTunnelPause(paused: boolean): Promise<McTunnel>;
	mcTunnelUnpair(): Promise<void>;
	mcWorlds(id: string): Promise<McWorld[]>;
	mcWorldReset(id: string, name: string): Promise<void>;
}
