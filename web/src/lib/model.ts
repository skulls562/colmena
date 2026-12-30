/** Convierte las respuestas de la API (docs/API.md) al modelo plano que usa la interfaz. */
import type {
	Access,
	AuditEntry,
	Backup,
	BackupSettings,
	CodedText,
	FileEntry,
	Instance,
	InstallInfo,
	Limits,
	Listing,
	MetricsRange,
	MetricsSeries,
	PortInfo,
	RestartPolicy,
	Run,
	Schedule,
	BackupReason,
	Security,
	Role,
	Task,
	Template,
	TextFile,
	TrashEntry,
	Updates,
	UpdateState,
	User,
	Webhook,
	Accent,
	Profile
} from './types';

type Raw = Record<string, any>; // eslint-disable-line @typescript-eslint/no-explicit-any

const num = (v: unknown, d = 0) => (typeof v === 'number' && Number.isFinite(v) ? v : d);
const str = (v: unknown, d = '') => (typeof v === 'string' ? v : d);
const arr = <T>(v: unknown): T[] => (Array.isArray(v) ? (v as T[]) : []);
const strOpt = (v: unknown): string | undefined => (typeof v === 'string' && v ? v : undefined);
const paramsOpt = (v: unknown): Record<string, string> | undefined => {
	if (!v || typeof v !== 'object' || Array.isArray(v)) return undefined;
	const entries = Object.entries(v as Record<string, unknown>).filter(([, val]) => typeof val === 'string') as [string, string][];
	return entries.length ? Object.fromEntries(entries) : undefined;
};
const codedListOpt = (v: unknown): CodedText[] | undefined => {
	if (!Array.isArray(v) || !v.length) return undefined;
	return v.map((x) => {
		const o = x && typeof x === 'object' ? (x as Raw) : {};
		const code = strOpt(o.code);
		const params = paramsOpt(o.params);
		return { ...(code ? { code } : {}), ...(params ? { params } : {}) };
	});
};

export function fromApiInstance(r: Raw): Instance {
	const tpl: Raw = typeof r.template === 'object' && r.template ? r.template : { id: str(r.template), name: str(r.template) };
	const m: Raw | null = r.metrics && typeof r.metrics === 'object' ? r.metrics : null;
	const limits: Limits = { ram_mb: num(r.limits?.ram_mb), cpu_percent: num(r.limits?.cpu_percent) };
	const ports = arr<PortInfo>(r.ports);
	const iStepCode = strOpt(r.install?.step_code);
	const iStepParams = paramsOpt(r.install?.step_params);
	const iErrCode = strOpt(r.install?.error_code);
	const iErrParams = paramsOpt(r.install?.error_params);
	const install: InstallInfo = {
		status: ['pending', 'installing', 'ready', 'failed'].includes(r.install?.status) ? r.install.status : 'ready',
		step: str(r.install?.step),
		...(iStepCode ? { step_code: iStepCode } : {}),
		...(iStepParams ? { step_params: iStepParams } : {}),
		error: str(r.install?.error),
		...(iErrCode ? { error_code: iErrCode } : {}),
		...(iErrParams ? { error_params: iErrParams } : {})
	};
	const lastErrCode = strOpt(r.last_error_code);
	const lastErrParams = paramsOpt(r.last_error_params);
	const warningCodes = codedListOpt(r.warning_codes);
	const restart: RestartPolicy = { enabled: !!r.restart?.enabled, max_attempts: num(r.restart?.max_attempts, 3), delay_s: num(r.restart?.delay_s, 5) };
	return {
		id: str(r.id),
		name: str(r.name),
		template: str(tpl.id),
		template_name: str(tpl.name, str(tpl.id)),
		cover: str(r.cover),
		art: `${str(r.cover)}:${str(r.id)}`,
		state: r.state,
		asleep: !!r.asleep,
		can_sleep: !!r.can_sleep,
		port: ports[0]?.port ?? 0,
		ports,
		tags: arr<string>(r.tags),
		players: num(m?.players),
		players_max: num(m?.players_max),
		timezone: str(r.timezone),
		zone: str(r.zone) || str(r.timezone),
		cpu: num(m?.cpu),
		ram_mb: num(m?.ram_mb),
		ram_max_mb: m ? num(m.ram_max_mb) : limits.ram_mb,
		limits,
		restart,
		autostart: !!r.autostart,
		variables: r.variables && typeof r.variables === 'object' ? r.variables : {},
		secrets_set: arr<string>(r.secrets_set),
		install,
		last_error: str(r.last_error),
		...(lastErrCode ? { last_error_code: lastErrCode } : {}),
		...(lastErrParams ? { last_error_params: lastErrParams } : {}),
		exit_code: typeof r.exit_code === 'number' ? r.exit_code : null,
		dir: str(r.dir),
		warnings: arr<string>(r.warnings),
		...(warningCodes ? { warning_codes: warningCodes } : {}),
		player_names: arr<string>(r.players),
		...(Array.isArray(r.caps) ? { caps: r.caps } : {}),
		...(['viewer', 'operator', 'editor', 'owner'].includes(r.access) ? { access: r.access as Access } : {}),
		...(r.shared_by ? { shared_by: str(r.shared_by) } : {})
	};
}

