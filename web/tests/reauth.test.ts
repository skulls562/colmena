import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError, createHttpBackend, retryAfterSeconds } from '../src/lib/api';
import { buildProof, classifyFailure, DEFAULT_WAIT_S, formatWait, proofProblems } from '../src/lib/reauth';
import { MOCK_OTP_CODE, MOCK_PASSWORD, MOCK_PROOF_FAILS, MOCK_RETRY_S, resetProofLimiter } from '../src/lib/mockExtra';

describe('prueba de identidad: lógica', () => {
	it('pide la contraseña, y el código solo si la cuenta lo usa', () => {
		expect(proofProblems('', '', false)).toEqual({ admin_password: 'password' });
		expect(proofProblems('x', '', false)).toEqual({});
		expect(proofProblems('x', '', true)).toEqual({ admin_code: 'code' });
		expect(proofProblems('x', 'abc', true)).toEqual({ admin_code: 'codeFormat' });
		expect(proofProblems('x', '123 456', true)).toEqual({});
		expect(proofProblems('x', 'abcde-fgh23', true)).toEqual({});
	});
	it('el código solo viaja si hace falta y va normalizado', () => {
		expect(buildProof('pw', '123 456', false)).toEqual({ admin_password: 'pw' });
		expect(buildProof('pw', '123 456', true)).toEqual({ admin_password: 'pw', admin_code: '123456' });
		expect(buildProof('pw', ' ABCDE-FGH23 ', true)).toEqual({ admin_password: 'pw', admin_code: 'abcde-fgh23' });
	});
	it('clasifica los errores: campo de la prueba, espera del 429 o ninguno', () => {
		expect(classifyFailure(new ApiError(400, 'mal', 'invalid_request', 'admin_password'))).toEqual({ field: 'admin_password', message: 'mal', wait: 0 });
		expect(classifyFailure(new ApiError(400, 'falta', 'invalid_request', 'admin_code'))).toMatchObject({ field: 'admin_code' });
		expect(classifyFailure(new ApiError(429, 'espera', 'too_many_requests', '', undefined, 90))).toEqual({ field: '', message: 'espera', wait: 90 });
		expect(classifyFailure(new ApiError(429, 'espera'))).toMatchObject({ wait: DEFAULT_WAIT_S });
		// La contraseña nueva (`password`) o un 409 no son de la prueba: se muestran como error general.
		expect(classifyFailure(new ApiError(400, 'corta', 'invalid_request', 'password'))).toBeNull();
		expect(classifyFailure(new ApiError(409, 'ya existe', 'conflict', 'username'))).toBeNull();
		expect(classifyFailure(new Error('x'))).toBeNull();
	});
	it('formatea la espera', () => {
		expect(formatWait(45)).toBe('45 s');
		expect(formatWait(60)).toBe('1 min');
		expect(formatWait(899)).toBe('14 min 59 s');
		expect(formatWait(-3)).toBe('0 s');
	});
	it('lee Retry-After solo en segundos', () => {
		expect(retryAfterSeconds('30')).toBe(30);
		expect(retryAfterSeconds('0')).toBe(0);
		expect(retryAfterSeconds(null)).toBe(0);
		expect(retryAfterSeconds('Wed, 21 Oct 2026 07:28:00 GMT')).toBe(0);
	});
});

describe('prueba de identidad: cliente HTTP', () => {
	const ok = (status: number, body?: unknown, headers: Record<string, string> = {}) =>
		new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json', ...headers } });
	const user = { id: 'u1', username: 'ana', role: 'viewer', created_at: '2026-12-23T00:00:00Z', totp: {} };
	function harness(r: Response) {
		const f = vi.fn(async () => r.clone());
		const api = createHttpBackend(f as unknown as typeof fetch);
		return { api, last: () => f.mock.calls.at(-1) as unknown as [string, RequestInit] };
	}
	it('restablecer la verificación manda el cuerpo JSON con la prueba', async () => {
		const h = harness(ok(204));
		await h.api.resetUserTotp('u1', { admin_password: 'pw', admin_code: '123456' });
		const [url, init] = h.last();
		expect(url).toBe('/api/users/u1/totp');
		expect(init.method).toBe('DELETE');
		expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json');
		expect(JSON.parse(init.body as string)).toEqual({ admin_password: 'pw', admin_code: '123456' });
	});
	it('crear y cambiar usuarios llevan la prueba junto a lo suyo', async () => {
		const h = harness(ok(200, user));
		await h.api.createUser({ username: 'nuevo', password: 'x'.repeat(10), role: 'admin', admin_password: 'pw' });
		expect(JSON.parse(h.last()[1].body as string)).toEqual({ username: 'nuevo', password: 'xxxxxxxxxx', role: 'admin', admin_password: 'pw' });
		await h.api.patchUser('u1', { password: 'y'.repeat(10), admin_password: 'pw', admin_code: '123456' });
		expect(JSON.parse(h.last()[1].body as string)).toEqual({ password: 'yyyyyyyyyy', admin_password: 'pw', admin_code: '123456' });
	});
	it('el error de la prueba llega con su campo y el 429 con su espera', async () => {
		const bad = await harness(ok(400, { error: { code: 'invalid_request', message: 'la contraseña no es correcta', field: 'admin_password' } })).api.resetUserTotp('u1', { admin_password: 'mal' }).catch((e) => e);
		expect(bad).toMatchObject({ status: 400, field: 'admin_password', retryAfter: 0 });
		const slow = await harness(ok(429, { error: { code: 'too_many_requests', message: 'demasiados intentos; espera 1 minutos' } }, { 'Retry-After': '61' })).api.resetUserTotp('u1', { admin_password: 'x' }).catch((e) => e);
		expect(slow).toMatchObject({ status: 429, retryAfter: 61 });
	});
});

