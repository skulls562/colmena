// Iconos en cubo de las secciones y de los accesos del inicio. Con las texturas originales descargadas, Jugadores,
// Copias y Archivos son la cabeza de Steve, el cofre y la librería del juego (reales.ts); sin ellas, dibujo propio de
// 16×16 sobre la textura de tablones: la cabeza es de un personaje propio, de pelo turquesa y cascos.
import { original, texture } from './art.svelte.ts';
import { REALES, type Layer } from './reales.ts';

export const ICONOS = ['cabeza', 'cofre', 'mesa', 'libro'] as const;
export type Icono = (typeof ICONOS)[number];
export const esIcono = (name: string): name is Icono => (ICONOS as readonly string[]).includes(name);

type Box = [x: number, y: number, w: number, h: number, color: string];

const HAIR = '#1f9e93';
const HAIR_D = '#13736d';
const SKIN = '#b9784f';
const GOLD = '#ffc93c';
const INK = '#23150c';
const IRON = '#d9dde3';

const frame: Box[] = [[0, 0, 16, 1, INK], [0, 15, 16, 1, INK], [0, 0, 1, 16, INK], [15, 0, 1, 16, INK]];
const lid: Box[] = [...frame, [0, 5, 16, 1, INK], [1, 6, 14, 1, 'rgb(255 230 170 / 0.45)']];
const rim: Box[] = [[0, 0, 16, 2, '#5b3a1c'], [0, 14, 16, 2, '#5b3a1c'], [0, 0, 2, 16, '#5b3a1c'], [14, 0, 2, 16, '#5b3a1c']];
const BOOKS: [color: string, x: number, w: number, drop: number][] = [['#d8485a', 2, 2, 0], ['#3b82d6', 4, 2, 1], ['#3aa35a', 6, 3, 0], [GOLD, 9, 2, 1], ['#8d5bd0', 11, 3, 0]];
const shelf = (y: number): Box[] => [
	[1, y - 1, 14, 6, INK],
	...BOOKS.flatMap(([color, x, w, drop]): Box[] => [[x, y + drop, w, 5 - drop, color], [x + w - 1, y + drop, 1, 5 - drop, 'rgb(0 0 0 / 0.3)'], [x, y + drop + 1, w, 1, 'rgb(255 255 255 / 0.45)']])
];

/** Cada cara: sobre tablones (`wood`) o lisa, y sus recuadros. */
const FACES: Record<Icono, { top: Box[]; left: Box[]; right: Box[]; wood: boolean }> = {
	cabeza: {
		wood: false,
		top: [[0, 0, 16, 16, HAIR], [3, 2, 4, 2, '#35bfb0'], [9, 9, 4, 2, HAIR_D], [0, 7, 16, 3, GOLD], [0, 9, 16, 1, '#c98d12']],
		left: [
			[0, 0, 16, 16, SKIN], [0, 0, 16, 4, HAIR], [0, 4, 3, 5, HAIR], [13, 4, 3, 2, HAIR], [7, 4, 6, 1, HAIR_D],
			[3, 7, 3, 3, '#fff'], [10, 7, 3, 3, '#fff'], [4, 8, 2, 2, INK], [10, 8, 2, 2, INK],
			[2, 11, 2, 1, '#e0685f'], [12, 11, 2, 1, '#e0685f'], [5, 12, 6, 1, INK], [6, 13, 4, 1, '#fff'], [0, 15, 16, 1, '#8d5537']
		],
		right: [[0, 0, 16, 16, HAIR], [0, 12, 6, 4, SKIN], [6, 2, 3, 9, GOLD], [3, 6, 9, 9, GOLD], [5, 8, 5, 5, INK], [6, 9, 3, 3, '#4a4f63']]
	},
	cofre: {
		wood: true,
		top: [...frame, [2, 2, 12, 12, 'rgb(255 220 150 / 0.18)']],
		left: [...lid, [2, 1, 2, 14, '#4a4f5c'], [12, 1, 2, 14, '#4a4f5c'], [5, 3, 6, 7, INK], [6, 4, 4, 5, GOLD], [7, 6, 2, 2, INK]],
		right: [...lid, [2, 1, 2, 14, '#4a4f5c'], [12, 1, 2, 14, '#4a4f5c']]
	},
	mesa: {
		wood: true,
		top: [...rim, [5, 2, 1, 12, '#5b3a1c'], [10, 2, 1, 12, '#5b3a1c'], [2, 5, 12, 1, '#5b3a1c'], [2, 10, 12, 1, '#5b3a1c'], [6, 6, 4, 4, '#e0455a'], [7, 7, 2, 2, '#ff9aa8']],
		// Martillo y sierra colgados.
		left: [[0, 0, 16, 3, '#5b3a1c'], [0, 3, 16, 1, INK], [3, 5, 7, 3, IRON], [3, 7, 7, 1, '#8b929e'], [6, 8, 2, 7, INK]],
		right: [[0, 0, 16, 3, '#5b3a1c'], [0, 3, 16, 1, INK], [3, 6, 4, 4, INK], [4, 7, 2, 2, '#b98a52'], [7, 6, 6, 3, IRON], [8, 9, 1, 1, IRON], [10, 9, 1, 1, IRON], [12, 9, 1, 1, IRON]]
	},
	libro: {
		wood: true,
		top: [...frame],
		left: [...shelf(3), ...shelf(10)],
		right: [...shelf(3), ...shelf(10)]
	}
};

type Caras = [HTMLCanvasElement, HTMLCanvasElement, HTMLCanvasElement];

/** Las caras recortadas de las texturas originales; falla si alguna no está. */
async function reales(name: keyof typeof REALES, version: string): Promise<Caras> {
	const cube = REALES[name];
	const face = async (layers: Layer[]) => {
		const out = document.createElement('canvas');
		out.width = out.height = cube.size;
		const c = out.getContext('2d')!;
		c.imageSmoothingEnabled = false;
		const images = await Promise.all(layers.map((l) => original(l.texture, version)));
		layers.forEach(({ from: [x, y, w, h], to: [dx, dy], flip }, i) => {
			c.save();
			c.translate(dx, flip ? dy + h : dy);
			if (flip) c.scale(1, -1);
			c.drawImage(images[i]!, x, y, w, h, 0, 0, w, h);
			c.restore();
		});
		return out;
	};
	return Promise.all([face(cube.top), face(cube.left), face(cube.right)]);
}

/** Las tres caras del cubo: arriba, la de la izquierda (la más iluminada) y la de la derecha. */
export async function caras(name: Icono, version: string): Promise<Caras> {
	// Quien las activó antes de que existieran estos cubos no las tiene todas: se dibuja como siempre.
	if (version && name !== 'mesa') return reales(name, version).catch(() => dibujadas(name, version));
	return dibujadas(name, version);
}

async function dibujadas(name: Icono, version: string): Promise<Caras> {
	const f = FACES[name];
	const wood = f.wood ? await texture('oak_planks', version) : null;
	const face = (list: Box[]) => {
		const out = document.createElement('canvas');
		out.width = out.height = 16;
		const c = out.getContext('2d')!;
		c.imageSmoothingEnabled = false;
		if (wood) c.drawImage(wood, 0, 0, wood.width, wood.width, 0, 0, 16, 16);
		for (const [x, y, w, h, color] of list) {
			c.fillStyle = color;
			c.fillRect(x, y, w, h);
		}
		return out;
	};
	return [face(f.top), face(f.left), face(f.right)];
}
