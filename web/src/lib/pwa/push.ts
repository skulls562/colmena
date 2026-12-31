/**
 * Avisos push de este navegador. Apagados hasta que la persona pulsa «Activar»; entonces se recuerda aquí de qué cuenta
 * son, para que otra persona que entre en el mismo navegador ni los herede ni los reciba.
 */
import { api, MOCK } from '../api';
import { getLocale, t } from '../i18n';
import { openWorker } from './register';

export const PUSH_OWNER_KEY = 'colmena.push';

export type PushState =
	| 'insecure' // sin HTTPS
	| 'install' // iPhone o iPad: solo con la app en la pantalla de inicio
	| 'unsupported'
	| 'worker' // el navegador no deja cargar el service worker: casi siempre, un certificado en el que no confía
	| 'blocked' // la persona negó el permiso
	| 'off'
	| 'on';

export interface PushEnv {
	secure: boolean;
	hasPush: boolean;
	ios: boolean;
	worker: boolean;
	permission: string;
	subscribed: boolean;
}

export function pushState(e: PushEnv): PushState {
	if (!e.secure) return 'insecure';
	if (!e.hasPush) return e.ios ? 'install' : 'unsupported';
	if (!e.worker) return 'worker';
	if (e.permission === 'denied') return 'blocked';
	return e.subscribed && e.permission === 'granted' ? 'on' : 'off';
}

/** El iPad se presenta como un Mac, pero con pantalla táctil. */
export const isIOS = (userAgent: string, touchPoints: number): boolean => /iPhone|iPad|iPod/.test(userAgent) || (/Macintosh/.test(userAgent) && touchPoints > 1);

export function keyBytes(key: string): Uint8Array<ArrayBuffer> {
	const bin = atob(key.replace(/-/g, '+').replace(/_/g, '/'));
	return Uint8Array.from(bin, (c) => c.charCodeAt(0));
}

export function sameKey(a: ArrayBuffer | null | undefined, b: Uint8Array): boolean {
	const x = new Uint8Array(a ?? new ArrayBuffer(0));
	return x.length === b.length && x.every((v, i) => v === b[i]);
}

const hasPush = () => typeof window !== 'undefined' && 'PushManager' in window && 'Notification' in window && 'serviceWorker' in navigator;

function owner(): string {
	try {
		return localStorage.getItem(PUSH_OWNER_KEY) ?? '';
	} catch {
		return '';
	}
}
function setOwner(id: string) {
	try {
		if (id) localStorage.setItem(PUSH_OWNER_KEY, id);
		else localStorage.removeItem(PUSH_OWNER_KEY);
	} catch {
		/* sin almacenamiento: habrá que activarlos en cada visita */
	}
}

/** Lo que ya hay en este navegador, sin registrar ni pedir nada. */
async function current(): Promise<PushSubscription | null> {
	if (!hasPush()) return null;
	const reg = await navigator.serviceWorker.getRegistration();
	return (await reg?.pushManager?.getSubscription()) ?? null;
}

export async function readPushState(userId: string): Promise<PushState> {
	const supported = hasPush();
	const worker = window.isSecureContext && supported ? await openWorker() : null;
	return pushState({
		secure: window.isSecureContext,
		hasPush: supported,
		ios: isIOS(navigator.userAgent, navigator.maxTouchPoints),
		worker: !!worker,
		permission: supported ? Notification.permission : 'default',
		subscribed: owner() === userId && !!(await worker?.pushManager.getSubscription())
	});
}

/** Pone al día la suscripción de este navegador en Colmena. Lanza si no se pudo. */
async function subscribe(): Promise<void> {
	if (!(await openWorker())) throw new Error(t('push.noWorker'));
	const { pushManager } = await navigator.serviceWorker.ready;
	const key = keyBytes(await api.pushKey());
	let sub = await pushManager.getSubscription();
	if (sub && !sameKey(sub.options.applicationServerKey, key)) {
		// Colmena estrenó clave (otra instalación o se borró session.key): la de antes ya no sirve.
		await sub.unsubscribe();
		sub = null;
	}
	sub ??= await pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key });
	const { keys } = sub.toJSON();
	await api.putPush({ endpoint: sub.endpoint, keys: { p256dh: keys?.p256dh ?? '', auth: keys?.auth ?? '' }, lang: getLocale() });
}

/** Solo tras un clic: pide el permiso y activa los avisos para esta cuenta. */
export async function enablePush(userId: string): Promise<void> {
	if ((await Notification.requestPermission()) !== 'granted') return;
	try {
		await subscribe();
		setOwner(userId);
	} catch (e) {
		await forget();
		throw e;
	}
}

async function forget(): Promise<void> {
	setOwner('');
	await (await current())?.unsubscribe();
}

/** Apaga los avisos aquí. Aunque Colmena no conteste, sin suscripción no llega nada y ella la olvida al primer rechazo. */
export async function disablePush(): Promise<void> {
	setOwner(''); // lo primero: si algo de esto se corta, syncPush lo termina al volver a entrar
	try {
		const sub = await current();
		if (sub) await api.deletePush(sub.endpoint).catch(() => {});
		await forget();
	} catch {
		/* un navegador que no deja ni mirar tampoco tiene avisos */
	}
}

export async function testPush(): Promise<void> {
	await api.testPush((await current())?.endpoint ?? '');
}

/** Al entrar una cuenta: renueva sus avisos si los tenía aquí, y quita los de otra. Nunca los activa por primera vez. */
export async function syncPush(userId: string): Promise<void> {
	if (MOCK) return;
	try {
		if (owner() !== userId) await forget();
		else if (hasPush() && Notification.permission === 'granted') await subscribe();
	} catch {
		/* sin red o sin permiso: se vuelve a intentar la próxima vez */
	}
}
