import { describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { parseServerMessage } from '../src/lib/protocol';

const res = (status: number, body?: unknown) =>
	new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

function harness(r: Response = res(200, {})) {
	const f = vi.fn(async () => r.clone());
	const uploads: { url: string; file: File }[] = [];
	const downloads: string[] = [];
	const api = createHttpBackend(f as unknown as typeof fetch, '', null, undefined, (u) => downloads.push(u));
	const calls = () => f.mock.calls.map((c) => c as unknown as [string, RequestInit]);
	return { api, calls, uploads, downloads };
}

describe('cliente M7a y M7b', () => {
	it('mundos: listar, reiniciar con opciones, semilla y descarga', async () => {
		const h = harness(res(200, { worlds: [{ name: 'world', active: true, size_bytes: 100, datapacks: [] }], next_seed: '42', backup: 'b1', notes: ['ok'] }));
		const v = await h.api.mcWorlds('i1');
		expect(h.calls()[0][0]).toBe('/api/instances/i1/minecraft/worlds');
		expect(v.next_seed).toBe('42');
		expect(v.worlds).toHaveLength(1);

		const changed = await h.api.mcWorldReset('i1', { name: 'world', dimension: 'nether', seed: '99', drop_datapacks: true });
		expect(h.calls()[1][0]).toBe('/api/instances/i1/minecraft/worlds/reset');
		expect(JSON.parse(h.calls()[1][1].body as string)).toEqual({ name: 'world', dimension: 'nether', seed: '99', drop_datapacks: true });
		expect(changed.backup).toBe('b1');

		const seedRes = await h.api.mcWorldSeed('i1', '123');
		expect(h.calls()[2][0]).toBe('/api/instances/i1/minecraft/worlds/seed');
		expect(h.calls()[2][1].method).toBe('PUT');
		expect(seedRes.next_seed).toBe('42');

		h.api.mcWorldDownload('i1', 'mi mundo');
		expect(h.downloads[0]).toBe('/api/instances/i1/minecraft/worlds/mi%20mundo/download');

		await h.api.mcDatapackRemove('i1', 'world', 'pack 1.zip').catch(() => {});
		expect(h.calls()[3][0]).toBe('/api/instances/i1/minecraft/worlds/world/datapacks/pack%201.zip');
		expect(h.calls()[3][1].method).toBe('DELETE');
	});

	it('reinicio con aviso y ficha para invitar', async () => {
		const h = harness(res(200, { operation: { action: 'restart', mode: 'countdown', phase: 'countdown', until: null, players: 1, error: '', user: 'ana', started_at: 'x', finished_at: null } }));
		const got = await h.api.mcRestartGet('i1');
		expect(h.calls()[0][0]).toBe('/api/instances/i1/minecraft/restart');
		expect(got.operation?.phase).toBe('countdown');

		await h.api.mcRestartStart('i1', { action: 'stop', mode: 'when_empty', max_wait_s: 600, on_timeout: 'cancel' });
		expect(h.calls()[1][1].method).toBe('POST');
		expect(JSON.parse(h.calls()[1][1].body as string)).toMatchObject({ action: 'stop', mode: 'when_empty' });

		await h.api.mcRestartCancel('i1');
		expect(h.calls()[2][1].method).toBe('DELETE');

		await h.api.mcInviteGet('i1');
		expect(h.calls()[3][0]).toBe('/api/instances/i1/minecraft/invite');
		await h.api.mcInviteCreate('i1', { label: 'Ana', hours: 24 });
		expect(h.calls()[4][0]).toBe('/api/instances/i1/minecraft/invite');
		expect(h.calls()[4][1].method).toBe('POST');
	});

	it('las 14 rutas M7b (updates, staging, recipes, performance)', async () => {
		const h = harness(res(200, { updates: [], copies: [], max: 2, recipes: [], reports: [] }));
		await h.api.mcUpdates('i1');
		expect(h.calls()[0][0]).toBe('/api/instances/i1/minecraft/updates');
		await h.api.mcUpdatePreview('i1', { kind: 'server', mc_version: '1.21.11' });
		expect(JSON.parse(h.calls()[1][1].body as string)).toMatchObject({ kind: 'server', mc_version: '1.21.11', dry_run: true });
		await h.api.mcUpdateStart('i1', { kind: 'server', mc_version: '1.21.11', auto_revert: true });
		expect(JSON.parse(h.calls()[2][1].body as string)).toMatchObject({ kind: 'server', dry_run: false, auto_revert: true });
		await h.api.mcUpdateGet('i1', 'u1');
		expect(h.calls()[3][0]).toBe('/api/instances/i1/minecraft/updates/u1');
		await h.api.mcUpdateRevert('i1', 'u1');
		expect(h.calls()[4][0]).toBe('/api/instances/i1/minecraft/updates/u1/revert');
		expect(h.calls()[4][1].method).toBe('POST');

		await h.api.mcStagingList('i1');
		expect(h.calls()[5][0]).toBe('/api/instances/i1/minecraft/staging');
		await h.api.mcStagingCreate('i1', { name: 'Prueba', port: 25575 });
		expect(h.calls()[6][1].method).toBe('POST');
		await h.api.mcStagingPromotePreview('i1', 'c1', { world: false });
		expect(JSON.parse(h.calls()[7][1].body as string)).toEqual({ world: false, dry_run: true });
		await h.api.mcStagingPromote('i1', 'c1', { world: true, auto_revert: true });
		expect(JSON.parse(h.calls()[8][1].body as string)).toEqual({ world: true, auto_revert: true, dry_run: false });
		await h.api.mcStagingDiscard('i1', 'c1');
		expect(h.calls()[9][0]).toBe('/api/instances/i1/minecraft/staging/c1');
		expect(h.calls()[9][1].method).toBe('DELETE');

		await h.api.mcRecipes('paper');
		expect(h.calls()[10][0]).toBe('/api/minecraft/recipes?software=paper');
		await h.api.mcRecipePreview('i1', 'basico', ['a']);
		expect(h.calls()[11][0]).toBe('/api/instances/i1/minecraft/recipes/basico/preview');
		await h.api.mcRecipeApply('i1', 'basico', { items: ['a'], confirm: 'abc' });
		expect(h.calls()[12][0]).toBe('/api/instances/i1/minecraft/recipes/basico/apply');

		await h.api.mcPerformance('i1');
		expect(h.calls()[13][0]).toBe('/api/instances/i1/minecraft/performance');
		await h.api.mcPerformanceInstallPreview('i1');
		expect(h.calls()[14][0]).toBe('/api/instances/i1/minecraft/performance/install');
		expect(JSON.parse(h.calls()[14][1].body as string)).toEqual({ dry_run: true });
		await h.api.mcPerformanceInstall('i1', { auto_revert: true });
		expect(JSON.parse(h.calls()[15][1].body as string)).toEqual({ auto_revert: true, dry_run: false });
		await h.api.mcPerformanceProfile('i1', { seconds: 30, share: false });
		expect(h.calls()[16][0]).toBe('/api/instances/i1/minecraft/performance/profile');
	});

	it('parseServerMessage reconoce eventos de tipo restart', () => {
		const m = parseServerMessage(
			JSON.stringify({
				type: 'restart',
				restart: { action: 'restart', mode: 'countdown', phase: 'countdown', until: '2026-12-25T00:00:00Z', players: 3, error: '', user: 'ana', started_at: '2026-12-24T23:59:00Z', finished_at: null }
			})
		);
		expect(m).toEqual({
			type: 'restart',
			restart: { action: 'restart', mode: 'countdown', phase: 'countdown', until: '2026-12-25T00:00:00Z', players: 3, error: '', user: 'ana', started_at: '2026-12-24T23:59:00Z', finished_at: null }
		});
	});
});
