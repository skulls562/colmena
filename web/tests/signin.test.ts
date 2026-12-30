import { afterEach, describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { openPicker } from '../src/lib/google';
import { setLocale, tApiError } from '../src/lib/i18n';

afterEach(() => {
	setLocale('es');
	vi.unstubAllGlobals();
});

describe('entrada con correo y Google', () => {
	it('códigos por correo, recuperación y envío SMTP usan sus rutas', async () => {
		const f = vi.fn(async () => new Response(null, { status: 204 }));
		const api = createHttpBackend(f as unknown as typeof fetch);
		await api.registerCode({ username: 'a@ejemplo.com', password: 'x'.repeat(10) });
		await api.recoverCode('a@ejemplo.com');
		await api.recover({ username: 'a@ejemplo.com', code: '123456', password: 'y'.repeat(10) });
		await api.googleSignupStart({ app: true, drive: false });
		await api.deleteSmtp({ admin_password: 'x' });
		const calls = f.mock.calls.map((c) => c as unknown as [string, RequestInit]);
		expect(calls.map(([url, init]) => `${init.method} ${url}`)).toEqual([
			'POST /api/register/code',
			'POST /api/recover/code',
			'POST /api/recover',
			'POST /api/register/google',
			'DELETE /api/settings/smtp'
		]);
		expect(JSON.parse(calls[3][1].body as string)).toEqual({ app: true, drive: false });
	});

	it('solo navega al paso de Google del propio panel', () => {
		const assign = vi.fn();
		vi.stubGlobal('location', { assign });
		openPicker({ interval: 1, expires_at: '', url: 'https://otro.ejemplo/api/google/go?k=1' });
		openPicker({ interval: 1, expires_at: '' });
		expect(assign).not.toHaveBeenCalled();
		openPicker({ interval: 1, expires_at: '', url: '/api/google/go?k=abc' });
		expect(assign).toHaveBeenCalledWith('/api/google/go?k=abc');
	});

	it('los errores nuevos tienen traducción', () => {
		setLocale('en');
		for (const message of ['el código no es correcto o ya caducó: pide otro', 'escribe el código que te llegó al correo', 'escribe un correo']) expect(tApiError(message), message).not.toBe(message);
		for (const message_code of ['mail.off', 'mail.send']) expect(tApiError({ message: 'algo', message_code }), message_code).not.toBe('algo');
	});
});
