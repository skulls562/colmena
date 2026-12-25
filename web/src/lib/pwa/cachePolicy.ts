/**
 * Decisión de caché del service worker, como funciones puras (sin `self`, sin `caches`) para poder probarla.
 *
 * Regla de oro: el service worker NUNCA guarda datos del usuario. Solo se cachea el esqueleto estático de la
 * interfaz (JS/CSS con huella, fuentes, iconos, el manifiesto y la página «sin conexión»). Todo lo demás pasa
 * directo a la red: `/api/**`, cualquier método que no sea GET, cualquier petición con `Authorization`, otros
 * orígenes y los WebSocket.
 */

export type CacheDecision =
	| 'bypass' // no tocar: que el navegador lo resuelva solo, sin caché del worker
	| 'navigate' // red primero; sin red, la página de respaldo
	| 'static'; // activo estático precacheado o con huella: de la caché, y si falta, de la red

export interface RequestInfo {
	method: string;
	url: string;
	/** `request.mode` (`navigate`, `cors`, `same-origin`, `no-cors`). */
	mode?: string;
	/** `request.headers.has('authorization')`. */
	hasAuthorization?: boolean;
	/** `request.headers.get('upgrade')`. */
	upgrade?: string | null;
}

export interface WorkerScope {
	/** Origen del propio service worker (`self.location.origin`). */
	origin: string;
	/** Rutas exactas precacheadas (`/_app/immutable/...`, `/icon-192.png`, ...). */
	precached: ReadonlySet<string>;
}

/** Rutas del servidor que nunca se cachean ni se interceptan: la API y los WebSocket cuelgan de `/api`. */
export const NEVER_CACHE_PREFIXES = ['/api'] as const;

/** Carpeta de los activos con huella de contenido que genera SvelteKit: cambian de nombre al cambiar de contenido. */
export const IMMUTABLE_PREFIX = '/_app/immutable/';

/** Página de respaldo sin conexión (estática, sin datos del usuario). */
export const OFFLINE_PATH = '/offline.html';

const isApiPath = (pathname: string): boolean => NEVER_CACHE_PREFIXES.some((p) => pathname === p || pathname.startsWith(`${p}/`));

export function decideCache(req: RequestInfo, scope: WorkerScope): CacheDecision {
	if (req.method.toUpperCase() !== 'GET') return 'bypass';
	if (req.hasAuthorization) return 'bypass';
	if (req.upgrade) return 'bypass';
	let url: URL;
	try {
		url = new URL(req.url);
	} catch {
		return 'bypass';
	}
	if (url.origin !== scope.origin) return 'bypass';
	if (url.protocol !== 'http:' && url.protocol !== 'https:') return 'bypass';
	if (isApiPath(url.pathname)) return 'bypass';
	// Una consulta (`?token=...`) es señal de algo dinámico: tampoco se cachea.
	if (req.mode === 'navigate') return 'navigate';
	if (url.search) return 'bypass';
	if (url.pathname.startsWith(IMMUTABLE_PREFIX) || scope.precached.has(url.pathname)) return 'static';
	return 'bypass';
}

export interface ResponseInfo {
	status: number;
	/** `response.type` (`basic` = mismo origen, sin redirecciones opacas). */
	type: string;
	cacheControl?: string | null;
	hasSetCookie?: boolean;
}

/** ¿Se puede guardar esta respuesta? Solo 200 del propio origen y sin señales de ser privada. */
export function canStoreResponse(res: ResponseInfo): boolean {
	if (res.status !== 200 || res.type !== 'basic') return false;
	if (res.hasSetCookie) return false;
	const cc = (res.cacheControl ?? '').toLowerCase();
	return !/\b(no-store|private)\b/.test(cc);
}

/** Nombre de la caché ligado a la versión de la app: al cambiar `version`, la anterior se borra al activar. */
export const CACHE_PREFIX = 'colmena-shell-';
export const cacheName = (version: string): string => `${CACHE_PREFIX}${version}`;

/** Cachés de Colmena que sobran: las del prefijo propio con otra versión. Nunca toca cachés ajenas. */
export function staleCaches(names: readonly string[], version: string): string[] {
	const keep = cacheName(version);
	return names.filter((n) => n.startsWith(CACHE_PREFIX) && n !== keep);
}

/**
 * Qué se precachea: los activos de la compilación (con huella) y unos pocos estáticos propios.
 * Se excluye lo que no hace falta para pintar la interfaz (capturas de marca, mapas de fuentes...).
 */
export const STATIC_SHELL = [OFFLINE_PATH, '/offline.js', '/manifest.webmanifest', '/icon.svg', '/icon-192.png', '/icon-512.png', '/icon-maskable-512.png', '/apple-touch-icon.png', '/favicon.ico'] as const;

/** SvelteKit 3 da las rutas sin barra inicial (`_app/immutable/...`); aquí siempre llevan una. */
export const asPath = (p: string): string => `/${p.replace(/^\/+/, '')}`;

export function precacheList(build: readonly string[], files: readonly string[]): string[] {
	const staticOk = new Set<string>(STATIC_SHELL);
	const out = new Set<string>();
	for (const raw of build) {
		const p = asPath(raw);
		if (p.startsWith(IMMUTABLE_PREFIX) && !p.endsWith('.map')) out.add(p);
	}
	for (const raw of files) {
		const p = asPath(raw);
		if (staticOk.has(p)) out.add(p);
	}
	return [...out];
}
