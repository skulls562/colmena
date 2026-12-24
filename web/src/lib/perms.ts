import { t, type MessageKey } from './i18n/index';
import type { Role } from './types';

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

export const allow: Perm = { ok: true, reason: '' };
export const deny = (reason: string): Perm => ({ ok: false, reason });
