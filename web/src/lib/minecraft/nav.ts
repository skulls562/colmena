import { hasCap } from '../perms';
import type { Cap, Instance } from '../types';

export const MC_SECTIONS = ['resumen', 'consola', 'jugadores', 'contenido', 'mundos', 'graficas', 'archivos', 'copias', 'programador', 'red', 'ajustes'] as const;
export type McSection = (typeof MC_SECTIONS)[number];

/** Dos grupos con una línea entre ellos: lo del juego y lo del servidor. */
export const MC_NAV_GROUPS: readonly (readonly McSection[])[] = [
	['resumen', 'consola', 'jugadores', 'contenido', 'mundos'],
	['graficas', 'archivos', 'copias', 'programador', 'red', 'ajustes']
];

/** Área que hace falta para cada sección. */
const MC_AREA: Record<McSection, Cap> = {
	resumen: 'view',
	consola: 'console',
	jugadores: 'players',
	contenido: 'files',
	mundos: 'files',
	graficas: 'view',
	archivos: 'files',
	copias: 'backups',
	programador: 'power',
	red: 'players',
	ajustes: 'files'
};

export const mcSections = (inst: Pick<Instance, 'caps'>): McSection[] => MC_SECTIONS.filter((k) => hasCap(inst, MC_AREA[k]));

/** La sección pedida; si no existe o no se alcanza, el resumen. */
export function sectionFrom(value: string | null | undefined, allowed: readonly McSection[] = MC_SECTIONS): McSection {
	return (allowed as readonly string[]).includes(value ?? '') ? (value as McSection) : 'resumen';
}
