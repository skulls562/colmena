import { describe, expect, it } from 'vitest';
import { countLevels, filterLines, isNearBottom, liveExpired, LIVE_TTL_MS, summarizeNew, tailWindow } from '../src/lib/consoleLogic';
import { formatMb, parseTags, pushCapped, slugify } from '../src/lib/format';
import { createMatcher } from '../src/lib/search';
import type { LogLine } from '../src/lib/types';

const L = (id: number, level: LogLine['level'], text: string): LogLine => ({ id, ts: id, level, text });
const lines = [L(0, 'debug', 'chunk 1'), L(1, 'info', 'Marina joined'), L(2, 'warn', "Can't keep up"), L(3, 'error', 'crash!'), L(4, 'info', 'Tomas left')];
const off = createMatcher('', { caseSensitive: false, regex: false });

describe('consola', () => {
	it('filtra por nivel mínimo', () => {
		expect(filterLines(lines, 'warn', off).map((l) => l.id)).toEqual([2, 3]);
		expect(filterLines(lines, 'info', off).map((l) => l.id)).toEqual([1, 2, 3, 4]);
		expect(filterLines(lines, 'all', off)).toHaveLength(5);
	});
	it('chat, comandos y avisos de Colmena cuentan como info', () => {
		const extra = [L(7, 'chat', '<ana> hola'), L(8, 'command', 'say x'), L(9, 'system', 'aviso')];
		expect(filterLines(extra, 'info', off)).toHaveLength(3);
		expect(filterLines(extra, 'warn', off)).toHaveLength(0);
	});
	it('combina nivel y búsqueda', () => {
		const m = createMatcher('joined|left', { caseSensitive: false, regex: true });
		expect(filterLines(lines, 'info', m).map((l) => l.id)).toEqual([1, 4]);
	});
	it('cuenta niveles y resume lo nuevo', () => {
		expect(countLevels(lines)).toEqual({ debug: 1, info: 2, chat: 0, command: 0, system: 0, warn: 1, error: 1 });
		expect(summarizeNew(lines)).toEqual({ total: 5, warn: 1, error: 1 });
	});
	it('tailWindow conserva el final', () => {
		expect(tailWindow([1, 2, 3, 4, 5], 2)).toEqual([4, 5]);
		expect(tailWindow([1, 2], 5)).toEqual([1, 2]);
	});
	it('detecta si el scroll está al final (con margen)', () => {
		expect(isNearBottom(1000, 600, 400)).toBe(true);
		expect(isNearBottom(1000, 590, 400)).toBe(true);
		expect(isNearBottom(1000, 300, 400)).toBe(false);
	});
	it('caducidad de la vista en vivo', () => {
		expect(liveExpired(0, LIVE_TTL_MS - 1)).toBe(false);
		expect(liveExpired(0, LIVE_TTL_MS)).toBe(true);
	});
});

describe('format', () => {
	it('pushCapped no muta y respeta el tope', () => {
		const a = [1, 2, 3];
		const b = pushCapped(a, 4, 3);
		expect(a).toEqual([1, 2, 3]);
		expect(b).toEqual([2, 3, 4]);
		expect(pushCapped([], 1, 3)).toEqual([1]);
	});
	it('formatMb', () => {
		expect(formatMb(512)).toBe('512 MB');
		expect(formatMb(2048)).toBe('2 GB');
		expect(formatMb(2840)).toBe('2.8 GB');
	});
	it('parseTags limpia, deduplica y limita', () => {
		expect(parseTags(' Amigos, survival ,amigos,, ')).toEqual(['amigos', 'survival']);
		expect(parseTags(Array.from({ length: 20 }, (_, i) => `t${i}`).join(','))).toHaveLength(8);
	});
	it('slugify', () => expect(slugify('Supervivencia: ¡Año 2!')).toBe('supervivencia-ano-2'));
});
