import { t, type MessageKey } from './i18n/index';
import type { Cap, Instance, Permissions, Role, Step } from './types';

export interface Perm {
	ok: boolean;
	/** Por qué no, en lenguaje llano; vacío si se puede. */
	reason: string;
}

const RANK: Record<Role, number> = { viewer: 0, operator: 1, admin: 2 };
export const ROLE_KEY: Record<Role, MessageKey> = { viewer: 'role.viewer', operator: 'role.operator', admin: 'role.admin' };

export function hasRole(role: Role | undefined, need: Role): boolean {
	return role !== undefined && RANK[role] >= RANK[need];
}

/** ¿Alcanza el rol? Si no, la razón dice qué rol hace falta (sirve de texto de ayuda de un botón apagado). */
export function need(role: Role | undefined, min: Role): Perm {
	return hasRole(role, min) ? { ok: true, reason: '' } : { ok: false, reason: t('perm.need', { role: t(ROLE_KEY[min]) }) };
}

/** Instalar contenido y cambiar archivos: a un lector le falta el rol; a un operador, el permiso. */
export function needModify(role: Role | undefined, canModify: boolean): Perm {
	const operator = need(role, 'operator');
	if (!operator.ok) return operator;
	return canModify ? allow : deny(t('perm.needModify'));
}

/* ---------- Áreas por servidor (docs/API.md, «Áreas por servidor») ---------- */
export const CAPS: readonly Cap[] = ['view', 'power', 'console', 'files', 'backups', 'players'];
type WithCaps = Pick<Instance, 'caps'>;

/** Sin `caps` (todavía sin leer) no se esconde nada: quien manda es el servidor. */
export const hasCap = (inst: WithCaps | undefined, area: Cap): boolean => !inst?.caps || inst.caps.includes(area);

/** Rol y área en ese servidor, en el orden en que los mira el servidor. */
export function canOn(inst: WithCaps | undefined, area: Cap, min: Role, role: Role | undefined): Perm {
	const r = need(role, min);
	if (!r.ok) return r;
	return hasCap(inst, area) ? allow : deny(t('perm.noArea'));
}

/** Áreas que exige lanzar una tarea programada: la unión de las de sus pasos. */
export function stepsCaps(steps: readonly Step[]): Cap[] {
	const by: Record<Step['action'], readonly Cap[]> = { start: ['power'], stop: ['power'], restart: ['power'], backup: ['backups'], wait: [], command: ['console'], notify: CAPS };
	return CAPS.filter((c) => steps.some((s) => (by[s.action] ?? CAPS).includes(c)));
}

/** Marcar cualquier área marca «ver»; quitar «ver» las quita todas. */
export function toggleCap(list: readonly Cap[], area: Cap, on: boolean): Cap[] {
	if (!on && area === 'view') return [];
	return CAPS.filter((c) => (c === area ? on : list.includes(c) || (on && c === 'view')));
}

export interface AreaChoice {
	all: boolean;
	/** Áreas de «Todos los servidores». */
	every: Cap[];
	/** Con «Elegir»: una fila por servidor. */
	rows: Record<string, Cap[]>;
	/** Con «Elegir»: lo que valdrá para un servidor sin fila (se conserva lo que ya tenía la cuenta). */
	rest: Cap[];
}

export function areaChoice(p: Permissions | undefined, ids: readonly string[]): AreaChoice {
	const def = p ? p.default : [...CAPS];
	const own = p?.servers ?? {};
	const all = !Object.keys(own).length;
	return { all, every: [...def], rows: Object.fromEntries(ids.map((id) => [id, [...(own[id] ?? def)]])), rest: all ? [] : [...def] };
}

export const areaPermissions = (c: AreaChoice): Permissions => (c.all ? { default: c.every, servers: {} } : { default: c.rest, servers: c.rows });

export const allow: Perm = { ok: true, reason: '' };
export const deny = (reason: string): Perm => ({ ok: false, reason });
