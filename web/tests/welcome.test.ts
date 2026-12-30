import { describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { welcomeStep } from '../src/lib/welcome';

const res = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });

describe('pantalla de texturas del primer arranque', () => {
	it('ofrece, baja, termina o falla según el estado', () => {
		expect(welcomeStep({ state: 'off', ask: true }, false)).toBe('offer');
		expect(welcomeStep({ state: 'downloading' }, true)).toBe('downloading');
		expect(welcomeStep({ state: 'ready', version: '1.21' }, true)).toBe('done');
		expect(welcomeStep({ state: 'off', error: 'sin red' }, true)).toBe('failed');
		expect(welcomeStep({ state: 'off' }, true)).toBe('failed');
	});

	it('usa el mismo endpoint que Administración: aceptar manda el EULA y «Ahora no» solo apaga', async () => {
		const f = vi.fn(async () => res({ state: 'off' }));
		const api = createHttpBackend(f as unknown as typeof fetch);
		await api.setTextures(true);
		await api.setTextures(false);
		const calls = f.mock.calls.map((c) => c as unknown as [string, RequestInit]);
		expect(calls.map(([url, init]) => `${init.method} ${url}`)).toEqual(['PUT /api/settings/textures', 'PUT /api/settings/textures']);
		expect(calls.map(([, init]) => JSON.parse(init.body as string))).toEqual([{ enabled: true, accept_eula: true }, { enabled: false }]);
	});
});
