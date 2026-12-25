import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { cacheName, canStoreResponse, decideCache, precacheList, staleCaches, type RequestInfo } from '../src/lib/pwa/cachePolicy';
import { shouldRegister } from '../src/lib/pwa/register';

const origin = 'https://colmena.example.ts.net';
const scope = { origin, precached: new Set(['/offline.html', '/icon-192.png', '/manifest.webmanifest', '/_app/immutable/entry/app.abc123.js']) };
const get = (path: string, extra: Partial<RequestInfo> = {}): RequestInfo => ({ method: 'GET', url: origin + path, mode: 'cors', ...extra });

describe('decideCache: nunca guarda datos del usuario', () => {
	it('nunca toca /api, ni la raíz de /api, ni sus subrutas', () => {
		for (const p of ['/api', '/api/', '/api/instances', '/api/instances/x/console', '/api/me', '/api/health', '/api/instances/x/files/download?path=a']) {
			expect(decideCache(get(p), scope), p).toBe('bypass');
		}
	});
	it('nunca cachea /api aunque se pida como navegación', () => {
		expect(decideCache(get('/api/me', { mode: 'navigate' }), scope)).toBe('bypass');
	});
	it('nunca cachea métodos que no sean GET', () => {
		for (const m of ['POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS']) {
			expect(decideCache(get('/_app/immutable/entry/app.abc123.js', { method: m }), scope), m).toBe('bypass');
		}
	});
	it('nunca cachea peticiones con Authorization', () => {
		expect(decideCache(get('/icon-192.png', { hasAuthorization: true }), scope)).toBe('bypass');
		expect(decideCache(get('/', { mode: 'navigate', hasAuthorization: true }), scope)).toBe('bypass');
	});
	it('no intercepta WebSocket ni otros orígenes', () => {
		expect(decideCache(get('/api/instances/x/console', { upgrade: 'websocket' }), scope)).toBe('bypass');
		expect(decideCache(get('/icon-192.png', { upgrade: 'websocket' }), scope)).toBe('bypass');
		expect(decideCache({ method: 'GET', url: 'https://otro.example/icon-192.png', mode: 'cors' }, scope)).toBe('bypass');
		expect(decideCache({ method: 'GET', url: 'wss://colmena.example.ts.net/api/x', mode: 'cors' }, scope)).toBe('bypass');
		expect(decideCache({ method: 'GET', url: 'no es una url' }, scope)).toBe('bypass');
	});
	it('los activos con huella y los precacheados salen de la caché', () => {
		expect(decideCache(get('/_app/immutable/chunks/xyz.js'), scope)).toBe('static');
		expect(decideCache(get('/_app/immutable/assets/geist.woff2'), scope)).toBe('static');
		expect(decideCache(get('/icon-192.png'), scope)).toBe('static');
		expect(decideCache(get('/manifest.webmanifest'), scope)).toBe('static');
		expect(decideCache(get('/offline.html'), scope)).toBe('static');
	});
	it('lo que no es esqueleto estático no se cachea: otras rutas, consultas y rutas dinámicas', () => {
		expect(decideCache(get('/algo-dinamico.json'), scope)).toBe('bypass');
		expect(decideCache(get('/icon-192.png?token=1'), scope)).toBe('bypass');
		expect(decideCache(get('/_app/version.json'), scope)).toBe('bypass');
	});
	it('la navegación va red primero (con página de respaldo)', () => {
		expect(decideCache(get('/hoy', { mode: 'navigate' }), scope)).toBe('navigate');
		expect(decideCache(get('/i/k3f9x2m7qa', { mode: 'navigate' }), scope)).toBe('navigate');
	});
});

describe('canStoreResponse', () => {
	it('solo guarda 200 del mismo origen sin señales de ser privada', () => {
		expect(canStoreResponse({ status: 200, type: 'basic' })).toBe(true);
		expect(canStoreResponse({ status: 200, type: 'basic', cacheControl: 'no-cache' })).toBe(true);
		expect(canStoreResponse({ status: 200, type: 'basic', cacheControl: 'public, max-age=31536000, immutable' })).toBe(true);
		expect(canStoreResponse({ status: 404, type: 'basic' })).toBe(false);
		expect(canStoreResponse({ status: 206, type: 'basic' })).toBe(false);
		expect(canStoreResponse({ status: 200, type: 'opaque' })).toBe(false);
		expect(canStoreResponse({ status: 200, type: 'cors' })).toBe(false);
		expect(canStoreResponse({ status: 200, type: 'basic', cacheControl: 'private' })).toBe(false);
		expect(canStoreResponse({ status: 200, type: 'basic', cacheControl: 'No-Store' })).toBe(false);
		expect(canStoreResponse({ status: 200, type: 'basic', hasSetCookie: true })).toBe(false);
	});
});

