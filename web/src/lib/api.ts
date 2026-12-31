/**
 * Único punto de contacto con el servidor. Contrato definitivo en docs/API.md.
 * Con VITE_MOCK=1 el mismo cliente HTTP habla con un servidor simulado en memoria
 * (src/lib/mock.ts), así la maqueta también prueba el parseo de errores y el mapeo.
 */
import {
	fromApiAudit,
	fromApiBackup,
	fromApiBackupSettings,
	fromApiFileEntry,
	fromApiInstance,
	fromApiListing,
	fromApiMetrics,
	fromApiRun,
	fromApiSchedule,
	fromApiSecurity,
	fromApiUpdates,
	fromApiTask,
	fromApiTemplate,
	fromApiText,
	fromApiTrash,
	fromApiUser,
	fromApiWebhook
} from './model';
import { ApiError } from './errors';
import { getLocale, tApiError } from './i18n';
import { createMinecraftClient } from './minecraft/client';
import { createDiscordClient } from './discord';
import { parseServerMessage } from './protocol';
import type {
	Backend,
	ConnectionStatus,
	ConsoleConnection,
	ConsoleHandlers,
	CreateInstanceBody,
	Credentials,
	FileEntry,
	GoogleStep,
	UploadHandle,
	UploadProgress,
	InstanceAction,
	MetricsRange,
	PatchInstanceBody,
	Task
} from './types';

export { ApiError };

export const MOCK = import.meta.env.VITE_MOCK === '1';

let onUnauthorized: (() => void) | null = null;
/** El layout registra aquí qué hacer si una llamada devuelve 401 (volver a /login). */
export function setUnauthorizedHandler(fn: (() => void) | null) {
	onUnauthorized = fn;
}

let onTotpSetup: (() => void) | null = null;
/** El layout registra aquí qué hacer si el rol exige la verificación en dos pasos y la cuenta no la tiene (403 `totp_setup_required`). */
export function setTotpSetupHandler(fn: (() => void) | null) {
	onTotpSetup = fn;
}

type FetchFn = typeof fetch;
type UploadFn = (url: string, files: File[], onProgress: (p: UploadProgress) => void) => UploadHandle;

interface ErrorBody {
	error?:
		| {
				code?: string;
				message?: string;
				field?: string;
				message_code?: string;
				message_params?: Record<string, string>;
				risks?: { id: string; title: string; detail: string; params?: Record<string, string> }[];
		  }
		| string;
	message?: string;
}

/** `Retry-After` en segundos enteros (la API no usa la forma de fecha); 0 si falta o no es válido. */
export function retryAfterSeconds(value: string | null | undefined): number {
	const n = Number(value);
	return value && Number.isFinite(n) && n > 0 ? Math.ceil(n) : 0;
}

function toApiError(status: number, statusText: string, data: unknown, retryAfter = 0): ApiError {
	const b = (data ?? {}) as ErrorBody;
	const e = typeof b.error === 'object' && b.error ? b.error : null;
	const raw = e?.message ?? (typeof b.error === 'string' ? b.error : undefined) ?? b.message ?? (statusText || 'error');
	const message = tApiError({
		code: e?.code ?? '',
		message: raw,
		field: e?.field ?? '',
		message_code: e?.message_code,
		message_params: e?.message_params,
		risks: e?.risks
	});
	return new ApiError(status, message, e?.code ?? '', e?.field ?? '', data, retryAfter);
}

