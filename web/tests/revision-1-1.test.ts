import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { formatDateTime } from '../src/lib/format';
import { setLocale, tApiError, tBackupName } from '../src/lib/i18n';
import { MOCK_PASSWORD } from '../src/lib/mockExtra';
import { fromApiBackup, fromApiInstance, fromApiSecurity, fromApiUser } from '../src/lib/model';
import { shareAreas } from '../src/lib/perms';
import { nextRuns, sameClock } from '../src/lib/weekGrid';

afterEach(() => setLocale('es'));

describe('horas de las tareas con el equipo de Colmena en otra zona', () => {
	// Lo visto en Ubuntu: equipo en UTC, quien mira en Bogotá y la instancia sin zona propia.
	const NOW = Date.UTC(2026, 11, 30, 20, 0);
	it('lo anunciado es lo que ejecuta el servidor', () => {
		const inst = fromApiInstance({ id: 'a', timezone: '', zone: 'UTC' });
		expect(inst).toMatchObject({ timezone: '', zone: 'UTC' });
		const [next] = nextRuns('0 4 * * *', inst.zone, NOW, 1);
		expect(new Date(next).toISOString()).toBe('2026-12-31T04:00:00.000Z');
		expect(formatDateTime(next, inst.zone)).toContain('31 dic, 04:00');
		expect(formatDateTime(next, 'America/Bogota')).toContain('30 dic, 23:00');
		expect(sameClock('UTC', 'America/Bogota', NOW)).toBe(false);
		expect(sameClock('Etc/GMT+5', 'America/Bogota', NOW)).toBe(true);
	});
	it('un servidor sin `zone` usa la suya', () => {
		expect(fromApiInstance({ id: 'a', timezone: 'America/Bogota' }).zone).toBe('America/Bogota');
	});
	it('las próximas cuentan el cambio de hora que haya por medio', () => {
		// En Madrid, el 28 de marzo de 2027 se pasa de UTC+1 a UTC+2.
		const runs = nextRuns('0 4 * * *', 'Europe/Madrid', Date.UTC(2027, 2, 26, 12), 3).map((at) => new Date(at).toISOString());
		expect(runs).toEqual(['2027-03-27T03:00:00.000Z', '2027-03-28T02:00:00.000Z', '2027-03-29T02:00:00.000Z']);
	});
});

describe('compartir y copias', () => {
	it('quien solo mira no enciende, aunque tenga la parte marcada', () => {
		const areas = ['view', 'power', 'console', 'players'] as const;
		expect(shareAreas({ areas: [...areas], level: 'viewer' })).toEqual(['view', 'console', 'players']);
		expect(shareAreas({ areas: [...areas], level: 'operator' })).toEqual(areas);
	});
	it('los nombres que pone Colmena se traducen; los de una persona no', () => {
		const pre = fromApiBackup({ id: 'b', name: 'Antes de restaurar', reason: 'pre_restore' });
		expect(tBackupName(pre)).toBe('Antes de restaurar');
		setLocale('en');
		expect(tBackupName(pre)).toBe('Before restoring');
		expect(tBackupName({ name: 'Antes de: Paper 1.21', reason: 'pre_update' })).toBe('Before: Paper 1.21');
		expect(tBackupName({ name: 'Antes de restaurar', reason: 'manual' })).toBe('Antes de restaurar');
		expect(fromApiBackup({ id: 'b', reason: 'pre_sync' }).reason).toBe('pre_sync');
	});
});

describe('crear cuentas desde fuera del equipo', () => {
	const store = new Map<string, string>();
	let api: ReturnType<typeof createHttpBackend>;
	beforeEach(async () => {
		store.clear();
		store.set('colmena.mock.admin', 'admin').set('colmena.mock.session', 'admin');
		vi.stubGlobal('localStorage', { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) });
		vi.resetModules();
		api = createHttpBackend((await import('../src/lib/mock')).mockFetch as unknown as typeof fetch);
	});
	afterEach(() => vi.unstubAllGlobals());

	it('viene cerrado, y abrirlo pide la contraseña', async () => {
		const now = await api.getSecurity();
		expect(now.signup_open).toBe(false);
		const body = { totp_required_roles: now.totp_required_roles, signup_open: true };
		await expect(api.putSecurity(body)).rejects.toMatchObject({ field: 'admin_password' });
		expect((await api.putSecurity(body, { admin_password: MOCK_PASSWORD })).signup_open).toBe(true);
		expect((await api.putSecurity({ ...body, signup_open: false })).signup_open).toBe(false);
	});
	it('sin decirlo el servidor, se da por cerrado', () => {
		expect(fromApiSecurity({}).signup_open).toBe(false);
	});
	it('el rechazo tiene traducción', () => {
		setLocale('en');
		expect(tApiError({ message: 'x', message_code: 'api.signup_closed' })).toContain('Accounts are created on the computer');
	});
	it('la dueña ve qué cuentas ganaron poder crear servidores', () => {
		expect(fromApiUser({ review_accounts: ['leo'] }).review_accounts).toEqual(['leo']);
		expect(fromApiUser({}).review_accounts).toEqual([]);
	});
});
