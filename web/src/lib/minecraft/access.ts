import { t, tApiError } from '../i18n';
import type { AccessEvent, AccessRequest, McAccess, McAccessMode, McOverview, McPublished, McTunnel, McTunnelPhase } from './types';

/* Lógica de «Red y túnel» sin pantalla: normaliza lo que manda el servidor, limpia lo que puede escribir un desconocido y decide los avisos. */

export const ACCESS_MODES: readonly McAccessMode[] = ['open', 'whitelist', 'gate'];

const PHASES: readonly McTunnelPhase[] = ['off', 'paused', 'connecting', 'connected'];
const asNum = (v: unknown, d = 0): number => (typeof v === 'number' && Number.isFinite(v) ? v : d);
const asStr = (v: unknown, d = ''): string => (typeof v === 'string' ? v : d);

/** Direcciones para compartir, la mejor primero: túnel propio > Playit > Tailscale > la de casa. */
export function shareAddresses(a: McOverview['address']): { k: 'tunnel' | 'playit' | 'tailscale' | 'local'; v: string }[] {
	const outside = (['tunnel', 'playit', 'tailscale'] as const).flatMap((k) => (a[k] ? [{ k, v: a[k] }] : []));
	return [...outside, { k: 'local', v: a.java }];
}

export function normalizePublished(v: unknown): McPublished {
	const o = (v && typeof v === 'object' ? v : {}) as Record<string, unknown>;
	return {
		enabled: o.enabled === true,
		name: asStr(o.name),
		address: typeof o.address === 'string' && o.address ? o.address : null,
		open: o.open === true,
		phase: (PHASES as readonly unknown[]).includes(o.phase) ? (o.phase as McTunnelPhase) : 'off',
		error: tApiError(asStr(o.error))
	};
}

export function normalizeAccess(v: unknown): McAccess {
	const o = (v && typeof v === 'object' ? v : {}) as Record<string, unknown>;
	return {
		mode: (ACCESS_MODES as readonly unknown[]).includes(o.mode) ? (o.mode as McAccessMode) : 'open',
		restart_required: o.restart_required === true,
		offline_mode: o.offline_mode === true,
		real_ip: o.real_ip === true,
		real_ip_supported: o.real_ip_supported === true,
		port: asNum(o.port),
		pending: Math.max(0, asNum(o.pending)),
		allowed: Math.max(0, asNum(o.allowed)),
		inside: Math.max(0, asNum(o.inside)),
		invites: Array.isArray(o.invites) ? (o.invites as McAccess['invites']) : [],
		tunnel: normalizePublished(o.tunnel),
		tailscale: asStr(o.tailscale),
		playit: asStr(o.playit),
		wake: { on: (o.wake as McAccess['wake'])?.on === true, idle_minutes: Math.max(0, asNum((o.wake as McAccess['wake'])?.idle_minutes, 15)) },
		warnings: Array.isArray(o.warnings) ? o.warnings.filter((w): w is string => typeof w === 'string' && w !== '') : [],
		...(Array.isArray(o.warning_codes) ? { warning_codes: o.warning_codes.filter((w): w is string => typeof w === 'string') } : {})
	};
}

export function normalizeTunnel(v: unknown): McTunnel {
	const o = (v && typeof v === 'object' ? v : {}) as Record<string, unknown>;
	return {
		phase: (PHASES as readonly unknown[]).includes(o.phase) ? (o.phase as McTunnelPhase) : 'off',
		relay: asStr(o.relay),
		domain: asStr(o.domain),
		account: asStr(o.account),
		max_tunnels: asNum(o.max_tunnels),
		since: typeof o.since === 'string' && o.since ? o.since : null,
		latency_ms: typeof o.latency_ms === 'number' && Number.isFinite(o.latency_ms) ? o.latency_ms : null,
		players: asNum(o.players),
		bytes_in: asNum(o.bytes_in),
		bytes_out: asNum(o.bytes_out),
		error: tApiError(asStr(o.error))
	};
}

/* ---------- Texto que escribe un desconocido ---------- */
// Controles, marcas de dirección (RLO/LRO…), espacios de ancho cero y separadores de línea: pueden esconder o invertir un nombre.
// eslint-disable-next-line no-control-regex
const HIDDEN = /[\u0000-\u001f\u007f-\u009f\u00ad\u200b-\u200f\u2028-\u202e\u2060-\u206f\ufeff\ufff9-\ufffb]/g;
export const NAME_SHOWN_MAX = 32;
// Los saltos y tabuladores se vuelven espacio antes de quitar controles: «A\nB» es «A B», no «AB».
const LINEBREAKS = /[\t\n\v\f\r\u2028\u2029]/g;

/** El nombre tal como se enseña: sin caracteres invisibles ni de dirección, en una línea y acotado. Nunca se usa para llamar a la API. */
export function cleanName(raw: unknown, empty = t('mc.net.noName')): string {
	const s = String(raw ?? '').replace(LINEBREAKS, ' ').replace(HIDDEN, '').replace(/\s+/g, ' ').trim();
	if (!s) return empty;
	const chars = [...s];
	return chars.length > NAME_SHOWN_MAX ? `${chars.slice(0, NAME_SHOWN_MAX - 1).join('')}…` : s;
}

