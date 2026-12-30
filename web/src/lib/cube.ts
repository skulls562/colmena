// Las proporciones de un bloque en el inventario de Minecraft: proyección ortográfica, girado 45° y visto desde 30°.
// El rombo de arriba es el doble de ancho que de alto y la arista vertical mide cos 30°/√2 del ancho (0,612).

type Point = readonly [number, number];
/** Una cara: dónde cae la esquina superior izquierda de su textura y sus dos lados. */
export interface Face {
	origin: Point;
	u: Point;
	v: Point;
}

const SIDE = Math.sqrt(6) / 4;

/** Las tres caras de un cubo que llena el alto de un lienzo cuadrado de lado `size`, centrado. */
export function cubeFaces(size: number): { top: Face; left: Face; right: Face } {
	const w = size / (0.5 + SIDE);
	const [x, h, q, d] = [(size - w) / 2, w / 2, w / 4, w * SIDE];
	return {
		top: { origin: [x + h, 0], u: [h, q], v: [-h, q] },
		left: { origin: [x, q], u: [h, q], v: [0, d] },
		right: { origin: [x + h, h], u: [h, -q], v: [0, d] }
	};
}
