// Service worker de Colmena (hecho a mano, sin librerías). La lógica de decisión vive en
// src/lib/pwa/cachePolicy.ts, que se prueba aparte. Nunca guarda /api, WebSocket ni nada con datos del usuario.
// También enseña los avisos push; pedir el permiso y activarlos es cosa de src/lib/pwa/push.ts.
import { version } from '$app/env';
import { assets, immutable } from '$app/manifest';
import { self } from '$app/service-worker';
import { cacheName, canStoreResponse, decideCache, OFFLINE_PATH, precacheList, staleCaches } from '../lib/pwa/cachePolicy';
import { readNotice } from '../lib/pwa/notices';

const CACHE = cacheName(version);
const PRECACHE = precacheList(
	immutable.map((f) => f.path),
	assets.map((f) => f.path)
);
const PRECACHED = new Set(PRECACHE);

self.addEventListener('install', (event) => {
	// Sin skipWaiting aquí: la versión nueva espera a que la persona pulse «Recargar» (mensaje SKIP_WAITING).
	event.waitUntil(caches.open(CACHE).then((c) => c.addAll(PRECACHE)));
});

self.addEventListener('activate', (event) => {
	event.waitUntil(
		(async () => {
			for (const name of staleCaches(await caches.keys(), version)) await caches.delete(name);
			await self.clients.claim();
		})()
	);
});

self.addEventListener('message', (event) => {
	if (event.data?.type === 'SKIP_WAITING') self.skipWaiting();
});

self.addEventListener('push', (event) => {
	const n = readNotice(event.data?.text());
	// renotify: uno nuevo sobre lo mismo reemplaza al anterior, pero también suena. TypeScript aún no lo conoce.
	const options = { body: n.body, tag: n.tag, renotify: true, icon: '/icon-192.png', data: n.path };
	event.waitUntil(self.registration.showNotification(n.title, options));
});

self.addEventListener('notificationclick', (event) => {
	event.notification.close();
	// Una ventana nueva y no la que esté abierta: podría tener un archivo a medio editar.
	event.waitUntil(self.clients.openWindow(event.notification.data));
});

self.addEventListener('fetch', (event) => {
	const req = event.request;
	const decision = decideCache(
		{
			method: req.method,
			url: req.url,
			mode: req.mode,
			hasAuthorization: req.headers.has('authorization'),
			upgrade: req.headers.get('upgrade')
		},
		{ origin: self.location.origin, precached: PRECACHED }
	);
	if (decision === 'bypass') return; // el navegador lo resuelve como si no hubiera worker
	if (decision === 'navigate') event.respondWith(navigate(req));
	else event.respondWith(fromCache(req));
});

async function navigate(req: Request): Promise<Response> {
	try {
		return await fetch(req);
	} catch {
		const cached = await (await caches.open(CACHE)).match(OFFLINE_PATH);
		return cached ?? new Response(self.navigator.language.startsWith('en') ? 'Cannot reach Colmena' : 'Sin conexión con Colmena', { status: 503, headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
	}
}

async function fromCache(req: Request): Promise<Response> {
	const cache = await caches.open(CACHE);
	const hit = await cache.match(req);
	if (hit) return hit;
	const res = await fetch(req);
	if (canStoreResponse({ status: res.status, type: res.type, cacheControl: res.headers.get('cache-control'), hasSetCookie: res.headers.has('set-cookie') })) {
		cache.put(req, res.clone()).catch(() => {});
	}
	return res;
}
