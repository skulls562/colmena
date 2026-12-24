import { describe, expect, it } from 'vitest';
import { displayText, groupLines, normalizeLine } from '../src/lib/minecraft/grouping';
import type { LogLine } from '../src/lib/types';

const L = (id: number, level: LogLine['level'], text: string): LogLine => ({ id, ts: id * 1000, level, text });
const CANT = (ms: number) => `[12:00:01 WARN]: Can't keep up! Is the server overloaded? Running ${ms}ms behind, skipping 4 tick(s)`;

describe('normalizeLine', () => {
	it('quita la hora del prefijo y los números', () => {
		expect(normalizeLine(CANT(2512))).toBe(normalizeLine(CANT(4100).replace('12:00:01', '12:03:44')));
		expect(normalizeLine('[12:00:01 INFO]: Tomas joined the game')).toBe('Tomas joined the game');
	});
	it('textos distintos siguen siendo distintos', () => {
		expect(normalizeLine('[12:00:01 INFO]: Tomas joined')).not.toBe(normalizeLine('[12:00:01 INFO]: Nerea joined'));
	});
});

describe('groupLines', () => {
	it('funde iguales y seguidas con su cuenta', () => {
		const g = groupLines([L(0, 'warn', CANT(1000)), L(1, 'warn', CANT(2000)), L(2, 'warn', CANT(3000))]);
		expect(g).toHaveLength(1);
		expect(g[0].count).toBe(3);
		expect(g[0].first.id).toBe(0);
		expect(g[0].last.id).toBe(2);
	});
	it('avisos repetidos se funden aunque haya líneas en medio', () => {
		const g = groupLines([L(0, 'warn', CANT(1000)), L(1, 'info', '[12:00:02 INFO]: Saved the game'), L(2, 'warn', CANT(2000)), L(3, 'info', '[12:00:03 INFO]: Saved the game')]);
		expect(g.map((x) => x.count)).toEqual([2, 2]);
	});
	it('las líneas info solo se funden si son seguidas', () => {
		const a = '[12:00:02 INFO]: Saved the game';
		const g = groupLines([L(0, 'info', a), L(1, 'info', '[12:00:03 INFO]: Tomas joined the game'), L(2, 'info', a)]);
		expect(g).toHaveLength(3);
	});
	it('chat y comandos nunca se agrupan', () => {
		const g = groupLines([L(0, 'chat', '<ana> hola'), L(1, 'chat', '<ana> hola'), L(2, 'command', 'save-all'), L(3, 'command', 'save-all')]);
		expect(g.map((x) => x.count)).toEqual([1, 1, 1, 1]);
	});
	it('niveles distintos con el mismo texto no se mezclan', () => {
		expect(groupLines([L(0, 'warn', 'x 1'), L(1, 'error', 'x 2')])).toHaveLength(2);
	});
	it('fuera de la ventana ya no se funde', () => {
		const filler = Array.from({ length: 6 }, (_, i) => L(i + 1, 'info', `[1 INFO]: otra ${'abcdef'[i]}`));
		const g = groupLines([L(0, 'warn', CANT(1)), ...filler, L(10, 'warn', CANT(2))], 3);
		expect(g.filter((x) => x.first.level === 'warn')).toHaveLength(2);
	});
	it('no muta la entrada y vacío da vacío', () => {
		const input = [L(0, 'warn', CANT(1)), L(1, 'warn', CANT(2))];
		groupLines(input);
		expect(input).toHaveLength(2);
		expect(groupLines([])).toEqual([]);
	});
});

describe('displayText', () => {
	it('quita el prefijo de hora y nivel del servidor', () => {
		expect(displayText('[12:00:01 INFO]: Tomas joined the game')).toBe('Tomas joined the game');
		expect(displayText('[12:00:01 WARN]: Can\'t keep up!')).toBe('Can\'t keep up!');
		expect(displayText('[12:00:01 INFO] [Essentials]: Cargado')).toBe('Cargado');
	});
	it('deja intacto lo que no tiene prefijo', () => {
		expect(displayText('<ana> hola [x]')).toBe('<ana> hola [x]');
		expect(displayText('java.lang.OutOfMemoryError: Java heap space')).toBe('java.lang.OutOfMemoryError: Java heap space');
	});
});
