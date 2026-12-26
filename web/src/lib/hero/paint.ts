// La escena de la portada, dibujada a píxeles: cielo, sierras, islas flotantes, lago y una loma con casita. Usa solo las
// texturas libres de static/arte/pp (CC BY-SA 4.0) y dibujo propio. Las medidas son píxeles lógicos (cada uno se ve como
// P×P en pantalla); nada se repite en mosaico: el relieve se calcula para el ancho que haya.
import { texture } from '../art.svelte.ts';
import { rng } from '../covers.ts';

/** Margen a cada lado para que el parallax no enseñe el borde. */
export const M = 8;
const B = 8; // lado de un bloque

const NAMES = ['grass_block_top', 'grass_block_side', 'dirt', 'stone', 'oak_planks', 'oak_log', 'oak_leaves', 'bricks', 'cobblestone', 'water_still', 'snow', 'diamond_ore', 'gold_ore'] as const;
type Name = (typeof NAMES)[number];
export type Textures = Record<Name, HTMLCanvasElement>;

/** Las texturas reducidas al tamaño de bloque de la escena. */
export async function loadTextures(): Promise<Textures> {
	const list = await Promise.all(
		NAMES.map(async (n) => {
			const img = await texture(n, '');
			const c = canvas(B, B);
			const d = ctx(c);
			d.drawImage(img, 0, 0, img.width, img.width, 0, 0, B, B);
			return [n, c] as const;
		})
	);
	return Object.fromEntries(list) as Textures;
}

export interface Light {
	x: number;
	y: number;
	color: string;
	phase: number;
}
export interface Painted {
	lights: Light[];
	stars: Light[];
	/** Boca de la chimenea. */
	smoke: [number, number];
}
export interface Layers {
	sky: HTMLCanvasElement;
	far: HTMLCanvasElement;
	isles: HTMLCanvasElement;
	front: HTMLCanvasElement;
}

function canvas(w: number, h: number) {
	const c = document.createElement('canvas');
	c.width = w;
	c.height = h;
	return c;
}
function ctx(c: HTMLCanvasElement) {
	const d = c.getContext('2d')!;
	d.imageSmoothingEnabled = false;
	return d;
}
const rect = (c: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, fill: string | CanvasPattern) => {
	c.fillStyle = fill;
	c.fillRect(Math.round(x), Math.round(y), Math.round(w), Math.round(h));
};
const tile = (c: CanvasRenderingContext2D, img: HTMLCanvasElement) => c.createPattern(img, 'repeat')!;

/** Disco de píxeles, sin suavizado. */
function disc(c: CanvasRenderingContext2D, cx: number, cy: number, r: number, fill: string) {
	for (let y = -r; y <= r; y++) {
		const half = Math.floor(Math.sqrt(r * r - y * y + r * 0.8));
		rect(c, cx - half, cy + y, half * 2 + 1, 1, fill);
	}
}

type Profile = [number, number][];
/** Altura suave en el punto `t` (0 a 1) de un perfil. */
function along(p: Profile, t: number): number {
	let i = 0;
	while (i < p.length - 2 && t > p[i + 1][0]) i++;
	const [x0, y0] = p[i];
	const [x1, y1] = p[i + 1];
	const k = Math.max(0, Math.min(1, (t - x0) / (x1 - x0)));
	return y0 + (y1 - y0) * k * k * (3 - 2 * k);
}