describe('versión de la caché', () => {
	it('el nombre lleva la versión y solo se borran las cachés viejas de Colmena', () => {
		expect(cacheName('42')).toBe('colmena-shell-42');
		const names = ['colmena-shell-41', 'colmena-shell-42', 'colmena-shell-7', 'otra-app-cache', 'workbox-precache'];
		expect(staleCaches(names, '42')).toEqual(['colmena-shell-41', 'colmena-shell-7']);
		expect(staleCaches(['colmena-shell-42'], '42')).toEqual([]);
	});
	it('acepta rutas sin barra inicial, como las da SvelteKit 3', () => {
		expect(precacheList(['_app/immutable/entry/app.js', '_app/version.json'], ['icon-192.png', 'offline.html', 'marca/x.svg']).sort()).toEqual(['/_app/immutable/entry/app.js', '/icon-192.png', '/offline.html']);
	});
	it('el precacheo incluye los activos con huella y solo los estáticos propios, sin mapas', () => {
		const list = precacheList(
			['/_app/immutable/entry/app.js', '/_app/immutable/chunks/a.js.map', '/_app/version.json'],
			['/icon-192.png', '/offline.html', '/marca/colmena-horizontal-claro.svg', '/robots.txt']
		);
		expect(list.sort()).toEqual(['/_app/immutable/entry/app.js', '/icon-192.png', '/offline.html']);
		expect(list.some((p) => p.startsWith('/api'))).toBe(false);
	});
});

describe('registro del service worker', () => {
	const ok = { secureContext: true, hasServiceWorker: true, doNotTrack: null, optOut: null };
	it('solo en contexto seguro y con soporte', () => {
		expect(shouldRegister(ok)).toBe(true);
		expect(shouldRegister({ ...ok, secureContext: false })).toBe(false);
		expect(shouldRegister({ ...ok, hasServiceWorker: false })).toBe(false);
	});
	it('respeta «no rastrear» y el apagado manual, sin preguntar', () => {
		expect(shouldRegister({ ...ok, doNotTrack: '1' })).toBe(false);
		expect(shouldRegister({ ...ok, doNotTrack: '0' })).toBe(true);
		expect(shouldRegister({ ...ok, optOut: 'off' })).toBe(false);
	});
});

describe('manifest.webmanifest', () => {
	const m = JSON.parse(readFileSync(new URL('../static/manifest.webmanifest', import.meta.url), 'utf8'));
	it('trae los campos de una PWA instalable', () => {
		expect(m.name).toBe('Colmena');
		expect(m.short_name).toBe('Colmena');
		expect(m.display).toBe('standalone');
		expect(m.start_url).toBe('/');
		expect(m.scope).toBe('/');
		expect(m.theme_color).toMatch(/^#[0-9a-f]{6}$/i);
		expect(m.background_color).toMatch(/^#[0-9a-f]{6}$/i);
	});
	it('tiene iconos 192 y 512 y uno maskable, y todos existen', () => {
		const sizes = (m.icons as { sizes: string; purpose?: string; src: string }[]).map((i) => `${i.sizes}:${i.purpose ?? 'any'}`);
		expect(sizes).toContain('192x192:any');
		expect(sizes).toContain('512x512:any');
		expect(sizes).toContain('512x512:maskable');
		for (const i of m.icons as { src: string }[]) expect(() => readFileSync(new URL('../static' + i.src, import.meta.url))).not.toThrow();
	});
	it('el atajo «Hoy» apunta a una ruta de la app dentro del alcance', () => {
		expect(m.shortcuts[0].url).toBe('/hoy');
		expect(m.shortcuts[0].url.startsWith(m.scope)).toBe(true);
	});
});

describe('app.html', () => {
	const html = readFileSync(new URL('../src/app.html', import.meta.url), 'utf8');
	it('declara viewport-fit=cover, modo app de Apple, theme-color y apple-touch-icon', () => {
		expect(html).toContain('viewport-fit=cover');
		expect(html).toContain('apple-mobile-web-app-capable');
		expect(html).toContain('name="theme-color"');
		expect(html).toContain('rel="apple-touch-icon"');
		expect(html).toContain('rel="manifest"');
	});
});

describe('página sin conexión', () => {
	it('dice «Sin conexión con el servidor» y trae botón de reintento', () => {
		const html = readFileSync(new URL('../static/offline.html', import.meta.url), 'utf8');
		expect(html).toContain('Sin conexión con el servidor');
		expect(html).toContain('id="r"');
		expect(html).not.toMatch(/<script>[^<]/); // CSP: nada de scripts en línea
	});
});
