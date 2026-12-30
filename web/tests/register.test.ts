import { afterEach, describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { setLocale, tApiError } from '../src/lib/i18n';
import { validName } from '../src/lib/username';

afterEach(() => setLocale('es'));

const res = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

describe('crear cuenta', () => {
	it('vale un usuario o un correo, con las mismas reglas que el servidor', () => {
		for (const ok of ['ana', ' Ana.Perez_1-x ', 'ana@ejemplo.com', 'Ana.Perez+juegos@sub.ejemplo.co']) expect(validName(ok), ok).toBe(true);
		for (const bad of ['', 'ab', 'con espacio', 'a@b', 'dos@@ejemplo.com', 'ñandú', 'a'.repeat(33), 'a'.repeat(250) + '@ejemplo.com']) expect(validName(bad), bad).toBe(false);
	});

	it('usa sus propias rutas: nunca las de entrar', async () => {
		const f = vi.fn(async () => res(200, { status: 'need', need: ['password'], email: 'a@ejemplo.com' }));
		const api = createHttpBackend(f as unknown as typeof fetch);
		await api.register({ username: 'ana', password: 'x'.repeat(10) });
		await api.googleSignupStart();
		await api.googleSignupPoll();
		await api.googleSignupFinish({ password: 'x'.repeat(10) });
		const calls = f.mock.calls.map((c) => c as unknown as [string, RequestInit]);
		expect(calls.map(([url, init]) => `${init.method} ${url}`)).toEqual([
			'POST /api/register',
			'POST /api/register/google',
			'POST /api/register/google/poll',
			'POST /api/register/google/finish'
		]);
		expect(JSON.parse(calls[0][1].body as string)).toEqual({ username: 'ana', password: 'xxxxxxxxxx' });
	});

	it('los errores nuevos tienen traducción', () => {
		setLocale('en');
		for (const message_code of ['store.too_many_users', 'auth.name_taken', 'store.not_set_up']) {
			expect(tApiError({ message: 'algo en español', message_code }), message_code).not.toBe('algo en español');
		}
	});
});
