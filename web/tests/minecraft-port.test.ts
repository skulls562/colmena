import { describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { freePort } from '../src/lib/minecraft/create';

describe('puerto sugerido', () => {
	const used = new Set([25565]);
	it('usa el del servidor', async () => {
		const f = vi.fn(async () => new Response(JSON.stringify({ port: 25570 }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
		const api = createHttpBackend(f as unknown as typeof fetch, '', null);
		expect(await freePort(() => api.mcSuggestPort(), used)).toBe(25570);
		expect((f.mock.calls[0] as unknown as [string])[0]).toBe('/api/minecraft/ports/suggest');
	});
	it('si el servidor no contesta o dice algo raro, se calcula con las instancias', async () => {
		expect(await freePort(async () => Promise.reject(new Error('404')), used)).toBe(25566);
		for (const bad of [0, 80, 70000, 25565, Number.NaN]) expect(await freePort(async () => bad, used)).toBe(25566);
	});
});
