// Arrastrar entre la tienda y el perfil con pointer events (ratón, lápiz y dedo). Las zonas se marcan con `data-drop`, las
// filas del perfil con `data-drop-row` y el asidero táctil (con `touch-action: none`) con `data-drag`.
import type { SetItem } from './minecraft/types';
import { dragStarted, dropIndex, dropOutcome, type DragFrom, type DropZone } from './sets';

export interface Dragging {
	from: DragFrom;
	item: SetItem;
	x: number;
	y: number;
	zone: DropZone;
	/** Hueco del perfil donde caería. */
	index: number;
}

const EDGE = 72;
const SPEED = 12;

export class Drag {
	current = $state<Dragging | null>(null);
	private stop: (() => void) | null = null;

	constructor(private drop: (outcome: 'add' | 'move' | 'remove', item: SetItem, index: number) => void) {}

	start(e: PointerEvent, from: DragFrom, item: SetItem) {
		const target = e.target as HTMLElement;
		const handle = target.closest('[data-drag]');
		// Con el dedo solo desde el asidero: el resto de la fila sigue desplazando la página.
		if (e.button !== 0 || (!handle && (e.pointerType === 'touch' || target.closest('button, a, input, label, select')))) return;
		this.cancel();
		e.preventDefault();
		if (handle instanceof HTMLButtonElement) handle.focus({ preventScroll: true });
		const { clientX: x0, clientY: y0, pointerId } = e;
		let frame = 0;

		const aim = (x: number, y: number) => {
			const zone = (document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-drop]')?.dataset.drop ?? null) as DropZone;
			const rows = zone === 'profile' ? [...document.querySelectorAll('[data-drop-row]')].map((r) => r.getBoundingClientRect()) : [];
			this.current = { from, item, x, y, zone, index: dropIndex(rows, y) };
		};
		// Cerca de un borde, se desplaza la lista que haya debajo o la página.
		const scroll = () => {
			const c = this.current;
			if (c) {
				const box = document.elementFromPoint(c.x, c.y)?.closest<HTMLElement>('[data-scroll]');
				const r = box?.getBoundingClientRect();
				if (box && r && box.scrollHeight > box.clientHeight && (c.y < r.top + EDGE || c.y > r.bottom - EDGE)) box.scrollBy(0, c.y < r.top + EDGE ? -SPEED : SPEED);
				else if (c.y < EDGE) window.scrollBy(0, -SPEED);
				else if (c.y > window.innerHeight - EDGE) window.scrollBy(0, SPEED);
				aim(c.x, c.y);
			}
			frame = requestAnimationFrame(scroll);
		};
		const move = (ev: PointerEvent) => {
			if (ev.pointerId !== pointerId) return;
			if (!this.current) {
				if (!dragStarted(ev.clientX - x0, ev.clientY - y0)) return;
				frame = requestAnimationFrame(scroll);
			}
			aim(ev.clientX, ev.clientY);
		};
		const up = (ev: PointerEvent) => {
			if (ev.pointerId !== pointerId) return;
			const c = this.current;
			this.cancel();
			if (!c) return;
			const outcome = dropOutcome(c.from, c.zone);
			if (outcome !== 'none') this.drop(outcome, c.item, c.index);
		};
		const key = (ev: KeyboardEvent) => {
			if (ev.key === 'Escape') this.cancel();
		};
		const abort = () => this.cancel();
		window.addEventListener('pointermove', move);
		window.addEventListener('pointerup', up);
		window.addEventListener('pointercancel', abort);
		window.addEventListener('keydown', key);
		this.stop = () => {
			cancelAnimationFrame(frame);
			window.removeEventListener('pointermove', move);
			window.removeEventListener('pointerup', up);
			window.removeEventListener('pointercancel', abort);
			window.removeEventListener('keydown', key);
		};
	}

	cancel() {
		this.stop?.();
		this.stop = null;
		this.current = null;
	}
}
