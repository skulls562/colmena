/** Qué enseña el service worker al recibir un aviso (docs/API.md, «Avisos push»). Sin DOM, para poder probarlo. */

export interface Notice {
	title: string;
	body: string;
	/** Los avisos con la misma etiqueta se reemplazan. */
	tag: string;
	/** Página de Colmena que abre. */
	path: string;
}

interface Texts {
	crash: (name: string) => [string, string];
	access: (name: string, player: string, pending: number) => [string, string];
	backup: (name: string) => [string, string];
	test: [string, string];
	other: [string, string];
}

// No salen de i18n para que el service worker no cargue todos los textos de la interfaz.
const TEXTS: Record<'es' | 'en', Texts> = {
	es: {
		crash: (name) => [`${name} se cayó`, 'Abre su consola para ver qué pasó.'],
		access: (name, player, pending) => [`${player} quiere entrar en ${name}`, pending > 1 ? `Hay ${pending} solicitudes esperando.` : 'Acéptala o recházala en «Hoy».'],
		backup: (name) => [`Falló una copia de ${name}`, 'Ábrela para ver el motivo.'],
		test: ['Los avisos funcionan', 'Así te llegarán los de Colmena.'],
		other: ['Colmena', 'Hay novedades en tus servidores.']
	},
	en: {
		crash: (name) => [`${name} crashed`, 'Open its console to see what happened.'],
		access: (name, player, pending) => [`${player} wants to join ${name}`, pending > 1 ? `${pending} requests are waiting.` : 'Accept or reject it in “Today”.'],
		backup: (name) => [`A backup of ${name} failed`, 'Open it to see why.'],
		test: ['Notifications work', 'This is how Colmena will notify you.'],
		other: ['Colmena', 'There is news about your servers.']
	}
};

const text = (v: unknown): string => (typeof v === 'string' ? v : '');

/** Siempre devuelve algo: el navegador (sobre todo en iPhone) retira el permiso si llega un aviso y no se enseña nada. */
export function readNotice(raw: string | undefined): Notice {
	let m: Record<string, unknown> = {};
	try {
		const v: unknown = JSON.parse(raw ?? '');
		if (v && typeof v === 'object') m = v as Record<string, unknown>;
	} catch {
		/* ilegible: el aviso genérico */
	}
	const words = TEXTS[m.lang === 'en' ? 'en' : 'es'];
	const id = /^[a-z0-9]{1,32}$/.test(text(m.instance)) ? text(m.instance) : '';
	const name = text(m.name) || 'Colmena';
	const make = ([title, body]: [string, string], path: string): Notice => ({ title, body, tag: `${text(m.kind)}-${id}`, path });
	if (id && m.kind === 'crash') return make(words.crash(name), `/i/${id}`);
	if (id && m.kind === 'access') return make(words.access(name, text(m.player) || '?', Number(m.pending) || 0), '/hoy');
	if (id && m.kind === 'backup') return make(words.backup(name), `/i/${id}?tab=copias`);
	if (m.kind === 'test') return make(words.test, '/cuenta');
	return make(words.other, '/hoy');
}