/** Envío multipart genérico con progreso real (devuelve el JSON tal cual). */
export function xhrUploadJson<T>(url: string, files: File | File[], onProgress: (p: UploadProgress) => void): { promise: Promise<T>; abort(): void } {
	const xhr = new XMLHttpRequest();
	const promise = new Promise<T>((resolve, reject) => {
		xhr.open('POST', url);
		xhr.withCredentials = true;
		xhr.setRequestHeader('Accept', 'application/json');
		xhr.setRequestHeader('Accept-Language', getLocale());
		xhr.upload.onprogress = (e) => onProgress({ loaded: e.loaded, total: e.lengthComputable ? e.total : 0 });
		xhr.onerror = () => reject(new ApiError(0, 'network'));
		xhr.onabort = () => reject(new ApiError(0, 'abort', 'aborted'));
		xhr.onload = () => {
			let data: unknown;
			try {
				data = xhr.responseText ? JSON.parse(xhr.responseText) : undefined;
			} catch {
				data = undefined;
			}
			if (xhr.status >= 200 && xhr.status < 300) resolve(data as T);
			else {
				if (xhr.status === 401) onUnauthorized?.();
				reject(toApiError(xhr.status, xhr.statusText, data));
			}
		};
		const form = new FormData();
		for (const f of Array.isArray(files) ? files : [files]) form.append('file', f, f.name);
		xhr.send(form);
	});
	return { promise, abort: () => xhr.abort() };
}

/** Envío con progreso real: `fetch` aún no informa de los bytes subidos, así que se usa XMLHttpRequest. */
export function xhrUpload(url: string, files: File[], onProgress: (p: UploadProgress) => void): UploadHandle {
	const xhr = new XMLHttpRequest();
	const promise = new Promise<FileEntry[]>((resolve, reject) => {
		xhr.open('POST', url);
		xhr.withCredentials = true;
		xhr.setRequestHeader('Accept', 'application/json');
		xhr.setRequestHeader('Accept-Language', getLocale());
		xhr.upload.onprogress = (e) => onProgress({ loaded: e.loaded, total: e.lengthComputable ? e.total : 0 });
		xhr.onerror = () => reject(new ApiError(0, 'network'));
		xhr.onabort = () => reject(new ApiError(0, 'abort', 'aborted'));
		xhr.onload = () => {
			let data: unknown;
			try {
				data = xhr.responseText ? JSON.parse(xhr.responseText) : undefined;
			} catch {
				data = undefined;
			}
			if (xhr.status >= 200 && xhr.status < 300) resolve(((data as unknown[]) ?? []).map((r) => fromApiFileEntry(r as never)));
			else {
				if (xhr.status === 401) onUnauthorized?.();
				reject(toApiError(xhr.status, xhr.statusText, data));
			}
		};
		const form = new FormData();
		for (const f of files) form.append('file', f, f.name);
		xhr.send(form);
	});
	return { promise, abort: () => xhr.abort() };
}

