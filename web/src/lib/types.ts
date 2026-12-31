import type { DiscordBackend } from './discord';
import type { AccessEvent, McRestartOp, MinecraftBackend } from './minecraft/types';

export type InstanceState = 'stopped' | 'starting' | 'running' | 'stopping' | 'crashed';
export type InstanceAction = 'start' | 'stop' | 'restart' | 'kill' | 'sleep';
/** `chat`, `command` y `system` los añade el servidor además de los niveles clásicos. */
export type LogLevel = 'debug' | 'info' | 'warn' | 'error' | 'chat' | 'command' | 'system';
export type InstallStatus = 'pending' | 'installing' | 'ready' | 'failed';
/** El de la cuenta: `admin` administra el equipo; en los servidores de los demás no cuenta. */
/** `owner`: la dueña del equipo, la primera cuenta. */
export type Role = 'owner' | 'member';
/** Lo que una cuenta puede en un servidor: su dueño, todo; con quien se comparte, lo que él diga. */
export type Access = 'viewer' | 'operator' | 'editor' | 'owner';
/** Área de un servidor: el nivel dice cuánto puede hacer una cuenta y el área, dónde. */
export type Cap = 'view' | 'power' | 'console' | 'files' | 'backups' | 'players';
/** Una cuenta con la que se comparte un servidor. */
export interface Share {
	user_id: string;
	username: string;
	areas: Cap[];
	level: 'viewer' | 'operator';
	/** Instalar contenido y cambiar archivos. */
	modify: boolean;
}
export interface ShareBody {
	username: string;
	areas: Cap[];
	level: Share['level'];
	modify?: boolean;
	/** Prueba de identidad del dueño: hace falta al dar archivos o `modify`. */
	password?: string;
	code?: string;
}

export interface CodedText {
	code?: string;
	params?: Record<string, string>;
}

export interface InstallInfo {
	status: InstallStatus;
	step: string;
	step_code?: string;
	step_params?: Record<string, string>;
	error: string;
	error_code?: string;
	error_params?: Record<string, string>;
}
export interface PortInfo {
	key: string;
	label: string;
	protocol: 'tcp' | 'udp' | 'both';
	port: number;
}
export interface Limits {
	ram_mb: number; // 0 = sin límite
	cpu_percent: number; // 0 = sin límite
}
export interface RestartPolicy {
	enabled: boolean;
	max_attempts: number;
	delay_s: number;
}

/** Modelo interno plano de una instancia; `fromApiInstance` (src/lib/model.ts) lo construye desde la API. */
export interface Instance {
	id: string;
	name: string;
	template: string;
	template_name: string;
	cover: string;
	/** Semilla de la portada: la clave de la plantilla más el id, para que cada instancia tenga la suya. */
	art: string;
	state: InstanceState;
	/** Apagada con su puerto atendido: se enciende al entrar alguien. `can_sleep`: admite ponerse así. */
	asleep: boolean;
	can_sleep: boolean;
	/** Puerto principal (el primero de la plantilla), 0 si no tiene. */
	port: number;
	ports: PortInfo[];
	tags: string[];
	players: number;
	players_max: number;
	/** Zona horaria IANA de las tareas programadas; `''` = la del sistema. */
	timezone: string;
	/** Zona con la que de verdad corren: la suya o, sin ella, la del equipo de Colmena, que puede no ser la de este navegador. */
	zone: string;
	cpu: number;
	ram_mb: number;
	/** 0 = sin límite configurado. */
	ram_max_mb: number;
	limits: Limits;
	restart: RestartPolicy;
	autostart: boolean;
	variables: Record<string, unknown>;
	/** Claves de variables secretas que ya tienen valor (el valor nunca se devuelve). */
	secrets_set: string[];
	install: InstallInfo;
	last_error: string;
	last_error_code?: string;
	last_error_params?: Record<string, string>;
	exit_code: number | null;
	/** Carpeta de sus archivos; solo la ve su dueño, si además administra el equipo. */
	dir: string;
	warnings: string[];
	warning_codes?: CodedText[];
	player_names: string[];
	/** Lo que alcanza esta cuenta en el servidor. */
	caps?: Cap[];
	access?: Access;
	/** De quién es, si lo comparten con esta cuenta. */
	shared_by?: string;
}

