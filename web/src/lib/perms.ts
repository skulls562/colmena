import { t, type MessageKey } from './i18n/index';
import type { Access, Cap, Instance, Role, Share, Step } from './types';

export interface Perm {
	ok: boolean;
	/** Por qué no, en lenguaje llano; vacío si se puede. */
	reason: string;
}

const RANK: Record<Access, number> = { viewer: 0, operator: 1, editor: 2, owner: 3 };
export const ROLE_KEY: Record<Role, MessageKey> = { member: 'role.member', owner: 'role.owner' };

export function hasAccess(access: Access | undefined, min: Access): boolean {
	return access !== undefined && RANK[access] >= RANK[min];
}

/** ¿Alcanza el nivel? Si no, la razón dice qué falta (sirve de texto de ayuda de un botón apagado). */
export function need(access: Access | undefined, min: Access): Perm {
	if (hasAccess(access, min)) return allow;
	if (min === 'owner') return deny(t('perm.ownerOnly'));
	return deny(t(hasAccess(access, 'operator') ? 'perm.needModify' : 'perm.viewOnly'));
}

/* ---------- Áreas por servidor (docs/API.md, «Áreas por servidor») ---------- */
export const CAPS: readonly Cap[] = ['view', 'power', 'console', 'files', 'backups', 'players'];
type WithCaps = Pick<Instance, 'caps' | 'access'>;

/** Sin `caps` (todavía sin leer) no se esconde nada: quien manda es el servidor. */
export const hasCap = (inst: WithCaps | undefined, area: Cap): boolean => !inst?.caps || inst.caps.includes(area);

/** Nivel y área en ese servidor, en el orden en que los mira el servidor. */
export function canOn(inst: WithCaps | undefined, area: Cap, min: Access): Perm {
	const r = need(inst?.access, min);
	if (!r.ok) return r;
	return hasCap(inst, area) ? allow : deny(t('perm.noArea'));
}

/** Áreas que exige lanzar una tarea programada: la unión de las de sus pasos. */
export function stepsCaps(steps: readonly Step[]): Cap[] {
	const by: Record<Step['action'], readonly Cap[]> = { start: ['power'], stop: ['power'], restart: ['power'], backup: ['backups'], wait: [], command: ['console'], notify: CAPS };
	return CAPS.filter((c) => steps.some((s) => (by[s.action] ?? CAPS).includes(c)));
}

/** Lo que de verdad puede hacer con quien se comparte: quien solo mira no enciende, aunque tenga esa parte marcada. */
export const shareAreas = (s: Pick<Share, 'areas' | 'level'>): Cap[] => CAPS.filter((c) => s.areas.includes(c) && (c !== 'power' || s.level === 'operator'));

/** Marcar cualquier área marca «ver»; quitar «ver» las quita todas. */
export function toggleCap(list: readonly Cap[], area: Cap, on: boolean): Cap[] {
	if (!on && area === 'view') return [];
	return CAPS.filter((c) => (c === area ? on : list.includes(c) || (on && c === 'view')));
}

export const allow: Perm = { ok: true, reason: '' };
export const deny = (reason: string): Perm => ({ ok: false, reason });
