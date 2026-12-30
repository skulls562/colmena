import { t } from './i18n';
import type { Matcher } from './search';
import type { LogLevel, LogLine } from './types';

// chat, command y system se comportan como info: se ven desde «Info» hacia arriba.
export const LEVEL_RANK: Record<LogLevel, number> = { debug: 0, info: 1, chat: 1, command: 1, system: 1, warn: 2, error: 3 };
export type MinLevel = 'all' | 'info' | 'warn' | 'error';
const MIN_RANK: Record<MinLevel, number> = { all: 0, info: 1, warn: 2, error: 3 };

export const MAX_BUFFER = 3000;
export const MAX_RENDER = 1000;
export const LIVE_TTL_MS = 15 * 60_000;

export function filterLines(lines: readonly LogLine[], minLevel: MinLevel, matcher: Matcher): LogLine[] {
	const min = MIN_RANK[minLevel];
	if (min === 0 && matcher.empty) return lines as LogLine[];
	return lines.filter((l) => LEVEL_RANK[l.level] >= min && matcher.test(l.text));
}

export function countLevels(lines: readonly LogLine[]): Record<LogLevel, number> {
	const c: Record<LogLevel, number> = { debug: 0, info: 0, chat: 0, command: 0, system: 0, warn: 0, error: 0 };
	for (const l of lines) c[l.level]++;
	return c;
}

/** Última ventana a pintar, para que el DOM no crezca con el búfer. */
export function tailWindow<T>(items: readonly T[], size = MAX_RENDER): T[] {
	return items.length > size ? items.slice(items.length - size) : (items as T[]);
}

export function isNearBottom(scrollHeight: number, scrollTop: number, clientHeight: number, slack = 24): boolean {
	return scrollHeight - scrollTop - clientHeight <= slack;
}

/** ¿Caducó la vista en vivo? */
export function liveExpired(startedAt: number, now: number, ttl = LIVE_TTL_MS): boolean {
	return now - startedAt >= ttl;
}

/** Texto breve para lectores de pantalla: resume en vez de leer cada línea. */
export function summarizeNew(added: readonly LogLine[]): { total: number; warn: number; error: number } {
	let warn = 0;
	let error = 0;
	for (const l of added) {
		if (l.level === 'warn') warn++;
		else if (l.level === 'error') error++;
	}
	return { total: added.length, warn, error };
}

/** Lo que se lee en voz alta de las líneas nuevas; cada cuenta lleva su propio singular. */
export function announceText(s: ReturnType<typeof summarizeNew>): string {
	if (!s.total) return '';
	return t('console.announce', { lines: t('console.nLines', { n: s.total }), warnings: t('console.nWarnings', { n: s.warn }), errors: t('console.nErrors', { n: s.error }) });
}
