// Bloques dibujados en el navegador (la portada de Inicio) a partir de texturas de 16×16: las libres de static/arte/pp
// («Pixel-Perfection», CC BY-SA 4.0; ver static/arte/CREDITOS.md) o, si un administrador las activó, las originales que
// el servidor bajó de Mojang. Si una original falta, se usa la libre.
import { api } from './api.ts';
import { cubeFaces, type Face } from './cube.ts';
import type { TexturesStatus } from './types.ts';

export const art = $state<TexturesStatus>({ state: 'off' });

const apply = (status: TexturesStatus) => Object.assign(art, { version: undefined, error: undefined, ask: undefined }, status);

export async function loadArt(): Promise<void> {
	try {
		apply(await api.textures());
	} catch {
		// Un corte mientras baja no la da por terminada: se vuelve a preguntar.
		if (art.state !== 'downloading') art.state = 'off';
	}
}

/** Activa (aceptando el EULA) o quita las originales; lo usan Administración y la pantalla del primer arranque. */
export async function chooseArt(enabled: boolean): Promise<void> {
	apply(await api.setTextures(enabled));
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

/** La textura original que bajó el equipo; falla si no la tiene. */
export const original = (name: string, version: string) => image(`/api/textures/${name}?v=${encodeURIComponent(version)}`);

/** La textura con ese nombre; `version` es la de las originales, o `''` para las libres. */
export function texture(name: string, version: string): Promise<HTMLImageElement> {
	const free = `/arte/pp/${name}.png`;
	return version ? original(name, version).catch(() => image(free)) : image(free);
}
export const artVersion = (): string => (art.state === 'ready' ? (art.version ?? 'x') : '');

type Picture = HTMLImageElement | HTMLCanvasElement;

/** Una cara del cubo: la textura deformada sobre ella, con sombra. */
function face(c: CanvasRenderingContext2D, img: Picture, { origin, u, v }: Face, shade: number) {
	const n = img.width;
	// Medio píxel de más tapa las costuras entre caras.
	const extra = (n * 0.5) / Math.hypot(u[0], u[1]);
	c.save();
	c.setTransform(u[0] / n, u[1] / n, v[0] / n, v[1] / n, origin[0], origin[1]);
	c.drawImage(img, 0, 0, n, n, 0, 0, n + extra, n + extra);
	if (shade) {
		c.fillStyle = `rgb(0 0 0 / ${shade})`;
		c.fillRect(0, 0, n, n);
	}
	c.restore();
}

/** Cubo como los del inventario, llenando un lienzo cuadrado de lado `size` (ver cube.ts). */
export function cube(c: CanvasRenderingContext2D, size: number, top: Picture, left: Picture, right = left) {
	const faces = cubeFaces(size);
	c.imageSmoothingEnabled = false;
	face(c, left, faces.left, 0.18);
	face(c, right, faces.right, 0.36);
	face(c, top, faces.top, 0);
}
