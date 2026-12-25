import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError, createHttpBackend } from '../src/lib/api';
import { Cooldown } from '../src/lib/cooldown.svelte';
import { DEFAULT_RATE_WAIT_S, isPlanChanged, isProofNeeded, isRateLimited, rateWait } from '../src/lib/errors';
import { mayHoldSecrets } from '../src/lib/files';
import { buildModpackBody, emptyDraft } from '../src/lib/minecraft/create';
import { setLocale, t } from '../src/lib/i18n';
import { MOCK_PASSWORD, resetProofLimiter } from '../src/lib/mockExtra';

const res = (status: number, body?: unknown, headers: Record<string, string> = {}) =>
	new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json', ...headers } });
function harness(r: Response = res(200, {})) {
	const f = vi.fn(async () => r.clone());
	const api = createHttpBackend(f as unknown as typeof fetch, '', null);
	const call = (n = -1) => {
		const [url, init] = f.mock.calls.at(n) as unknown as [string, RequestInit];
		return { url, method: init.method, body: init.body ? JSON.parse(init.body as string) : undefined };
	};
	return { api, call };
}

describe('sello del plan: cliente', () => {
	it('la vista previa de contenido pide dry_run y trae el sello, las subidas y las dependencias', async () => {
		const h = harness(res(200, { dry_run: true, installed: [], updates: [{ id: 'a', source: 'modrinth', name: 'A', from: '1', to: '2', channel: 'release' }], skipped: [{ name: 'B', reason: 'beta' }], adds: ['lib'], confirm: 'abc123' }));
		const plan = await h.api.mcContentUpdatePreview('i1', ['a']);
		expect(h.call()).toEqual({ url: '/api/instances/i1/content/update', method: 'POST', body: { ids: ['a'], dry_run: true } });
		expect(plan).toMatchObject({ confirm: 'abc123', adds: ['lib'], skipped: [{ name: 'B', reason: 'beta' }] });
		expect(plan.updates).toHaveLength(1);
		await h.api.mcContentUpdatePreview('i1', []);
		expect(h.call()).toEqual({ url: '/api/instances/i1/content/update-all', method: 'POST', body: { dry_run: true } });
	});
	it('tolera una respuesta sin sello ni listas', async () => {
		expect(await harness(res(200, {})).api.mcContentUpdatePreview('i1', [])).toEqual({ updates: [], skipped: [], adds: [], confirm: '' });
	});
	it('al aplicar manda el sello; sin sello, nada (el servidor no comprueba)', async () => {
		const h = harness(res(200, { installed: [{ id: 'a' }] }));
		await h.api.mcContentUpdate('i1', ['a'], 'abc123');
		expect(h.call().body).toEqual({ ids: ['a'], confirm: 'abc123' });
		await h.api.mcContentUpdate('i1', []);
		expect(h.call()).toEqual({ url: '/api/instances/i1/content/update-all', method: 'POST', body: {} });
		await h.api.mcContentUpdate('i1', [], 'zz');
		expect(h.call().body).toEqual({ confirm: 'zz' });
	});
	it('las actualizaciones de contenido y modpack llevan el sello en el cuerpo', async () => {
		const h = harness(res(202, { update: {}, task: { id: 't' } }));
		await h.api.mcUpdateStart('i1', { kind: 'content', confirm: 'sello', accept: ['x'] });
		expect(h.call().body).toEqual({ kind: 'content', confirm: 'sello', accept: ['x'], dry_run: false });
	});
	it('el modpack manda el sello de la vista previa al instalar', () => {
		const d = { ...emptyDraft(), kind: 'modpack' as const, name: 'Pack', modpack: 'p1' };
		expect(buildModpackBody(d, 'tok').confirm).toBeUndefined();
		expect(buildModpackBody(d, 'tok', 'sello9')).toMatchObject({ token: 'tok', confirm: 'sello9' });
	});
	it('reconoce el 409 plan_changed y nada más', () => {
		expect(isPlanChanged(new ApiError(409, 'x', 'plan_changed', 'confirm'))).toBe(true);
		expect(isPlanChanged(new ApiError(409, 'x', 'conflict'))).toBe(false);
		expect(isPlanChanged(new ApiError(400, 'x', 'plan_changed'))).toBe(false);
		expect(isPlanChanged(new Error('x'))).toBe(false);
	});
	it('el texto del plan cambiado existe en español e inglés', () => {
		expect(t('seal.changed')).toBe('El plan cambió desde la vista previa: revísalo de nuevo.');
		setLocale('en');
		expect(t('seal.changed')).toBe('The plan changed since the preview: review it again.');
		setLocale('es');
	});
});

