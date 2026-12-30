import type { GoogleStart } from './types';

/** La ventana de Windows lo pone antes de cargar la página: Google se aprueba en el navegador del equipo. */
export const inApp = () => !!(globalThis as { colmenaApp?: boolean }).colmenaApp;

/** Con `url` se elige la cuenta en el navegador (el servidor solo lo ofrece en este mismo equipo); sin ella, va con código. */
export function openPicker(start: GoogleStart) {
	// Solo una dirección del propio panel: el servidor ya lo decide, esto es la segunda comprobación.
	if (start.url?.startsWith('/api/google/go?')) location.assign(start.url);
}
