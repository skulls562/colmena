/**
 * Lógica pura de las acciones de Minecraft en la interfaz. El catálogo lo manda el servidor (`GET …/actions`): aquí solo se
 * valida lo que se escribe antes de pedir la vista previa, se decide qué se puede pulsar y se ordenan las acciones según
 * las preferencias guardadas. La interfaz nunca arma comandos: manda `action` + `params` y el servidor devuelve el texto exacto.
 */
import { REASONS } from './catalog';
import type { McActionDef, McActionGroup, McActionPrefs, McParamDef, McPlayers } from './types';

export { REASONS };

/** Nombre de Minecraft: 1 a 16 letras, números o guion bajo; un punto delante es de Bedrock (Floodgate). */
export const PLAYER_RE = /^\.?[A-Za-z0-9_]{1,16}$/;
export const MAX_TEXT = 200;
// eslint-disable-next-line no-control-regex
const CONTROL_RE = /[\u0000-\u001f\u007f]/;

/** Quita espacios y caracteres invisibles de los extremos. No cambia mayúsculas: el servidor distingue lo que escribió la persona. */
export function normalizeName(raw: string): string {
	return raw.replace(/[\u200b-\u200f\u2060\ufeff]/g, '').trim();
}
export const isValidName = (raw: string): boolean => PLAYER_RE.test(raw);
export const isBedrockName = (name: string): boolean => name.startsWith('.');
export const isReason = (v: string): boolean => (REASONS as readonly string[]).includes(v);

export type ParamError = 'required' | 'player' | 'option' | 'text' | 'range';

export function validateParam(p: McParamDef, raw: string): ParamError | null {
	const v = p.type === 'player' ? normalizeName(raw) : raw;
	if (!v.trim()) return p.optional ? null : 'required';
	if (p.type === 'player') return PLAYER_RE.test(v) ? null : 'player';
	if (p.type === 'enum') return p.options?.includes(v) ? null : 'option';
	if (p.type === 'item') return /^([a-z0-9_.-]+:)?[a-z0-9_./-]+$/.test(v) && v.length <= 100 ? null : 'option';
	if (p.type === 'text') return v.length <= (p.max || MAX_TEXT) && !CONTROL_RE.test(v) ? null : 'text';
	const n = Number(v);
	return /^[0-9]{1,6}$/.test(v) && n >= (p.min ?? 0) && n <= (p.max ?? 1e9) ? null : 'range';
}

/** Errores por parámetro; vacío si se puede pedir la vista previa. */
export function validateParams(a: McActionDef, values: Record<string, string>): Partial<Record<string, ParamError>> {
	const out: Partial<Record<string, ParamError>> = {};
	for (const p of a.params) {
		const e = validateParam(p, values[p.key] ?? '');
		if (e) out[p.key] = e;
	}
	if (a.id === 'tp' && !out.player && !out.target && normalizeName(values.player ?? '') === normalizeName(values.target ?? '')) out.target = 'player';
	return out;
}

/** Lo que se manda al servidor: limpio y sin opcionales vacíos. */
export function requestParams(a: McActionDef, values: Record<string, string>): Record<string, string> {
	const out: Record<string, string> = {};
	for (const p of a.params) {
		const raw = values[p.key] ?? '';
		const v = p.type === 'player' ? normalizeName(raw) : raw.trim();
		if (v) out[p.key] = v;
	}
	return out;
}

/** Valor inicial de cada parámetro: el primero de una lista cerrada (salvo si es opcional) y vacío en el resto. */
export function initialValues(a: McActionDef, fixed: Record<string, string> = {}): Record<string, string> {
	return Object.fromEntries(a.params.map((p) => [p.key, fixed[p.key] ?? (p.type === 'enum' && !p.optional ? (p.options?.[0] ?? '') : '')]));
}

export const optionLabel = (p: McParamDef, v: string): string => p.labels?.[v] ?? v;

/** Nombres sugeridos para un parámetro `player`, según su `source`, sin repetir y siempre válidos. */
export function suggestions(p: McParamDef, pl: McPlayers | null): string[] {
	if (!pl || p.type !== 'player') return [];
	const lists: Record<string, string[]> = {
		online: pl.online.map((o) => o.name),
		known: [...pl.online.map((o) => o.name), ...pl.known, ...pl.whitelist, ...pl.ops],
		ops: pl.ops,
		banned: pl.banned.map((b) => b.name),
		whitelist: pl.whitelist
	};
	return [...new Set(lists[p.source ?? 'known'] ?? lists.known)].filter(isValidName);
}

