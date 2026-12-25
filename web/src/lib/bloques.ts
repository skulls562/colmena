import { hashString } from './covers.ts';

/** Bloques isométricos de Kenney (CC0), en static/arte/. */
export const BLOQUES = ['cesped', 'diamante', 'oro', 'lava', 'esmeralda', 'ladrillo', 'tronco', 'hielo', 'piedra', 'rubi'] as const;
export type Bloque = (typeof BLOQUES)[number];
export const bloqueSrc = (b: Bloque) => `/arte/${b}.png`;
/** El mismo texto de portada da siempre el mismo bloque. */
export const bloqueDe = (cover: string): Bloque => BLOQUES[hashString(cover || 'colmena') % BLOQUES.length];

/** Paisajes de bloques CC0 para las instancias sin mapa todavía; el mismo id da siempre el mismo. */
export const PAISAJES = ['paisaje', 'paisaje-islas', 'paisaje-cueva', 'paisaje-cumbres', 'paisaje-pueblo', 'paisaje-desierto'] as const;
export const paisajeDe = (id: string): string => `/arte/${PAISAJES[hashString(id || 'colmena') % PAISAJES.length]}.webp`;