export type VariableType = 'string' | 'int' | 'bool' | 'enum' | 'secret';
export interface TemplateVariable {
	key: string;
	/** Cambia el programa que se ejecuta: solo la toca quien administra el equipo. */
	trusted?: boolean;
	label: string;
	description: string;
	type: VariableType;
	default?: unknown;
	required: boolean;
	min?: number;
	max?: number;
	pattern?: string;
	options?: string[];
}
export interface Template {
	id: string;
	version: string;
	name: string;
	description: string;
	cover: string;
	category: string;
	supported: boolean;
	variables: TemplateVariable[];
	ports: { key: string; label: string; protocol: 'tcp' | 'udp' | 'both'; default: number }[];
	limits: Limits;
	restart: RestartPolicy;
	/** Únicos comandos que las tareas programadas pueden enviar. */
	commands: TemplateCommand[];
	/** Sucesos que pueden disparar una tarea programada. */
	events: string[];
	saves_before_backup: boolean;
}
export interface TemplateCommand {
	key: string;
	label: string;
	description: string;
	params: TemplateVariable[];
}

export interface PushBody {
	endpoint: string;
	keys: { p256dh: string; auth: string };
	lang: 'es' | 'en';
}

export interface CreateInstanceBody {
	name: string;
	template: string;
	variables?: Record<string, unknown>;
	ports?: Record<string, number>;
	limits?: Partial<Limits>;
	restart?: RestartPolicy;
	autostart?: boolean;
	tags?: string[];
	/** Carpeta propia (solo Windows); sin ella, una nueva en la de los servidores. */
	dir?: string;
}
export type PatchInstanceBody = Partial<Omit<CreateInstanceBody, 'template' | 'dir'> & { timezone: string }>;

export interface MetricPoint {
	ts: number;
	cpu: number;
	ram_mb: number;
	players?: number;
}
export type MetricsRange = '1h' | '24h' | '7d';
export interface MetricsSeries {
	range: MetricsRange;
	step_s: number;
	points: MetricPoint[];
}

export interface LogLine {
	id: number;
	ts: number;
	level: LogLevel;
	text: string;
}

export type ServerMessage =
	| { type: 'line'; ts: number; level: LogLevel; text: string }
	| { type: 'state'; state: InstanceState }
	| { type: 'metrics'; cpu: number; ram_mb: number; ram_max_mb: number; players: number; players_max: number }
	| { type: 'error'; code: string; message: string }
	| { type: 'task'; task: Task }
	| { type: 'access'; access: AccessEvent }
	| { type: 'restart'; restart: McRestartOp };

export interface TotpInfo {
	enabled: boolean;
	/** El rol de la cuenta exige la verificación en dos pasos. */
	required: boolean;
	recovery_codes_left: number;
}
export interface User {
	id: string;
	username: string;
	role: Role;
	created_at: string;
	totp: TotpInfo;
	usage: { servers: number; running: number; ram_mb: number };
	/** Problema de este equipo que debe ver su dueña; solo en la cuenta propia. */
	warning?: string;
	/** Tras actualizar: conviene mirar quién entra en sus servidores; solo en la cuenta propia. */
	review_shares?: boolean;
	/** Cuentas que antes solo miraban o manejaban servidores ajenos y ahora pueden crear los suyos; solo para la dueña del equipo. */
	review_accounts?: string[];
	/** El usuario es un correo comprobado; solo en la cuenta propia. */
	email_verified?: boolean;
	profile?: Profile;
}

export type Accent = '' | 'cesped' | 'agua' | 'lava' | 'amatista';
/** Adorno y preferencias; vacío es lo de siempre. */
export interface Profile {
	display_name: string;
	accent: Accent;
	lang: '' | 'es' | 'en';
	/** `library`, `today` o `instance:<id>`: dónde se abre al entrar. */
	home: string;
	/** Cuándo se subió la foto; 0, sin foto. */
	avatar: number;
}

export interface Credentials {
	username: string;
	password: string;
	/** Segundo factor; solo en el acceso. */
	code?: string;
}

