/**
 * Portadas procedurales: a partir de un texto («ember-3») se obtiene siempre la misma
 * composición. Arte propio, sin imágenes de terceros. Los tonos evitan el violeta.
 */
export interface CoverShape {
	kind: 'ridge' | 'orb' | 'band';
	d?: string; // trazado para ridge
	cx?: number;
	cy?: number;
	r?: number;
	y?: number;
	h?: number;
	fill: string;
	opacity: number;
}
export interface CoverSpec {
	hue: number;
	bg: [string, string];
	shapes: CoverShape[];
}

export function hashString(s: string): number {
	let h = 2166136261;
	for (let i = 0; i < s.length; i++) {
		h ^= s.charCodeAt(i);
		h = Math.imul(h, 16777619);
	}
	return h >>> 0;
}

/** Generador mulberry32: pequeño y determinista. */
export function rng(seed: number): () => number {
	let a = seed >>> 0;
	return () => {
		a = (a + 0x6d2b79f5) >>> 0;
		let t = a;
		t = Math.imul(t ^ (t >>> 15), t | 1);
		t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
		return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
	};
}

// Rangos de tono permitidos (grados): cálidos, verdes, cian y azules. Fuera: 255-335 (violetas).
const HUES: [number, number][] = [
	[8, 48],
	[85, 175],
	[185, 235]
];

export const W = 320;
export const H = 180;

function ridge(rand: () => number, base: number, amp: number): string {
	const steps = 7;
	const pts: [number, number][] = [];
	for (let i = 0; i <= steps; i++) pts.push([(W / steps) * i, base - rand() * amp]);
	let d = `M0 ${H} L${pts[0][0]} ${pts[0][1].toFixed(1)}`;
	for (let i = 1; i < pts.length; i++) {
		const [x0, y0] = pts[i - 1];
		const [x1, y1] = pts[i];
		const mx = (x0 + x1) / 2;
		d += ` C${mx.toFixed(1)} ${y0.toFixed(1)} ${mx.toFixed(1)} ${y1.toFixed(1)} ${x1.toFixed(1)} ${y1.toFixed(1)}`;
	}
	return d + ` L${W} ${H} Z`;
}

export function coverSpec(cover: string): CoverSpec {
	const rand = rng(hashString(cover || 'colmena'));
	const range = HUES[Math.floor(rand() * HUES.length)];
	const hue = Math.round(range[0] + rand() * (range[1] - range[0]));
	const bg: [string, string] = [`hsl(${hue} 42% 16%)`, `hsl(${(hue + 24) % 360} 38% 9%)`];
	const shapes: CoverShape[] = [];
	const orbs = 1 + Math.floor(rand() * 2);
	for (let i = 0; i < orbs; i++) {
		shapes.push({
			kind: 'orb',
			cx: 40 + rand() * (W - 80),
			cy: 20 + rand() * 70,
			r: 28 + rand() * 46,
			fill: `hsl(${(hue + 12 * i) % 360} 70% ${52 + rand() * 12}%)`,
			opacity: 0.35 + rand() * 0.3
		});
	}
	const layers = 3 + Math.floor(rand() * 2);
	for (let i = 0; i < layers; i++) {
		const t = i / layers;
		shapes.push({
			kind: 'ridge',
			d: ridge(rand, H * (0.5 + t * 0.4), 34 + rand() * 38),
			fill: `hsl(${(hue + 10 * i) % 360} ${40 - i * 4}% ${26 - i * 5}%)`,
			opacity: 0.55 + t * 0.4
		});
	}
	if (rand() > 0.5) {
		shapes.push({ kind: 'band', y: 18 + rand() * 40, h: 1, fill: `hsl(${hue} 60% 70%)`, opacity: 0.35 });
	}
	return { hue, bg, shapes };
}

const WORDS = ['brasa', 'ceniza', 'ascua', 'duna', 'bruma', 'cobre', 'musgo', 'fiordo', 'marea', 'roca', 'alba', 'pinar'];
export function randomCover(rand: () => number = Math.random): string {
	return `${WORDS[Math.floor(rand() * WORDS.length)]}-${1 + Math.floor(rand() * 99)}`;
}
