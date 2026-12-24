import { describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { checkCurseKey, CURSEFORGE_CONSOLE, CURSEFORGE_SETTINGS_PATH } from '../src/lib/minecraft/curseforge';

const res = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
function harness(r: Response) {
	const f = vi.fn(async () => r.clone());
	const api = createHttpBackend(f as unknown as typeof fetch, '', null);
	return { api, calls: () => f.mock.calls.map((c) => c as unknown as [string, RequestInit]) };
}
// Clave FALSA de prueba: nunca una real.
const FAKE = 'FALSA-clave-de-prueba-0123456789';

describe('clave de CurseForge: validación', () => {
	it('recorta lo pegado y detecta lo vacío y lo mal formado', () => {
		expect(checkCurseKey('  ' + FAKE + '\n')).toEqual({ key: FAKE });
		expect(checkCurseKey('   ').problem).toBe('empty');
		expect(checkCurseKey('corta').problem).toBe('format');
		expect(checkCurseKey('con espacios dentro de la clave').problem).toBe('format');
		expect(checkCurseKey('x'.repeat(401)).problem).toBe('format');
	});
	it('apunta a la pestaña de Administración y a la consola oficial', () => {
		expect(CURSEFORGE_SETTINGS_PATH).toBe('/admin?seccion=contenido');
		expect(new URL(CURSEFORGE_CONSOLE).protocol).toBe('https:');
	});
});

describe('clave de CurseForge: cliente', () => {
	it('lee solo si hay clave', async () => {
		const h = harness(res(200, { key_set: true, key: 'no-debería-salir' }));
		expect(await h.api.mcCurseforge()).toEqual({ key_set: true });
		expect(h.calls()[0][0]).toBe('/api/settings/minecraft/curseforge');
	});
	it('guarda con PUT {key} y borra con una clave vacía', async () => {
		const h = harness(res(200, { key_set: true, verified: false }));
		expect(await h.api.mcCurseforgeSave(FAKE)).toEqual({ key_set: true, verified: false });
		expect(h.calls()[0][1].method).toBe('PUT');
		expect(JSON.parse(h.calls()[0][1].body as string)).toEqual({ key: FAKE });
		await harness(res(200, { key_set: false })).api.mcCurseforgeSave('');
	});
	it('un rechazo de CurseForge llega con su campo', async () => {
		const e = await harness(res(400, { error: { code: 'invalid_request', message: 'CurseForge no aceptó esa clave', field: 'key' } })).api.mcCurseforgeSave(FAKE).catch((x) => x);
		expect(e).toMatchObject({ status: 400, field: 'key' });
	});
});

describe('clave de CurseForge: maqueta', () => {
	it('estado, guardar, tienda y borrar; la clave nunca vuelve; no se escribe en el navegador', async () => {
		const store = new Map<string, string>();
		(globalThis as unknown as { localStorage: unknown }).localStorage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) };
		store.set('colmena.mock.admin', 'admin');
		store.set('colmena.mock.session', 'admin');
		const { mockFetch } = await import('../src/lib/mock');
		const { resetCurseforgeMock } = await import('../src/lib/minecraft/mock');
		resetCurseforgeMock();
		const api = createHttpBackend(mockFetch as unknown as typeof fetch);
		expect(await api.mcCurseforge()).toEqual({ key_set: false });
		const cf = async () => (await api.mcContentSources()).find((s) => s.id === 'curseforge');
		expect(await cf()).toMatchObject({ needs_key: true, key_set: false, available: true });
		await expect(api.mcContentSearch({ source: 'curseforge', q: '', kind: 'plugin' } as never)).rejects.toMatchObject({ status: 409, code: 'key_missing' });

		await expect(api.mcCurseforgeSave('corta')).rejects.toMatchObject({ status: 400, field: 'key' });
		await expect(api.mcCurseforgeSave('esta-es-rechazada-123')).rejects.toMatchObject({ status: 400 });
		expect(await api.mcCurseforge()).toEqual({ key_set: false });

		expect(await api.mcCurseforgeSave(FAKE)).toEqual({ key_set: true, verified: true });
		expect(await api.mcCurseforge()).toEqual({ key_set: true });
		expect(await cf()).toMatchObject({ key_set: true, available: true });
		await expect(api.mcContentSearch({ source: 'curseforge', q: '', kind: 'plugin' } as never)).resolves.toBeDefined();
		expect((await api.mcCurseforgeSave('sinred-clave-falsa-123')).verified).toBe(false);
		// Nada de la clave se guarda en el almacenamiento del navegador.
		expect([...store.values()].some((v) => v.includes('FALSA') || v.includes('clave-falsa'))).toBe(false);

		expect(await api.mcCurseforgeSave('')).toEqual({ key_set: false, verified: true });
		expect(await api.mcCurseforge()).toEqual({ key_set: false });
	});
	it('solo un administrador la ve o la cambia', async () => {
		const store = new Map<string, string>();
		(globalThis as unknown as { localStorage: unknown }).localStorage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) };
		const { mockFetch } = await import('../src/lib/mock');
		const api = createHttpBackend(mockFetch as unknown as typeof fetch);
		await api.logout().catch(() => {});
		await expect(api.mcCurseforge()).rejects.toBeDefined();
	});
});
