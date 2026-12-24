/** Preferencias de acciones de una instancia nueva de la maqueta: el orden del catálogo, nada fijado ni oculto (como el servidor). */
import { CATALOG } from './catalog';
import type { McActionPrefs } from './types';

export const layoutDefaults = (): McActionPrefs => ({ order: CATALOG.map((a) => a.id), pinned: [], hidden: [] });
