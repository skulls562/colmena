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