export function createHttpBackend(
	fetchFn: FetchFn = (...a) => fetch(...a),
	base = '',
	WS: typeof WebSocket | null = null,
	uploadFn: UploadFn = (u, f, p) => xhrUpload(base + u, f, p),
	downloadFn: (url: string) => void = (url) => {
		const a = document.createElement('a');
		a.href = url;
		a.download = '';
		a.rel = 'noopener';
		document.body.append(a);
		a.click();
		a.remove();
	},
	rawUploadFn: typeof xhrUploadJson = xhrUploadJson
): Backend {
	async function request<T>(method: string, path: string, body?: unknown, quiet401 = false, signal?: AbortSignal): Promise<T> {
		let res: Response;
		try {
			res = await fetchFn(base + path, {
				method,
				credentials: 'same-origin',
				headers:
					body === undefined
						? { Accept: 'application/json', 'Accept-Language': getLocale() }
						: { Accept: 'application/json', 'Accept-Language': getLocale(), 'Content-Type': 'application/json' },
				body: body === undefined ? undefined : JSON.stringify(body),
				signal
			});
		} catch {
			throw new ApiError(0, 'network');
		}
		if (res.status === 204) return undefined as T;
		const text = await res.text();
		let data: unknown;
		try {
			data = text ? JSON.parse(text) : undefined;
		} catch {
			data = undefined;
		}
		if (!res.ok) {
			if (res.status === 401 && !quiet401) onUnauthorized?.();
			if (res.status === 403 && (data as ErrorBody | undefined)?.error && typeof (data as ErrorBody).error === 'object' && ((data as ErrorBody).error as { code?: string }).code === 'totp_setup_required') onTotpSetup?.();
			throw toApiError(res.status, res.statusText, data, retryAfterSeconds(res.headers.get('Retry-After')));
		}
		return data as T;
	}

	const googleStep = (r: unknown): GoogleStep => {
		const step = r as GoogleStep;
		return step.user ? { ...step, user: fromApiUser(step.user as never) } : step;
	};
	const enc = encodeURIComponent;
	const inst = (id: string) => `/api/instances/${enc(id)}`;
	const q = (path: string) => `path=${enc(path)}`;
	const list = <R>(map: (r: never) => R) => (data: unknown) => (Array.isArray(data) ? data : []).map((r) => map(r as never));
	return {
		...createDiscordClient(request),
		...createMinecraftClient(
			request,
			<T>(u: string, files: File | File[], onProgress: (p: UploadProgress) => void) => rawUploadFn<T>(base + u, files, onProgress),
			(u: string) => downloadFn(base + u)
		),
		health: () => request('GET', '/api/health'),
		setup: async (c: Credentials) => fromApiUser(await request('POST', '/api/setup', c, true)),
		login: async (c: Credentials) => fromApiUser(await request('POST', '/api/login', c, true)),
		logout: () => request<void>('POST', '/api/logout', undefined, true),
		register: async (c) => fromApiUser(await request('POST', '/api/register', c, true)),
		registerCode: (c) => request<void>('POST', '/api/register/code', c, true),
		recoverCode: (username) => request<void>('POST', '/api/recover/code', { username }, true),
		recover: (b) => request<void>('POST', '/api/recover', b, true),
		getSmtp: () => request('GET', '/api/settings/smtp'),
		putSmtp: (b, proof) => request('PUT', '/api/settings/smtp', { ...b, ...proof }),
		deleteSmtp: (proof) => request('DELETE', '/api/settings/smtp', proof),
		googleSignupStart: (b) => request('POST', '/api/register/google', b),
		googleSignupPoll: async () => googleStep(await request('POST', '/api/register/google/poll', undefined, true)),
		googleSignupFinish: async (b) => googleStep(await request('POST', '/api/register/google/finish', b, true)),
		googleLoginStart: (b) => request('POST', '/api/login/google', b),
		googleLoginPoll: async () => googleStep(await request('POST', '/api/login/google/poll', undefined, true)),
		googleLoginFinish: async (b) => googleStep(await request('POST', '/api/login/google/finish', b, true)),
		googleAccount: () => request('GET', '/api/me/google'),
		googleLinkStart: (b) => request('POST', '/api/me/google', b),
		googleLinkPoll: async () => googleStep(await request('POST', '/api/me/google/poll')),
		googleLinkConfirm: () => request('POST', '/api/me/google/confirm'),
		googleUnlink: () => request<void>('DELETE', '/api/me/google'),
		getGoogleSettings: () => request('GET', '/api/settings/google'),
		putGoogleSettings: (b, proof) => request('PUT', '/api/settings/google', { ...b, ...proof }),
		deleteGoogleSettings: (proof) => request('DELETE', '/api/settings/google', proof),
		cloudStatus: () => request('GET', '/api/cloud'),
		createCloudKey: (proof) => request('POST', '/api/cloud/key', proof),
		showCloudKey: (proof) => request('POST', '/api/cloud/key/show', proof),
		importCloudKey: (key, proof) => request('PUT', '/api/cloud/key', { key, ...proof }),
		disconnectDrive: () => request('DELETE', '/api/cloud/drive'),
		cloudConnect: (provider, proof) => request('POST', `/api/cloud/connect/${enc(provider)}`, proof),
		cloudConnectFinish: (provider, code) => request('POST', `/api/cloud/connect/${enc(provider)}/finish`, { code }),
		cloudConnectPoll: (provider) => request('POST', `/api/cloud/connect/${enc(provider)}/poll`),
		getCloudApp: (provider) => request('GET', `/api/settings/cloud/${enc(provider)}`),
		putCloudApp: (provider, client_id, proof) => request('PUT', `/api/settings/cloud/${enc(provider)}`, { client_id, ...proof }),
		deleteCloudApp: (provider, proof) => request('DELETE', `/api/settings/cloud/${enc(provider)}`, proof),
		listAllCloud: () => request('GET', '/api/cloud/backups'),
		recoverCloud: (server, copy, name) => request('POST', `/api/cloud/backups/${enc(server)}/${enc(copy)}/recover`, { name }),
		listCloud: (id) => request('GET', `${inst(id)}/cloud`),
		uploadBackup: async (id, backup) => fromApiTask(await request('POST', `${inst(id)}/backups/${enc(backup)}/upload`)),
		fetchCloud: async (id, copy) => fromApiTask(await request('POST', `${inst(id)}/cloud/${enc(copy)}/fetch`)),
		listSync: () => request('GET', '/api/sync'),
		getSync: (id) => request('GET', `${inst(id)}/sync`),
		enableSync: (id) => request('PUT', `${inst(id)}/sync`),
		disableSync: (id) => request('DELETE', `${inst(id)}/sync`),
		startSync: async (id, force) => fromApiTask(await request('POST', `${inst(id)}/sync/start`, { force })),
		syncDevice: () => request('GET', '/api/cloud/device'),
		saveSyncDevice: (d) => request('PUT', '/api/cloud/device', d),
		listCloudServers: () => request('GET', '/api/cloud/servers'),
		useCloudServer: (server) => request('POST', `/api/cloud/servers/${enc(server)}/use`),
		deleteCloudServer: (server) => request<void>('DELETE', `/api/cloud/servers/${enc(server)}`),
		listLoans: () => request('GET', '/api/loans'),
		lendServer: async (id, friend) => fromApiTask(await request('POST', `${inst(id)}/loan`, { friend })),
		returnServer: async (id) => fromApiTask(await request('POST', `${inst(id)}/loan/return`)),
		recoverServer: async (id) => fromApiTask(await request('POST', `${inst(id)}/loan/recover`)),
		reviewLoan: (id, approve) => request('POST', `${inst(id)}/loan/review`, { approve }),
		receiveLoan: (file, accept, onProgress) => rawUploadFn<{ instance: string; task: Task; returned: boolean }>(`${base}/api/loans/receive?accept=${accept}`, file, onProgress),
		friends: () => request('GET', '/api/friends'),
		addFriend: (b) => request('POST', '/api/friends', b),
		removeFriend: (id) => request<void>('DELETE', `/api/friends/${enc(id)}`),
		getLoansSetting: () => request('GET', '/api/settings/loans'),
		putLoansSetting: (on) => request('PUT', '/api/settings/loans', { on }),
		me: async () => fromApiUser(await request('GET', '/api/me', undefined, true)),
		listInstances: async () => (await request<unknown[]>('GET', '/api/instances')).map((r) => fromApiInstance(r as never)),
		getInstance: async (id) => fromApiInstance(await request('GET', `/api/instances/${enc(id)}`)),
		createInstance: async (b: CreateInstanceBody) => fromApiInstance(await request('POST', '/api/instances', b)),
		patchInstance: async (id, b: PatchInstanceBody) => fromApiInstance(await request('PATCH', `/api/instances/${enc(id)}`, b)),
		deleteInstance: (id) => request<void>('DELETE', `/api/instances/${enc(id)}`),
		instanceAction: async (id, a: InstanceAction | 'install') => fromApiInstance(await request('POST', `/api/instances/${enc(id)}/${a}`)),
		listTemplates: async () => (await request<unknown[]>('GET', '/api/templates')).map((r) => fromApiTemplate(r as never)),
		metrics: async (id, range: MetricsRange) => fromApiMetrics(await request('GET', `/api/instances/${enc(id)}/metrics?range=${range}`), range),
		hostFirewall: () => request('GET', '/api/host/firewall'),
		allowFirewall: () => request<void>('POST', '/api/host/firewall'),
		hostUsage: (id?: string) => request('GET', id ? `${inst(id)}/host` : '/api/host'),
		playit: (id: string) => request('GET', `${inst(id)}/playit`),
		playitConnect: (id: string) => request('POST', `${inst(id)}/playit`),
		playitDisconnect: (id: string) => request('DELETE', `${inst(id)}/playit`),
		openConsole: (id, handlers) => openSocket(`/api/instances/${enc(id)}/console`, handlers, WS ?? WebSocket),

		pushKey: async () => (await request<{ public_key: string }>('GET', '/api/me/push')).public_key,
		putPush: (b) => request<void>('PUT', '/api/me/push', b),
		deletePush: (endpoint) => request<void>('DELETE', '/api/me/push', { endpoint }),
		testPush: (endpoint) => request<void>('POST', '/api/me/push/test', { endpoint }),
		changePassword: (b) => request<void>('POST', '/api/me/password', b),
		totpStart: async (password) => {
			const r = await request<{ secret?: string; otpauth_url?: string }>('POST', '/api/me/totp', { password });
			return { secret: r.secret ?? '', otpauth_url: r.otpauth_url ?? '' };
		},
		totpConfirm: async (code) => ((await request<{ recovery_codes?: string[] }>('POST', '/api/me/totp/confirm', { code })).recovery_codes ?? []),
		totpDisable: (b) => request<void>('POST', '/api/me/totp/disable', b),
		totpRecovery: async (b) => ((await request<{ recovery_codes?: string[] }>('POST', '/api/me/totp/recovery-codes', b)).recovery_codes ?? []),

		listUsers: async () => list(fromApiUser)(await request('GET', '/api/users')),
		// Borrar una cuenta pide la prueba de identidad en el cuerpo (como `DELETE …/totp`).
		deleteUser: (id, servers, proof) => request<void>('DELETE', `/api/users/${enc(id)}`, { servers, ...proof }),
		patchProfile: async (b) => fromApiUser(await request('PATCH', '/api/me/profile', b)),
		audit: async (limit, id) => list(fromApiAudit)(await request('GET', `${id ? inst(id) : '/api'}/audit?limit=${limit}`)),
		listShares: (id) => request('GET', `${inst(id)}/shares`),
		putShare: (id, b) => request('PUT', `${inst(id)}/shares`, b),
		deleteShare: (id, user) => request<void>('DELETE', `${inst(id)}/shares/${enc(user)}`),
		leaveShare: (id) => request<void>('DELETE', `${inst(id)}/shares/me`),
		sharesReviewed: () => request<void>('POST', '/api/me/shares/reviewed'),
		listWebhooks: async () => list(fromApiWebhook)(await request('GET', '/api/webhooks')),
		createWebhook: async (b) => fromApiWebhook(await request('POST', '/api/webhooks', b)),
		deleteWebhook: (id) => request<void>('DELETE', `/api/webhooks/${enc(id)}`),
		getSecurity: async () => fromApiSecurity(await request('GET', '/api/settings/security')),
		putSecurity: async (b, proof) => fromApiSecurity(await request('PUT', '/api/settings/security', { ...b, ...proof })),
		textures: async () => request('GET', '/api/textures'),
		setTextures: async (enabled) => request('PUT', '/api/settings/textures', enabled ? { enabled, accept_eula: true } : { enabled }),
		getHeads: () => request('GET', '/api/settings/heads'),
		putHeads: (enabled) => request('PUT', '/api/settings/heads', { enabled }),
		folderSettings: () => request('GET', '/api/settings/folders'),
		setServersFolder: (dir) => request('PUT', '/api/settings/folders', { dir }),
		browseFolders: (path) => request('GET', `/api/folders?path=${enc(path)}`),
		moveInstance: async (id, dir) => fromApiTask(await request('POST', `${inst(id)}/folder/move`, { dir })),
		openInstanceFolder: (id) => request<void>('POST', `${inst(id)}/folder/open`),
		getUpdates: async (ask) => fromApiUpdates(await request('GET', `/api/settings/updates${ask ? `?ask=${ask}` : ''}`)),
		applyUpdate: async (proof) => fromApiUpdates(await request('POST', '/api/settings/updates/apply', proof)),
		putUpdates: async (check) => fromApiUpdates(await request('PUT', '/api/settings/updates', { check })),

		listFiles: async (id, path) => fromApiListing(await request('GET', `${inst(id)}/files?${q(path)}`)),
		readFile: async (id, path) => fromApiText(await request('GET', `${inst(id)}/files/content?${q(path)}`)),
		writeFile: async (id, b) => fromApiFileEntry(await request('PUT', `${inst(id)}/files/content`, b)),
		trashFile: async (id, path) => fromApiTrash(await request('DELETE', `${inst(id)}/files?${q(path)}`)),
		mkdir: async (id, path) => fromApiFileEntry(await request('POST', `${inst(id)}/files/mkdir`, { path })),
		moveFile: async (id, b) => fromApiFileEntry(await request('POST', `${inst(id)}/files/move`, b)),
		copyFile: async (id, b) => fromApiTask(await request('POST', `${inst(id)}/files/copy`, b)),
		compress: async (id, b) => fromApiTask(await request('POST', `${inst(id)}/files/compress`, b)),
		extract: async (id, b) => fromApiTask(await request('POST', `${inst(id)}/files/extract`, b)),
		fetchUrl: async (id, b) => fromApiTask(await request('POST', `${inst(id)}/files/fetch`, b)),
		upload: (id, path, files, overwrite, onProgress) => uploadFn(`${inst(id)}/files/upload?${q(path)}&overwrite=${overwrite}`, files, onProgress),
		download: (target) =>
			downloadFn(
				base +
					(target.kind === 'file'
						? `${inst(target.id)}/files/download?${q(target.path)}`
						: target.kind === 'backup'
							? `${inst(target.id)}/backups/${enc(target.backup)}/download`
							: `${inst(target.id)}/${target.kind === 'loan' ? 'loan/file' : 'export'}`)
			),
		importServer: (file, opts, onProgress) =>
			rawUploadFn<{ instance: string; task: Task }>(`${base}/api/instances/import?accept=${opts.accept}&name=${enc(opts.name)}`, file, onProgress),
		listTrash: async (id) => list(fromApiTrash)(await request('GET', `${inst(id)}/trash`)),
		restoreTrash: async (id, item) => fromApiFileEntry(await request('POST', `${inst(id)}/trash/${enc(item)}/restore`)),
		emptyTrash: async (id) => fromApiTask(await request('DELETE', `${inst(id)}/trash`)),
		listTasks: async (id) => list(fromApiTask)(await request('GET', `${inst(id)}/tasks`)),
		cancelTask: (id, task) => request<void>('POST', `${inst(id)}/tasks/${enc(task)}/cancel`),

		listBackups: async (id) => list(fromApiBackup)(await request('GET', `${inst(id)}/backups`)),
		createBackup: async (id, b) => fromApiTask(await request('POST', `${inst(id)}/backups`, b)),
		getBackupSettings: async (id) => fromApiBackupSettings(await request('GET', `${inst(id)}/backups/settings`)),
		putBackupSettings: async (id, b) => fromApiBackupSettings(await request('PUT', `${inst(id)}/backups/settings`, b)),
		patchBackup: async (id, backup, b) => fromApiBackup(await request('PATCH', `${inst(id)}/backups/${enc(backup)}`, b)),
		deleteBackup: (id, backup) => request<void>('DELETE', `${inst(id)}/backups/${enc(backup)}`),
		verifyBackup: async (id, backup) => fromApiTask(await request('POST', `${inst(id)}/backups/${enc(backup)}/verify`)),
		restoreBackup: async (id, backup, b) => fromApiTask(await request('POST', `${inst(id)}/backups/${enc(backup)}/restore`, b)),

		listSchedules: async (id) => list(fromApiSchedule)(await request('GET', `${inst(id)}/schedules`)),
		createSchedule: async (id, b) => fromApiSchedule(await request('POST', `${inst(id)}/schedules`, b)),
		patchSchedule: async (id, s, b) => fromApiSchedule(await request('PATCH', `${inst(id)}/schedules/${enc(s)}`, b)),
		deleteSchedule: (id, s) => request<void>('DELETE', `${inst(id)}/schedules/${enc(s)}`),
		runSchedule: async (id, s) => fromApiRun(await request('POST', `${inst(id)}/schedules/${enc(s)}/run`)),
		listRuns: async (id, s) => list(fromApiRun)(await request('GET', `${inst(id)}/schedules/${enc(s)}/runs`))
	};
}

