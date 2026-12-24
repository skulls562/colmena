import { describe, expect, it, vi } from 'vitest';
import { ApiError, createHttpBackend, openSocket, setUnauthorizedHandler } from '../src/lib/api';

function res(status: number, body?: unknown): Response {
	return new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}
const mkFetch = (r: Response | (() => Response)) => vi.fn(async () => (typeof r === 'function' ? r() : r.clone()));

describe('cliente HTTP', () => {
	it('login envía JSON por POST con cookies de la misma origen', async () => {
		const f = mkFetch(res(200, { id: 'u1', username: 'ana', role: 'operator' }));
		const api = createHttpBackend(f as unknown as typeof fetch);
		await expect(api.login({ username: 'ana', password: 'x' })).resolves.toMatchObject({ id: 'u1', username: 'ana', role: 'operator', totp: { enabled: false } });
		const [url, init] = f.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toBe('/api/login');
		expect(init.method).toBe('POST');
		expect(init.credentials).toBe('same-origin');
		expect(init.body).toBe('{"username":"ana","password":"x"}');
		expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json');
	});

	it('las acciones usan la ruta correcta y escapan el id', async () => {
		const f = mkFetch(res(200, { id: 'a/b' }));
		const api = createHttpBackend(f as unknown as typeof fetch);
		await api.instanceAction('a/b', 'restart');
		await api.metrics('a b', '7d');
		await api.getInstance('x');
		await api.patchInstance('x', { name: 'N' });
		await api.deleteInstance('x');
		const urls = f.mock.calls.map((c) => [(c as unknown as [string, RequestInit])[0], (c as unknown as [string, RequestInit])[1].method]);
		expect(urls).toEqual([
			['/api/instances/a%2Fb/restart', 'POST'],
			['/api/instances/a%20b/metrics?range=7d', 'GET'],
			['/api/instances/x', 'GET'],
			['/api/instances/x', 'PATCH'],
			['/api/instances/x', 'DELETE']
		]);
	});

	it('204 devuelve undefined', async () => {
		const api = createHttpBackend(mkFetch(new Response(null, { status: 204 })) as unknown as typeof fetch);
		await expect(api.logout()).resolves.toBeUndefined();
	});

	it('los errores traen el mensaje del servidor y el estado', async () => {
		const api = createHttpBackend(mkFetch(res(409, { error: { code: 'conflict', message: 'el puerto ya lo usa otra instancia', field: 'ports.game' } })) as unknown as typeof fetch);
		const e = await api.listInstances().catch((x) => x);
		expect(e).toBeInstanceOf(ApiError);
		expect(e).toMatchObject({ status: 409, code: 'conflict', field: 'ports.game', message: 'el puerto ya lo usa otra instancia' });
	});

	it('un 401 avisa al manejador, salvo en /me y /login', async () => {
		const handler = vi.fn();
		setUnauthorizedHandler(handler);
		const api = createHttpBackend(mkFetch(res(401, { error: 'no' })) as unknown as typeof fetch);
		await api.listInstances().catch(() => {});
		expect(handler).toHaveBeenCalledTimes(1);
		await api.me().catch(() => {});
		await api.login({ username: 'a', password: 'b' }).catch(() => {});
		expect(handler).toHaveBeenCalledTimes(1);
		setUnauthorizedHandler(null);
	});

	it('health informa si falta crear el administrador', async () => {
		const api = createHttpBackend(mkFetch(res(200, { status: 'ok', version: '0.1.0', setup_required: true })) as unknown as typeof fetch);
		await expect(api.health()).resolves.toMatchObject({ setup_required: true });
	});

	it('convierte las respuestas de la API al modelo interno', async () => {
		const inst = { id: 'a1', name: 'N', template: { id: 't', name: 'Plantilla', version: '1' }, cover: 'c', state: 'stopped', ports: [{ key: 'game', label: 'P', protocol: 'tcp', port: 25565 }], limits: { ram_mb: 512, cpu_percent: 0 }, install: { status: 'ready', step: '', error: '' }, metrics: null };
		const api = createHttpBackend(mkFetch(res(200, [inst])) as unknown as typeof fetch);
		const [i] = await api.listInstances();
		expect(i).toMatchObject({ id: 'a1', template_name: 'Plantilla', port: 25565, ram_max_mb: 512, art: 'c:a1' });
		const u = await createHttpBackend(mkFetch(res(201, { id: 'u', username: 'ana', role: 'admin' })) as unknown as typeof fetch).setup({ username: 'ana', password: 'x'.repeat(10) });
		expect(u).toMatchObject({ id: 'u', username: 'ana', role: 'admin' });
	});

	it('el error legado en texto y las respuestas sin JSON siguen dando mensaje', async () => {
		const api = createHttpBackend(mkFetch(res(400, { error: 'texto plano' })) as unknown as typeof fetch);
		await expect(api.listInstances()).rejects.toMatchObject({ message: 'texto plano' });
	});

	it('instalar usa POST /install', async () => {
		const f = mkFetch(res(202, { id: 'a', name: 'n', state: 'stopped', template: 't' }));
		await createHttpBackend(f as unknown as typeof fetch).instanceAction('a', 'install');
		expect((f.mock.calls[0] as unknown as [string])[0]).toBe('/api/instances/a/install');
	});

	it('si no hay red lanza ApiError con estado 0', async () => {
		const f = vi.fn(async () => {
			throw new TypeError('fail');
		});
		const api = createHttpBackend(f as unknown as typeof fetch);
		await expect(api.listTemplates()).rejects.toMatchObject({ status: 0 });
	});

	it('respuestas no JSON con error no revientan', async () => {
		const api = createHttpBackend(mkFetch(new Response('<html>502</html>', { status: 502, statusText: 'Bad Gateway' })) as unknown as typeof fetch);
		await expect(api.listInstances()).rejects.toMatchObject({ status: 502, message: 'Bad Gateway' });
	});
});

