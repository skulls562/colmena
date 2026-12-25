/**
 * Cuenta atrás tras un `429`: el aviso enseña los segundos que faltan y, al llegar a cero, llama a `onDone` (reintento automático).
 * `stop()` la cancela (al cambiar de búsqueda o cerrar la pantalla).
 */
export class Cooldown {
	/** Segundos que faltan; 0 si no hay espera. */
	left = $state(0);
	/** Segundos de la espera que empezó (para el anuncio de accesibilidad, que no cambia cada segundo). */
	total = $state(0);
	#timer: ReturnType<typeof setInterval> | undefined;
	#onDone: () => void;

	constructor(onDone: () => void) {
		this.#onDone = onDone;
	}

	start(seconds: number) {
		this.stop();
		this.total = this.left = Math.max(1, Math.ceil(seconds));
		this.#timer = setInterval(() => {
			this.left -= 1;
			if (this.left > 0) return;
			this.stop();
			this.#onDone();
		}, 1000);
	}

	stop() {
		clearInterval(this.#timer);
		this.#timer = undefined;
		this.left = 0;
		this.total = 0;
	}
}
