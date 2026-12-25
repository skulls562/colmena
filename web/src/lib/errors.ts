/** Error de la API con el estado HTTP, el código de docs/API.md y el campo que falló (si lo hay). */
export class ApiError extends Error {
	constructor(
		public status: number,
		message: string,
		public code = '',
		public field = '',
		public body?: unknown,
		/** Segundos de espera del encabezado `Retry-After` (429); 0 si no vino. */
		public retryAfter = 0
	) {
		super(message);
		this.name = 'ApiError';
	}
}

/** `409 plan_changed` (campo `confirm`): lo que se iba a aplicar ya no es lo que se vio en la vista previa. No se aplicó nada. */
export function isPlanChanged(e: unknown): e is ApiError {
	return e instanceof ApiError && e.status === 409 && e.code === 'plan_changed';
}

/** `429 too_many_requests`: el límite de peticiones por minuto a las tiendas de contenido (y a las recetas). */
export function isRateLimited(e: unknown): e is ApiError {
	return e instanceof ApiError && e.status === 429;
}

/** Espera usada si un 429 llega sin `Retry-After` (el servidor siempre lo manda, pero no se confía en ello). */
export const DEFAULT_RATE_WAIT_S = 30;

/** Segundos que hay que esperar tras un 429: el `Retry-After` o, si falta, un valor prudente. */
export function rateWait(e: ApiError): number {
	return e.retryAfter > 0 ? e.retryAfter : DEFAULT_RATE_WAIT_S;
}

/**
 * ¿El servidor pide la contraseña de quien actúa? Es el `400` con `field` `admin_password` (falta o no es la correcta) o un `428`
 * por si una versión futura usa «se requiere confirmación». La interfaz reacciona pidiéndola y repitiendo la acción.
 */
export function isProofNeeded(e: unknown): boolean {
	return e instanceof ApiError && ((e.status === 400 && e.field === 'admin_password') || e.status === 428);
}
