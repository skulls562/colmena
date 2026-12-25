import { describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { packGroups, reasonText } from '../src/lib/minecraft/packmods';

const res = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });

describe('de qué lado es cada mod de un modpack', () => {
	it('agrupa en orden, sin grupos vacíos, y lo que no conoce es «sin dato»', () => {
		const m = (name: string, group: string) => ({ name, file: `${name}.jar`, group }) as never;
		const got = packGroups([m('a', 'client'), m('b', 'both'), m('c', 'marciano'), m('d', 'client')]);
		expect(got.map((g) => [g.group, g.mods.map((x) => x.name)])).toEqual([['both', ['b']], ['client', ['a', 'd']], ['unknown', ['c']]]);
		expect(packGroups(undefined)).toEqual([]);
	});
	it('dice el motivo y quién lo necesita; uno desconocido no se inventa', () => {
		expect(reasonText({ why: 'needed', by: ['Chipped', 'Otro'] })).toBe('parece de cliente, pero lo necesita Chipped, Otro');
		expect(reasonText({ why: 'file' })).toBe('lo dice el propio mod');
		expect(reasonText({ why: 'marciano' })).toBe('');
		expect(reasonText({})).toBe('');
	});
});

describe('modpacks por tienda', () => {
	it('la búsqueda manda la fuente y el texto', async () => {
		const f = vi.fn(async () => res({ hits: [] }));
		await createHttpBackend(f as unknown as typeof fetch, '', null).mcModpacks('a b', 'curseforge');
		const u = new URL((f.mock.calls[0] as unknown as [string])[0], 'http://x');
		expect(u.pathname).toBe('/api/minecraft/modpacks/search');
		expect(Object.fromEntries(u.searchParams)).toEqual({ source: 'curseforge', q: 'a b' });
	});
	it('maqueta: CurseForge pide clave; con ella trae packs con su fuente y las descargas manuales', async () => {
		const store = new Map<string, string>();
		(globalThis as unknown as { localStorage: unknown }).localStorage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) };
		store.set('colmena.mock.admin', 'admin');
		store.set('colmena.mock.session', 'admin');
		const { mockFetch } = await import('../src/lib/mock');
		const { resetCurseforgeMock } = await import('../src/lib/minecraft/mock');
		resetCurseforgeMock();
		const api = createHttpBackend(mockFetch as unknown as typeof fetch);
		await expect(api.mcModpacks('', 'curseforge')).rejects.toMatchObject({ status: 409, code: 'key_missing' });
		expect((await api.mcModpacks('', 'modrinth')).every((m) => m.source === 'modrinth')).toBe(true);
		await api.mcCurseforgeSave('clave-falsa-123456');
		const hits = await api.mcModpacks('', 'curseforge');
		expect(hits.length).toBeGreaterThan(0);
		expect(hits.every((m) => m.source === 'curseforge')).toBe(true);
		const p = await api.mcModpackPreview({ source: 'curseforge', id: hits[0].id });
		expect(p.format).toBe('curseforge');
		expect(p.server_pack).toBe(true);
		expect(packGroups(p.mods).map((g) => g.group)).toEqual(['both', 'server', 'client', 'unknown']);
		expect(p.client_only).toBe(packGroups(p.mods)[2].mods.length);
		const { instance } = await api.mcModpackInstall({ token: p.token, name: 'Con pack', ports: { game: 25999 }, variables: { eula_accepted: true, ram_mb: 4096 } } as never);
		expect((await api.mcContentList(instance.id)).left_out?.map((m) => m.name)).toEqual(['Embeddium', 'Freecam', 'OptiFine']);
		expect(p.manual[0]).toMatchObject({ name: expect.any(String), url: expect.stringContaining('curseforge.com') });
	});
});