/** Una dirección larga o rara no descuadra la fila: se acota y se limpia. */
export function cleanAddr(raw: unknown, max = 45): string {
	const s = String(raw ?? '').replace(HIDDEN, '').trim();
	const chars = [...s];
	return chars.length > max ? `${chars.slice(0, max - 1).join('')}…` : s;
}

/* ---------- Modos ---------- */
/** Qué cambia al pasar a ese modo, para decirlo antes de elegirlo. */
export function modeChanges(from: McAccessMode, to: McAccessMode): { changes: boolean; localOnly: boolean; offWhitelist: boolean; leavesGate: boolean } {
	return { changes: from !== to, localOnly: to === 'gate' && from !== 'gate', offWhitelist: to === 'gate' && from === 'whitelist', leavesGate: from === 'gate' && to !== 'gate' };
}

/** ¿Alguno de los avisos del servidor ya habla del modo en línea? Así la interfaz no repite el aviso con otras palabras. */
export const hasOfflineWarning = (warnings: readonly string[]): boolean => warnings.some((w) => /en l[ií]nea|online|falsific|comprueba las cuentas|nombre de otro/i.test(w));

/** «3 min», «2 h 5 min», «1 d 4 h»: lo que duró una entrada. `null` si las fechas no valen. */
export function durationText(startIso: string, endIso: string): string | null {
	const ms = Date.parse(endIso) - Date.parse(startIso);
	if (!Number.isFinite(ms) || ms < 0) return null;
	const min = Math.round(ms / 60_000);
	if (min < 1) return '< 1 min';
	if (min < 60) return `${min} min`;
	const h = Math.floor(min / 60);
	if (h < 24) return min % 60 ? `${h} h ${min % 60} min` : `${h} h`;
	const d = Math.floor(h / 24);
	return h % 24 ? `${d} d ${h % 24} h` : `${d} d`;
}

/* ---------- Solicitudes ---------- */
/** Aprobar un nombre que ya está aprobado desde otra dirección pide confirmación: puede ser un suplantador. */
export const needsConfirm = (r: Pick<AccessRequest, 'name_known'>): boolean => r.name_known === true;

/** Las nuevas arriba (lo último que llegó), conservando el orden del servidor entre iguales. */
export function sortRequests(list: readonly AccessRequest[]): AccessRequest[] {
	return [...list].sort((a, b) => (Date.parse(b.last_at || b.at) || 0) - (Date.parse(a.last_at || a.at) || 0));
}

/** Contador de la barra lateral: «9+» pasada la decena para que no desborde el globo. */
export const badgeText = (n: number): string => (n > 9 ? '9+' : String(Math.max(0, Math.floor(n))));

/** Aplica el aviso en vivo al contador de esa instancia. El número del servidor manda; si falta, suma uno. */
export function applyAccessEvent(counts: Readonly<Record<string, number>>, id: string, ev: Pick<AccessEvent, 'pending'>): Record<string, number> {
	const n = Number.isFinite(ev.pending) && ev.pending > 0 ? Math.floor(ev.pending) : (counts[id] ?? 0) + 1;
	return { ...counts, [id]: n };
}

/* ---------- Invitaciones ---------- */
export const INVITE_HOURS = [1, 24, 168, 720] as const;
export const INVITE_MAX_UNUSED = 20;
export const INVITE_LABEL_MAX = 40;

export function inviteLabel(raw: string): string {
	return [...raw.replace(LINEBREAKS, ' ').replace(HIDDEN, '').replace(/\s+/g, ' ').trim()].slice(0, INVITE_LABEL_MAX).join('');
}

/** Texto listo para pegar en un chat. */
export function shareText(opts: { address: string; label?: string }, lines: { intro: string; how: string; wait: string }): string {
	const who = opts.label ? ` (${cleanName(opts.label, '')})` : '';
	return [`${lines.intro}${who}`, '', `${lines.how} ${opts.address}`, lines.wait].join('\n');
}

/* ---------- Túnel propio ---------- */
export const TUNNEL_NAME_RE = /^[a-z0-9-]{3,32}$/;

/** `null` si el subdominio vale; si no, la causa (la pantalla la traduce). */
export function tunnelNameError(name: string): 'short' | 'long' | 'chars' | null {
	const n = name.trim();
	if (n.length < 3) return 'short';
	if (n.length > 32) return 'long';
	return TUNNEL_NAME_RE.test(n) ? null : 'chars';
}

/** Propuesta de subdominio a partir del nombre del servidor: minúsculas, sin acentos, con guiones. */
export function suggestTunnelName(instName: string): string {
	const s = instName
		.normalize('NFD')
		.replace(/[\u0300-\u036f]/g, '')
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, '-')
		.replace(/^-+|-+$/g, '')
		.slice(0, 32)
		.replace(/-+$/g, '');
	return s.length >= 3 ? s : '';
}

/** El código de emparejamiento lo da `colmena-relay code create` y empieza por «colmena-». */
export const pairCodeLooksValid = (code: string): boolean => /^colmena-[A-Za-z0-9_\-.:=+/]{8,}$/.test(code.trim());

/** Latencia redondeada o «—» si aún no hay medida. */
export const latencyText = (ms: number | null): string => (ms === null ? '—' : `${Math.round(ms)} ms`);