function sky(c: CanvasRenderingContext2D, w: number, h: number, night: boolean, rand: () => number): Light[] {
	const stops = night
		? ['#060a1f', '#0a1130', '#101a42', '#182554', '#243466', '#344578', '#4a5688', '#6b6a94']
		: ['#3f93e0', '#4fa3e8', '#63b4ee', '#7bc4f2', '#95d2f5', '#afdef8', '#c9eafa', '#e6f4f6'];
	const band = (h * 0.85) / stops.length;
	stops.forEach((s, i) => {
		rect(c, 0, i * band, w, i === stops.length - 1 ? h : band + 1, s);
		// Tramado entre franjas: se funden sin degradado liso.
		if (i) for (let x = i % 2; x < w; x += 2) rect(c, x, i * band, 1, 1, stops[i - 1]);
	});
	const stars: Light[] = [];
	const ox = M + Math.round((w - 2 * M) * 0.8);
	const oy = Math.round(h * 0.2);
	const r = Math.max(7, Math.round(h * 0.075));
	const glow = c.createRadialGradient(ox, oy, r, ox, oy, r * 5);
	glow.addColorStop(0, night ? 'rgb(190 210 255 / 0.32)' : 'rgb(255 236 150 / 0.65)');
	glow.addColorStop(1, 'rgb(255 255 255 / 0)');
	rect(c, ox - r * 5, oy - r * 5, r * 10, r * 10, glow as unknown as string);
	if (night) {
		for (let i = 0; i < (w * h) / 260; i++) {
			const x = Math.floor(rand() * w);
			const y = Math.floor(rand() * h * 0.6);
			rect(c, x, y, 1, 1, rand() < 0.3 ? '#fff' : '#8fa0d6');
			if (rand() < 0.14) stars.push({ x, y, color: '#fff', phase: rand() * 6 });
		}
		disc(c, ox, oy, r, '#eef1ff');
		for (const [dx, dy, s] of [[-0.35, -0.2, 0.28], [0.3, 0.3, 0.2], [0.15, -0.45, 0.14]]) disc(c, ox + dx * r, oy + dy * r, Math.round(s * r), '#c6cdea');
	} else {
		disc(c, ox, oy, r, '#ffe27a');
		disc(c, ox - 1, oy - 1, r - 3, '#fff4bd');
	}
	return stars;
}

/** Una sierra con picos: cada columna lleva su cara de luz o de sombra y, arriba, nieve dentada. */
function ridge(c: CanvasRenderingContext2D, w: number, h: number, base: number, amp: number, step: number, lit: string, dark: string, cap: [string, string] | null, rand: () => number) {
	const peaks: Profile = [];
	for (let x = -step, i = 0; x < w + step * 2; x += step * (0.55 + rand() * 0.9), i++) peaks.push([x, i % 2 ? base + amp * (0.45 + rand() * 0.55) : base + amp * rand() * 0.25]);
	const at = (x: number) => {
		let i = 0;
		while (i < peaks.length - 2 && x > peaks[i + 1][0]) i++;
		const [x0, y0] = peaks[i];
		const [x1, y1] = peaks[i + 1];
		return { v: y0 + ((y1 - y0) * (x - x0)) / (x1 - x0), up: y1 > y0 };
	};
	for (let x = 0; x < w; x++) {
		const { v, up } = at(x);
		const jag = Math.sin(x / 3.1) + Math.sin(x / 1.7) * 0.6;
		const top = h - Math.round(v * h + jag);
		rect(c, x, top, 1, h - top, up ? lit : dark);
		if (cap) {
			const snow = Math.round((v - base - amp * 0.45) * h + ((x * 7) % 5) - 2);
			if (snow > 0) rect(c, x, top, 1, Math.min(snow, 11), up ? cap[0] : cap[1]);
		}
	}
}

/** Bosque lejano: pinos de una sola tinta sobre una loma. */
function woods(c: CanvasRenderingContext2D, w: number, h: number, base: number, fill: string, tip: string | null, rand: () => number) {
	const line = (x: number) => h - Math.round((base + 0.035 * Math.sin(x / 37 + 2) + 0.025 * Math.sin(x / 13)) * h);
	for (let x = 0; x < w; x++) rect(c, x, line(x), 1, h - line(x), fill);
	for (let x = 0; x < w; x += 3 + Math.floor(rand() * 7)) {
		const tall = 5 + Math.floor(rand() * 11);
		const foot = line(x) + 2;
		for (let y = 0; y < tall; y++) {
			const half = Math.floor(((y % 4) + y * 0.8) / 3);
			rect(c, x - half, foot - tall + y, half * 2 + 1, 1, fill);
			if (tip && y % 4 === 3) rect(c, x - half, foot - tall + y, half * 2 + 1, 1, tip);
		}
	}
}

