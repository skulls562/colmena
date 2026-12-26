import { tApiError } from './i18n';
import { fromApiTask } from './model';
import type { InstanceState, LogLevel, ServerMessage } from './types';

const STATES: readonly InstanceState[] = ['stopped', 'starting', 'running', 'stopping', 'crashed'];
const LEVELS: readonly LogLevel[] = ['debug', 'info', 'warn', 'error', 'chat', 'command', 'system'];

export function normalizeLevel(raw: unknown): LogLevel {
	const v = String(raw ?? '').toLowerCase();
	if (v === 'warning') return 'warn';
	if (v === 'err' || v === 'fatal' || v === 'severe') return 'error';
	if (v === 'trace') return 'debug';
	return (LEVELS as readonly string[]).includes(v) ? (v as LogLevel) : 'info';
}

/** Deduce el nivel de una línea de texto crudo, p. ej. «[12:00:01 WARN]: ...» (formato de Minecraft). */
export function inferLevel(text: string): LogLevel {
	const m = /^\[[^\]]*?\b(TRACE|DEBUG|INFO|WARN|WARNING|ERROR|SEVERE|FATAL)\b[^\]]*\]/i.exec(text);
	return m ? normalizeLevel(m[1]) : 'info';
}

const num = (v: unknown, fallback = 0): number => (typeof v === 'number' && Number.isFinite(v) ? v : fallback);

/** Convierte un mensaje del WebSocket en uno tipado. Devuelve null si no se entiende (nunca lanza). */
export function parseServerMessage(data: string, now: () => number = Date.now): ServerMessage | null {
	let obj: unknown;
	try {
		obj = JSON.parse(data);
	} catch {
		// Texto plano: se muestra como línea en vez de perderlo.
		return data.trim() ? { type: 'line', ts: now(), level: inferLevel(data), text: data } : null;
	}
	if (!obj || typeof obj !== 'object') return null;
	const o = obj as Record<string, unknown>;
	switch (o.type) {
		case 'line':
			if (typeof o.text !== 'string') return null;
			return { type: 'line', ts: num(o.ts, now()), level: o.level ? normalizeLevel(o.level) : inferLevel(o.text), text: o.text };
		case 'state':
			return (STATES as readonly unknown[]).includes(o.state) ? { type: 'state', state: o.state as InstanceState } : null;
		case 'metrics':
			return {
				type: 'metrics',
				cpu: num(o.cpu),
				ram_mb: num(o.ram_mb),
				ram_max_mb: num(o.ram_max_mb),
				players: num(o.players),
				players_max: num(o.players_max)
			};
		case 'error':
			return typeof o.message === 'string'
				? {
						type: 'error',
						code: typeof o.code === 'string' ? o.code : '',
						message: tApiError({
							code: typeof o.code === 'string' ? o.code : '',
							message: o.message,
							message_code: typeof o.message_code === 'string' ? o.message_code : undefined,
							message_params:
								o.message_params && typeof o.message_params === 'object' && !Array.isArray(o.message_params)
									? (o.message_params as Record<string, string>)
									: undefined
						})
					}
				: null;
		case 'task':
			return o.task && typeof o.task === 'object' ? { type: 'task', task: fromApiTask(o.task as Record<string, unknown>) } : null;
		case 'access': {
			const a = o.access as Record<string, unknown> | null | undefined;
			if (!a || typeof a !== 'object' || typeof a.request !== 'string') return null;
			return { type: 'access', access: { request: a.request, name: typeof a.name === 'string' ? a.name : '', invited: a.invited === true, pending: Math.max(0, Math.floor(num(a.pending))) } };
		}
		case 'restart': {
			const r = o.restart as Record<string, unknown> | null | undefined;
			if (!r || typeof r !== 'object' || typeof r.phase !== 'string') return null;
			return {
				type: 'restart',
				restart: {
					action: (typeof r.action === 'string' ? r.action : 'restart') as 'restart' | 'stop' | 'update',
					mode: (typeof r.mode === 'string' ? r.mode : 'countdown') as 'countdown' | 'when_empty',
					phase: r.phase as 'waiting' | 'countdown' | 'stopping' | 'updating' | 'starting' | 'done' | 'failed' | 'canceled',
					until: typeof r.until === 'string' ? r.until : null,
					players: Math.max(0, Math.floor(num(r.players))),
					error: typeof r.error === 'string' ? tApiError(r.error) : '',
					user: typeof r.user === 'string' ? r.user : '',
					started_at: typeof r.started_at === 'string' ? r.started_at : '',
					finished_at: typeof r.finished_at === 'string' ? r.finished_at : null
				}
			};
		}
		default:
			return null;
	}
}
