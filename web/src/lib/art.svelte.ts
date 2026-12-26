// Bloques y paisajes dibujados en el navegador a partir de texturas de 16×16: las libres de static/arte/pp
// («Pixel-Perfection», CC BY-SA 4.0; ver static/arte/CREDITOS.md) o, si un administrador las activó, las originales que
// el servidor bajó de Mojang. Si una original falta, se usa la libre.
import { api } from './api.ts';
import { rng, hashString } from './covers.ts';
import type { TexturesStatus } from './types.ts';

export const art = $state<TexturesStatus>({ state: 'off' });

export async function loadArt(): Promise<void> {
	try {
		Object.assign(art, { version: undefined, error: undefined }, await api.textures());
	} catch {
		art.state = 'off';
	}
}

const images = new Map<string, Promise<HTMLImageElement>>();
function image(src: string): Promise<HTMLImageElement> {
	let p = images.get(src);
	if (!p) {
		p = new Promise((resolve, reject) => {
			const img = new Image();
			img.onload = () => resolve(img);
			img.onerror = () => {
				images.delete(src);
				reject(new Error(src));
			};
			img.src = src;
		});
		images.set(src, p);
	}
	return p;
}

const original = (name: string, version: string) => `/api/textures/${name}?v=${encodeURIComponent(version)}`;

/** La textura con ese nombre; `version` es la de las originales, o `''` para las libres. */
export function texture(name: string, version: string): Promise<HTMLImageElement> {
	const free = `/arte/pp/${name}.png`;
	return version ? image(original(name, version)).catch(() => image(free)) : image(free);
}
export const panorama = (version: string) => image(original('panorama_0', version));
export const artVersion = (): string => (art.state === 'ready' ? (art.version ?? 'x') : '');

type Point = [number, number];

/** Una cara del cubo: la textura deformada entre el origen y los dos lados, con sombra. */
function face(c: CanvasRenderingContext2D, img: HTMLImageElement | HTMLCanvasElement, [x, y]: Point, [ux, uy]: Point, [vx, vy]: Point, shade: number) {
	const n = img.width;
	c.save();
	c.transform(ux / n, uy / n, vx / n, vy / n, x, y);
	// Un pelo de más tapa las costuras entre bloques.
	c.drawImage(img, 0, 0, n, n, 0, 0, n + 0.3, n + 0.3);
	if (shade) {
		c.fillStyle = `rgb(0 0 0 / ${shade})`;
		c.fillRect(0, 0, n, n);
	}
	c.restore();
}

/** Cubo isométrico de ancho `w` cuyo vértice superior izquierdo está en (x, y). Ocupa w de ancho y w de alto. */
export function cube(c: CanvasRenderingContext2D, x: number, y: number, w: number, top: HTMLImageElement | HTMLCanvasElement, side: HTMLImageElement | HTMLCanvasElement, right = side) {
	const h = w / 2;
	const q = w / 4;
	c.imageSmoothingEnabled = false;
	face(c, side, [x, y + q], [h, q], [0, h], 0.18);
	face(c, right, [x + h, y + h], [h, -q], [0, h], 0.36);
	face(c, top, [x + h, y], [h, q], [-h, q], 0);
}

interface Biome {
	sky: [string, string];
	ground: [string, string];
	low: [string, string];
	high: [string, string];
	trunk?: string;
	leaves?: string;
	/** Agua en lo más hondo. */
	water: boolean;
}
const grass: [string, string] = ['grass_block_top', 'grass_block_side'];
const BIOMES: Biome[] = [
	{ sky: ['#5fb4ee', '#cdeefb'], ground: grass, low: ['sand', 'sand'], high: grass, trunk: 'oak_log', leaves: 'oak_leaves', water: true },
	{ sky: ['#f2a65a', '#ffe3b0'], ground: ['sand', 'sand'], low: ['sand', 'sand'], high: ['sandstone', 'sandstone'], trunk: 'cactus_side', water: true },
	{ sky: ['#8fb3d9', '#e8f1fa'], ground: ['snow', 'snow'], low: ['ice', 'ice'], high: ['snow', 'stone'], trunk: 'oak_log', leaves: 'oak_leaves', water: false },
	{ sky: ['#3b4a6b', '#e08a62'], ground: ['stone', 'stone'], low: ['lava_still', 'lava_still'], high: ['diamond_ore', 'stone'], water: false }
];

export const SCENE_W = 640;
export const SCENE_H = 360;

/** Paisaje de bloques: el mismo texto da siempre el mismo terreno. */
export async function scene(c: CanvasRenderingContext2D, seed: string, version: string): Promise<void> {
	const rand = rng(hashString(seed || 'colmena'));
	const b = BIOMES[Math.floor(rand() * BIOMES.length)];
	const names = [...b.ground, ...b.low, ...b.high, 'water_still', ...(b.trunk ? [b.trunk] : []), ...(b.leaves ? [b.leaves] : [])];
	const tex = new Map(await Promise.all([...new Set(names)].map(async (n) => [n, await texture(n, version)] as const)));
	const get = (n: string) => tex.get(n)!;

	const sky = c.createLinearGradient(0, 0, 0, SCENE_H);
	sky.addColorStop(0, b.sky[0]);
	sky.addColorStop(0.6, b.sky[1]);
	c.fillStyle = sky;
	c.fillRect(0, 0, SCENE_W, SCENE_H);

	const phase = [rand() * 6, rand() * 6, rand() * 6];
	const height = (i: number, j: number) =>
		Math.max(0, Math.min(5, Math.round(2 + 1.6 * Math.sin(i / 3 + phase[0]) + 1.4 * Math.cos(j / 4 + phase[1]) + Math.sin((i + j) / 5 + phase[2]))));
	const N = 24;
	const W = 64;
	const at = (i: number, j: number, h: number): Point => [SCENE_W / 2 - W / 2 + ((i - j) * W) / 2, 60 + ((i + j) * W) / 4 - (h * W) / 2];
	const block = (i: number, j: number, h: number, top: string, side: string) => {
		const [x, y] = at(i, j, h);
		if (x > -W && x < SCENE_W && y > -W && y < SCENE_H) cube(c, x, y, W, get(top), get(side));
	};
	for (let sum = 0; sum <= 2 * (N - 1); sum++) {
		for (let i = Math.max(0, sum - N + 1); i <= Math.min(N - 1, sum); i++) {
			const j = sum - i;
			const h = height(i, j);
			const wet = h === 0 && b.water;
			const [top, side] = wet ? ['water_still', 'water_still'] : h === 0 ? b.low : h >= 4 ? b.high : b.ground;
			for (let level = Math.max(0, h - 3); level <= h; level++) block(i, j, level, top, side);
			const tree = rand();
			if (b.trunk && h > 0 && h < 4 && tree < 0.05) {
				block(i, j, h + 1, b.trunk, b.trunk);
				block(i, j, h + 2, b.leaves ?? b.trunk, b.leaves ?? b.trunk);
			}
		}
	}
}
