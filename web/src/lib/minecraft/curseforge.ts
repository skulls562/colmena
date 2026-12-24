/**
 * Clave personal de CurseForge (Administración → Contenido). La clave solo vive en el campo mientras se escribe:
 * no se guarda en ningún almacenamiento del navegador ni se escribe en logs, y el servidor nunca la devuelve.
 */

export const CURSEFORGE_CONSOLE = 'https://console.curseforge.com/';
/** Mismos límites que el servidor: caracteres imprimibles sin espacios, de 8 a 400. */
const KEY_RE = /^[\x21-\x7e]{8,400}$/;

export type KeyProblem = 'empty' | 'format';

/** Limpia lo pegado (espacios y saltos de línea de alrededor) y dice si tiene pinta de clave. */
export function checkCurseKey(raw: string): { key: string; problem?: KeyProblem } {
	const key = raw.trim();
	if (!key) return { key, problem: 'empty' };
	return KEY_RE.test(key) ? { key } : { key, problem: 'format' };
}

/** Dónde llevar a quien no tiene clave (solo un administrador puede ponerla). */
export const CURSEFORGE_SETTINGS_PATH = '/admin?seccion=contenido';