/** Copa hecha de bolas, con la textura de hojas; `frost` la nieva por arriba. */
function crown(c: CanvasRenderingContext2D, t: Textures, balls: [number, number, number][], frost: boolean) {
	const leaves = tile(c, t.oak_leaves);
	const inside = (x: number, y: number) => balls.some(([a, b, r]) => (x - a) ** 2 + (y - b) ** 2 <= r * r);
	const x0 = Math.floor(Math.min(...balls.map((b) => b[0] - b[2])));
	const x1 = Math.ceil(Math.max(...balls.map((b) => b[0] + b[2])));
	const y0 = Math.floor(Math.min(...balls.map((b) => b[1] - b[2])));
	const y1 = Math.ceil(Math.max(...balls.map((b) => b[1] + b[2])));
	for (let x = x0; x <= x1; x++) {
		for (let y = y0; y <= y1; y++) {
			if (!inside(x, y)) continue;
			rect(c, x, y, 1, 1, leaves);
			if (!inside(x, y + 3)) rect(c, x, y, 1, 1, 'rgb(5 20 30 / 0.45)');
			else if (!inside(x - 2, y - 3)) rect(c, x, y, 1, 1, 'rgb(255 255 190 / 0.18)');
			if (frost && !inside(x, y - 2 - (x % 3 === 0 ? 1 : 0))) rect(c, x, y, 1, 1, '#eef6ff');
		}
	}
}

function oak(c: CanvasRenderingContext2D, t: Textures, x: number, ground: number, size: number, frost: boolean) {
	const trunk = Math.round(size * 1.3);
	rect(c, x - 2, ground - trunk, 5, trunk + 1, tile(c, t.oak_log));
	rect(c, x + 1, ground - trunk, 2, trunk + 1, 'rgb(0 0 0 / 0.25)');
	const y = ground - trunk - size * 0.5;
	crown(c, t, [[x, y - size * 0.45, size * 0.8], [x - size * 0.7, y + size * 0.15, size * 0.65], [x + size * 0.72, y, size * 0.7], [x + size * 0.1, y + size * 0.2, size * 0.7]], frost);
}

/** Pino por pisos; devuelve el medio ancho de cada fila, para colgarle adornos. */
function pine(c: CanvasRenderingContext2D, t: Textures, x: number, ground: number, tall: number, frost: boolean): number[] {
	const leaves = tile(c, t.oak_leaves);
	const foot = ground - 4;
	const top = foot - tall;
	rect(c, x - 2, foot, 4, 6, tile(c, t.oak_log));
	const tier = Math.max(6, Math.round(tall / 4));
	const widths: number[] = [];
	for (let i = 0; i < tall; i++) {
		const half = Math.round(1 + i * 0.26 + (i % tier) * 0.55);
		widths.push(half);
		rect(c, x - half, top + i, half * 2 + 1, 1, leaves);
		rect(c, x - half, top + i, half * 2 + 1, 1, 'rgb(3 30 38 / 0.38)');
		rect(c, x + Math.round(half * 0.3), top + i, half - Math.round(half * 0.3) + 1, 1, 'rgb(0 10 20 / 0.25)');
		if (frost && i % tier === tier - 1) {
			for (let dx = -half; dx <= half; dx++) rect(c, x + dx, top + i - ((dx & 3) === 0 ? 2 : 1), 1, 2, '#e9f3ff');
		}
	}
	if (frost) rect(c, x - 1, top - 1, 3, 3, '#f4f9ff');
	return widths;
}

const BULBS = ['#ff4d5e', '#ffd23f', '#4fd1ff', '#6dff8b', '#ff8be0'];

/** Guirnalda de luces que cuelga entre dos puntos. */
function garland(c: CanvasRenderingContext2D, [x0, y0]: [number, number], [x1, y1]: [number, number], sag: number, lights: Light[]) {
	const n = Math.abs(Math.round(x1 - x0));
	for (let i = 0; i <= n; i++) {
		const k = i / n;
		const x = x0 + (x1 - x0) * k;
		const y = y0 + (y1 - y0) * k + sag * 4 * k * (1 - k);
		rect(c, x, y, 1, 1, '#14161f');
		if (i % 6 === 3) lights.push({ x: Math.round(x), y: Math.round(y) + 1, color: BULBS[lights.length % BULBS.length], phase: lights.length * 1.7 });
	}
}

