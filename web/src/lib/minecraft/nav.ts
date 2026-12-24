export const MC_SECTIONS = ['resumen', 'consola', 'jugadores', 'contenido', 'mundos', 'archivos', 'copias', 'programador', 'red', 'asistente', 'ajustes'] as const;
export type McSection = (typeof MC_SECTIONS)[number];

/** Dos grupos con una línea entre ellos: lo del juego y lo del servidor. */
export const MC_NAV_GROUPS: readonly (readonly McSection[])[] = [
	['resumen', 'consola', 'jugadores', 'contenido', 'mundos'],
	['archivos', 'copias', 'programador', 'red', 'asistente', 'ajustes']
];

export function sectionFrom(value: string | null | undefined): McSection {
	return (MC_SECTIONS as readonly string[]).includes(value ?? '') ? (value as McSection) : 'resumen';
}
