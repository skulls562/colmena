import { describe, expect, it, vi } from 'vitest';
import { ApiError, createHttpBackend, setTotpSetupHandler } from '../src/lib/api';
import { fromApiListing, fromApiTemplate, fromApiUser } from '../src/lib/model';

const res = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
function harness(r: Response | (() => Response) = res(200, {})) {
	const f = vi.fn(async () => (typeof r === 'function' ? r() : r.clone()));
	const downloads: string[] = [];
	const api = createHttpBackend(f as unknown as typeof fetch, '', null, undefined, (u) => downloads.push(u));
	const calls = () => f.mock.calls.map((c) => c as unknown as [string, RequestInit]);
	return { api, f, calls, downloads };
}

describe('rutas nuevas del cliente', () => {
	it('el primer arranque manda solo usuario y contraseña', async () => {
		const h = harness(res(201, { id: 'u', username: 'admin', role: 'owner' }));
		await h.api.setup({ username: 'admin', password: 'x'.repeat(10) });
		expect(JSON.parse(h.calls()[0][1].body as string)).toEqual({ username: 'admin', password: 'xxxxxxxxxx' });
	});
	it('cabezas de jugadores: leer y cambiar el ajuste', async () => {
		const h = harness(res(200, { enabled: true }));
		await h.api.getHeads();
		await h.api.putHeads(false);
		expect(h.calls().map(([u, i]) => [i.method, u, i.body])).toEqual([
			['GET', '/api/settings/heads', undefined],
			['PUT', '/api/settings/heads', '{"enabled":false}']
		]);
	});
	it('el acceso en dos pasos: totp_required y luego el código', async () => {
		const h = harness(res(401, { error: { code: 'totp_required', message: 'escribe el código', field: 'code' } }));
		await expect(h.api.login({ username: 'ana', password: 'x' })).rejects.toMatchObject({ code: 'totp_required' });
		await h.api.login({ username: 'ana', password: 'x', code: '123456' }).catch(() => {});
		expect(JSON.parse(h.calls()[1][1].body as string).code).toBe('123456');
	});
	it('archivos: rutas, métodos y escape de la ruta', async () => {
		const h = harness(res(200, { path: '.', entries: null }));
		await h.api.listFiles('i1', 'mods/a b');
		await h.api.readFile('i1', 'config/a.txt');
		await h.api.writeFile('i1', { path: 'a.txt', content: 'x', sha256: 'h' });
		await h.api.trashFile('i1', 'mods/a.jar');
		await h.api.mkdir('i1', 'nueva');
		await h.api.moveFile('i1', { from: 'a', to: 'b' });
		await h.api.copyFile('i1', { from: 'a', to: 'b' });
		await h.api.compress('i1', { paths: ['a'], to: 'a.zip' });
		await h.api.extract('i1', { path: 'a.zip' });
		await h.api.fetchUrl('i1', { url: 'https://x.y/a.jar', to: 'mods/a.jar' });
		await h.api.listTrash('i1');
		await h.api.restoreTrash('i1', 't9');
		await h.api.emptyTrash('i1');
		await h.api.listTasks('i1');
		await h.api.cancelTask('i1', 't8');
		expect(h.calls().map(([u, i]) => `${i.method} ${u}`)).toEqual([
			'GET /api/instances/i1/files?path=mods%2Fa%20b',
			'GET /api/instances/i1/files/content?path=config%2Fa.txt',
			'PUT /api/instances/i1/files/content',
			'DELETE /api/instances/i1/files?path=mods%2Fa.jar',
			'POST /api/instances/i1/files/mkdir',
			'POST /api/instances/i1/files/move',
			'POST /api/instances/i1/files/copy',
			'POST /api/instances/i1/files/compress',
			'POST /api/instances/i1/files/extract',
			'POST /api/instances/i1/files/fetch',
			'GET /api/instances/i1/trash',
			'POST /api/instances/i1/trash/t9/restore',
			'DELETE /api/instances/i1/trash',
			'GET /api/instances/i1/tasks',
			'POST /api/instances/i1/tasks/t8/cancel'
		]);
		expect(JSON.parse(h.calls()[2][1].body as string)).toEqual({ path: 'a.txt', content: 'x', sha256: 'h' });
	});
	it('descargas y subidas apuntan a la ruta del servidor', async () => {
		const h = harness();
		h.api.download({ kind: 'file', id: 'i1', path: 'mods/a b.jar' });
		h.api.download({ kind: 'backup', id: 'i1', backup: 'b4' });
		expect(h.downloads).toEqual(['/api/instances/i1/files/download?path=mods%2Fa%20b.jar', '/api/instances/i1/backups/b4/download']);
		let url = '';
		const api = createHttpBackend(vi.fn() as unknown as typeof fetch, '', null, (u) => ((url = u), { promise: Promise.resolve([]), abort() {} }));
		api.upload('i1', 'mods', [], true, () => {});
		expect(url).toBe('/api/instances/i1/files/upload?path=mods&overwrite=true');
	});
	it('copias y programador', async () => {
		const h = harness(res(200, {}));
		await h.api.listBackups('i1');
		await h.api.createBackup('i1', { name: 'x' });
		await h.api.getBackupSettings('i1');
		await h.api.putBackupSettings('i1', { keep: 5 });
		await h.api.patchBackup('i1', 'b1', { pinned: true });
		await h.api.deleteBackup('i1', 'b1');
		await h.api.verifyBackup('i1', 'b1');
		await h.api.restoreBackup('i1', 'b1', { start_after: true });
		await h.api.listSchedules('i1');
		await h.api.createSchedule('i1', { name: 'n', trigger: { type: 'cron', cron: '0 4 * * *' }, steps: [{ action: 'backup' }] });
		await h.api.patchSchedule('i1', 's1', { enabled: false });
		await h.api.runSchedule('i1', 's1');
		await h.api.listRuns('i1', 's1');
		await h.api.deleteSchedule('i1', 's1');
		expect(h.calls().map(([u, i]) => `${i.method} ${u}`)).toEqual([
			'GET /api/instances/i1/backups',
			'POST /api/instances/i1/backups',
			'GET /api/instances/i1/backups/settings',
			'PUT /api/instances/i1/backups/settings',
			'PATCH /api/instances/i1/backups/b1',
			'DELETE /api/instances/i1/backups/b1',
			'POST /api/instances/i1/backups/b1/verify',
			'POST /api/instances/i1/backups/b1/restore',
			'GET /api/instances/i1/schedules',
			'POST /api/instances/i1/schedules',
			'PATCH /api/instances/i1/schedules/s1',
			'POST /api/instances/i1/schedules/s1/run',
			'GET /api/instances/i1/schedules/s1/runs',
			'DELETE /api/instances/i1/schedules/s1'
		]);
		expect(JSON.parse(h.calls()[7][1].body as string)).toEqual({ start_after: true });
	});
	it('cuenta y administración', async () => {
		const h = harness(res(200, { secret: 'S', otpauth_url: 'otpauth://x', recovery_codes: ['a-b'] }));
		expect(await h.api.totpStart('pw')).toEqual({ secret: 'S', otpauth_url: 'otpauth://x' });
		expect(await h.api.totpConfirm('123456')).toEqual(['a-b']);
		expect(await h.api.totpRecovery({ password: 'p', code: 'c' })).toEqual(['a-b']);
		await h.api.totpDisable({ password: 'p', code: 'c' });
		await h.api.changePassword({ password: 'a', new_password: 'b' });
		await h.api.putPush({ endpoint: 'https://fcm.googleapis.com/x', keys: { p256dh: 'p', auth: 'a' }, lang: 'es' });
		await h.api.testPush('https://fcm.googleapis.com/x');
		await h.api.deletePush('https://fcm.googleapis.com/x');
		await h.api.audit(250);
		await h.api.getSecurity();
		await h.api.putSecurity({ totp_required_roles: ['owner'] });
		await h.api.getUpdates();
		await h.api.putUpdates(false);
		await h.api.getUpdates('now');
		await h.api.applyUpdate({ admin_password: 'p' });
		await h.api.createWebhook({ name: 'D', url: 'https://discord.com/x' });
		await h.api.deleteWebhook('w1');
		await h.api.audit(100, 'a1');
		await h.api.listShares('a1');
		await h.api.putShare('a1', { username: 'leo', areas: ['view'], level: 'viewer' });
		await h.api.deleteShare('a1', 'u1');
		await h.api.leaveShare('a1');
		await h.api.sharesReviewed();
		expect(h.calls().map(([u, i]) => `${i.method} ${u}`)).toEqual([
			'POST /api/me/totp',
			'POST /api/me/totp/confirm',
			'POST /api/me/totp/recovery-codes',
			'POST /api/me/totp/disable',
			'POST /api/me/password',
			'PUT /api/me/push',
			'POST /api/me/push/test',
			'DELETE /api/me/push',
			'GET /api/audit?limit=250',
			'GET /api/settings/security',
			'PUT /api/settings/security',
			'GET /api/settings/updates',
			'PUT /api/settings/updates',
			'GET /api/settings/updates?ask=now',
			'POST /api/settings/updates/apply',
			'POST /api/webhooks',
			'DELETE /api/webhooks/w1',
			'GET /api/instances/a1/audit?limit=100',
			'GET /api/instances/a1/shares',
			'PUT /api/instances/a1/shares',
			'DELETE /api/instances/a1/shares/u1',
			'DELETE /api/instances/a1/shares/me',
			'POST /api/me/shares/reviewed'
		]);
	});
	it('un 403 totp_setup_required avisa al manejador', async () => {
		const handler = vi.fn();
		setTotpSetupHandler(handler);
		const h = harness(res(403, { error: { code: 'totp_setup_required', message: 'activa la verificación' } }));
		await h.api.listInstances().catch(() => {});
		expect(handler).toHaveBeenCalledTimes(1);
		setTotpSetupHandler(null);
	});
	it('los nulos de Go (listas vacías) no rompen los modelos', () => {
		expect(fromApiListing({ path: 'mods', entries: null }).entries).toEqual([]);
		expect(fromApiUser({ id: 'u', username: 'a', role: 'owner', totp: { enabled: true, required: false, recovery_codes_left: 7 } }).totp).toEqual({ enabled: true, required: false, recovery_codes_left: 7 });
		const t = fromApiTemplate({ id: 'x', commands: null, events: null });
		expect([t.commands, t.events, t.saves_before_backup]).toEqual([[], [], false]);
	});
});

