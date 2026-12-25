import { isActive } from '../tasks';
import type { Task } from '../types';

/** Clases de tarea de Minecraft que lanzan actualizar, promover, revertir, instalar spark y perfilar. */
export const MC_TASK_KINDS = ['minecraft.update', 'minecraft.update.revert', 'minecraft.staging', 'minecraft.profile'] as const;

export interface FollowOptions {
	/** Pide las tareas de la instancia (`GET …/tasks`). */
	list: () => Promise<Task[]>;
	/** Se llama en cada vuelta con las tareas de Minecraft que siguen en marcha (vacía al terminar). */
	onActive?: (active: Task[]) => void;
	/** Una tarea que se vio en marcha ya terminó (bien, mal o cancelada), o desapareció de la lista. */
	onFinished: (task: Task) => void;
	kinds?: readonly string[];
	intervalMs?: number;
	/** Vueltas seguidas sin nada en marcha antes de dejar de preguntar. */
	idleTicks?: number;
	/** Para pruebas: sustituye a setTimeout. Devuelve cómo cancelar. */
	schedule?: (fn: () => void, ms: number) => () => void;
}

export interface Follower {
	/** Avisa de que se acaba de lanzar algo (o de que hay algo en marcha): empieza a preguntar si no lo hacía. */
	poke(): void;
	stop(): void;
	readonly running: boolean;
}

/**
 * Sigue las tareas de Minecraft de una instancia sondeando la lista mientras haya alguna en marcha. Es lo que usan Actualizaciones,
 * Copias de prueba y Rendimiento para refrescarse solos al terminar. No abre sockets propios y se para solo cuando no queda nada.
 */
export function createFollower(o: FollowOptions): Follower {
	const kinds = o.kinds ?? MC_TASK_KINDS;
	const interval = o.intervalMs ?? 2000;
	const idleLimit = o.idleTicks ?? 3;
	const schedule = o.schedule ?? ((fn, ms) => {
		const h = setTimeout(fn, ms);
		return () => clearTimeout(h);
	});
	const seen = new Map<string, Task>();
	let cancel: (() => void) | null = null;
	let running = false;
	let idle = 0;
	let dead = false;

	async function tick() {
		cancel = null;
		if (dead) return;
		let all: Task[] | null = null;
		try {
			all = await o.list();
		} catch {
			all = null;
		}
		if (dead) return;
		if (all) {
			const mine = all.filter((t) => kinds.includes(t.kind));
			const active = mine.filter(isActive);
			const activeIds = new Set(active.map((t) => t.id));
			for (const t of active) seen.set(t.id, t);
			for (const [id, last] of [...seen]) {
				if (activeIds.has(id)) continue;
				seen.delete(id);
				o.onFinished(mine.find((t) => t.id === id) ?? last);
			}
			o.onActive?.(active);
			idle = active.length ? 0 : idle + 1;
		} else idle++;
		if (idle >= idleLimit) {
			running = false;
			return;
		}
		cancel = schedule(tick, interval);
	}

	return {
		poke() {
			if (dead) return;
			idle = 0;
			if (running) return;
			running = true;
			cancel = schedule(tick, 0);
		},
		stop() {
			dead = true;
			running = false;
			cancel?.();
			cancel = null;
		},
		get running() {
			return running;
		}
	};
}

/** Resultado que se enseña de un cambio que acaba de salir de «en marcha» o «revirtiendo». */
export type UpdateOutcome = 'done' | 'failed' | 'auto_reverted' | 'reverted';

const SYSTEM_USER = '(colmena)';

/** Cómo terminó un cambio según su ficha; `null` si todavía está en marcha. */
export function finalOutcome(e: { status: string; reverted_by?: string }, wasReverting = false): UpdateOutcome | null {
	if (e.status === 'done') return 'done';
	if (e.status === 'failed') return 'failed';
	if (e.status === 'reverted') return wasReverting ? 'reverted' : e.reverted_by === SYSTEM_USER ? 'auto_reverted' : 'reverted';
	return null;
}

export function updateOutcome(prev: { status: string } | undefined, next: { status: string; reverted_by?: string }): UpdateOutcome | null {
	if (!prev || (prev.status !== 'running' && prev.status !== 'reverting')) return null;
	return finalOutcome(next, prev.status === 'reverting');
}

/** ¿Hay algo en el historial que todavía se está haciendo o deshaciendo? */
export const hasUpdateInFlight = (updates: readonly { status: string; task?: string }[]) =>
	updates.some((u) => u.status === 'running' || u.status === 'reverting' || !!u.task);
