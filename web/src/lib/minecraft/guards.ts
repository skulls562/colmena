/** Comprobaciones pequeñas de las pantallas de actualizar, probar y medir. Aparte para poder probarlas sin pantalla. */

import { t } from '../i18n';

const SPARK_ORIGIN = 'https://spark.lucko.me/';

/** El enlace de un informe solo se pinta si es de spark.lucko.me por https: el servidor lo da, pero viene de un tercero. */
export function safeSparkLink(href: unknown): string | null {
	if (typeof href !== 'string' || !href.startsWith(SPARK_ORIGIN)) return null;
	try {
		const u = new URL(href);
		return u.protocol === 'https:' && u.hostname === 'spark.lucko.me' && !u.username && !u.password ? u.href : null;
	} catch {
		return null;
	}
}

export interface RevertInput {
	title: string;
	created_at: string;
	revert_note: string;
	changed: boolean;
}

/** Fecha corta y fija para el cuerpo de la confirmación (el servidor da el momento en UTC). */
const day = (iso: string) => (Number.isNaN(Date.parse(iso)) ? '' : new Date(iso).toISOString().slice(0, 16).replace('T', ' ') + ' UTC');

/**
 * Qué se pide al deshacer: el cuerpo es la nota que manda el servidor (qué se pierde) con título y fecha, y si el cambio tocó
 * los archivos —y con ellos el mundo— hay que escribir el nombre de la instancia.
 */
export function revertConfirmation(u: RevertInput, instanceName: string, fallback: string): { head: string; body: string; requireText: string } {
	const when = day(u.created_at);
	const title = t('common.quoted', { text: u.title });
	const head = when ? `${title} · ${when}` : title;
	return { head, body: `${head}. ${u.revert_note.trim() || fallback}`, requireText: u.changed ? instanceName : '' };
}

/** Puerto de una copia de prueba: vacío es «automático»; si no, un entero de 1024 a 65535. */
export function parseStagingPort(raw: string | number): { ok: true; port: number | null } | { ok: false } {
	const s = String(raw ?? '').trim();
	if (!s) return { ok: true, port: null };
	if (!/^\d{1,5}$/.test(s)) return { ok: false };
	const n = Number(s);
	return n >= 1024 && n <= 65535 ? { ok: true, port: n } : { ok: false };
}

/** Estado de la ficha de invitar al cerrar el diálogo: sin ficha (y con ella el código de invitación), sin error y sin etiqueta. */
export function clearInvite(): { card: null; error: null; label: string } {
	return { card: null, error: null, label: '' };
}