export interface Health {
	status: string;
	version: string;
	setup_required: boolean;
	/** Desde aquí se puede crear una cuenta. */
	signup?: boolean;
	/** Se puede ofrecer Google: sin ello no se enseña ningún botón. */
	google?: boolean;
	/** Este navegador está en el equipo de Colmena: se elige la cuenta sin código. */
	google_picker?: boolean;
	/** Hay envío de correos: se puede crear y recuperar cuentas con correo. */
	email?: boolean;
}

/** El código que se escribe en Google. */
export interface GoogleStart {
	/** Con `url` se elige la cuenta en el navegador; sin ella se escribe `user_code` en Google. */
	url?: string;
	user_code?: string;
	verification_url?: string;
	interval: number;
	expires_at: string;
}
export interface GoogleStep {
	status: 'pending' | 'denied' | 'expired' | 'unlinked' | 'need' | 'done' | 'confirm' | 'exists';
	interval?: number;
	need?: string[];
	email?: string;
	user?: User;
}
export interface GoogleAccount {
	linked: boolean;
	email?: string;
	drive?: 'off' | 'ok' | 'broken';
}
export interface SmtpSettings {
	configured: boolean;
	host: string;
	port: number;
	security: 'starttls' | 'tls' | '';
	username: string;
	from: string;
	password_set: boolean;
}
export type SmtpInput = Pick<SmtpSettings, 'host' | 'port' | 'username' | 'from'> & { security: 'starttls' | 'tls'; password: string };

export interface GoogleSettings {
	source: 'builtin' | 'custom' | 'none';
	client_id: string;
	secret_set: boolean;
}

/* ---------- Cuenta y administración ---------- */
export interface TotpSetup {
	secret: string;
	otpauth_url: string;
}
/** Hasta dónde cierra el sistema a cada juego lo que no es suyo (Landlock, en Linux). */
export type ConfinementLevel = 'full' | 'partial' | 'missing' | 'off' | 'unsupported';
export interface SecurityInput {
	totp_required_roles: Role[];
	/** Sin él, el servidor lo deja como está. */
	require_confinement?: boolean;
	/** Igual. */
	signup_open?: boolean;
}
export interface Security {
	totp_required_roles: Role[];
	require_confinement: boolean;
	confinement: { level: ConfinementLevel; detail: string };
	/** Se pueden crear cuentas también desde fuera del equipo. */
	signup_open: boolean;
}
/** Aviso de versión nueva de Colmena. `latest` vacía: no hay. */
/** Texturas originales de Minecraft bajadas de Mojang por el propio servidor. */
export interface FolderSettings {
	/** ¿Se pueden elegir carpetas en ese equipo? (Windows) */
	supported: boolean;
	/** ¿Abrir una carpeta se vería en esta pantalla? */
	can_open: boolean;
	dir: string;
	custom: boolean;
}
export interface FolderList {
	/** Vacía: los discos. */
	path: string;
	parent: string;
	folders: { name: string; path: string }[];
}
export interface TexturesStatus {
	state: 'off' | 'downloading' | 'ready';
	version?: string;
	error?: string;
	/** La dueña del equipo aún no ha dicho si las quiere. */
	ask?: boolean;
}

/** Si las cabezas de los jugadores usan su skin, que se pide a Mojang. */
export interface HeadsSettings {
	enabled: boolean;
}

export interface Updates {
	check: boolean;
	current: string;
	latest: string;
	url: string;
	/** Orden que la instala; vacía si hay que descargarla a mano. */
	command: string;
	failed: boolean;
	/** Servidores de otras cuentas encendidos, que se apagarían. */
	others_running: number;
	/** Se puede instalar desde el panel. */
	apply: boolean;
	/** Versión ya puesta que espera un reinicio, o vacía. */
	installed: string;
	/** Al instalarla desde el panel, Colmena se reinicia sola. */
	restarts: boolean;
	/** Cómo va, o cómo acabó, lo último que se pidió así. */
	progress: UpdateProgress | null;
}

/** `failed` y `busy` no cambiaron nada; `reverted` volvió a la versión de antes; `broken` hay que mirarlo en el equipo. */
export type UpdateState = 'running' | 'none' | 'busy' | 'failed' | 'reverted' | 'broken';

