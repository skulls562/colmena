import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { readNotice } from '../src/lib/pwa/notices';
import { api } from '../src/lib/api';
import { disablePush, enablePush, isIOS, keyBytes, PUSH_OWNER_KEY, pushState, sameKey, syncPush, type PushEnv } from '../src/lib/pwa/push';

describe('readNotice: lo que enseña el service worker', () => {
	const read = (v: object) => readNotice(JSON.stringify(v));
	it('escribe cada aviso en su idioma y abre su página', () => {
		expect(read({ kind: 'crash', lang: 'es', instance: 'abc', name: 'Mundo' })).toEqual({ title: 'Mundo se cayó', body: 'Abre su consola para ver qué pasó.', tag: 'crash-abc', path: '/i/abc' });
		expect(read({ kind: 'crash', lang: 'en', instance: 'abc', name: 'Mundo' }).title).toBe('Mundo crashed');
		expect(read({ kind: 'backup', lang: 'es', instance: 'abc', name: 'Mundo' }).path).toBe('/i/abc?tab=copias');
		expect(read({ kind: 'access', lang: 'es', instance: 'abc', name: 'Mundo', player: 'Ana', pending: 1 })).toMatchObject({ title: 'Ana quiere entrar en Mundo', path: '/hoy' });
		expect(read({ kind: 'access', lang: 'en', instance: 'abc', name: 'Mundo', player: 'Ana', pending: 3 }).body).toBe('3 requests are waiting.');
		expect(read({ kind: 'test', lang: 'es' }).title).toBe('Los avisos funcionan');
	});
	it('siempre enseña algo, aunque no lo entienda, y nunca abre otra web', () => {
		for (const raw of [undefined, '', 'x', 'null', '[]', '{"kind":"nuevo"}', '{"kind":5}', '{"kind":"crash","instance":"//evil.example"}', '{"kind":"crash","instance":"../admin"}']) {
			const n = readNotice(raw);
			expect(n.title, raw).toBeTruthy();
			expect(n.path, raw).toBe('/hoy');
		}
	});
});

describe('pushState: qué se explica en Cuenta', () => {
	const ok: PushEnv = { secure: true, hasPush: true, ios: false, worker: true, permission: 'default', subscribed: false };
	it('apagado mientras nadie los active', () => {
		expect(pushState(ok)).toBe('off');
		expect(pushState({ ...ok, permission: 'granted' })).toBe('off');
		expect(pushState({ ...ok, permission: 'granted', subscribed: true })).toBe('on');
	});
	it('cada impedimento tiene su explicación', () => {
		expect(pushState({ ...ok, secure: false, hasPush: false, worker: false })).toBe('insecure');
		expect(pushState({ ...ok, worker: false })).toBe('worker');
		expect(pushState({ ...ok, hasPush: false, ios: true })).toBe('install');
		expect(pushState({ ...ok, hasPush: false })).toBe('unsupported');
		expect(pushState({ ...ok, permission: 'denied', subscribed: true })).toBe('blocked');
	});
	it('reconoce un iPad, que se presenta como un Mac', () => {
		expect(isIOS('Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)', 5)).toBe(true);
		expect(isIOS('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)', 5)).toBe(true);
		expect(isIOS('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)', 0)).toBe(false);
		expect(isIOS('Mozilla/5.0 (Linux; Android 15)', 5)).toBe(false);
	});
});

describe('avisos de este navegador', () => {
	const KEY = 'BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8';
	let sub: { endpoint: string; options: { applicationServerKey: ArrayBuffer }; toJSON: () => object; unsubscribe: () => Promise<boolean> } | null;
	let answer: NotificationPermission;
	let unsubscribed: number;
	const store = new Map<string, string>();

	const make = (key: Uint8Array<ArrayBuffer>) => ({
		endpoint: 'https://web.push.apple.com/x',
		options: { applicationServerKey: key.buffer },
		toJSON: () => ({ endpoint: 'https://web.push.apple.com/x', expirationTime: null, keys: { p256dh: 'p', auth: 'a' } }),
		unsubscribe: async () => {
			sub = null;
			unsubscribed++;
			return true;
		}
	});

	beforeEach(() => {
		sub = null;
		unsubscribed = 0;
		answer = 'granted';
		store.clear();
		const pushManager = {
			getSubscription: async () => sub,
			subscribe: async (o: { applicationServerKey: Uint8Array<ArrayBuffer> }) => (sub = make(o.applicationServerKey))
		};
		const reg = { pushManager };
		const notification = { permission: 'default', requestPermission: async () => (notification.permission = answer) };
		vi.stubGlobal('window', { isSecureContext: true, PushManager: {}, Notification: {} });
		vi.stubGlobal('Notification', notification);
		vi.stubGlobal('navigator', { doNotTrack: null, serviceWorker: { register: async () => reg, getRegistration: async () => reg, ready: Promise.resolve(reg) } });
		vi.stubGlobal('localStorage', { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) });
		vi.spyOn(api, 'pushKey').mockResolvedValue(KEY);
		vi.spyOn(api, 'putPush').mockResolvedValue();
		vi.spyOn(api, 'deletePush').mockResolvedValue();
	});
	afterEach(() => {
		vi.unstubAllGlobals();
		vi.restoreAllMocks();
	});

	it('al activar manda solo lo que acepta la API', async () => {
		await enablePush('ana');
		expect(api.putPush).toHaveBeenCalledExactlyOnceWith({ endpoint: 'https://web.push.apple.com/x', keys: { p256dh: 'p', auth: 'a' }, lang: 'es' });
		expect(store.get(PUSH_OWNER_KEY)).toBe('ana');
	});
	it('sin permiso, o si Colmena no contesta, queda apagado', async () => {
		answer = 'denied';
		await enablePush('ana');
		expect(sub).toBeNull();
		answer = 'granted';
		vi.mocked(api.putPush).mockRejectedValue(new Error('sin red'));
		await expect(enablePush('ana')).rejects.toThrow('sin red');
		expect(sub).toBeNull();
		expect(store.has(PUSH_OWNER_KEY)).toBe(false);
	});
	it('entrar en la cuenta nunca los activa por primera vez', async () => {
		await syncPush('ana');
		expect(api.pushKey).not.toHaveBeenCalled();
		expect(sub).toBeNull();
	});
	it('la misma cuenta los renueva; otra los apaga sin heredarlos', async () => {
		await enablePush('ana');
		await syncPush('ana');
		expect(api.putPush).toHaveBeenCalledTimes(2);
		expect(unsubscribed).toBe(0);
		await syncPush('beto');
		expect(api.putPush).toHaveBeenCalledTimes(2);
		expect(sub).toBeNull();
		await syncPush('ana');
		expect(sub).toBeNull();
	});
	it('si Colmena cambió de clave, se vuelve a suscribir', async () => {
		await enablePush('ana');
		sub!.options.applicationServerKey = new Uint8Array(65).buffer;
		await syncPush('ana');
		expect(unsubscribed).toBe(1);
		expect(sameKey(sub!.options.applicationServerKey, keyBytes(KEY))).toBe(true);
	});
	it('apagarlos vale aunque Colmena no conteste', async () => {
		await enablePush('ana');
		vi.mocked(api.deletePush).mockRejectedValue(new Error('sin red'));
		await disablePush();
		expect(sub).toBeNull();
		expect(store.has(PUSH_OWNER_KEY)).toBe(false);
	});
});