const RECONNECT_MIN = 1000;
const RECONNECT_MAX = 15000;
const CLOSE_UNAUTHORIZED = 4401;
const CLOSE_DELETED = 4404;

/** WebSocket con reconexión exponencial. `close()` lo detiene; 4401 y 4404 también (no tiene sentido reintentar). */
export function openSocket(path: string, handlers: ConsoleHandlers, WS: typeof WebSocket = WebSocket, origin?: string): ConsoleConnection {
	let ws: WebSocket | null = null;
	let closed = false;
	let delay = RECONNECT_MIN;
	let timer: ReturnType<typeof setTimeout> | undefined;
	const url = () => (origin ?? `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}`) + path;
	const status = (s: ConnectionStatus) => handlers.onStatus(s);

	function connect(first: boolean) {
		status(first ? 'connecting' : 'reconnecting');
		ws = new WS(url());
		ws.onopen = () => {
			delay = RECONNECT_MIN;
			status('open');
		};
		ws.onmessage = (ev) => {
			const m = typeof ev.data === 'string' ? parseServerMessage(ev.data) : null;
			if (m) handlers.onMessage(m);
		};
		ws.onclose = (ev) => {
			if (closed) return;
			const code = (ev as CloseEvent | undefined)?.code;
			if (code === CLOSE_UNAUTHORIZED || code === CLOSE_DELETED) {
				closed = true;
				status('closed');
				handlers.onClosed?.(code === CLOSE_UNAUTHORIZED ? 'unauthorized' : 'deleted');
				if (code === CLOSE_UNAUTHORIZED) onUnauthorized?.();
				return;
			}
			status('reconnecting');
			timer = setTimeout(() => connect(false), delay);
			delay = Math.min(delay * 2, RECONNECT_MAX);
		};
		ws.onerror = () => ws?.close();
	}
	connect(true);

	return {
		send(text) {
			if (ws && ws.readyState === 1) ws.send(JSON.stringify({ type: 'command', text }));
		},
		close() {
			closed = true;
			clearTimeout(timer);
			ws?.close();
			status('closed');
		}
	};
}

