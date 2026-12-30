import { t, type MessageKey } from './i18n';
import type { AuditEntry } from './types';

export interface AuditFilter {
	query: string;
	user: string;
	action: string;
	failedOnly: boolean;
}
/** Nombre legible de un código; si es uno que esta versión no conoce, el propio código. */
const named = (key: string, code: string) => (t(key as MessageKey) === key ? code : t(key as MessageKey));
export function actionLabel(action: string): string {
	// Las tareas de archivos anotan además «<acción>.end» cuando fallan.
	if (action.endsWith('.end')) return t('act.ended', { what: actionLabel(action.slice(0, -4)) });
	return named(`act.${action}`, action);
}
export const groupLabel = (group: string) => named(`actg.${group}`, group);

const fold = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();

export function filterAudit(list: readonly AuditEntry[], f: AuditFilter): AuditEntry[] {
	const q = fold(f.query.trim());
	return list.filter((e) => {
		if (f.user && e.user !== f.user) return false;
		if (f.action && !e.action.startsWith(f.action)) return false;
		if (f.failedOnly && e.ok) return false;
		return !q || fold(`${e.user} ${e.action} ${actionLabel(e.action)} ${e.target} ${e.detail} ${e.ip}`).includes(q);
	});
}

/** Grupos de acciones («instance», «user»…), por el prefijo antes del punto. */
export const actionGroups = (list: readonly AuditEntry[]) => [...new Set(list.map((e) => e.action.split('.')[0]))].sort();
export const auditUsers = (list: readonly AuditEntry[]) => [...new Set(list.map((e) => e.user).filter(Boolean))].sort();