function house(c: CanvasRenderingContext2D, t: Textures, x: number, ground: number, night: boolean, lights: Light[]): [number, number] {
	const w = 40;
	const wall = 21;
	const left = x - w / 2;
	const top = ground - wall;
	// Chimenea, detrás del tejado.
	const chim = left + w - 12;
	rect(c, chim, top - 17, 7, 16, tile(c, t.cobblestone));
	rect(c, chim - 1, top - 19, 9, 2, night ? '#eef6ff' : '#5a5a60');
	rect(c, left, top, w, wall, tile(c, t.oak_planks));
	rect(c, left, ground - 3, w, 4, tile(c, t.cobblestone));
	for (const px of [left, left + w - 4]) rect(c, px, top, 4, wall, tile(c, t.oak_log));
	// Tejado escalonado.
	const steps = 8;
	for (let i = 0; i < steps; i++) {
		const half = w / 2 + 5 - i * 3.1;
		const y = top - (i + 1) * 2;
		rect(c, x - half, y, half * 2, 2, tile(c, t.bricks));
		rect(c, x - half, y + 1, half * 2, 1, 'rgb(40 0 0 / 0.3)');
		if (night) {
			rect(c, x - half, y, 4, 1, '#eef6ff');
			rect(c, x + half - 4, y, 4, 1, '#cfdcf5');
		}
	}
	if (night) rect(c, x - 3, top - steps * 2 - 1, 6, 2, '#eef6ff');
	rect(c, left - 5, top, w + 10, 1, 'rgb(0 0 0 / 0.4)');
	// Puerta y ventanas encendidas.
	rect(c, x - 4, ground - 14, 9, 14, '#4a2d14');
	rect(c, x - 3, ground - 13, 7, 13, '#6e4520');
	rect(c, x - 2, ground - 11, 5, 3, '#ffd766');
	rect(c, x + 2, ground - 6, 1, 1, '#ffd766');
	for (const wx of [x - 15, x + 8]) {
		rect(c, wx - 1, top + 5, 10, 10, '#4a2d14');
		rect(c, wx, top + 6, 8, 8, '#ffc93c');
		rect(c, wx, top + 6, 8, 3, '#ffe9a3');
		rect(c, wx + 3, top + 6, 1, 8, '#4a2d14');
		rect(c, wx, top + 10, 8, 1, '#4a2d14');
		rect(c, wx - 2, top + 15, 12, 1, night ? '#eef6ff' : '#8a5a2b');
	}
	// Ventanuco del desván.
	rect(c, x - 3, top - 8, 6, 6, '#4a2d14');
	rect(c, x - 2, top - 7, 4, 4, '#ffd766');
	if (night) {
		for (const wx of [x - 11, x + 12]) {
			const g = c.createRadialGradient(wx, top + 12, 1, wx, top + 12, 26);
			g.addColorStop(0, 'rgb(255 190 70 / 0.42)');
			g.addColorStop(1, 'rgb(255 190 70 / 0)');
			c.fillStyle = g;
			c.fillRect(wx - 26, top - 14, 52, 52);
		}
		garland(c, [left - 5, top + 1], [x, top + 1], 3, lights);
		garland(c, [x, top + 1], [left + w + 5, top + 1], 3, lights);
	}
	return [chim + 3, top - 20];
}

/** Isla flotante: hierba arriba, tierra y piedra que se afinan hacia abajo, con su árbol. */
function island(c: CanvasRenderingContext2D, t: Textures, cx: number, y: number, half: number, frost: boolean, fall: boolean, rand: () => number) {
	if (fall) {
		const fx = cx + Math.round(half * 0.45);
		for (let i = 0; i < half * 2; i++) {
			rect(c, fx, y + 3 + i, 3, 1, `rgb(120 200 255 / ${0.85 * (1 - i / (half * 2))})`);
			if (i % 5 < 2) rect(c, fx + 1, y + 3 + i, 1, 1, `rgb(255 255 255 / ${0.7 * (1 - i / (half * 2))})`);
		}
	}
	const dirt = tile(c, t.dirt);
	const stone = tile(c, t.stone);
	for (let dx = -half; dx <= half; dx++) {
		const x = cx + dx;
		const round = Math.sqrt(1 - (dx / (half + 1)) ** 2);
		const depth = Math.round(round * half * 0.75 + rand() * 5 + (dx % 9 === 0 ? 5 : 0));
		const lip = Math.round((1 - round) * 4);
		rect(c, x, y + lip, 1, depth, dirt);
		if (depth > 9) rect(c, x, y + lip + 7 + (x % 3), 1, depth - 7, stone);
		rect(c, x, y + lip + 6, 1, Math.max(0, depth - 6), 'rgb(8 10 30 / 0.3)');
		rect(c, x, y + lip, 1, 3, frost ? '#eef6ff' : '#5fa83a');
		rect(c, x, y + lip + 3, 1, x % 3 === 0 ? 2 : 1, frost ? '#c6d8f2' : '#3f7d28');
	}
	oak(c, t, cx - Math.round(half * 0.25), y + 1, Math.round(half * 0.42), frost);
}