export function fromApiTemplate(r: Raw): Template {
	return {
		id: str(r.id),
		version: str(r.version),
		name: str(r.name, str(r.id)),
		description: str(r.description),
		cover: str(r.cover, str(r.id)),
		category: str(r.category),
		supported: r.supported !== false,
		variables: arr(r.variables),
		ports: arr(r.ports),
		limits: { ram_mb: num(r.limits?.ram_mb), cpu_percent: num(r.limits?.cpu_percent) },
		restart: { enabled: !!r.restart?.enabled, max_attempts: num(r.restart?.max_attempts, 3), delay_s: num(r.restart?.delay_s, 5) },
		commands: arr<Raw>(r.commands).map((c) => ({
			key: str(c.key),
			label: str(c.label, str(c.key)),
			description: str(c.description),
			params: arr(c.params)
		})),
		events: arr<string>(r.events),
		saves_before_backup: !!r.saves_before_backup
	};
}

export const toRole = (v: unknown): Role => (v === 'owner' ? 'owner' : 'member');

export function fromApiUser(r: Raw): User {
	return {
		id: str(r.id),
		username: str(r.username),
		role: toRole(r.role),
		created_at: str(r.created_at),
		totp: { enabled: !!r.totp?.enabled, required: !!r.totp?.required, recovery_codes_left: num(r.totp?.recovery_codes_left) },
		usage: { servers: num(r.usage?.servers), running: num(r.usage?.running), ram_mb: num(r.usage?.ram_mb) },
		warning: str(r.warning),
		review_shares: !!r.review_shares,
		review_accounts: arr<string>(r.review_accounts),
		...(r.profile ? { profile: { display_name: str(r.profile.display_name), accent: str(r.profile.accent) as Accent, lang: str(r.profile.lang) as Profile['lang'], home: str(r.profile.home), avatar: num(r.profile.avatar) } } : {})
	};
}

export function fromApiSecurity(r: Raw): Security {
	const level = r.confinement?.level;
	return {
		totp_required_roles: arr<unknown>(r.totp_required_roles).map(toRole),
		require_confinement: !!r.require_confinement,
		signup_open: !!r.signup_open,
		confinement: { level: ['full', 'partial', 'missing', 'off'].includes(level) ? level : 'unsupported', detail: str(r.confinement?.detail) }
	};
}

const UPDATE_STATES: readonly string[] = ['running', 'none', 'busy', 'failed', 'reverted', 'broken'] satisfies UpdateState[];

export function fromApiUpdates(r: Raw): Updates {
	const url = str(r.url);
	const progress = UPDATE_STATES.includes(r.progress?.state) ? { state: r.progress.state as UpdateState, version: str(r.progress.version) } : null;
	// Va a un enlace: solo la página de versiones, nunca otro esquema.
	return { check: !!r.check, current: str(r.current), latest: str(r.latest), url: url.startsWith('https://github.com/') ? url : '', command: str(r.command), failed: !!r.failed, others_running: num(r.others_running), apply: !!r.apply, installed: str(r.installed), restarts: !!r.restarts, progress };
}

export function fromApiFileEntry(r: Raw): FileEntry {
	return {
		name: str(r.name, str(r.path).split('/').pop() ?? ''),
		path: str(r.path),
		type: ['file', 'dir', 'link', 'other'].includes(r.type) ? r.type : 'other',
		size: num(r.size),
		modified_at: str(r.modified_at)
	};
}

export function fromApiListing(r: Raw): Listing {
	return { path: str(r.path, '.'), truncated: !!r.truncated, entries: arr<Raw>(r.entries).map(fromApiFileEntry) };
}

export function fromApiText(r: Raw): TextFile {
	return { path: str(r.path), content: str(r.content), sha256: str(r.sha256), size: num(r.size), modified_at: str(r.modified_at), redacted: !!r.redacted };
}

export function fromApiTrash(r: Raw): TrashEntry {
	return {
		id: str(r.id),
		path: str(r.path),
		type: ['file', 'dir', 'link', 'other'].includes(r.type) ? r.type : 'other',
		size: num(r.size),
		deleted_at: str(r.deleted_at),
		deleted_by: str(r.deleted_by)
	};
}

const TASK_STATUS = ['queued', 'running', 'done', 'failed', 'canceled'];
export function fromApiTask(r: Raw): Task {
	const stepCode = strOpt(r.step_code);
	const stepParams = paramsOpt(r.step_params);
	const msgCode = strOpt(r.message_code);
	const msgParams = paramsOpt(r.message_params);
	const errCode = strOpt(r.error_code);
	const errParams = paramsOpt(r.error_params);
	return {
		id: str(r.id),
		kind: str(r.kind),
		status: TASK_STATUS.includes(r.status) ? r.status : 'running',
		step: str(r.step),
		...(stepCode ? { step_code: stepCode } : {}),
		...(stepParams ? { step_params: stepParams } : {}),
		done: num(r.done),
		total: num(r.total),
		message: str(r.message),
		...(msgCode ? { message_code: msgCode } : {}),
		...(msgParams ? { message_params: msgParams } : {}),
		error: str(r.error),
		...(errCode ? { error_code: errCode } : {}),
		...(errParams ? { error_params: errParams } : {}),
		ref: str(r.ref),
		user: str(r.user),
		created_at: str(r.created_at),
		finished_at: typeof r.finished_at === 'string' ? r.finished_at : null
	};
}

