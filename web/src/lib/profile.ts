import type { User } from './types';

/** El nombre que se enseña de adorno; para confirmar o anotar se usa siempre `username`. */
export const shownName = (u: User | null | undefined): string => u?.profile?.display_name || u?.username || '';

/** Dónde abrir al entrar. */
export function homePath(u: User | null | undefined): string {
	if (u?.totp.required && !u.totp.enabled) return '/cuenta';
	const home = u?.profile?.home ?? '';
	if (home === 'today') return '/hoy';
	if (home.startsWith('instance:')) return `/i/${encodeURIComponent(home.slice('instance:'.length))}`;
	return '/';
}