export interface UpdateProgress {
	state: UpdateState;
	/** La versión que se intenta poner; vacía si no llegó a saberse. */
	version: string;
}
export interface AuditEntry {
	id: number;
	ts: number;
	user: string;
	ip: string;
	action: string;
	target: string;
	detail: string;
	ok: boolean;
}
export interface Webhook {
	id: string;
	name: string;
	host: string;
	allow_private: boolean;
	created_at: string;
}
/** Prueba de identidad de quien actúa (docs/API.md, «Prueba de identidad de quien actúa»). Va solo en el cuerpo de la petición. */
export interface AdminProof {
	admin_password: string;
	/** Solo si la cuenta de quien actúa tiene verificación en dos pasos. */
	admin_code?: string;
}
/* ---------- Archivos y tareas ---------- */
export type FileType = 'file' | 'dir' | 'link' | 'other';
export interface FileEntry {
	name: string;
	path: string;
	type: FileType;
	size: number;
	modified_at: string;
}
export interface Listing {
	path: string;
	truncated: boolean;
	entries: FileEntry[];
}
export interface TextFile {
	path: string;
	content: string;
	sha256: string;
	size: number;
	modified_at: string;
	/** Hay valores secretos tapados con `***` (solo para el rol viewer). */
	redacted: boolean;
}
export interface TrashEntry {
	id: string;
	path: string;
	type: FileType;
	size: number;
	deleted_at: string;
	deleted_by: string;
}
export type TaskStatus = 'queued' | 'running' | 'done' | 'failed' | 'canceled';
export type TaskKind = 'file.copy' | 'file.compress' | 'file.extract' | 'file.fetch' | 'file.empty_trash' | 'backup' | 'backup_verify' | 'backup_restore' | 'backup_upload' | 'backup_fetch' | 'backup_recover' | 'backup_import' | 'instance.move';
export interface Task {
	id: string;
	kind: TaskKind | string;
	status: TaskStatus;
	step: string;
	step_code?: string;
	step_params?: Record<string, string>;
	done: number;
	total: number;
	message: string;
	message_code?: string;
	message_params?: Record<string, string>;
	error: string;
	error_code?: string;
	error_params?: Record<string, string>;
	ref: string;
	user: string;
	created_at: string;
	finished_at: string | null;
}
export interface FetchBody {
	url: string;
	to: string;
	sha256?: string;
	overwrite?: boolean;
	allow_private?: boolean;
}
export interface UploadProgress {
	loaded: number;
	total: number;
}
export interface UploadHandle {
	promise: Promise<FileEntry[]>;
	abort(): void;
}