const BACKUP_REASONS: readonly string[] = ['manual', 'scheduled', 'pre_restore', 'cloud', 'sync', 'pre_sync', 'pre_update', 'pre_world', 'staging'] satisfies BackupReason[];

export function fromApiBackup(r: Raw): Backup {
	const v: Raw | null = r.verified && typeof r.verified === 'object' ? r.verified : null;
	const warningCodes = codedListOpt(r.warning_codes);
	const errCode = strOpt(r.error_code);
	const errParams = paramsOpt(r.error_params);
	const vErrCode = v ? strOpt(v.error_code) : undefined;
	const vErrParams = v ? paramsOpt(v.error_params) : undefined;
	return {
		id: str(r.id),
		name: str(r.name),
		status: ['running', 'ready', 'failed'].includes(r.status) ? r.status : 'ready',
		reason: BACKUP_REASONS.includes(r.reason) ? r.reason : 'manual',
		format: str(r.format),
		hot: !!r.hot,
		pinned: !!r.pinned,
		size: num(r.size),
		content_size: num(r.content_size),
		files: num(r.files),
		sha256: str(r.sha256),
		warnings: arr<string>(r.warnings),
		...(warningCodes ? { warning_codes: warningCodes } : {}),
		error: str(r.error),
		...(errCode ? { error_code: errCode } : {}),
		...(errParams ? { error_params: errParams } : {}),
		user: str(r.user),
		created_at: str(r.created_at),
		finished_at: typeof r.finished_at === 'string' ? r.finished_at : null,
		verified: v
			? {
					at: str(v.at),
					ok: !!v.ok,
					error: str(v.error),
					...(vErrCode ? { error_code: vErrCode } : {}),
					...(vErrParams ? { error_params: vErrParams } : {})
				}
			: null
	};
}

export function fromApiBackupSettings(r: Raw): BackupSettings {
	return { dir: str(r.dir), keep: num(r.keep), exclude: arr<string>(r.exclude), min_free_mb: num(r.min_free_mb) };
}

export function fromApiSchedule(r: Raw): Schedule {
	return {
		id: str(r.id),
		name: str(r.name),
		enabled: !!r.enabled,
		trigger: r.trigger && typeof r.trigger === 'object' ? r.trigger : { type: 'interval', every_s: 3600 },
		steps: arr(r.steps),
		retry: { max_attempts: num(r.retry?.max_attempts, 1), delay_s: num(r.retry?.delay_s, 30) },
		missed: r.missed === 'run_once' ? 'run_once' : 'skip',
		next_run_at: typeof r.next_run_at === 'string' ? r.next_run_at : null,
		running: !!r.running,
		created_at: str(r.created_at),
		updated_at: str(r.updated_at)
	};
}

export function fromApiRun(r: Raw): Run {
	const errCode = strOpt(r.error_code);
	const errParams = paramsOpt(r.error_params);
	return {
		id: num(r.id),
		cause: str(r.cause),
		status: ['running', 'ok', 'failed', 'canceled', 'skipped'].includes(r.status) ? r.status : 'ok',
		step: num(r.step),
		attempts: num(r.attempts),
		error: str(r.error),
		...(errCode ? { error_code: errCode } : {}),
		...(errParams ? { error_params: errParams } : {}),
		user: str(r.user),
		started_at: str(r.started_at),
		finished_at: typeof r.finished_at === 'string' ? r.finished_at : null
	};
}

export function fromApiWebhook(r: Raw): Webhook {
	return { id: str(r.id), name: str(r.name), host: str(r.host), allow_private: !!r.allow_private, created_at: str(r.created_at) };
}

export function fromApiAudit(r: Raw): AuditEntry {
	return { id: num(r.id), ts: num(r.ts), user: str(r.user), ip: str(r.ip), action: str(r.action), target: str(r.target), detail: str(r.detail), ok: r.ok !== false };
}

export function fromApiMetrics(r: Raw, range: MetricsRange): MetricsSeries {
	return {
		range: r.range === '1h' || r.range === '24h' || r.range === '7d' ? r.range : range,
		step_s: num(r.step_s, 60),
		points: arr<Raw>(r.points).map((p) => ({ ts: num(p.ts), cpu: num(p.cpu), ram_mb: num(p.ram_mb), players: typeof p.players === 'number' ? p.players : undefined }))
	};
}

/** ¿Se puede ofrecer «iniciar»? Solo con la instalación terminada. */
export const isInstalled = (i: Pick<Instance, 'install'>) => i.install.status === 'ready';
export const isInstalling = (i: Pick<Instance, 'install'>) => i.install.status === 'pending' || i.install.status === 'installing';
