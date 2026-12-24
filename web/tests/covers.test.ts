import { describe, expect, it } from 'vitest';
import { coverSpec, hashString, randomCover, rng } from '../src/lib/covers';
import { anchor, layoutMap, NODE_H, NODE_W } from '../src/lib/mapLayout';

describe('portadas procedurales', () => {
	it('son deterministas', () => {
		expect(coverSpec('ceniza-12')).toEqual(coverSpec('ceniza-12'));
		expect(coverSpec('ceniza-12')).not.toEqual(coverSpec('duna-47'));
	});
	it('nunca caen en tonos violetas', () => {
		for (let i = 0; i < 300; i++) {
			const { hue } = coverSpec(`semilla-${i}`);
			expect(hue < 255 || hue > 335, `hue ${hue}`).toBe(true);
		}
	});
	it('hash y rng estables', () => {
		expect(hashString('a')).toBe(hashString('a'));
		const r = rng(7);
		const v = [r(), r(), r()];
		expect(v.every((x) => x >= 0 && x < 1)).toBe(true);
		expect(new Set(v).size).toBe(3);
	});
	it('randomCover genera el formato palabra-número', () => {
		expect(randomCover(() => 0.5)).toMatch(/^[a-z]+-\d+$/);
	});
});

describe('mapa', () => {
	const overlaps = (a: { x: number; y: number; w: number; h: number }, b: typeof a) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
	it('en pantallas anchas ningún nodo se solapa ni sale del lienzo', () => {
		for (let n = 1; n <= 16; n++) {
			const l = layoutMap(n, 1100);
			for (const [i, a] of l.nodes.entries()) {
				expect(a.x).toBeGreaterThanOrEqual(0);
				expect(a.x + a.w).toBeLessThanOrEqual(l.width);
				expect(a.y).toBeGreaterThanOrEqual(0);
				expect(a.y + a.h).toBeLessThanOrEqual(l.height);
				expect(overlaps(a, l.hub), `n=${n} hub`).toBe(false);
				for (const b of l.nodes.slice(i + 1)) expect(overlaps(a, b), `n=${n}`).toBe(false);
			}
		}
	});
	it('en pantallas estrechas usa columna', () => {
		const l = layoutMap(3, 360);
		expect(l.compact).toBe(true);
		expect(l.nodes.every((b) => b.x + b.w <= 360)).toBe(true);
		expect(l.nodes[1].y).toBeGreaterThan(l.nodes[0].y);
	});
	it('el ancla cae sobre el borde del nodo', () => {
		const a = { x: 0, y: 0, w: NODE_W, h: NODE_H };
		const p = anchor(a, { x: 500, y: 0, w: 10, h: 10 });
		expect(p.x).toBeCloseTo(NODE_W);
	});
});