/* ---------- Copias ---------- */
export type BackupReason = 'manual' | 'scheduled' | 'pre_restore' | 'cloud' | 'sync' | 'pre_sync' | 'pre_update' | 'pre_world' | 'staging';
/* ---------- Sincronización entre equipos ---------- */
export type SyncWhere = 'none' | 'here' | 'elsewhere' | 'stale' | 'unknown';
export interface SyncStatus {
	on: boolean;
	where: SyncWhere;
	/** Solo lo ve su dueña, como `copies` y `problem`. */
	device?: string;
	finishing?: boolean;
	phase?: 'claiming' | 'reading' | 'uploading' | 'downloading' | 'copying';
	done: number;
	total: number;
	saved_at: string | null;
	cloud_at?: string;
	pending: boolean;
	offline_since?: string;
	checked_at: string | null;
	loose?: boolean;
	saving_copy?: boolean;
	only_stopped?: boolean;
	problem?: { message: string; code?: string; params?: Record<string, string> };
	copies?: { instance: string; name: string; at: string }[];
}
export interface SyncDevice {
	name: string;
	limit_kb: number;
}
/** Un archivo de otra persona que espera a que lo apruebe la dueña del servidor. */
export interface LoanItem {
	path: string;
	kind: 'program' | 'script' | 'control' | 'secret' | 'unknown';
	change: 'new' | 'changed' | 'removed';
	size: number;
	sha256: string;
}
/** Préstamo a otra persona (docs/API.md). Quien no es la dueña solo recibe `role`, `state` y `blocked`. */
export interface LoanStatus {
	role: '' | 'lent' | 'borrowed';
	state: '' | 'out' | 'here' | 'sent' | 'arriving' | 'placing';
	friend?: string;
	at?: string;
	cleared?: number;
	left_out?: string[];
	review: LoanItem[];
	author?: string;
	blocked: boolean;
}
export interface Friend {
	id: string;
	name: string;
	number: string;
	added_at: string;
}
export interface CloudServer {
	server: string;
	name: string;
	/** El de este equipo que lo sincroniza, si lo hay. */
	instance?: string;
	where: SyncWhere;
	device?: string;
	saved_at: string | null;
	size: number;
}
/* ---------- Copias en la nube ---------- */
/** Las nubes que se conectan fuera de la cuenta de Google. */
export type CloudProvider = 'dropbox' | 'onedrive';
export const CLOUD_NAMES = { drive: 'Google Drive', dropbox: 'Dropbox', onedrive: 'OneDrive' } as const;
export interface CloudStart {
	/** Con `url` se autoriza y se pega el código; sin ella se escribe `user_code` en `verification_url`. */
	url?: string;
	user_code?: string;
	verification_url?: string;
	interval?: number;
	expires_at: string;
}
export interface CloudApp {
	source: 'builtin' | 'custom' | 'none';
	client_id: string;
}
export interface CloudStatus {
	/** Hay credencial de Google con la que conectar Drive. */
	google: boolean;
	/** Hay app de Dropbox o de OneDrive con la que conectar. */
	dropbox: boolean;
	onedrive: boolean;
	/** La nube conectada; falta si no hay ninguna. */
	provider?: 'drive' | CloudProvider;
	/** Estado de la conexión, sea cual sea la nube. */
	drive: 'off' | 'ok' | 'broken';
	email: string;
	key: 'none' | 'ready' | 'unreadable';
}
export interface CloudCopy {
	/** El de la copia de la que salió. */
	id: string;
	server: string;
	label: string;
	created_at: string;
	size: number;
}
export interface Backup {
	id: string;
	name: string;
	status: 'running' | 'ready' | 'failed';
	reason: BackupReason;
	format: string;
	hot: boolean;
	pinned: boolean;
	size: number;
	content_size: number;
	files: number;
	sha256: string;
	warnings: string[];
	warning_codes?: CodedText[];
	error: string;
	error_code?: string;
	error_params?: Record<string, string>;
	user: string;
	created_at: string;
	finished_at: string | null;
	verified: { at: string; ok: boolean; error: string; error_code?: string; error_params?: Record<string, string> } | null;
}
export interface BackupSettings {
	dir: string;
	keep: number;
	exclude: string[];
	min_free_mb: number;
}

/* ---------- Programador ---------- */
export type Trigger =
	| { type: 'interval'; every_s: number }
	| { type: 'cron'; cron: string }
	| { type: 'event'; event: string; cooldown_s?: number; pattern?: string };
export type Step =
	| { action: 'start' | 'stop' | 'restart' | 'backup' }
	| { action: 'wait'; seconds: number }
	| { action: 'command'; command: string; args: Record<string, unknown> }
	| { action: 'notify'; webhook: string; message: string };
export interface Schedule {
	id: string;
	name: string;
	enabled: boolean;
	trigger: Trigger;
	steps: Step[];
	retry: { max_attempts: number; delay_s: number };
	missed: 'skip' | 'run_once';
	next_run_at: string | null;
	running: boolean;
	created_at: string;
	updated_at: string;
}
export interface ScheduleBody {
	name: string;
	enabled?: boolean;
	trigger: Trigger;
	steps: Step[];
	retry?: { max_attempts: number; delay_s: number };
	missed?: 'skip' | 'run_once';
}
export interface Run {
	id: number;
	cause: string;
	status: 'running' | 'ok' | 'failed' | 'canceled' | 'skipped';
	step: number;
	attempts: number;
	error: string;
	error_code?: string;
	error_params?: Record<string, string>;
	user: string;
	started_at: string;
	finished_at: string | null;
}

export type ConnectionStatus = 'connecting' | 'open' | 'reconnecting' | 'closed';
/** Por qué se cerró para siempre la consola: sesión vencida o instancia borrada. */
export type CloseReason = 'unauthorized' | 'deleted';

export interface ConsoleHandlers {
	onMessage(message: ServerMessage): void;
	onStatus(status: ConnectionStatus): void;
	onClosed?(reason: CloseReason): void;
}
export interface ConsoleConnection {
	send(text: string): void;
	close(): void;
}

