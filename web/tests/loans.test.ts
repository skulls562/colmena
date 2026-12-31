import { afterEach, describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { setLocale, t, tSavedError } from '../src/lib/i18n';
import en from '../src/lib/i18n/en.loan';
import es from '../src/lib/i18n/es.loan';
import { approvals, canDownload, canRecover, ifRejected, loanStop } from '../src/lib/loans';
import type { LoanItem, LoanStatus } from '../src/lib/types';

afterEach(() => setLocale('es'));
const st = (o: Partial<LoanStatus> = {}): LoanStatus => ({ role: '', state: '', review: [], blocked: false, ...o });
const item = (path: string, o: Partial<LoanItem> = {}): LoanItem => ({ path, kind: 'program', change: 'new', size: 1, sha256: `h-${path}`, ...o });

describe('prestar un servidor', () => {
	it('dice por qué no se enciende, también a quien no ve la lista', () => {
		expect(loanStop(undefined)).toBeNull();
		expect(loanStop(st({ role: 'borrowed', state: 'here' }))).toBeNull();
		expect(loanStop(st({ role: 'lent', state: 'out', blocked: true }))).toBe('lent');
		expect(loanStop(st({ role: 'borrowed', state: 'sent', blocked: true }))).toBe('sent');
		expect(loanStop(st({ role: 'lent', state: 'placing', blocked: true }))).toBe('half');
		expect(loanStop(st({ role: 'borrowed', state: 'here', blocked: true }))).toBe('review');
		expect(loanStop(st({ blocked: true }))).toBe('review');
	});
	it('solo se descarga o recupera lo que se soltó', () => {
		expect([st({ state: 'out' }), st({ state: 'sent' }), st({ state: 'here' }), st({ state: 'placing' })].map(canDownload)).toEqual([true, true, false, false]);
		expect([st({ state: 'out' }), st({ state: 'sent' }), st({ state: 'here' }), st({ state: 'placing' })].map(canRecover)).toEqual([true, true, false, true]);
	});
	it('aprueba por ruta y huella, y solo lo marcado', () => {
		const items = [item('plugins/a.jar'), item('plugins/b.jar')];
		expect(approvals(items, new Set(['plugins/b.jar', 'no-esta.jar']))).toEqual([{ path: 'plugins/b.jar', sha256: 'h-plugins/b.jar' }]);
		expect(approvals(items, new Set())).toEqual([]);
		expect(ifRejected(item('a'))).toBe('loan.rejectNew');
		expect(ifRejected(item('a', { change: 'removed' }))).toBe('loan.rejectKeep');
	});
	it('usa las rutas de docs/API.md', async () => {
		const f = vi.fn(async (_u: string, _i?: RequestInit) => new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } }));
		const downloads: string[] = [];
		const api = createHttpBackend(f as unknown as typeof fetch, '', null, undefined, (u) => downloads.push(u));
		await api.listLoans();
		await api.lendServer('i1', 'f1');
		await api.returnServer('i1');
		await api.recoverServer('i1');
		await api.reviewLoan('i1', []);
		await api.addFriend({ name: 'Luis', code: 'c' });
		await api.removeFriend('f1');
		await api.putLoansSetting(true);
		api.download({ kind: 'loan', id: 'i1' });
		expect(f.mock.calls.map(([u, i]) => `${i?.method} ${u} ${i?.body ?? ''}`.trim())).toEqual([
			'GET /api/loans',
			'POST /api/instances/i1/loan {"friend":"f1"}',
			'POST /api/instances/i1/loan/return',
			'POST /api/instances/i1/loan/recover',
			'POST /api/instances/i1/loan/review {"approve":[]}',
			'POST /api/friends {"name":"Luis","code":"c"}',
			'DELETE /api/friends/f1',
			'PUT /api/settings/loans {"on":true}'
		]);
		expect(downloads).toEqual(['/api/instances/i1/loan/file']);
	});
	it('tiene los mismos textos en los dos idiomas, con los mismos huecos', () => {
		const holes = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
		expect(Object.keys(en).sort()).toEqual(Object.keys(es).sort());
		for (const [k, v] of Object.entries(es)) expect(holes(en[k as keyof typeof en]), k).toEqual(holes(v));
	});
	it('traduce por qué falló', () => {
		setLocale('en');
		expect(tSavedError({ error: 'este servidor está prestado', error_code: 'loan.lent' })).toBe('This server is lent out; take it back to start it here');
		expect(t('loan.apply', { n: 1 })).toBe('Use the ticked one and discard the rest');
	});
});
