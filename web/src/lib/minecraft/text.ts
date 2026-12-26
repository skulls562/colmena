/** Limpieza del texto que no escribe Colmena (nombres de plugins, resúmenes de tiendas, propuestas de arreglo): se pinta siempre como texto. */

/** Hasta dónde se pinta de un texto de fuera: uno desbocado no debe colgar la página. */
export const MAX_SHOWN = 20_000;

/**
 * Quita lo que no es texto legible: caracteres de control (menos salto de línea y tabulador), marcas de dirección (que reordenan lo que
 * se ve) y caracteres invisibles. No es una defensa contra HTML (eso lo da pintar como texto), sino contra texto que engaña a la vista.
 */
export function cleanText(raw: unknown): string {
	const s = typeof raw === 'string' ? raw : '';
	// eslint-disable-next-line no-control-regex
	return s.replace(/\r\n?/g, '\n').replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f\u200b-\u200f\u202a-\u202e\u2060-\u2064\u2066-\u2069\ufeff]/g, '').slice(0, MAX_SHOWN);
}

/** Una línea suelta sin saltos, para títulos y nombres (de un plugin, de un arreglo) que también son datos no confiables. */
export const oneLine = (raw: unknown, max = 200): string => cleanText(raw).replace(/\s+/g, ' ').trim().slice(0, max);