/** Todo lo que la interfaz necesita del servidor. */
export interface HostUsage {
	/** -1: este sistema no lo dice. Un total 0 es «no se sabe». */
	cpu: number;
	ram_used_mb: number;
	ram_total_mb: number;
	disk_used: number;
	disk_total: number;
}

export interface PlayitState {
	supported: boolean;
	status: 'off' | 'waiting' | 'downloading' | 'no_tunnel' | 'online' | 'error';
	error?: 'rejected' | 'expired' | 'download' | 'start' | 'revoked' | 'api';
	claim_url?: string;
	address?: string;
	local_port?: string;
}

/** La regla del Firewall de Windows que deja entrar desde la red local. `local`: se mira desde el equipo de Colmena. */
export interface FirewallState {
	supported: boolean;
	allowed: boolean;
	asked: boolean;
	local: boolean;
}

export interface Backend extends MinecraftBackend, DiscordBackend {
	hostFirewall(): Promise<FirewallState>;
	allowFirewall(): Promise<void>;
	/** Sin id, el equipo; con id, con el disco de esa instancia. */
	hostUsage(id?: string): Promise<HostUsage>;
	playit(id: string): Promise<PlayitState>;
	playitConnect(id: string): Promise<PlayitState>;
	playitDisconnect(id: string): Promise<PlayitState>;
	health(): Promise<Health>;
	setup(c: Credentials): Promise<User>;
	login(c: Credentials): Promise<User>;
	logout(): Promise<void>;
	me(): Promise<User>;
	listInstances(): Promise<Instance[]>;
	getInstance(id: string): Promise<Instance>;
	createInstance(body: CreateInstanceBody): Promise<Instance>;
	patchInstance(id: string, body: PatchInstanceBody): Promise<Instance>;
	deleteInstance(id: string): Promise<void>;
	instanceAction(id: string, action: InstanceAction | 'install'): Promise<Instance>;
	listTemplates(): Promise<Template[]>;
	metrics(id: string, range: MetricsRange): Promise<MetricsSeries>;
	openConsole(id: string, handlers: ConsoleHandlers): ConsoleConnection;

	/* Google */
	/* Crear cuenta: sin permisos hasta que un administrador los dé. */
	register(c: Credentials): Promise<User>;
	/** Manda el código con el que se crea una cuenta con correo. */
	registerCode(c: Credentials): Promise<void>;
	recoverCode(username: string): Promise<void>;
	recover(b: { username: string; code: string; password: string }): Promise<void>;
	getSmtp(): Promise<SmtpSettings>;
	putSmtp(b: SmtpInput, proof: AdminProof): Promise<SmtpSettings>;
	deleteSmtp(proof: AdminProof): Promise<SmtpSettings>;
	googleSignupStart(b?: { app?: boolean; drive?: boolean }): Promise<GoogleStart>;
	googleSignupPoll(): Promise<GoogleStep>;
	googleSignupFinish(b: { password: string }): Promise<GoogleStep>;
	googleLoginStart(b?: { app?: boolean }): Promise<GoogleStart>;
	googleLoginPoll(): Promise<GoogleStep>;
	googleLoginFinish(b: { password?: string; code?: string }): Promise<GoogleStep>;
	googleAccount(): Promise<GoogleAccount>;
	googleLinkStart(b: { password: string; code?: string; drive?: boolean; app?: boolean }): Promise<GoogleStart>;
	googleLinkPoll(): Promise<GoogleStep>;
	googleLinkConfirm(): Promise<GoogleAccount>;
	googleUnlink(): Promise<void>;
	getGoogleSettings(): Promise<GoogleSettings>;
	putGoogleSettings(b: { client_id: string; client_secret: string }, proof: AdminProof): Promise<GoogleSettings>;
	deleteGoogleSettings(proof: AdminProof): Promise<GoogleSettings>;