class FakeWS {
	static all: FakeWS[] = [];
	readyState = 0;
	sent: string[] = [];
	onopen: (() => void) | null = null;
	onclose: ((e?: { code: number }) => void) | null = null;
	onerror: (() => void) | null = null;
	onmessage: ((e: { data: unknown }) => void) | null = null;
	constructor(public url: string) {
		FakeWS.all.push(this);
	}
	send(s: string) {
		this.sent.push(s);
	}
	close() {
		this.readyState = 3;
		this.onclose?.();
	}
	open() {
		this.readyState = 1;
		this.onopen?.();
	}
}

describe('WebSocket de la consola', () => {
	it('entrega mensajes tipados, envía comandos y reconecta con espera', async () => {
		vi.useFakeTimers();
		FakeWS.all = [];
		const msgs: unknown[] = [];
		const status: string[] = [];
		const c = openSocket('/api/instances/x/console', { onMessage: (m) => msgs.push(m), onStatus: (s) => status.push(s) }, FakeWS as unknown as typeof WebSocket, 'ws://h');
		const ws = FakeWS.all[0];
		expect(ws.url).toBe('ws://h/api/instances/x/console');
		ws.open();
		ws.onmessage?.({ data: '{"type":"state","state":"running"}' });
		ws.onmessage?.({ data: 'basura que no es json' });
		expect(msgs).toHaveLength(2);
		c.send('say hola');
		expect(JSON.parse(ws.sent[0])).toEqual({ type: 'command', text: 'say hola' });

		ws.onclose?.(); // se cae
		expect(status.at(-1)).toBe('reconnecting');
		await vi.advanceTimersByTimeAsync(1000);
		expect(FakeWS.all).toHaveLength(2);
		FakeWS.all[1].onclose?.();
		await vi.advanceTimersByTimeAsync(1999);
		expect(FakeWS.all).toHaveLength(2); // la segunda espera es de 2 s
		await vi.advanceTimersByTimeAsync(1);
		expect(FakeWS.all).toHaveLength(3);

		c.close();
		expect(status.at(-1)).toBe('closed');
		FakeWS.all[2].onclose?.();
		await vi.advanceTimersByTimeAsync(60_000);
		expect(FakeWS.all).toHaveLength(3); // cerrado a propósito: no reconecta
		vi.useRealTimers();
	});

	it('4401 y 4404 cierran para siempre y avisan el motivo; 1013 sí reconecta', async () => {
		vi.useFakeTimers();
		for (const [code, reason] of [[4401, 'unauthorized'], [4404, 'deleted']] as const) {
			FakeWS.all = [];
			const closed: string[] = [];
			const status: string[] = [];
			openSocket('/p', { onMessage() {}, onStatus: (s) => status.push(s), onClosed: (r) => closed.push(r) }, FakeWS as unknown as typeof WebSocket, 'ws://h');
			FakeWS.all[0].onclose?.({ code });
			await vi.advanceTimersByTimeAsync(60_000);
			expect(FakeWS.all).toHaveLength(1);
			expect(closed).toEqual([reason]);
			expect(status.at(-1)).toBe('closed');
		}
		FakeWS.all = [];
		openSocket('/p', { onMessage() {}, onStatus() {} }, FakeWS as unknown as typeof WebSocket, 'ws://h');
		FakeWS.all[0].onclose?.({ code: 1013 });
		await vi.advanceTimersByTimeAsync(1000);
		expect(FakeWS.all).toHaveLength(2);
		vi.useRealTimers();
	});

	it('no envía si el socket no está abierto', () => {
		FakeWS.all = [];
		const c = openSocket('/p', { onMessage() {}, onStatus() {} }, FakeWS as unknown as typeof WebSocket, 'ws://h');
		c.send('x');
		expect(FakeWS.all[0].sent).toEqual([]);
		c.close();
	});
});
