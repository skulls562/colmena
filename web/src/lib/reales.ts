// De qué recortes de las texturas originales (las que el equipo baja de Mojang) sale cada cubo de las secciones. No hay
// aquí ninguna imagen: solo coordenadas.

export interface Layer {
	texture: 'steve' | 'chest' | 'bookshelf' | 'oak_planks';
	/** Recorte de la textura: x, y, ancho y alto. */
	from: readonly [number, number, number, number];
	/** Dónde cae en la cara. */
	to: readonly [number, number];
	/** El cofre guarda sus lados cabeza abajo. */
	flip?: boolean;
}

export interface RealCube {
	/** Píxeles de lado de cada cara. */
	size: number;
	top: Layer[];
	left: Layer[];
	right: Layer[];
}

// La cara y, encima, la capa del sombrero, que está 32 píxeles a la derecha.
const head = (x: number, y: number): Layer[] => [x, x + 32].map((from) => ({ texture: 'steve', from: [from, y, 8, 8], to: [0, 0] }));

// El cofre es una tapa de 5 de alto sobre una base de 10 que se solapan en 1: caras de 14.
const chest = (x: number): Layer[] => [
	{ texture: 'chest', from: [x, 33, 14, 10], to: [0, 4], flip: true },
	{ texture: 'chest', from: [x, 14, 14, 5], to: [0, 0], flip: true }
];
const lock: Layer = { texture: 'chest', from: [4, 1, 2, 4], to: [6, 3], flip: true };

const whole = (texture: Layer['texture']): Layer[] => [{ texture, from: [0, 0, 16, 16], to: [0, 0] }];

export const REALES: Record<'cabeza' | 'cofre' | 'libro', RealCube> = {
	// Steve: la cara a la izquierda y su costado izquierdo a la derecha.
	cabeza: { size: 8, top: head(8, 0), left: head(8, 8), right: head(16, 8) },
	cofre: { size: 14, top: [{ texture: 'chest', from: [28, 0, 14, 14], to: [0, 0] }], left: [...chest(42), lock], right: chest(28) },
	libro: { size: 16, top: whole('oak_planks'), left: whole('bookshelf'), right: whole('bookshelf') }
};
