/**
 * Registro del service worker. Solo en contexto seguro (HTTPS o localhost), nunca si la persona pidió «no rastrear»
 * (DNT) o lo apagó a mano (`localStorage['colmena.pwa'] = 'off'`), y sin preguntar nada.
 * Las actualizaciones no recargan solas: avisan y esperan a que la persona pulse «Recargar».
 */

export const SW_URL = '/service-worker.js';
export const PWA_OPT_OUT_KEY = 'colmena.pwa';

export interface RegisterEnv {
	secureContext: boolean;
	hasServiceWorker: boolean;
	doNotTrack: string | null | undefined;
	optOut: string | null | undefined;
}

export function shouldRegister(env: RegisterEnv): boolean {
	if (!env.secureContext || !env.hasServiceWorker) return false;
	if (env.doNotTrack === '1' || env.doNotTrack === 'yes') return false;
	if (env.optOut === 'off') return false;
	return true;
}

export interface UpdateHandle {
	/** Activa la versión que espera y recarga cuando ya manda. Solo se llama tras un clic. */
	apply: () => void;
}

/** Lee el entorno del navegador (separado para poder probar `shouldRegister` sin DOM). */
export function currentEnv(): RegisterEnv {
	const optOut = (() => {
		try {
			return localStorage.getItem(PWA_OPT_OUT_KEY);
		} catch {
			return null;
		}
	})();
	return {
		secureContext: typeof window !== 'undefined' && window.isSecureContext === true,
		hasServiceWorker: typeof navigator !== 'undefined' && 'serviceWorker' in navigator,
		doNotTrack: typeof navigator === 'undefined' ? null : navigator.doNotTrack,
		optOut
	};
}

/** Registra el worker (o devuelve el que ya está). `null` si no se puede o no se quiere. */
export async function openWorker(): Promise<ServiceWorkerRegistration | null> {
	if (!shouldRegister(currentEnv())) return null;
	try {
		return await navigator.serviceWorker.register(SW_URL, { scope: '/', updateViaCache: 'none' });
	} catch {
		return null; // sin worker la interfaz funciona igual
	}
}

/**
 * Registra el worker y llama a `onUpdate` cuando hay una versión nueva esperando (y ya hay otra en uso).
 * Devuelve `null` si no se registró.
 */
export async function registerWorker(onUpdate: (h: UpdateHandle) => void): Promise<ServiceWorkerRegistration | null> {
	const reg = await openWorker();
	if (!reg) return null;
	const announce = (w: ServiceWorker) =>
		onUpdate({
			apply() {
				navigator.serviceWorker.addEventListener('controllerchange', () => location.reload(), { once: true });
				w.postMessage({ type: 'SKIP_WAITING' });
			}
		});
	// Ya había una versión nueva esperando al abrir la página.
	if (reg.waiting && navigator.serviceWorker.controller) announce(reg.waiting);
	reg.addEventListener('updatefound', () => {
		const w = reg.installing;
		w?.addEventListener('statechange', () => {
			if (w.state === 'installed' && navigator.serviceWorker.controller) announce(w);
		});
	});
	// Busca versiones nuevas al volver a la pestaña, como mucho una vez cada hora.
	let last = Date.now();
	document.addEventListener('visibilitychange', () => {
		if (document.visibilityState !== 'visible' || Date.now() - last < 3_600_000) return;
		last = Date.now();
		reg.update().catch(() => {});
	});
	return reg;
}
