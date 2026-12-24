import { describe, expect, it } from 'vitest';
import { createMatcher, isUnsafePattern, MAX_PATTERN, splitByRanges } from '../src/lib/search';

const base = { caseSensitive: false, regex: false };

describe('createMatcher', () => {
	it('sin consulta coincide con todo y no resalta', () => {
		const m = createMatcher('', base);
		expect(m.empty).toBe(true);
		expect(m.test('lo que sea')).toBe(true);
		expect(m.ranges('lo que sea')).toEqual([]);
	});

	it('texto literal ignora mayúsculas por defecto y escapa símbolos de regex', () => {
		const m = createMatcher('a.b', base);
		expect(m.test('xx A.B yy')).toBe(true);
		expect(m.test('axb')).toBe(false);
	});

	it('alterna mayúsculas', () => {
		expect(createMatcher('Joined', { ...base, caseSensitive: true }).test('joined the game')).toBe(false);
		expect(createMatcher('Joined', { ...base, caseSensitive: true }).test('Joined the game')).toBe(true);
	});

	it('modo regex encuentra y devuelve rangos', () => {
		const m = createMatcher('\\d+ms', { caseSensitive: false, regex: true });
		expect(m.ranges('Running 2500ms behind, 40ms')).toEqual([
			{ start: 8, end: 14 },
			{ start: 23, end: 27 }
		]);
	});

	it('regex inválida no lanza y no coincide', () => {
		const m = createMatcher('([a-', { caseSensitive: false, regex: true });
		expect(m.error).toBe('invalid');
		expect(m.test('([a-')).toBe(false);
	});

	it('bloquea patrones con backtracking catastrófico', () => {
		for (const p of ['(a+)+$', '(.*)*x', '(a|b*)+c', '(\\w+\\s?)*$']) {
			const m = createMatcher(p, { caseSensitive: false, regex: true });
			expect(m.error, p).toBe('unsafe');
		}
	});

	it('no marca como peligrosas regex normales', () => {
		for (const p of ['ERROR|WARN', '\\[\\d{2}:\\d{2}\\]', '^(foo|bar)$', 'a+b*', '(abc)+']) {
			expect(isUnsafePattern(p), p).toBe(false);
		}
	});

	it('rechaza patrones demasiado largos', () => {
		expect(createMatcher('x'.repeat(MAX_PATTERN + 1), base).error).toBe('too-long');
	});

	it('una regex que casa vacío no cuelga', () => {
		const m = createMatcher('x*', { caseSensitive: false, regex: true });
		expect(m.ranges('abc')).toEqual([]);
	});

	it('acota el trabajo en líneas enormes', () => {
		const m = createMatcher('z', base);
		const long = 'a'.repeat(5000) + 'z';
		expect(m.test(long)).toBe(false); // la «z» queda fuera del tramo analizado
	});
});

describe('splitByRanges', () => {
	it('parte el texto en tramos alternos', () => {
		expect(splitByRanges('hola mundo', [{ start: 5, end: 10 }])).toEqual([
			{ text: 'hola ', hit: false },
			{ text: 'mundo', hit: true }
		]);
	});
	it('sin rangos devuelve el texto entero', () => {
		expect(splitByRanges('abc', [])).toEqual([{ text: 'abc', hit: false }]);
	});
});