describe('429 de las tiendas', () => {
	it('lee Retry-After y lo usa; sin él, una espera prudente', async () => {
		const h = harness(res(429, { error: { code: 'too_many_requests', message: 'demasiadas búsquedas' } }, { 'Retry-After': '17' }));
		const e = await h.api.mcContentSearch({ source: 'modrinth', q: 'a', kind: 'plugin' }).catch((x) => x);
		expect(isRateLimited(e)).toBe(true);
		expect(rateWait(e)).toBe(17);
		const sin = await harness(res(429, { error: { code: 'too_many_requests', message: 'x' } })).api.mcModpacks('a').catch((x) => x);
		expect(rateWait(sin)).toBe(DEFAULT_RATE_WAIT_S);
		expect(isRateLimited(new ApiError(409, 'x'))).toBe(false);
	});
	it('el mensaje dice los segundos y respeta el singular, en los dos idiomas', () => {
		expect(t('rate.wait', { n: 12 })).toBe('Demasiadas búsquedas seguidas: espera 12 segundos.');
		expect(t('rate.wait', { n: 1 })).toBe('Demasiadas búsquedas seguidas: espera 1 segundo.');
		setLocale('en');
		expect(t('rate.wait', { n: 12 })).toBe('Too many searches in a row: wait 12 seconds.');
		expect(t('rate.action', { n: 1 })).toContain('wait 1 second');
		setLocale('es');
	});
});

describe('cuenta atrás tras un 429', () => {
	beforeEach(() => vi.useFakeTimers());
	afterEach(() => vi.useRealTimers());
	it('cuenta los segundos y al llegar a cero avisa una sola vez', () => {
		const done = vi.fn();
		const c = new Cooldown(done);
		c.start(3);
		expect([c.left, c.total]).toEqual([3, 3]);
		vi.advanceTimersByTime(2000);
		expect(c.left).toBe(1);
		expect(done).not.toHaveBeenCalled();
		vi.advanceTimersByTime(1000);
		expect([c.left, c.total]).toEqual([0, 0]);
		expect(done).toHaveBeenCalledTimes(1);
		vi.advanceTimersByTime(5000);
		expect(done).toHaveBeenCalledTimes(1);
	});
	it('stop() la cancela sin avisar; start() otra vez la reinicia', () => {
		const done = vi.fn();
		const c = new Cooldown(done);
		c.start(5);
		c.stop();
		vi.advanceTimersByTime(10_000);
		expect(done).not.toHaveBeenCalled();
		c.start(2);
		c.start(4);
		vi.advanceTimersByTime(3000);
		expect(done).not.toHaveBeenCalled();
		vi.advanceTimersByTime(1000);
		expect(done).toHaveBeenCalledTimes(1);
	});
	it('una espera de 0 o negativa dura al menos un segundo', () => {
		const c = new Cooldown(() => {});
		c.start(0);
		expect(c.left).toBe(1);
		c.stop();
	});
});

describe('prueba de identidad: roles y borrado', () => {
	it('reconoce cuándo el servidor pide la contraseña', () => {
		expect(isProofNeeded(new ApiError(400, 'x', 'invalid_request', 'admin_password'))).toBe(true);
		expect(isProofNeeded(new ApiError(428, 'se requiere confirmación'))).toBe(true);
		expect(isProofNeeded(new ApiError(400, 'x', 'invalid_request', 'admin_code'))).toBe(false);
		expect(isProofNeeded(new ApiError(400, 'x', 'invalid_request', 'password'))).toBe(false);
		expect(isProofNeeded(new ApiError(429, 'x'))).toBe(false);
	});
	it('borrar un usuario manda la prueba en el cuerpo; sin prueba, sin cuerpo', async () => {
		const h = harness(res(204));
		await h.api.deleteUser('u1', { admin_password: 'pw', admin_code: '123456' });
		expect(h.call()).toEqual({ url: '/api/users/u1', method: 'DELETE', body: { admin_password: 'pw', admin_code: '123456' } });
		await h.api.deleteUser('u1');
		expect(h.call().body).toBeUndefined();
	});
	it('la lista de roles con verificación obligatoria lleva la prueba junto a la lista', async () => {
		const h = harness(res(200, { totp_required_roles: [] }));
		await h.api.putSecurity({ totp_required_roles: [] });
		expect(h.call().body).toEqual({ totp_required_roles: [] });
		await h.api.putSecurity({ totp_required_roles: ['admin'] }, { admin_password: 'pw' });
		expect(h.call().body).toEqual({ totp_required_roles: ['admin'], admin_password: 'pw' });
	});
});