describe('copias en la nube', () => {
	it('rutas, métodos y la prueba de identidad en el cuerpo', async () => {
		const h = harness();
		const proof = { admin_password: 'x' };
		await h.api.cloudStatus();
		await h.api.createCloudKey(proof);
		await h.api.showCloudKey(proof);
		await h.api.importCloudKey('AAAAA', proof);
		await h.api.disconnectDrive();
		await h.api.listAllCloud();
		await h.api.recoverCloud('s1', 'c1', 'Nuevo');
		await h.api.listCloud('i1');
		await h.api.uploadBackup('i1', 'b1');
		await h.api.fetchCloud('i1', 'c1');
		await h.api.cloudConnect('dropbox', proof);
		await h.api.cloudConnectFinish('dropbox', 'abc');
		await h.api.cloudConnectPoll('onedrive');
		await h.api.getCloudApp('dropbox');
		await h.api.putCloudApp('dropbox', 'key', proof);
		await h.api.deleteCloudApp('onedrive', proof);
		expect(h.calls().map(([u, i]) => `${i.method} ${u}`)).toEqual([
			'GET /api/cloud',
			'POST /api/cloud/key',
			'POST /api/cloud/key/show',
			'PUT /api/cloud/key',
			'DELETE /api/cloud/drive',
			'GET /api/cloud/backups',
			'POST /api/cloud/backups/s1/c1/recover',
			'GET /api/instances/i1/cloud',
			'POST /api/instances/i1/backups/b1/upload',
			'POST /api/instances/i1/cloud/c1/fetch',
			'POST /api/cloud/connect/dropbox',
			'POST /api/cloud/connect/dropbox/finish',
			'POST /api/cloud/connect/onedrive/poll',
			'GET /api/settings/cloud/dropbox',
			'PUT /api/settings/cloud/dropbox',
			'DELETE /api/settings/cloud/onedrive'
		]);
		expect(JSON.parse(h.calls()[3][1].body as string)).toEqual({ key: 'AAAAA', admin_password: 'x' });
	});
});

describe('sincronización entre equipos', () => {
	it('rutas, métodos y lo que se confirma', async () => {
		const h = harness();
		await h.api.listSync();
		await h.api.getSync('i1');
		await h.api.enableSync('i1');
		await h.api.disableSync('i1');
		await h.api.startSync('i1', 'takeover');
		await h.api.syncDevice();
		await h.api.saveSyncDevice({ name: 'PC', limit_kb: 0 });
		await h.api.listCloudServers();
		await h.api.useCloudServer('s1');
		await h.api.deleteCloudServer('s1');
		expect(h.calls().map(([u, i]) => `${i.method} ${u}`)).toEqual([
			'GET /api/sync',
			'GET /api/instances/i1/sync',
			'PUT /api/instances/i1/sync',
			'DELETE /api/instances/i1/sync',
			'POST /api/instances/i1/sync/start',
			'GET /api/cloud/device',
			'PUT /api/cloud/device',
			'GET /api/cloud/servers',
			'POST /api/cloud/servers/s1/use',
			'DELETE /api/cloud/servers/s1'
		]);
		expect(JSON.parse(h.calls()[4][1].body as string)).toEqual({ force: 'takeover' });
	});
});