/* ---------- Quién puede pulsar qué ---------- */
export interface Viewer {
	operate: boolean;
	admin: boolean;
}
export type Blocked = { kind: 'viewer' | 'admin' | 'phase' | 'invalid'; why?: string };

/**
 * Por qué una acción no se puede pulsar ahora, o `null` si sí. El orden importa: primero el rol (sin él ni se explica el resto),
 * luego la fase del servidor, que es lo que sabe el servidor (`available`, `why_not`).
 */
export function blockedReason(a: McActionDef, who: Viewer): Blocked | null {
	if (!who.operate) return { kind: 'viewer' };
	if (a.admin_only && !who.admin) return { kind: 'admin' };
	if (!a.available) return { kind: 'phase', why: a.why_not };
	return null;
}

/* ---------- Orden, fijadas y ocultas ---------- */
export const GROUPS: readonly McActionGroup[] = ['players', 'world', 'server', 'settings'];

export interface Layout {
	pinned: McActionDef[];
	rest: McActionDef[];
	hidden: McActionDef[];
}

/** Las acciones de un grupo (o todas) repartidas en fijadas, normales y ocultas, cada lista en el orden guardado. */
export function layout(actions: readonly McActionDef[], prefs: McActionPrefs, group?: McActionGroup): Layout {
	const rank = new Map(prefs.order.map((id, i) => [id, i]));
	const sorted = [...actions].filter((a) => !group || a.group === group).sort((a, b) => (rank.get(a.id) ?? 1e6) - (rank.get(b.id) ?? 1e6));
	return {
		pinned: sorted.filter((a) => prefs.pinned.includes(a.id) && !prefs.hidden.includes(a.id)),
		rest: sorted.filter((a) => !prefs.pinned.includes(a.id) && !prefs.hidden.includes(a.id)),
		hidden: sorted.filter((a) => prefs.hidden.includes(a.id))
	};
}

const without = (ids: string[], id: string) => ids.filter((x) => x !== id);

/** Fija o suelta una acción. Una acción oculta no puede estar fijada. */
export function togglePin(p: McActionPrefs, id: string): McActionPrefs {
	return p.pinned.includes(id) ? { ...p, pinned: without(p.pinned, id) } : { ...p, pinned: [...p.pinned, id], hidden: without(p.hidden, id) };
}
export function toggleHidden(p: McActionPrefs, id: string): McActionPrefs {
	return p.hidden.includes(id) ? { ...p, hidden: without(p.hidden, id) } : { ...p, hidden: [...p.hidden, id], pinned: without(p.pinned, id) };
}
/** Sube o baja una acción un puesto entre las del mismo grupo (así «subir» siempre se nota en pantalla). */
export function move(p: McActionPrefs, actions: readonly McActionDef[], id: string, dir: -1 | 1): McActionPrefs {
	const group = actions.find((a) => a.id === id)?.group;
	const peers = p.order.filter((x) => actions.find((a) => a.id === x)?.group === group && !p.hidden.includes(x));
	const i = peers.indexOf(id);
	const j = i + dir;
	if (i < 0 || j < 0 || j >= peers.length) return p;
	const order = [...p.order];
	const a = order.indexOf(peers[i]);
	const b = order.indexOf(peers[j]);
	[order[a], order[b]] = [order[b], order[a]];
	return { ...p, order };
}

/* ---------- Ficha de un jugador ---------- */
export interface PlayerState {
	online: boolean;
	op: boolean;
	whitelisted: boolean;
	banned: boolean;
}
export function playerState(name: string, pl: McPlayers): PlayerState {
	return { online: pl.online.some((o) => o.name === name), op: pl.ops.includes(name), whitelisted: pl.whitelist.includes(name), banned: pl.banned.some((b) => b.name === name) };
}

/**
 * Las acciones del catálogo que tienen sentido para este jugador ahora: no se ofrece «quitar el veto» a quien no está vetado ni
 * «expulsar» a quien no está conectado. Mismo orden que el catálogo guardado; si el servidor está apagado siguen saliendo (con su
 * motivo), porque eso lo dice `available`.
 */
export function playerActions(actions: readonly McActionDef[], st: PlayerState): McActionDef[] {
	const fits: Record<string, boolean> = {
		op: !st.op,
		deop: st.op,
		kick: st.online,
		ban: !st.banned,
		pardon: st.banned,
		whitelist_add: !st.whitelisted,
		whitelist_remove: st.whitelisted,
		gamemode: st.online,
		tp: st.online,
		give: st.online
	};
	return actions.filter((a) => a.group === 'players' && a.params.some((p) => p.key === 'player') && fits[a.id]);
}
