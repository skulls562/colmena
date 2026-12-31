// Perfiles de mods (en la API, «conjuntos»): orden, arrastre, vista previa y cola de guardado. Todo puro, sin DOM.
import { MC_TEMPLATE, type ContentKind, type SetItem, type SetItemInput, type SetPlan } from './minecraft/types';
import { PLUGIN_SOFTWARE } from './minecraft/compat';

export const MOD_SOFTWARE = ['fabric', 'quilt', 'forge', 'neoforge'];
export const SET_SOFTWARE = [...MOD_SOFTWARE, ...PLUGIN_SOFTWARE.filter((s) => s !== 'spigot')];

export const keyOf = (i: { source: string; id: string }) => `${i.source}:${i.id}`;

/** La lista entera se manda en cada cambio: sin `version_id` la versión fijada se perdería. */
export const toInput = (i: SetItem): SetItemInput => ({ source: i.source, id: i.id, ...(i.version_id ? { version_id: i.version_id } : {}), enabled: i.enabled });

/* Las funciones de orden devuelven la misma lista cuando no cambia nada: así no se guarda por gusto. */
export function insertAt(list: SetItem[], item: SetItem, index: number): SetItem[] {
	if (list.some((i) => keyOf(i) === keyOf(item))) return list;
	const at = Math.max(0, Math.min(index, list.length));
	return [...list.slice(0, at), item, ...list.slice(at)];
}

export function without(list: SetItem[], key: string): SetItem[] {
	return list.filter((i) => keyOf(i) !== key);
}

/** `index` es el hueco (0 a n) de la lista tal como se ve, con el que se mueve todavía dentro. */
export function moveTo(list: SetItem[], key: string, index: number): SetItem[] {
	const from = list.findIndex((i) => keyOf(i) === key);
	if (from < 0) return list;
	const to = Math.max(0, Math.min(index > from ? index - 1 : index, list.length - 1));
	if (to === from) return list;
	const rest = without(list, key);
	return [...rest.slice(0, to), list[from]!, ...rest.slice(to)];
}

export function step(list: SetItem[], key: string, delta: -1 | 1): SetItem[] {
	const from = list.findIndex((i) => keyOf(i) === key);
	if (from < 0) return list;
	return moveTo(list, key, delta > 0 ? from + 2 : from - 1);
}

/* ---------- Arrastre ---------- */
export type DragFrom = 'store' | 'profile';
export type DropZone = 'store' | 'profile' | null;
/** Menos de esto es un clic o el temblor de un dedo. */
export const DRAG_PX = 6;
export const dragStarted = (dx: number, dy: number) => Math.hypot(dx, dy) >= DRAG_PX;

export function dropIndex(rows: readonly { top: number; height: number }[], y: number): number {
	const i = rows.findIndex((r) => y < r.top + r.height / 2);
	return i < 0 ? rows.length : i;
}

export function dropOutcome(from: DragFrom, to: DropZone): 'add' | 'move' | 'remove' | 'none' {
	if (to === 'profile') return from === 'store' ? 'add' : 'move';
	return to === 'store' && from === 'profile' ? 'remove' : 'none';
}

/* ---------- Aplicar a un servidor ---------- */
export type PlanKind = 'install' | 'change' | 'enable' | 'disable' | 'remove' | 'kept' | 'manual' | 'skipped';
export interface PlanRow {
	name: string;
	detail: string;
	icon: string;
}

export function planSections(p: SetPlan): { kind: PlanKind; rows: PlanRow[] }[] {
	const present = (l: SetPlan['remove']) => l.map((x) => ({ name: x.name, detail: x.version, icon: x.icon }));
	const all: { kind: PlanKind; rows: PlanRow[] }[] = [
		{ kind: 'install', rows: p.install.map((x) => ({ name: x.name, detail: x.version, icon: x.icon })) },
		{ kind: 'change', rows: p.change.map((x) => ({ name: x.name, detail: `${x.from} → ${x.to}`, icon: '' })) },
		{ kind: 'enable', rows: present(p.enable) },
		{ kind: 'disable', rows: present(p.disable) },
		{ kind: 'remove', rows: present(p.remove) },
		{ kind: 'kept', rows: present(p.kept) },
		{ kind: 'manual', rows: present(p.manual) },
		{ kind: 'skipped', rows: p.skipped.map((x) => ({ name: x.name, detail: x.reason, icon: '' })) }
	];
	return all.filter((s) => s.rows.length);
}

/** `empty`: no cambiaría nada; `stop`: hay que apagar el servidor antes. */
export function canApply(p: SetPlan, running: boolean): 'ok' | 'empty' | 'stop' {
	if (!(p.install.length + p.change.length + p.enable.length + p.disable.length + p.remove.length)) return 'empty';
	return p.needs_stop && running ? 'stop' : 'ok';
}

export function serversForSet<T extends { template: string; variables: Record<string, unknown> }>(list: readonly T[], kind: ContentKind): T[] {
	const software = kind === 'mod' ? MOD_SOFTWARE : PLUGIN_SOFTWARE;
	return list.filter((i) => i.template === MC_TEMPLATE && software.includes(String(i.variables.software ?? '')));
}

/* ---------- Guardado ---------- */
/**
 * Un envío cada vez: la API rechaza una revisión vieja y cuenta cada cambio de la lista contra el tope por minuto. Lo que se
 * pida mientras tanto se junta en uno con la lista más nueva.
 */
export class Saver<V, R extends { rev: number }> {
	busy = false;
	private pending: { value: V } | null = null;

	constructor(
		private rev: number,
		private send: (value: V, rev: number) => Promise<R>,
		private done: (result: R) => void,
		private failed: (error: unknown) => void
	) {}

	push(value: V) {
		this.pending = { value };
		if (!this.busy) void this.run();
	}

	private async run() {
		this.busy = true;
		let last: R | undefined;
		try {
			while (this.pending) {
				const { value } = this.pending;
				this.pending = null;
				last = await this.send(value, this.rev);
				this.rev = last.rev;
			}
			this.busy = false;
			this.done(last!);
		} catch (e) {
			this.pending = null;
			this.busy = false;
			this.failed(e);
		}
	}
}