describe('archivos con claves para quien solo mira', () => {
	const f = (path: string, type: 'file' | 'dir' = 'file') => ({ path, name: path.split('/').pop()!, type });
	it('marca la configuración de plugins, config/, server.properties y .env', () => {
		expect(mayHoldSecrets(f('plugins/Essentials/config.yml'))).toBe(true);
		expect(mayHoldSecrets(f('plugins/LuckPerms/config.json'))).toBe(true);
		expect(mayHoldSecrets(f('config/paper.yml'))).toBe(true);
		expect(mayHoldSecrets(f('server.properties'))).toBe(true);
		expect(mayHoldSecrets(f('.env'))).toBe(true);
	});
	it('deja en paz lo demás', () => {
		expect(mayHoldSecrets(f('plugins'))).toBe(false);
		expect(mayHoldSecrets(f('plugins/Essentials', 'dir'))).toBe(false);
		expect(mayHoldSecrets(f('plugins/EssentialsX.jar'))).toBe(false);
		expect(mayHoldSecrets(f('logs/latest.log'))).toBe(false);
		expect(mayHoldSecrets(f('readme.yml'))).toBe(false);
	});
});

/** La maqueta a través del mismo cliente: valida igual que el servidor. */
describe('maqueta: sello, 429, roles y archivos', () => {
	const store = new Map<string, string>();
	let mock: typeof import('../src/lib/mock');
	let api: ReturnType<typeof createHttpBackend>;
	const as = (name: string) => store.set('colmena.mock.session', name);

	beforeEach(async () => {
		store.clear();
		store.set('colmena.mock.admin', 'admin');
		store.set('colmena.mock.session', 'admin');
		vi.stubGlobal('localStorage', { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) });
		vi.stubGlobal('location', { search: '' });
		vi.resetModules();
		mock = await import('../src/lib/mock');
		(await import('../src/lib/mockExtra')).resetProofLimiter();
		api = createHttpBackend(mock.mockFetch as unknown as typeof fetch);
	});
	afterEach(() => vi.unstubAllGlobals());

	/** Una instancia de Minecraft con algo por actualizar. */
	async function withUpdates() {
		for (const i of await api.listInstances()) {
			const list = await api.mcContentList(i.id).catch(() => null);
			if (list?.items.some((x) => x.update_to)) return i.id;
		}
		throw new Error('la maqueta no tiene contenido por actualizar');
	}

	it('la vista previa da un sello estable y aplicar con él funciona', async () => {
		const id = await withUpdates();
		const a = await api.mcContentUpdatePreview(id, []);
		const b = await api.mcContentUpdatePreview(id, []);
		expect(a.confirm).toMatch(/^sello/);
		expect(a.confirm).toBe(b.confirm);
		expect(a.updates.length).toBeGreaterThan(0);
		const r = await api.mcContentUpdate(id, [], a.confirm);
		expect(r.installed.length).toBe(a.updates.length);
	});
	it('un sello viejo da 409 plan_changed y no cambia nada', async () => {
		const id = await withUpdates();
		const before = (await api.mcContentList(id)).items.map((x) => x.version);
		const e = await api.mcContentUpdate(id, [], 'sello-viejo').catch((x) => x);
		expect(e).toMatchObject({ status: 409, code: 'plan_changed', field: 'confirm' });
		expect(isPlanChanged(e)).toBe(true);
		expect((await api.mcContentList(id)).items.map((x) => x.version)).toEqual(before);
	});
	it('con ?drift el primer aplicar falla y, tras mirar otra vez, el segundo pasa', async () => {
		vi.stubGlobal('location', { search: '?drift' });
		const id = await withUpdates();
		const first = await api.mcContentUpdatePreview(id, []);
		const e = await api.mcContentUpdate(id, [], first.confirm).catch((x) => x);
		expect(isPlanChanged(e)).toBe(true);
		const second = await api.mcContentUpdatePreview(id, []);
		expect(second.confirm).not.toBe(first.confirm);
		await expect(api.mcContentUpdate(id, [], second.confirm)).resolves.toBeDefined();
	});
	it('la actualización de contenido de «Actualizaciones» también lleva sello', async () => {
		const id = await withUpdates();
		const pv = await api.mcUpdatePreview(id, { kind: 'content' });
		expect(pv.confirm).toMatch(/^sello/);
		await expect(api.mcUpdateStart(id, { kind: 'content', confirm: 'viejo', accept: pv.risks.map((r) => r.id) })).rejects.toMatchObject({ status: 409, code: 'plan_changed' });
		await expect(api.mcUpdateStart(id, { kind: 'content', confirm: pv.confirm, accept: pv.risks.map((r) => r.id) })).resolves.toBeDefined();
	});
	it('el modpack: la vista previa da sello y instalar con otro da plan_changed', async () => {
		const pv = await api.mcModpackPreview({ id: 'pack-x' });
		expect(pv.confirm).toMatch(/^sello/);
		const body = { token: pv.token, name: 'P', variables: { eula_accepted: true }, ports: { game: 25999 }, confirm: 'otro' };
		await expect(api.mcModpackInstall(body)).rejects.toMatchObject({ status: 409, code: 'plan_changed' });
		await expect(api.mcModpackInstall({ ...body, confirm: pv.confirm })).resolves.toBeDefined();
	});
	it('buscar «429» da un 429 con Retry-After y la espera pasa', async () => {
		vi.useFakeTimers({ toFake: ['Date'] }); // solo el reloj: la maqueta usa temporizadores reales para su latencia
		try {
			const e = await api.mcContentSearch({ source: 'modrinth', q: '429', kind: 'plugin' }).catch((x) => x);
			expect(e).toMatchObject({ status: 429, code: 'too_many_requests' });
			expect(rateWait(e)).toBe(12);
			const again = await api.mcModpacks('429').catch((x) => x);
			expect(isRateLimited(again)).toBe(true);
			vi.advanceTimersByTime(13_000);
			await expect(api.mcContentSearch({ source: 'modrinth', q: 'a', kind: 'plugin' })).resolves.toBeDefined();
		} finally {
			vi.useRealTimers();
		}
	});
	it('crear un operador y borrar un usuario piden la contraseña', async () => {
		const mk = (role: 'operator' | 'viewer', extra = {}) => api.createUser({ username: `nuevo${role}`, password: 'x'.repeat(12), role, ...extra });
		await expect(mk('operator')).rejects.toMatchObject({ field: 'admin_password' });
		await expect(mk('operator', { admin_password: MOCK_PASSWORD })).resolves.toMatchObject({ role: 'operator' });
		const lector = await mk('viewer');
		await expect(api.deleteUser(lector.id)).rejects.toMatchObject({ field: 'admin_password' });
		await expect(api.deleteUser(lector.id, { admin_password: 'mal' })).rejects.toMatchObject({ field: 'admin_password' });
		resetProofLimiter();
		await expect(api.deleteUser(lector.id, { admin_password: MOCK_PASSWORD })).resolves.toBeUndefined();
	});
	it('quitar roles de la verificación obligatoria pide la contraseña; añadirlos, no', async () => {
		await api.patchUser((await api.listUsers()).find((u) => u.username === 'ana')!.id, { role: 'admin', admin_password: MOCK_PASSWORD });
		await expect(api.putSecurity({ totp_required_roles: ['viewer'] })).resolves.toMatchObject({ totp_required_roles: ['viewer'] });
		await expect(api.putSecurity({ totp_required_roles: [] })).rejects.toMatchObject({ field: 'admin_password' });
		resetProofLimiter();
		await expect(api.putSecurity({ totp_required_roles: [] }, { admin_password: MOCK_PASSWORD })).resolves.toMatchObject({ totp_required_roles: [] });
	});
	it('exigir juegos confinados no pide la contraseña; dejar de exigirlo, sí', async () => {
		const roles = { totp_required_roles: [] };
		await expect(api.putSecurity({ ...roles, require_confinement: true })).resolves.toMatchObject({ require_confinement: true });
		await expect(api.putSecurity(roles)).resolves.toMatchObject({ require_confinement: true });
		await expect(api.putSecurity({ ...roles, require_confinement: false })).rejects.toMatchObject({ field: 'admin_password' });
		resetProofLimiter();
		await expect(api.putSecurity({ ...roles, require_confinement: false }, { admin_password: MOCK_PASSWORD })).resolves.toMatchObject({ require_confinement: false });
	});
	it('un lector no abre la configuración de plugins: 403 con el mensaje del servidor', async () => {
		const id = (await api.listInstances())[0].id;
		const files = await api.listFiles(id, '.').catch(() => null);
		expect(files).not.toBeNull();
		as('leo');
		const e = await api.readFile(id, 'config/paper.yml').catch((x) => x);
		expect(e).toMatchObject({ status: 403 });
		expect(e.message).toContain('claves');
		as('admin');
		await expect(api.readFile(id, 'config/paper.yml')).resolves.toBeDefined();
	});
	it('el aviso de la carpeta de datos solo sale con ?warn y a un administrador', async () => {
		expect((await api.me()).warning).toBeFalsy();
		vi.stubGlobal('location', { search: '?warn' });
		expect((await api.me()).warning).toContain('carpeta de datos');
		as('leo');
		expect((await api.me()).warning).toBeFalsy();
	});
});
