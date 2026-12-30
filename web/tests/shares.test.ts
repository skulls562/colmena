import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { MOCK_PASSWORD } from '../src/lib/mockExtra';

/** La maqueta a través del cliente HTTP: valida igual que el servidor. */
describe('dueños y personas', () => {
	const store = new Map<string, string>();
	let api: ReturnType<typeof createHttpBackend>;
	const as = (name: string) => store.set('colmena.mock.session', name);
	const ID = 'k3f9x2m7qa';

	beforeEach(async () => {
		store.clear();
		store.set('colmena.mock.admin', 'admin');
		as('admin');
		vi.stubGlobal('localStorage', { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) });
		vi.resetModules();
		api = createHttpBackend((await import('../src/lib/mock')).mockFetch as unknown as typeof fetch);
	});

	it('una cuenta recién creada crea su servidor, y nadie más lo ve, tampoco quien administra', async () => {
		await api.register({ username: 'nueva', password: 'x'.repeat(12) });
		expect(await api.me()).toMatchObject({ role: 'member', creates: true, max_servers: 2, unreviewed: true });
		expect(await api.listInstances()).toEqual([]);
		const mine = await api.createInstance({ name: 'Mío', template: 'minecraft-bedrock', ports: { game: 19999 } });
		expect(mine.access).toBe('owner');
		as('admin');
		expect((await api.listInstances()).some((i) => i.id === mine.id)).toBe(false);
		await expect(api.getInstance(mine.id)).rejects.toMatchObject({ status: 404 });
	});
	it('compartir archivos pide la contraseña, y quien lo recibe se puede salir', async () => {
		await expect(api.putShare(ID, { username: 'leo', areas: ['view', 'files'], level: 'viewer' })).rejects.toMatchObject({ field: 'password' });
		await expect(api.putShare(ID, { username: 'nadie', areas: ['view'], level: 'viewer' })).rejects.toMatchObject({ status: 404, field: 'username' });
		const list = await api.putShare(ID, { username: 'leo', areas: ['view', 'files'], level: 'operator', modify: true, password: MOCK_PASSWORD });
		expect(list.find((s) => s.username === 'leo')).toMatchObject({ level: 'operator', modify: true });
		as('leo');
		expect(await api.getInstance(ID)).toMatchObject({ access: 'editor', shared_by: 'admin', caps: ['view', 'files'] });
		await expect(api.listShares(ID)).rejects.toMatchObject({ status: 403 });
		await api.leaveShare(ID);
		await expect(api.getInstance(ID)).rejects.toMatchObject({ status: 404 });
	});
});
