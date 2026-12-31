import { MC_TEMPLATE } from './minecraft/types';
import type { Backup, Instance, LogLine } from './types';

/** Cuántas líneas de consola enseña «Hoy»: lo justo para ver qué pasa, sin saturar la pantalla. */
export const HOY_LINES = 20;

/** Instancia que se muestra al abrir «Hoy»: la primera en marcha o, si no hay, la primera de la lista. */
export function defaultSelected(list: readonly Pick<Instance, 'id' | 'state'>[]): string {
	return (list.find((i) => i.state === 'running') ?? list[0])?.id ?? '';
}

/** Solo las instancias de Minecraft tienen portería y solicitudes (docs/API.md, «Acceso y túnel»). */
export const hasGate = (i: Pick<Instance, 'template'>): boolean => i.template === MC_TEMPLATE;

/** Últimas `n` líneas, sin mutar el original. */
export function lastLines(lines: readonly LogLine[], n: number = HOY_LINES): LogLine[] {
	return lines.length > n ? lines.slice(lines.length - n) : lines.slice();
}

/** Un servidor que no contestó conserva las solicitudes que ya se veían; `order` es el de la lista. */
export function keepFailed<T extends { inst: { id: string } }>(prev: readonly T[], next: readonly T[], failed: readonly string[], order: readonly string[]): T[] {
	const kept = prev.filter((g) => failed.includes(g.inst.id));
	return [...kept, ...next].sort((a, b) => order.indexOf(a.inst.id) - order.indexOf(b.inst.id));
}

export interface BackupSummary {
	count: number;
	totalBytes: number;
	/** ISO de la última copia terminada bien, o `null`. */
	lastOkAt: string | null;
	/** La copia más reciente terminó mal. */
	lastFailed: boolean;
}

export function summarizeBackups(list: readonly Backup[]): BackupSummary {
	const done = list.filter((b) => b.status !== 'running');
	const ready = done.filter((b) => b.status === 'ready');
	const time = (b: Backup) => Date.parse(b.finished_at ?? b.created_at) || 0;
	const newest = [...done].sort((a, b) => time(b) - time(a))[0];
	const lastOk = [...ready].sort((a, b) => time(b) - time(a))[0];
	return {
		count: ready.length,
		totalBytes: ready.reduce((n, b) => n + (b.size > 0 ? b.size : 0), 0),
		lastOkAt: lastOk ? (lastOk.finished_at ?? lastOk.created_at) : null,
		lastFailed: newest?.status === 'failed'
	};
}