let backendPromise: Promise<Backend> | null = null;
function backend(): Promise<Backend> {
	if (!backendPromise) {
		// La rama MOCK se elimina en la compilación normal: la maqueta no llega a producción.
		backendPromise = MOCK
			? import('./mock').then((m) => createHttpBackend(m.mockFetch, '', m.MockWebSocket as unknown as typeof WebSocket, m.mockUpload, m.mockDownload, m.mockRawUpload))
			: Promise.resolve(createHttpBackend());
	}
	return backendPromise;
}

type AsyncKeys = Exclude<keyof Backend, 'openConsole' | 'upload' | 'download' | 'mcWorldUpload' | 'mcDatapackAdd' | 'mcModpackUpload' | 'mcSetImport' | 'mcWorldDownload' | 'mcContentUpload' | 'importServer' | 'receiveLoan'>;
function lazy<K extends AsyncKeys>(key: K): Backend[K] {
	return ((...args: unknown[]) => backend().then((b) => (b[key] as (...a: unknown[]) => unknown)(...args))) as unknown as Backend[K];
}

// Cada método asíncrono del cliente HTTP se expone tal cual; el servidor simulado se carga solo con VITE_MOCK=1.
const ASYNC_KEYS = Object.keys(createHttpBackend()).filter((k) => !['openConsole', 'upload', 'download', 'mcWorldUpload', 'mcDatapackAdd', 'mcModpackUpload', 'mcSetImport', 'mcWorldDownload', 'mcContentUpload', 'importServer', 'receiveLoan'].includes(k)) as AsyncKeys[];
const lazyMethods = Object.fromEntries(ASYNC_KEYS.map((k) => [k, lazy(k)])) as Pick<Backend, AsyncKeys>;

