/**
 * Qué se enseña en «Mi cuenta» según el caso (tabla en docs/DISENO.md). Solo decide lo que se ve: quién puede hacer qué
 * lo sigue mandando el servidor.
 */
import type { CloudStatus } from './types';

export type AccountTab = 'perfil' | 'seguridad' | 'conexiones' | 'avisos';
export const ACCOUNT_TABS: readonly AccountTab[] = ['perfil', 'seguridad', 'conexiones', 'avisos'];

/** La sección que pide la dirección; null si no pide ninguna. */
export function tabFromUrl(url: { searchParams: Pick<URLSearchParams, 'get' | 'has'>; hash: string }): AccountTab | null {
	const q = url.searchParams;
	const wanted = ACCOUNT_TABS.find((t) => t === q.get('seccion'));
	if (wanted) return wanted;
	// Vueltas de Google y enlaces del aviso de la nube.
	if (q.has('google') || q.has('conectar')) return 'conexiones';
	return url.hash === '#avisos' ? 'avisos' : null;
}

export type Recovery = 'recover.mail' | 'recover.noSmtp' | 'recover.unverified' | 'recover.noEmail';
export type Terminal = 'recover.terminalOwner' | 'recover.terminalOther';

/** Cómo se recupera la contraseña de esta cuenta; `terminal` es el camino que queda cuando el correo no sirve. */
export function recovery(user: { username: string; email_verified?: boolean }, mail: boolean, owner: boolean): { why: Recovery; terminal: Terminal | null } {
	const why: Recovery = !user.username.includes('@') ? 'recover.noEmail' : !user.email_verified ? 'recover.unverified' : mail ? 'recover.mail' : 'recover.noSmtp';
	return { why, terminal: why === 'recover.mail' ? null : owner ? 'recover.terminalOwner' : 'recover.terminalOther' };
}

export type GoogleView = 'linked' | 'linked-off' | 'link' | 'off';
export function googleView(available: boolean, linked: boolean): GoogleView {
	if (linked) return available ? 'linked' : 'linked-off';
	return available ? 'link' : 'off';
}

/** Qué pide el aviso del inicio sobre la nube propia. */
export function cloudNotice(s: CloudStatus): 'hidden' | 'connect' | 'nogoogle' | 'key' {
	if (s.drive !== 'ok') return s.google || s.dropbox || s.onedrive ? 'connect' : 'nogoogle';
	return s.key === 'ready' ? 'hidden' : 'key';
}

/** `picker`: este navegador está en el equipo y se puede elegir la cuenta sin credencial de código. */
export function cloudParts(s: CloudStatus, picker: boolean) {
	const drive = s.google || picker;
	const connect = drive || s.dropbox || s.onedrive;
	return {
		drive,
		connect,
		// Sin Drive, sin clave y sin forma de conectarlo, crear una clave no sirve de nada.
		key: connect || s.drive !== 'off' || s.key !== 'none',
		copies: s.drive === 'ok' && s.key === 'ready'
	};
}
