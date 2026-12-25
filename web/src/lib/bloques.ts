import { hashString } from './covers.ts';

/** Bloques isométricos de Kenney (CC0), en static/arte/. */
export const BLOQUES = ['cesped', 'diamante', 'oro', 'lava', 'esmeralda', 'ladrillo', 'tronco', 'hielo', 'piedra', 'rubi'] as const;
export type Bloque = (typeof BLOQUES)[number];
export const bloqueSrc = (b: Bloque) => `/arte/${b}.png`;
/** El mismo texto de portada da siempre el mismo bloque. */
export const bloqueDe = (cover: string): Bloque => BLOQUES[hashString(cover || 'colmena') % BLOQUES.length];