	/* Copias en la nube */
	cloudStatus(): Promise<CloudStatus>;
	createCloudKey(proof: AdminProof): Promise<{ key: string }>;
	showCloudKey(proof: AdminProof): Promise<{ key: string }>;
	importCloudKey(key: string, proof: AdminProof): Promise<CloudStatus>;
	disconnectDrive(): Promise<CloudStatus>;
	cloudConnect(provider: CloudProvider, proof: AdminProof): Promise<CloudStart>;
	cloudConnectFinish(provider: CloudProvider, code: string): Promise<CloudStatus>;
	cloudConnectPoll(provider: CloudProvider): Promise<{ status: 'pending' | 'done'; interval?: number }>;
	getCloudApp(provider: CloudProvider): Promise<CloudApp>;
	putCloudApp(provider: CloudProvider, id: string, proof: AdminProof): Promise<CloudApp>;
	deleteCloudApp(provider: CloudProvider, proof: AdminProof): Promise<CloudApp>;
	listAllCloud(): Promise<CloudCopy[]>;
	recoverCloud(server: string, copy: string, name: string): Promise<{ instance: string; task: Task }>;
	listCloud(id: string): Promise<{ ready: boolean; sync: boolean; backups: CloudCopy[] }>;
	uploadBackup(id: string, backup: string): Promise<Task>;
	fetchCloud(id: string, copy: string): Promise<Task>;

	/* Sincronización entre equipos */
	listSync(): Promise<Record<string, SyncStatus>>;
	getSync(id: string): Promise<SyncStatus>;
	enableSync(id: string): Promise<SyncStatus>;
	disableSync(id: string): Promise<SyncStatus>;
	startSync(id: string, force: 'takeover' | 'offline'): Promise<Task>;
	syncDevice(): Promise<SyncDevice>;
	saveSyncDevice(d: SyncDevice): Promise<SyncDevice>;
	listCloudServers(): Promise<CloudServer[]>;
	useCloudServer(server: string): Promise<{ instance: string; task: Task }>;
	deleteCloudServer(server: string): Promise<void>;

	/* préstamos a otras personas */
	listLoans(): Promise<{ on: boolean; servers: Record<string, LoanStatus> }>;
	lendServer(id: string, friend: string): Promise<Task>;
	returnServer(id: string): Promise<Task>;
	recoverServer(id: string): Promise<Task>;
	reviewLoan(id: string, approve: { path: string; sha256: string }[]): Promise<LoanStatus>;
	receiveLoan(file: File, accept: boolean, onProgress: (p: UploadProgress) => void): { promise: Promise<{ instance: string; task: Task; returned: boolean }>; abort(): void };
	friends(): Promise<{ me: { code: string; number: string }; friends: Friend[] }>;
	addFriend(b: { name: string; code: string }): Promise<Friend>;
	removeFriend(id: string): Promise<void>;
	getLoansSetting(): Promise<{ on: boolean }>;
	putLoansSetting(on: boolean): Promise<{ on: boolean }>;