function lazyRawUpload<T>(run: (b: Backend) => { promise: Promise<T>; abort(): void }): { promise: Promise<T>; abort(): void } {
	let handle: { promise: Promise<T>; abort(): void } | null = null;
	let aborted = false;
	const promise = backend().then((b) => {
		if (aborted) throw new ApiError(0, 'abort', 'aborted');
		handle = run(b);
		return handle.promise;
	});
	return {
		promise,
		abort() {
			aborted = true;
			handle?.abort();
		}
	};
}

export const api: Backend = {
	...lazyMethods,
	mcWorldUpload(id, file, opts, onProgress) {
		return lazyRawUpload((b) => b.mcWorldUpload(id, file, opts, onProgress));
	},
	mcDatapackAdd(id, world, file, replace, onProgress) {
		return lazyRawUpload((b) => b.mcDatapackAdd(id, world, file, replace, onProgress));
	},
	mcModpackUpload(file, onProgress) {
		return lazyRawUpload((b) => b.mcModpackUpload(file, onProgress));
	},
	mcSetImport(file, onProgress) {
		return lazyRawUpload((b) => b.mcSetImport(file, onProgress));
	},
	mcContentUpload(id, files, opts, onProgress) {
		return lazyRawUpload((b) => b.mcContentUpload(id, files, opts, onProgress));
	},
	importServer(file, opts, onProgress) {
		return lazyRawUpload((b) => b.importServer(file, opts, onProgress));
	},
	receiveLoan(file, accept, onProgress) {
		return lazyRawUpload((b) => b.receiveLoan(file, accept, onProgress));
	},
	mcWorldDownload(id, world) {
		backend().then((b) => b.mcWorldDownload(id, world));
	},
	openConsole(id, handlers) {
		let inner: ConsoleConnection | null = null;
		let closed = false;
		backend().then((b) => {
			if (!closed) inner = b.openConsole(id, handlers);
		});
		return {
			send: (t) => inner?.send(t),
			close() {
				closed = true;
				inner?.close();
			}
		};
	},
	upload(id, path, files, overwrite, onProgress) {
		let handle: UploadHandle | null = null;
		let aborted = false;
		const promise = backend().then((b) => {
			if (aborted) throw new ApiError(0, 'abort', 'aborted');
			handle = b.upload(id, path, files, overwrite, onProgress);
			return handle.promise;
		});
		return {
			promise,
			abort() {
				aborted = true;
				handle?.abort();
			}
		};
	},
	download(target) {
		backend().then((b) => b.download(target));
	}
};
