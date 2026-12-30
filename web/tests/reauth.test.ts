import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError, createHttpBackend, retryAfterSeconds } from '../src/lib/api';
import { buildProof, classifyFailure, DEFAULT_WAIT_S, formatWait, proofProblems } from '../src/lib/reauth';
import { MOCK_PASSWORD, MOCK_PROOF_FAILS, MOCK_RETRY_S, resetProofLimiter } from '../src/lib/mockExtra';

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
	const user = { id: 'u1', username: 'ana', role: 'member', created_at: '2026-12-23T00:00:00Z', totp: {} };
	function harness(r: Response) {
		const f = vi.fn(async () => r.clone());
		const api = createHttpBackend(f as unknown as typeof fetch);
		return { api, last: () => f.mock.calls.at(-1) as unknown as [string, RequestInit] };
	}
	it('quitar una cuenta manda el cuerpo JSON con la prueba', async () => {
		const h = harness(ok(204));
		await h.api.deleteUser('u1', 0, { admin_password: 'pw', admin_code: '123456' });
		const [url, init] = h.last();
		expect(url).toBe('/api/users/u1');
		expect(init.method).toBe('DELETE');
		expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json');
		expect(JSON.parse(init.body as string)).toEqual({ servers: 0, admin_password: 'pw', admin_code: '123456' });
	});
	it('el error de la prueba llega con su campo y el 429 con su espera', async () => {
		const bad = await harness(ok(400, { error: { code: 'invalid_request', message: 'la contraseña no es correcta', field: 'admin_password' } })).api.deleteUser('u1', 0, { admin_password: 'mal' }).catch((e) => e);
		expect(bad).toMatchObject({ status: 400, field: 'admin_password', retryAfter: 0 });
		const slow = await harness(ok(429, { error: { code: 'too_many_requests', message: 'demasiados intentos; espera 1 minutos' } }, { 'Retry-After': '61' })).api.deleteUser('u1', 0, { admin_password: 'x' }).catch((e) => e);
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

	it('quitar una cuenta pide la prueba y un cuerpo JSON; la dueña del equipo no se puede quitar', async () => {
		await expect(api.deleteUser(ids.leo, 0, { admin_password: 'mal' })).rejects.toMatchObject({ field: 'admin_password' });
		await expect(api.deleteUser(ids.admin, 0, { admin_password: MOCK_PASSWORD })).rejects.toMatchObject({ status: 409 });
		// Sin cuerpo: 415, como el servidor.
		const raw = await mock.mockFetch('/api/users/' + ids.leo, { method: 'DELETE' });
		expect(raw.status).toBe(415);
		await expect(api.deleteUser(ids.leo, 0, { admin_password: MOCK_PASSWORD })).resolves.toBeUndefined();
		expect((await api.listUsers()).map((u) => u.username)).not.toContain('leo');
	});
	it('solo la dueña del equipo ve las cuentas', async () => {
		asAna();
		await expect(api.listUsers()).rejects.toMatchObject({ status: 403 });
	});
	it(`tras ${MOCK_PROOF_FAILS} fallos llega el 429 con Retry-After`, async () => {
		for (let i = 0; i < MOCK_PROOF_FAILS; i++) await expect(api.deleteUser(ids.leo, 0, { admin_password: 'mal' })).rejects.toMatchObject({ status: 400 });
		const e = await api.deleteUser(ids.leo, 0, { admin_password: MOCK_PASSWORD }).catch((x) => x);
		expect(e).toBeInstanceOf(ApiError);
		expect(e).toMatchObject({ status: 429, code: 'too_many_requests' });
		expect(e.retryAfter).toBeGreaterThan(0);
		expect(e.retryAfter).toBeLessThanOrEqual(MOCK_RETRY_S);
		resetProofLimiter();
	});
});
