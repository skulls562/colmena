import type { LogLine } from '../types';

/** Una línea del registro, o varias iguales juntas (`count` > 1). */
export interface LogGroup {
	/** Id de la primera línea del grupo (estable mientras el grupo exista). */
	id: number;
	first: LogLine;
	last: LogLine;
	count: number;
}

/** Quita lo que cambia entre líneas «iguales»: la hora del prefijo y los números (ms de retraso, coordenadas…). */
export function normalizeLine(text: string): string {
	return text
		.replace(/^\[[0-9:. -]+(?:\s+[A-Za-z]+)?\](?:\s*\[[^\]]*\])?:?\s*/, '')
		.replace(/-?\d+(?:[.,]\d+)?/g, '#')
		.replace(/\s+/g, ' ')
		.trim();
}

/** Los avisos y errores se repiten entre otras líneas; el chat y los comandos nunca se agrupan. */
const SPREAD_LEVELS = new Set(['warn', 'error']);
const NEVER = new Set(['chat', 'command']);
export const GROUP_WINDOW = 25;

/**
 * Agrupa líneas repetidas sin tocar el original. Dos reglas:
 * 1. iguales y seguidas (mismo nivel y texto normalizado) se funden siempre;
 * 2. avisos y errores iguales a uno de los últimos `window` grupos se funden con él aunque haya líneas en medio.
 */
export function groupLines(lines: readonly LogLine[], window = GROUP_WINDOW): LogGroup[] {
	const groups: LogGroup[] = [];
	const keys: string[] = [];
	for (const l of lines) {
		const key = NEVER.has(l.level) ? `#${l.id}` : `${l.level}|${normalizeLine(l.text)}`;
		const lastIdx = groups.length - 1;
		let hit = lastIdx >= 0 && keys[lastIdx] === key ? lastIdx : -1;
		if (hit < 0 && SPREAD_LEVELS.has(l.level)) {
			for (let i = lastIdx - 1; i >= 0 && i >= lastIdx - window; i--) {
				if (keys[i] === key) {
					hit = i;
					break;
				}
			}
		}
		if (hit >= 0) {
			const g = groups[hit];
			groups[hit] = { ...g, last: l, count: g.count + 1 };
		} else {
			groups.push({ id: l.id, first: l, last: l, count: 1 });
			keys.push(key);
		}
	}
	return groups;
}

/** El texto sin el prefijo `[12:00:01 INFO]: ` del servidor: la interfaz ya muestra su propia hora y marca de nivel. */
export function displayText(text: string): string {
	return text.replace(/^\[[0-9:.]+\s+[A-Za-z]+\](?:\s*\[[^\]]*\])?:\s*/, '');
}
