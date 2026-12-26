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
	code?: string;
	params?: Record<string, string>;
	fixes?: McFix[];
}
export interface McOverview {
	world: { name: string; size_bytes: number; seed?: string; difficulty: string; gamemode: string };
	/** `java` es la de casa; las demás sirven desde fuera y solo vienen si las hay. */
	address: { java: string; tunnel?: string; tailscale?: string; playit?: string };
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
	/** Lo que no se instaló del modpack por ser solo de cliente. Falta en `rollback` y en servidores viejos. */
	left_out?: ModpackLeftOut[];
}
/** Por qué un mod se toma por solo de cliente (o se queda aunque lo parezca: `needed`, `undecided`). */
export type ModpackModWhy = 'pack' | 'store' | 'file' | 'known' | 'needed' | 'undecided';
export type ModpackModGroup = 'both' | 'server' | 'client' | 'unknown';
export interface ModpackMod {
	name: string;
	file: string;
	group: ModpackModGroup;
	why?: ModpackModWhy;
	/** Quién lo necesita, con `needed` y `undecided`. */
	by?: string[];
}
export interface ModpackLeftOut {
	name: string;
	file: string;
	why?: ModpackModWhy;
	source?: string;
	id?: string;
}
export interface ContentInstallResult {
	installed: ContentItem[];
	warnings?: string[];
	optional?: { id: string; name: string; kind: string }[];
	restart_required?: boolean;
}
/** Vista previa de `POST …/content/update` (`dry_run`): qué se subiría, qué se salta, las dependencias nuevas y el sello del plan. */
export interface ContentUpdatePlan {
	updates: { id: string; source: string; name: string; from: string; to: string; channel?: string }[];
	skipped: { name: string; reason: string }[];
	adds: string[];
	confirm: string;
}
export interface ContentSearchParams {
	source: ContentSourceId;
	q: string;
	kind: ContentKind;
	mc_version?: string;
	loader?: string;
	page?: number;
}
/** Las tiendas donde se buscan modpacks. */
export type ModpackSource = 'modrinth' | 'curseforge';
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
	params?: Record<string, string>;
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
export interface ModpackManual {
	name: string;
	file: string;
	url: string;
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
	/** Los mods que trae, cada uno en su grupo; los de `client` no se instalan. Falta en servidores viejos. */
	mods?: ModpackMod[];
	/** Se usa el paquete para servidores que publica su autor. */
	server_pack?: boolean;
	recommended_ram_mb: number;
	/** Cómo correrá en este equipo: bien, justo o no, y qué manda (ram, ram_free, disk). Los 0 son «no se sabe». */
	fit?: { verdict: 'ok' | 'tight' | 'no'; why?: string; need_ram_mb: number; total_ram_mb: number; free_ram_mb: number; need_disk_mb: number; free_disk_mb: number };
	ignored: string[];
	warnings: string[];
	/** Archivos que su autor no deja descargar a un programa. */
	manual: ModpackManual[];
	scripts: ModpackScript[];
	/** Sello del pack: se devuelve al instalar para comprobar que es el mismo que se vio. */
	confirm?: string;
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

export type McParamType = 'player' | 'enum' | 'text' | 'int' | 'item';
export interface McItem {
	id: string;
	es: string;
	en: string;
}
export interface McItems {
	state: 'loading' | 'ready' | 'unavailable';
	version: string;
	items: McItem[];
}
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
	code?: string;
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
	params?: Record<string, string>;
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
export interface CodedText {
	code?: string;
	params?: Record<string, string>;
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
	missing_code?: string;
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
	warning_code?: string;
	warning_params?: Record<string, string>;
	available: boolean;
	why_not?: string;
	why_not_code?: string;
}
export interface AssistantMessage {
	id: string;
	role: 'user' | 'assistant';
	/** Lo escribió el modelo (o la persona): texto plano no confiable. Si `system`, lo escribió Colmena. */
	text: string;
	code?: string;
	params?: Record<string, string>;
	at: string;
	user?: string;
	incident?: string;
	proposals?: AssistantProposal[];
	notices?: string[];
	notice_codes?: CodedText[];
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
	missing_code?: string;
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
	why_code?: string;
	origin: 'colmena' | 'ia';
	warning?: string;
	warning_code?: string;
	warning_params?: Record<string, string>;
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
	dropped: { name: string; reason: string; code?: string; params?: Record<string, string> }[];
	modpacks: AssistantContent[];
	reply: string;
	notes: string[];
	note_codes?: CodedText[];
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
	/** El juego ve la dirección real de cada jugador. Solo con la portería. */
	real_ip: boolean;
	/** El software instalado lo admite (Paper, Purpur o Folia); si no, no se ofrece. */
	real_ip_supported: boolean;
	port: number;
	pending: number;
	allowed: number;
	/** Los que pasan ahora por la portería o el túnel. */
	inside: number;
	invites: McInviteSummary[];
	tunnel: McPublished;
	/** Dirección por Tailscale y la de Playit pegada a mano; vacías si no hay. */
	tailscale?: string;
	playit?: string;
	/** Encender cuando alguien intenta entrar; `idle_minutes` 0 es no apagar nunca. */
	wake?: McWake;
	/** Avisos para enseñar tal cual. */
	warnings: string[];
	warning_codes?: string[];
}
export interface McWake {
	on: boolean;
	idle_minutes: number;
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

/* ---------- Mundos, reinicio con aviso e invitación (M7a; contrato firme: docs/API.md) ---------- */
export interface McWorldDimension {
	id: string;
	size_bytes: number;
}
export interface McDatapack {
	file: string;
	folder: boolean;
	description: string;
	format: number;
	size_bytes: number;
	enabled?: boolean;
	problem?: string;
}
export interface McWorld {
	name: string;
	active: boolean;
	exists?: boolean;
	size_bytes: number;
	modified_at?: string | null;
	seed?: string;
	mc_version?: string;
	folders?: string[];
	dimensions?: McWorldDimension[];
	datapacks: string[];
	packs?: McDatapack[];
	problem?: string;
}
export interface McWorldsView {
	worlds: McWorld[];
	next_seed: string;
}
export interface McChangedWorlds extends McWorldsView {
	backup: string;
	notes: string[];
}
export interface McWorldResetBody {
	name: string;
	dimension?: string;
	seed?: string;
	drop_datapacks?: boolean;
}
export interface McDatapackAdded {
	datapack: McDatapack;
	restart_required: boolean;
}
export interface McWorldUploadHandle<T = McChangedWorlds> {
	promise: Promise<T>;
	abort(): void;
}

export type McRestartAction = 'restart' | 'stop' | 'update';
export type McRestartMode = 'countdown' | 'when_empty';
export type McRestartPhase = 'waiting' | 'countdown' | 'stopping' | 'updating' | 'starting' | 'done' | 'failed' | 'canceled';
export interface McRestartOptions {
	action?: McRestartAction;
	mode?: McRestartMode;
	seconds?: number;
	always_count?: boolean;
	max_wait_s?: number;
	on_timeout?: 'force' | 'cancel';
}
export interface McRestartOp {
	action: McRestartAction;
	mode: McRestartMode;
	phase: McRestartPhase;
	until: string | null;
	players: number;
	error: string;
	user: string;
	started_at: string;
	finished_at: string | null;
}

export interface McInviteCardCode {
	id: string;
	label: string;
	expires_at: string;
	code: string;
}
export interface McInviteCard {
	name: string;
	edition: string;
	software: string;
	mc_version: string;
	address: string;
	scope: 'internet' | 'local' | string;
	local_address: string;
	mode: McAccessMode | string;
	offline_mode: boolean;
	mods?: string;
	invite: McInviteCardCode | null;
	steps: string[];
	step_codes?: string[];
	text: string;
	warnings: string[];
	warning_codes?: string[];
}

/* ---------- Actualizaciones seguras, staging, recetas y rendimiento (M7b; docs/API.md) ---------- */
export type McUpdateKind = 'content' | 'server' | 'modpack' | 'recipe' | 'promote';
export type McUpdateStatus = 'running' | 'done' | 'failed' | 'reverting' | 'reverted';
export type McRiskLevel = 'info' | 'confirm' | 'blocked';
export interface McUpdateChange {
	action: 'update' | 'add' | 'remove' | string;
	name: string;
	from?: string;
	to?: string;
	detail?: string;
}
export interface McUpdateRisk {
	id: string;
	level: McRiskLevel;
	title: string;
	detail: string;
	items: string[];
	params?: Record<string, string>;
}
export interface McUpdatePreview {
	kind: McUpdateKind;
	title: string;
	title_code?: string;
	title_params?: Record<string, string>;
	changes: McUpdateChange[];
	risks: McUpdateRisk[];
	notes: string[];
	note_codes?: CodedText[];
	blocked: boolean;
	token?: string;
	/** Sello del plan (contenido y modpacks): se manda al aplicar para comprobar que sigue siendo el mismo. */
	confirm?: string;
}
export interface McUpdateCheck {
	ok: boolean;
	ready: boolean;
	seconds: number;
	incidents: { id: string; rule: string; title: string; detail: string; hint?: string; params?: Record<string, string> }[];
	findings: AuditFinding[];
	error: string;
	error_code?: string;
	error_params?: Record<string, string>;
}
export interface McUpdateEntry {
	id: string;
	kind: McUpdateKind;
	title: string;
	title_code?: string;
	title_params?: Record<string, string>;
	status: McUpdateStatus;
	phase: string;
	auto_revert: boolean;
	changes: McUpdateChange[];
	accepted: string[];
	backup_id: string;
	check: McUpdateCheck | null;
	error: string;
	error_code?: string;
	error_params?: Record<string, string>;
	user: string;
	created_at: string;
	finished_at: string | null;
	reverted_at: string | null;
	reverted_by: string;
	revert_check: McUpdateCheck | null;
	before: { variables: Record<string, unknown> | null; software: string; mc_version: string; build: string; online: boolean };
	changed: boolean;
	task: string;
	revertible: boolean;
	revert_note: string;
	revert_code?: string;
	revert_params?: Record<string, string>;
}
export interface McUpdatesView {
	current: { software: string; mc_version: string; build: string } | null;
	updates: McUpdateEntry[];
}
export interface McUpdateHow {
	dry_run?: boolean;
	auto_revert?: boolean;
	accept?: string[];
}
export interface McUpdateRequest extends McUpdateHow {
	kind: McUpdateKind;
	ids?: string[];
	mc_version?: string;
	loader_version?: string;
	remove_incompatible?: boolean;
	token?: string;
	source?: string;
	id?: string;
	version_id?: string;
	/** Sello que dio la vista previa (`confirm` de `McUpdatePreview`). */
	confirm?: string;
}
export interface McUpdateStarted {
	update: McUpdateEntry;
	task: { id: string };
}

export interface McStagingCopy {
	id: string;
	name: string;
	state: 'creating' | 'ready' | 'failed';
	error: string;
	online: boolean;
	port: number;
	network: boolean;
	software: string;
	mc_version: string;
	build: string;
	warnings: string[];
	warning_codes?: CodedText[];
	user: string;
	created_at: string;
	promoted_at: string | null;
}
export interface McStagingView {
	copies: McStagingCopy[];
	copy_of: string | null;
	max: number;
}
export interface McStagingCreateBody {
	name: string;
	port?: number;
	network?: boolean;
}

export interface McRecipeItem {
	source: string;
	id: string;
	name: string;
	why: string;
	optional: boolean;
}
export interface McRecipe {
	id: string;
	version: number;
	name: string;
	summary: string;
	kind: ContentKind;
	software: string[];
	items: McRecipeItem[];
	notes: string[];
}
export interface McRecipeLine {
	source: string;
	id: string;
	name: string;
	status: 'install' | 'dependency' | 'installed' | 'left_out' | 'skipped' | string;
	version: string;
	version_id: string;
	why: string;
	reason: string;
	optional: boolean;
	url: string;
	size: number;
}
export interface McRecipePreview {
	recipe: McRecipe;
	items: McRecipeLine[];
	warnings: string[];
	risks: McUpdateRisk[];
	confirm: string;
}
export interface McRecipeApplyBody {
	items?: string[];
	confirm: string;
	auto_revert?: boolean;
	accept?: string[];
}

export interface McPerfReport {
	id: string;
	source: 'spark' | 'colmena' | string;
	at: string;
	seconds: number;
	user: string;
	tps?: { last_5s: number; last_10s: number; last_1m: number; last_5m: number; last_15m: number } | null;
	ticks?: { min: number; median: number; p95: number; max: number } | null;
	cpu?: { process_10s: number; process_1m: number; system_10s: number; system_1m: number } | null;
	memory?: { used_mb: number; max_mb: number; percent: number } | null;
	players: number;
	state: 'ok' | 'warn' | 'bad' | string;
	title: string;
	title_code?: string;
	title_params?: Record<string, string>;
	advice: string[];
	advice_codes?: CodedText[];
	incidents: string[];
	incident_rules?: string[];
	file: string;
	link: string;
}
export interface McPerformanceView {
	spark: 'bundled' | 'installed' | 'missing' | 'unavailable' | string;
	note: string;
	note_code?: string;
	note_params?: Record<string, string>;
	online: boolean;
	tps: number | null;
	mspt: number | null;
	reports: McPerfReport[];
	upload_notice: string;
}
export interface McProfileRequest {
	seconds?: number;
	share?: boolean;
	accept_upload?: boolean;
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
	dir?: string;
	/** Sello de la vista previa (`ModpackPreview.confirm`). */
	confirm?: string;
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
	mcModpacks(q: string, source?: ModpackSource): Promise<ModpackHit[]>;
	/** Un puerto libre para un servidor nuevo (solo administrador). */
	mcSuggestPort(): Promise<number>;
	mcContentList(id: string): Promise<ContentList>;
	mcContentAudit(id: string): Promise<AuditFinding[]>;
	mcContentRollback(id: string): Promise<ContentList>;
	mcModpackPreview(b: { source?: string; id: string; version_id?: string }): Promise<ModpackPreview>;
	mcModpackUpload(file: File, onProgress: (p: { loaded: number; total: number }) => void): McWorldUploadHandle<ModpackPreview>;
	mcModpackInstall(b: ModpackInstallBody): Promise<{ instance: Instance }>;
	mcContentInstall(id: string, b: { source: ContentSourceId; content_id: string; version_id?: string; force?: boolean }): Promise<ContentInstallResult>;
	mcContentRemove(id: string, contentId: string, source: string, force?: boolean): Promise<void>;
	/** Vista previa de la actualización (`dry_run`); trae el sello `confirm`. Sin ids, todo lo que tenga versión nueva. */
	mcContentUpdatePreview(id: string, ids: string[]): Promise<ContentUpdatePlan>;
	/** Aplica la actualización; con `confirm` el servidor comprueba que el plan no cambió (`409 plan_changed`). */
	mcContentUpdate(id: string, ids: string[], confirm?: string): Promise<ContentInstallResult>;
	mcPlayers(id: string): Promise<McPlayers>;
	mcItems(id: string): Promise<McItems>;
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
	/** Sin `realIp`, la IP real se queda como estaba. */
	mcAccessMode(id: string, mode: McAccessMode, realIp?: boolean): Promise<McAccess>;
	mcPlayit(id: string, address: string): Promise<McAccess>;
	/** Sin `idleMinutes` se queda el que había, o el de siempre. */
	mcWake(id: string, on: boolean, idleMinutes?: number): Promise<McAccess>;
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
	mcWorlds(id: string): Promise<McWorldsView>;
	mcWorldReset(id: string, b: McWorldResetBody): Promise<McChangedWorlds>;
	mcWorldSeed(id: string, seed: string): Promise<{ next_seed: string }>;
	mcWorldUpload(id: string, file: File, opts: { name?: string; replace?: boolean; activate?: boolean }, onProgress: (p: { loaded: number; total: number }) => void): McWorldUploadHandle<McChangedWorlds>;
	mcWorldDownload(id: string, world: string): void;
	mcDatapackAdd(id: string, world: string, file: File, replace: boolean, onProgress: (p: { loaded: number; total: number }) => void): McWorldUploadHandle<McDatapackAdded>;
	mcDatapackRemove(id: string, world: string, pack: string): Promise<void>;
	mcRestartGet(id: string): Promise<{ operation: McRestartOp | null }>;
	mcRestartStart(id: string, opts: McRestartOptions): Promise<{ operation: McRestartOp }>;
	mcRestartCancel(id: string): Promise<{ operation: McRestartOp }>;
	mcInviteGet(id: string): Promise<McInviteCard>;
	mcInviteCreate(id: string, b: { label?: string; hours?: number }): Promise<McInviteCard>;
	mcUpdates(id: string): Promise<McUpdatesView>;
	mcUpdatePreview(id: string, b: McUpdateRequest): Promise<McUpdatePreview>;
	mcUpdateStart(id: string, b: McUpdateRequest): Promise<McUpdateStarted>;
	mcUpdateGet(id: string, update: string): Promise<McUpdateEntry>;
	mcUpdateRevert(id: string, update: string): Promise<{ id: string }>;
	mcStagingList(id: string): Promise<McStagingView>;
	mcStagingCreate(id: string, b: McStagingCreateBody): Promise<{ copy: McStagingCopy; task: { id: string } }>;
	mcStagingPromotePreview(id: string, copy: string, b: { world?: boolean }): Promise<McUpdatePreview>;
	mcStagingPromote(id: string, copy: string, b: { world?: boolean } & McUpdateHow): Promise<McUpdateStarted>;
	mcStagingDiscard(id: string, copy: string): Promise<void>;
	mcRecipes(software?: string): Promise<McRecipe[]>;
	mcRecipePreview(id: string, recipe: string, items?: string[]): Promise<McRecipePreview>;
	mcRecipeApply(id: string, recipe: string, b: McRecipeApplyBody): Promise<McUpdateStarted>;
	mcPerformance(id: string): Promise<McPerformanceView>;
	mcPerformanceInstallPreview(id: string): Promise<McUpdatePreview>;
	mcPerformanceInstall(id: string, b?: McUpdateHow): Promise<McUpdateStarted>;
	mcPerformanceProfile(id: string, b: McProfileRequest): Promise<{ id: string }>;
}
