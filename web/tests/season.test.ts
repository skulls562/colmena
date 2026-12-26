import { describe, expect, it } from 'vitest';
import { inSeason, seasonPref, winter } from '../src/lib/hero/season';

const day = (y: number, m: number, d: number, h = 12) => new Date(y, m - 1, d, h);

describe('temporada de invierno', () => {
	it('va del 1 de diciembre al 6 de enero, ambos incluidos', () => {
		for (const d of [day(2026, 12, 1, 0), day(2026, 12, 31), day(2027, 1, 1), day(2027, 1, 6, 23)]) expect(inSeason(d)).toBe(true);
		for (const d of [day(2026, 11, 30, 23), day(2027, 1, 7, 0), day(2026, 7, 2)]) expect(inSeason(d)).toBe(false);
	});
	it('lo elegido manda sobre la fecha', () => {
		expect(winter('on', day(2026, 7, 1))).toBe(true);
		expect(winter('off', day(2026, 12, 24))).toBe(false);
		expect(winter('auto', day(2026, 12, 24))).toBe(true);
	});
	it('un valor guardado raro cuenta como automático', () => {
		expect([null, '', 'si', 'on', 'off'].map(seasonPref)).toEqual(['auto', 'auto', 'auto', 'on', 'off']);
	});
});
