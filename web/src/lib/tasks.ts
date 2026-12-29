import { hasRole } from './perms';
import type { Role, Task, TaskStatus } from './types';

export const MAX_TASKS = 20;

export const isActive = (t: Pick<Task, 'status'>) => t.status === 'queued' || t.status === 'running';

/** Pone la tarea nueva o actualiza la que ya estaba (por id); las más recientes primero; se recuerdan 20, como el servidor. */
export function upsertTask(list: readonly Task[], task: Task): Task[] {
	const next = list.some((t) => t.id === task.id) ? list.map((t) => (t.id === task.id ? task : t)) : [task, ...list];
	return next.sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at) || b.id.localeCompare(a.id)).slice(0, MAX_TASKS);
}

/** Porcentaje 0–100 de la etapa actual, o `null` si no se conoce el total (barra indeterminada). */
export function taskPercent(t: Pick<Task, 'done' | 'total'>): number | null {
	if (!(t.total > 0)) return null;
	return Math.max(0, Math.min(100, Math.round((t.done / t.total) * 100)));
}

const OPERATOR_CANCEL = new Set(['backup', 'backup_verify', 'backup_upload', 'minecraft.profile']);
const EDITOR_CANCEL = new Set([
	'file.copy',
	'file.compress',
	'file.extract',
	'file.fetch',
	'content.install',
	'content.upload',
	'content.remove',
	'content.update',
	'content.rollback'
]);

/** Cancelar una tarea exige el mismo permiso que iniciarla; lo desconocido exige administrador. */
export function canCancel(task: Pick<Task, 'kind' | 'status'>, role: Role | undefined, canModify = false): boolean {
	if (!isActive(task)) return false;
	if (OPERATOR_CANCEL.has(task.kind)) return hasRole(role, 'operator');
	if (EDITOR_CANCEL.has(task.kind)) return hasRole(role, 'admin') || (hasRole(role, 'operator') && canModify);
	return hasRole(role, 'admin');
}

export const finishedStatus = (s: TaskStatus) => s === 'done' || s === 'failed' || s === 'canceled';

/** Tareas que afectan a los archivos de la carpeta: al terminar conviene recargar el listado. */
export const touchesFiles = (kind: string) => kind.startsWith('file.') || kind === 'backup_restore' || kind === 'backup_recover';
export const isBackupTask = (kind: string) => kind === 'backup' || kind.startsWith('backup_');

/** ¿Hay una restauración en curso? Mientras dura no se puede encender ni cambiar archivos. */
export const restoring = (list: readonly Task[]) => list.some((t) => t.kind === 'backup_restore' && isActive(t));

const RECENT_MS = 60_000;
/** Tareas que merece la pena enseñar: las activas y las que acabaron hace poco (sin las que se descartaron a mano). */
export function visibleTasks(list: readonly Task[], kinds: (kind: string) => boolean, hidden: ReadonlySet<string>, now: number = Date.now()): Task[] {
	return list.filter((t) => kinds(t.kind) && !hidden.has(t.id) && (isActive(t) || now - Date.parse(t.finished_at ?? t.created_at) < RECENT_MS));
}