/** Relieve cercano por bloques: lomas a los lados y un lago en medio. */
function ground(c: CanvasRenderingContext2D, t: Textures, W: number, h: number, night: boolean, behind: HTMLCanvasElement[], rand: () => number): Painted {
	const full = W + 2 * M;
	const narrow = W < 260;
	const profile: Profile = narrow
		? [[0, 0.3], [0.16, 0.24], [0.3, 0.08], [0.46, 0.08], [0.6, 0.24], [0.86, 0.25], [1, 0.3]]
		: [[0, 0.34], [0.09, 0.4], [0.2, 0.28], [0.3, 0.09], [0.47, 0.07], [0.58, 0.14], [0.66, 0.26], [0.82, 0.27], [0.9, 0.2], [1, 0.36]];
	const cols = Math.ceil(full / B);
	const col = (f: number) => Math.round((M + f * W) / B);
	const heights = Array.from({ length: cols }, (_, i) => {
		const x = i * B + B / 2 - M;
		return Math.max(1, Math.round((along(profile, x / W) * h + Math.sin(i * 1.9) * 2.4 + Math.sin(i * 0.7) * 2) / B));
	});
	// Suelo llano bajo la casa.
	const hx = col(narrow ? 0.75 : 0.74);
	for (let i = hx - 3; i <= hx + 3; i++) if (i >= 0 && i < cols) heights[i] = heights[hx];
	const top = (i: number) => h - heights[Math.max(0, Math.min(cols - 1, i))] * B;

	for (let i = 0; i < cols; i++) {
		const x = i * B;
		const y0 = top(i);
		for (let y = y0; y < h; y += B) {
			const depth = (y - y0) / B;
			const ore = rand();
			const name: Name = depth === 0 ? 'grass_block_side' : depth < 3 ? 'dirt' : ore < 0.05 ? 'diamond_ore' : ore < 0.1 ? 'gold_ore' : 'stone';
			c.drawImage(t[name], x, y);
			if (depth > 0) rect(c, x, y, B, B, `rgb(6 8 24 / ${Math.min(0.55, depth * 0.11)})`);
		}
		if (night) {
			rect(c, x, y0, B, 3, '#eef6ff');
			rect(c, x + 1, y0 + 3, 2, 2, '#eef6ff');
			rect(c, x + 5, y0 + 3, 2, 1, '#cbdcf6');
		} else if (rand() < 0.35) {
			const fx = x + 1 + Math.floor(rand() * 5);
			rect(c, fx, y0 - 2, 1, 2, '#2f7d24');
			rect(c, fx - 1, y0 - 4, 3, 2, rand() < 0.5 ? '#ff6478' : '#ffd23f');
		}
		// Canto iluminado donde el terreno baja.
		if (i > 0 && top(i - 1) > y0) rect(c, x, y0, 1, top(i - 1) - y0, 'rgb(255 255 220 / 0.22)');
		if (i < cols - 1 && top(i + 1) > y0) rect(c, x + B - 1, y0, 1, top(i + 1) - y0, 'rgb(0 0 20 / 0.3)');
	}

	const water = Math.round((h - h * 0.21) / B) * B + 3;
	// El lago tapa las columnas hundidas: reflejo de lo de atrás, partido en rayas, y el hielo o el agua encima.
	const wet = heights.map((_, i) => top(i) > water);
	for (let i = 0; i < cols; i++) {
		if (!wet[i]) continue;
		const x = i * B;
		rect(c, x, water, B, h - water, night ? '#22376a' : '#3f86d6');
		for (let y = water; y < h; y++) {
			const src = 2 * water - y - 1;
			const shift = night ? 0 : Math.round(Math.sin(y * 1.3) * 1.5);
			c.globalAlpha = night ? 0.5 : 0.42;
			for (const layer of behind) c.drawImage(layer, x, src, B, 1, x + shift, y, B, 1);
		}
		c.globalAlpha = 1;
		rect(c, x, water, B, h - water, night ? 'rgb(150 190 255 / 0.2)' : 'rgb(30 110 200 / 0.18)');
		rect(c, x, water, B, 2, night ? '#cfe2ff' : '#d6f2ff');
		for (let k = 0; k < 3; k++) rect(c, x + Math.floor(rand() * 5), water + 3 + Math.floor(rand() * (h - water - 4)), 3 + Math.floor(rand() * 5), 1, 'rgb(255 255 255 / 0.35)');
	}

	const lights: Light[] = [];
	const at = (f: number): [number, number] => [col(f) * B + B / 2, top(col(f))];

	if (!narrow) {
		pine(c, t, ...at(0.035), 30, night);
		oak(c, t, ...at(0.115), 12, night);
		pine(c, t, ...at(0.215), 24, night);
		pine(c, t, ...at(0.875), 26, night);
		oak(c, t, ...at(0.955), 11, night);
		if (W > 520) {
			oak(c, t, ...at(0.17), 8, night);
			pine(c, t, ...at(0.56), 17, night);
		}
	} else oak(c, t, ...at(0.09), 9, night);

	const hxp = hx * B + B / 2;
	const smoke = house(c, t, hxp, top(hx), night, lights);

	// El árbol grande, en la loma de la izquierda de la casa (en pantallas estrechas, al otro lado del lago).
	const [tx, ty] = at(narrow ? 0.22 : 0.63);
	const tall = narrow ? 34 : 46;
	const widths = pine(c, t, tx, ty, tall, false);
	const tip = ty - 4 - tall;
	if (night) {
		for (let i = 7; i < tall - 1; i += 5) {
			const half = widths[i] - 1;
			for (let dx = -half; dx <= half; dx++) rect(c, tx + dx, tip + i + Math.round((dx + half) * 0.22), 1, 1, '#ffd766');
			for (let dx = -half + 1 + (i % 3); dx < half; dx += 5) {
				const color = BULBS[(i + dx + 40) % BULBS.length];
				rect(c, tx + dx, tip + i + 2, 2, 2, color);
				lights.push({ x: tx + dx, y: tip + i + 2, color, phase: lights.length * 2.3 });
			}
		}
		for (const [dy, hw] of [[-7, 0], [-6, 0], [-5, 1], [-4, 4], [-3, 2], [-2, 1], [-1, 2]]) rect(c, tx - hw, tip + dy, hw * 2 + 1, 1, '#ffd23f');
		lights.push({ x: tx - 1, y: tip - 4, color: '#fff0a8', phase: 0 });
		// Regalos al pie.
		for (const [dx, s, color] of [[-13, 6, '#e0455a'], [-6, 4, '#3b82d6'], [8, 5, '#3aa35a']] as const) {
			rect(c, tx + dx, ty - s, s + 1, s, color);
			rect(c, tx + dx + s / 2, ty - s, 1, s, '#ffe27a');
			rect(c, tx + dx, ty - s - 1, s + 1, 1, '#fff');
		}
		if (!narrow) {
			const post = at(0.22);
			garland(c, [post[0], post[1] - 18], [tx - 9, ty - 17], 9, lights);
		}
	}
	return { lights, stars: [], smoke };
}

