import { describe, expect, it } from 'vitest';
import { cubeFaces } from '../src/lib/cube';
import { REALES } from '../src/lib/reales';

const length = ([x, y]: readonly [number, number]) => Math.hypot(x, y);
const at = (f: ReturnType<typeof cubeFaces>['top'], a: number, b: number) => [f.origin[0] + a * f.u[0] + b * f.v[0], f.origin[1] + a * f.u[1] + b * f.v[1]].map((n) => Math.round(n * 100) / 100);

describe('cubo del inventario', () => {
	const size = 128;
	const { top, left, right } = cubeFaces(size);
	const width = right.origin[0] + right.u[0] - left.origin[0];

	it('tiene las proporciones de un bloque girado 45° y visto desde 30°', () => {
		expect((2 * top.u[1]) / width).toBeCloseTo(0.5); // el rombo de arriba es el doble de ancho que de alto
		expect(length(left.v) / width).toBeCloseTo(Math.cos(Math.PI / 6) / Math.SQRT2); // los lados no van aplastados
		expect(length(right.v)).toBeCloseTo(length(left.v));
	});

	it('ocupa todo el alto del lienzo, centrado y sin salirse', () => {
		expect(at(top, 0, 0)).toEqual([size / 2, 0]);
		expect(at(left, 1, 1)).toEqual([size / 2, size]);
		expect(left.origin[0]).toBeCloseTo((size - width) / 2);
		expect(left.origin[0]).toBeGreaterThanOrEqual(0);
	});

	it('las tres caras cierran entre sí', () => {
		expect(at(top, 1, 1)).toEqual(at(left, 1, 0));
		expect(at(top, 1, 1)).toEqual(at(right, 0, 0));
		expect(at(top, 0, 1)).toEqual(at(left, 0, 0));
		expect(at(top, 1, 0)).toEqual(at(right, 1, 0));
	});
});

describe('cubos con texturas originales', () => {
	it('cada recorte cabe en su cara y en su textura', () => {
		for (const [name, cube] of Object.entries(REALES)) {
			for (const layers of [cube.top, cube.left, cube.right]) {
				expect(layers.length, name).toBeGreaterThan(0);
				for (const { texture, from: [x, y, w, h], to: [dx, dy] } of layers) {
					const side = texture === 'steve' || texture === 'chest' ? 64 : 16;
					expect(x + w, name).toBeLessThanOrEqual(side);
					expect(y + h, name).toBeLessThanOrEqual(side);
					expect(dx + w, name).toBeLessThanOrEqual(cube.size);
					expect(dy + h, name).toBeLessThanOrEqual(cube.size);
				}
			}
		}
	});
});
