import { describe, expect, it } from 'vitest';
import { nearest, segments } from '../src/lib/chart.ts';

const at = (...ts: number[]) => ts.map((t) => ({ t, v: 0 }));

describe('gráficas', () => {
	it('parte la línea donde faltan muestras', () => {
		expect(segments(at(0, 60, 120, 600, 660), 90).map((s) => s.map((p) => p.t))).toEqual([[0, 60, 120], [600, 660]]);
		expect(segments(at(0, 600), undefined)).toHaveLength(1);
		expect(segments([], 90)).toEqual([]);
	});

	it('busca la muestra más cercana', () => {
		expect(nearest(at(0, 60, 600), 400)).toBe(2);
		expect(nearest(at(0, 60, 600), 20)).toBe(0);
	});
});
