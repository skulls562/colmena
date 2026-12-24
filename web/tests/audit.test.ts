import { describe, expect, it } from 'vitest';
import { actionGroups, auditUsers, filterAudit } from '../src/lib/audit';
import { hasRole, need } from '../src/lib/perms';
import type { AuditEntry } from '../src/lib/types';

const e = (id: number, user: string, action: string, o: Partial<AuditEntry> = {}): AuditEntry => ({ id, ts: id, user, ip: '127.0.0.1', action, target: '', detail: '', ok: true, ...o });
const list = [e(3, 'admin', 'instance.start', { target: 'k3f9' }), e(2, 'ana', 'files.write', { detail: 'server.properties' }), e(1, '(colmena)', 'backup.end', { ok: false, detail: 'no hay espacio' })];

describe('auditoría', () => {
	const none = { query: '', user: '', action: '', failedOnly: false };
	it('filtra por usuario, tipo, fallos y texto sin importar acentos', () => {
		expect(filterAudit(list, none)).toHaveLength(3);
		expect(filterAudit(list, { ...none, user: 'ana' }).map((x) => x.id)).toEqual([2]);
		expect(filterAudit(list, { ...none, action: 'instance' }).map((x) => x.id)).toEqual([3]);
		expect(filterAudit(list, { ...none, failedOnly: true }).map((x) => x.id)).toEqual([1]);
		expect(filterAudit(list, { ...none, query: 'SERVER.properties' }).map((x) => x.id)).toEqual([2]);
		expect(filterAudit(list, { ...none, query: 'espácio' }).map((x) => x.id)).toEqual([1]);
	});
	it('lista usuarios y grupos de acción', () => {
		expect(auditUsers(list)).toEqual(['(colmena)', 'admin', 'ana']);
		expect(actionGroups(list)).toEqual(['backup', 'files', 'instance']);
	});
});

describe('permisos', () => {
	it('el rol manda y la razón nombra el rol necesario', () => {
		expect(hasRole('admin', 'operator')).toBe(true);
		expect(hasRole('viewer', 'operator')).toBe(false);
		expect(hasRole(undefined, 'viewer')).toBe(false);
		expect(need('operator', 'admin')).toEqual({ ok: false, reason: 'Hace falta el rol Administrador o superior.' });
		expect(need('admin', 'admin').ok).toBe(true);
	});
});
