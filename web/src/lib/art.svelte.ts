// Bloques dibujados en el navegador (la portada de Inicio) a partir de texturas de 16×16: las libres de static/arte/pp
// («Pixel-Perfection», CC BY-SA 4.0; ver static/arte/CREDITOS.md) o, si un administrador las activó, las originales que
// el servidor bajó de Mojang. Si una original falta, se usa la libre.
import { api } from './api.ts';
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