/** La maqueta a través del mismo cliente HTTP: valida igual que el servidor. */
describe('prueba de identidad: maqueta', () => {
	const store = new Map<string, string>();
	let mock: typeof import('../src/lib/mock');
	let api: ReturnType<typeof createHttpBackend>;
	const ids: Record<string, string> = {};

	beforeEach(async () => {
		store.clear();
		store.set('colmena.mock.admin', 'admin');
		store.set('colmena.mock.session', 'admin');
		vi.stubGlobal('localStorage', { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) });
		vi.resetModules();
		mock = await import('../src/lib/mock');
		const extra = await import('../src/lib/mockExtra');
		extra.resetProofLimiter();
		api = createHttpBackend(mock.mockFetch as unknown as typeof fetch);
		for (const u of await api.listUsers()) ids[u.username] = u.id;
	});

	const asAna = () => {
		store.set('colmena.mock.session', 'ana');
	};

	it('crear un administrador o un operador exige la contraseña; crear un lector no', async () => {
		await expect(api.createUser({ username: 'segundo', password: 'x'.repeat(12), role: 'admin' })).rejects.toMatchObject({ status: 400, field: 'admin_password' });
		await expect(api.createUser({ username: 'segundo', password: 'x'.repeat(12), role: 'admin', admin_password: 'mal' })).rejects.toMatchObject({ field: 'admin_password' });
		const u = await api.createUser({ username: 'segundo', password: 'x'.repeat(12), role: 'admin', admin_password: MOCK_PASSWORD });
		expect(u).toMatchObject({ username: 'segundo', role: 'admin' });
		await expect(api.createUser({ username: 'oper', password: 'x'.repeat(12), role: 'operator' })).rejects.toMatchObject({ status: 400, field: 'admin_password' });
		await expect(api.createUser({ username: 'oper', password: 'x'.repeat(12), role: 'operator', admin_password: MOCK_PASSWORD })).resolves.toMatchObject({ role: 'operator' });
		await expect(api.createUser({ username: 'lector', password: 'x'.repeat(12), role: 'viewer' })).resolves.toMatchObject({ role: 'viewer' });
	});
	it('cambiar el rol o la contraseña de otra cuenta exige la prueba', async () => {
		await expect(api.patchUser(ids.leo, { role: 'operator' })).rejects.toMatchObject({ field: 'admin_password' });
		await expect(api.patchUser(ids.leo, { password: 'y'.repeat(12) })).rejects.toMatchObject({ field: 'admin_password' });
		await expect(api.patchUser(ids.leo, { role: 'operator', admin_password: MOCK_PASSWORD })).resolves.toMatchObject({ role: 'operator' });
		await expect(api.patchUser(ids.leo, { password: 'y'.repeat(12), admin_password: MOCK_PASSWORD })).resolves.toBeTruthy();
	});
	it('la contraseña nueva corta sigue siendo error del campo password, no de la prueba', async () => {
		await expect(api.patchUser(ids.leo, { password: 'corta', admin_password: MOCK_PASSWORD })).rejects.toMatchObject({ field: 'password' });
	});
	it('cambiar tu propia contraseña por aquí da 409', async () => {
		await expect(api.patchUser(ids.admin, { password: 'y'.repeat(12), admin_password: MOCK_PASSWORD })).rejects.toMatchObject({ status: 409 });
	});
	it('restablecer la verificación pide la prueba y un cuerpo JSON', async () => {
		await expect(api.resetUserTotp(ids.ana, { admin_password: 'mal' })).rejects.toMatchObject({ field: 'admin_password' });
		await expect(api.resetUserTotp(ids.ana, { admin_password: MOCK_PASSWORD })).resolves.toBeUndefined();
		const users = await api.listUsers();
		expect(users.find((u) => u.username === 'ana')?.totp.enabled).toBe(false);
		// Sin cuerpo: 415, como el servidor.
		const raw = await mock.mockFetch('/api/users/' + ids.leo + '/totp', { method: 'DELETE' });
		expect(raw.status).toBe(415);
	});
	it('con verificación en dos pasos pide también el código (123456 en la maqueta)', async () => {
		await api.patchUser(ids.ana, { role: 'admin', admin_password: MOCK_PASSWORD });
		asAna();
		await expect(api.patchUser(ids.leo, { role: 'operator', admin_password: MOCK_PASSWORD })).rejects.toMatchObject({ field: 'admin_code' });
		await expect(api.patchUser(ids.leo, { role: 'operator', admin_password: MOCK_PASSWORD, admin_code: '000000' })).rejects.toMatchObject({ field: 'admin_code' });
		await expect(api.patchUser(ids.leo, { role: 'operator', admin_password: MOCK_PASSWORD, admin_code: MOCK_OTP_CODE })).resolves.toMatchObject({ role: 'operator' });
	});
	it(`tras ${MOCK_PROOF_FAILS} fallos llega el 429 con Retry-After`, async () => {
		for (let i = 0; i < MOCK_PROOF_FAILS; i++) await expect(api.patchUser(ids.leo, { role: 'operator', admin_password: 'mal' })).rejects.toMatchObject({ status: 400 });
		const e = await api.patchUser(ids.leo, { role: 'operator', admin_password: MOCK_PASSWORD }).catch((x) => x);
		expect(e).toBeInstanceOf(ApiError);
		expect(e).toMatchObject({ status: 429, code: 'too_many_requests' });
		expect(e.retryAfter).toBeGreaterThan(0);
		expect(e.retryAfter).toBeLessThanOrEqual(MOCK_RETRY_S);
		resetProofLimiter();
	});
});