export function paint(layers: Layers, t: Textures, W: number, h: number, night: boolean): Painted {
	const full = W + 2 * M;
	for (const c of Object.values(layers) as HTMLCanvasElement[]) {
		c.width = full;
		c.height = h;
		ctx(c);
	}
	const rand = rng(20261201);
	const stars = sky(ctx(layers.sky), full, h, night, rand);

	const far = ctx(layers.far);
	ridge(far, full, h, 0.3, 0.3, 46, night ? '#2e3f74' : '#8bb4dc', night ? '#24325f' : '#7aa3cf', night ? ['#c9d7f7', '#97a9d8'] : ['#f6fbff', '#cfe2f5'], rand);
	ridge(far, full, h, 0.2, 0.22, 34, night ? '#1e2c55' : '#5f8fb4', night ? '#182447' : '#517da3', night ? ['#9fb2e0', '#7f92c4'] : null, rand);
	woods(far, full, h, 0.19, night ? '#10213d' : '#356e5c', night ? '#6f86b8' : null, rand);

	const isles = ctx(layers.isles);
	const narrow = W < 260;
	island(isles, t, M + Math.round(W * (narrow ? 0.07 : 0.215)), Math.round(h * (narrow ? 0.3 : 0.27)), narrow ? 13 : 26, night, !narrow, rand);
	if (!narrow) island(isles, t, M + Math.round(W * 0.9), Math.round(h * 0.4), 17, night, false, rand);

	const painted = ground(ctx(layers.front), t, W, h, night, [layers.sky, layers.far], rand);
	return { ...painted, stars };
}
