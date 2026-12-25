import { intlLocale, t } from './i18n/index';

export function formatMb(mb: number): string {
	if (mb >= 1024) {
		const g = mb / 1024;
		return `${Number.isInteger(g) ? g : g.toFixed(1)} GB`;
	}
	return `${Math.round(mb)} MB`;
}

/** 0 significa «sin límite» en la API. */
export function formatLimit(mb: number, none = t('common.noLimit')): string {
	return mb > 0 ? formatMb(mb) : none;
}

export function formatPercent(v: number): string {
	return `${Math.round(v)}%`;
}

export function formatClock(ts: number): string {
	const d = new Date(ts);
	const p = (n: number) => String(n).padStart(2, '0');
	return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

export function slugify(s: string): string {
	return s
		.normalize('NFD')
		.replace(/[\u0300-\u036f]/g, '')
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, '-')
		.replace(/^-+|-+$/g, '')
		.slice(0, 40);
}

export function parseTags(input: string): string[] {
	return [...new Set(input.split(/[,\n]/).map((t) => t.trim().toLowerCase()).filter(Boolean))].slice(0, 8);
}

/** Añade una línea a un búfer acotado sin mutar el original. */
export function pushCapped<T>(buf: readonly T[], item: T, cap: number): T[] {
	const next = buf.length >= cap ? buf.slice(buf.length - cap + 1) : buf.slice();
	next.push(item);
	return next;
}

/** Tamaño de archivo con unidades de 1024 (1,5 MB, 320 KB). */
export function formatBytes(n: number): string {
	if (!(n > 0)) return '0 B';
	const u = ['B', 'KB', 'MB', 'GB', 'TB'];
	const i = Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1024)));
	const v = n / 1024 ** i;
	return `${v >= 100 || i === 0 ? Math.round(v) : v.toLocaleString(intlLocale(), { minimumFractionDigits: 1, maximumFractionDigits: 1 })} ${u[i]}`;
}
export const fileSizeMb = (n: number) => Math.ceil(n / (1024 * 1024));

export function formatDateTime(iso: string | number, tz?: string): string {
	const d = new Date(iso);
	if (Number.isNaN(d.getTime())) return '';
	try {
		return d.toLocaleString(intlLocale(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', timeZone: tz || undefined });
	} catch {
		return d.toLocaleString(intlLocale(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
	}
}

/** «hace 5 min» / «5 min ago»; futuro: «en 5 min» / «in 5 min». Usa Intl con el idioma de la interfaz. */
export function relativeTime(iso: string | number, now: number = Date.now()): string {
	const ms = new Date(iso).getTime();
	if (Number.isNaN(ms)) return '';
	const diff = Math.round((ms - now) / 1000);
	const abs = Math.abs(diff);
	const rtf = new Intl.RelativeTimeFormat(intlLocale(), { numeric: 'auto', style: 'short' });
	if (abs < 5) return rtf.format(0, 'second');
	const sign = diff < 0 ? -1 : 1;
	if (abs < 60) return rtf.format(sign * abs, 'second');
	if (abs < 3600) return rtf.format(sign * Math.round(abs / 60), 'minute');
	if (abs < 86400) return rtf.format(sign * Math.round(abs / 3600), 'hour');
	return rtf.format(sign * Math.round(abs / 86400), 'day');
}
