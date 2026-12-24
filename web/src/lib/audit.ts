import type { AuditEntry } from './types';

export interface AuditFilter {
	query: string;
	user: string;
	action: string;
	failedOnly: boolean;
}
const fold = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();

export function filterAudit(list: readonly AuditEntry[], f: AuditFilter): AuditEntry[] {
	const q = fold(f.query.trim());
	return list.filter((e) => {
		if (f.user && e.user !== f.user) return false;
		if (f.action && !e.action.startsWith(f.action)) return false;
		if (f.failedOnly && e.ok) return false;
		return !q || fold(`${e.user} ${e.action} ${e.target} ${e.detail} ${e.ip}`).includes(q);
	});
}

/** Grupos de acciones («instance», «user»…), por el prefijo antes del punto. */
export const actionGroups = (list: readonly AuditEntry[]) => [...new Set(list.map((e) => e.action.split('.')[0]))].sort();
export const auditUsers = (list: readonly AuditEntry[]) => [...new Set(list.map((e) => e.user).filter(Boolean))].sort();