	/* cuenta */
	/** Clave con la que este navegador reconoce los avisos de esta Colmena. */
	pushKey(): Promise<string>;
	putPush(b: PushBody): Promise<void>;
	deletePush(endpoint: string): Promise<void>;
	testPush(endpoint: string): Promise<void>;
	changePassword(b: { password: string; new_password: string; code?: string }): Promise<void>;
	totpStart(password: string): Promise<TotpSetup>;
	totpConfirm(code: string): Promise<string[]>;
	totpDisable(b: { password: string; code: string }): Promise<void>;
	totpRecovery(b: { password: string; code: string }): Promise<string[]>;
	/* administración */
	listUsers(): Promise<User[]>;
	/** Con la prueba de identidad de quien actúa (`admin_password`, `admin_code?`) en el cuerpo. */
	/** `servers`: cuántos servidores suyos se borran con ella. */
	deleteUser(id: string, servers: number, proof?: AdminProof): Promise<void>;
	patchProfile(b: Partial<Omit<Profile, 'avatar'>>): Promise<User>;
	/** Sin `id`, la del equipo; con él, la de ese servidor (solo su dueño). */
	audit(limit: number, id?: string): Promise<AuditEntry[]>;
	listShares(id: string): Promise<Share[]>;
	putShare(id: string, b: ShareBody): Promise<Share[]>;
	deleteShare(id: string, user: string): Promise<void>;
	/** Deja de ver un servidor que comparten con esta cuenta. */
	leaveShare(id: string): Promise<void>;
	sharesReviewed(): Promise<void>;
	listWebhooks(): Promise<Webhook[]>;
	createWebhook(b: { name: string; url: string; allow_private?: boolean }): Promise<Webhook>;
	deleteWebhook(id: string): Promise<void>;
	getSecurity(): Promise<Security>;
	/** Quitar roles de la verificación obligatoria pide la prueba de identidad: va en el cuerpo, junto a la lista. */
	putSecurity(b: SecurityInput, proof?: AdminProof): Promise<Security>;
	textures(): Promise<TexturesStatus>;
	setTextures(enabled: boolean): Promise<TexturesStatus>;
	getHeads(): Promise<HeadsSettings>;
	putHeads(enabled: boolean): Promise<HeadsSettings>;
	/* carpetas de los servidores */
	folderSettings(): Promise<FolderSettings>;
	setServersFolder(dir: string): Promise<FolderSettings>;
	browseFolders(path: string): Promise<FolderList>;
	moveInstance(id: string, dir: string): Promise<Task>;
	openInstanceFolder(id: string): Promise<void>;
	/** `no`: solo la versión, sin preguntar a GitHub; `now`: preguntar aunque el aviso esté apagado. */
	getUpdates(ask?: 'no' | 'now'): Promise<Updates>;
	applyUpdate(proof: AdminProof): Promise<Updates>;
	putUpdates(check: boolean): Promise<Updates>;
	/* archivos */
	listFiles(id: string, path: string): Promise<Listing>;
	readFile(id: string, path: string): Promise<TextFile>;
	writeFile(id: string, b: { path: string; content: string; sha256?: string }): Promise<FileEntry>;
	trashFile(id: string, path: string): Promise<TrashEntry>;
	mkdir(id: string, path: string): Promise<FileEntry>;
	moveFile(id: string, b: { from: string; to: string; overwrite?: boolean }): Promise<FileEntry>;
	copyFile(id: string, b: { from: string; to: string }): Promise<Task>;
	compress(id: string, b: { paths: string[]; to: string }): Promise<Task>;
	extract(id: string, b: { path: string; to?: string; overwrite?: boolean }): Promise<Task>;
	fetchUrl(id: string, b: FetchBody): Promise<Task>;
	upload(id: string, path: string, files: File[], overwrite: boolean, onProgress: (p: UploadProgress) => void): UploadHandle;
	download(target: { kind: 'file'; id: string; path: string } | { kind: 'backup'; id: string; backup: string } | { kind: 'server'; id: string } | { kind: 'loan'; id: string }): void;
	/** Importa un servidor descargado de otra Colmena: crea uno nuevo. */
	importServer(file: File, opts: { name: string; accept: boolean }, onProgress: (p: UploadProgress) => void): { promise: Promise<{ instance: string; task: Task }>; abort(): void };
	listTrash(id: string): Promise<TrashEntry[]>;
	restoreTrash(id: string, item: string): Promise<FileEntry>;
	emptyTrash(id: string): Promise<Task>;
	listTasks(id: string): Promise<Task[]>;
	cancelTask(id: string, task: string): Promise<void>;
	/* copias */
	listBackups(id: string): Promise<Backup[]>;
	createBackup(id: string, b: { name?: string; pinned?: boolean }): Promise<Task>;
	getBackupSettings(id: string): Promise<BackupSettings>;
	putBackupSettings(id: string, b: Partial<BackupSettings>): Promise<BackupSettings>;
	patchBackup(id: string, backup: string, b: { name?: string; pinned?: boolean }): Promise<Backup>;
	deleteBackup(id: string, backup: string): Promise<void>;
	verifyBackup(id: string, backup: string): Promise<Task>;
	restoreBackup(id: string, backup: string, b: { start_after?: boolean }): Promise<Task>;
	/* programador */
	listSchedules(id: string): Promise<Schedule[]>;
	createSchedule(id: string, b: ScheduleBody): Promise<Schedule>;
	patchSchedule(id: string, schedule: string, b: Partial<ScheduleBody>): Promise<Schedule>;
	deleteSchedule(id: string, schedule: string): Promise<void>;
	runSchedule(id: string, schedule: string): Promise<Run>;
	listRuns(id: string, schedule: string): Promise<Run[]>;
}
