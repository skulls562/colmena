import { describe, expect, it } from 'vitest';
import { canCancel, restoring, taskPercent, upsertTask, visibleTasks } from '../src/lib/tasks';
import { fromApiTask } from '../src/lib/model';
import { parseServerMessage } from '../src/lib/protocol';
import type { Task } from '../src/lib/types';

const mk = (o: Partial<Task>): Task => ({ id: 't1', kind: 'backup', status: 'running', step: '', done: 0, total: 0, message: '', error: '', ref: '', user: 'admin', created_at: '2026-12-23T20:00:00Z', finished_at: null, ...o });

describe('tareas', () => {
	it('actualiza por id y conserva solo las 20 últimas, las nuevas primero', () => {
		let l: Task[] = [];
		for (let i = 0; i < 25; i++) l = upsertTask(l, mk({ id: `t${String(i).padStart(2, '0')}`, created_at: new Date(2026, 11, 1, 0, i).toISOString() }));
		expect(l).toHaveLength(20);
		expect(l[0].id).toBe('t24');
		l = upsertTask(l, mk({ id: 't24', status: 'done', created_at: new Date(2026, 11, 1, 0, 24).toISOString() }));
		expect(l).toHaveLength(20);
		expect(l[0].status).toBe('done');
	});
	it('calcula el porcentaje y deja la barra indeterminada sin total', () => {
		expect(taskPercent({ done: 50, total: 200 })).toBe(25);
		expect(taskPercent({ done: 300, total: 200 })).toBe(100);
		expect(taskPercent({ done: 5, total: 0 })).toBeNull();
	});
	it('cancelar exige el mismo permiso que la tarea', () => {
		expect(canCancel(mk({ kind: 'backup' }), 'operator')).toBe(true);
		expect(canCancel(mk({ kind: 'file.copy' }), 'operator')).toBe(false);
		expect(canCancel(mk({ kind: 'file.copy' }), 'operator', true)).toBe(true);
		expect(canCancel(mk({ kind: 'file.copy' }), 'viewer', true)).toBe(false);
		expect(canCancel(mk({ kind: 'backup_restore' }), 'operator', true)).toBe(false);
		expect(canCancel(mk({ kind: 'file.empty_trash' }), 'operator', true)).toBe(false);
		expect(canCancel(mk({ kind: 'minecraft.staging' }), 'operator', true)).toBe(false);
		expect(canCancel(mk({ kind: 'world.reset' }), 'operator', true)).toBe(false);
		expect(canCancel(mk({ kind: 'backup_restore' }), 'admin')).toBe(true);
		expect(canCancel(mk({ status: 'done' }), 'admin')).toBe(false);
	});
	it('detecta una restauración en curso', () => {
		expect(restoring([mk({ kind: 'backup_restore' })])).toBe(true);
		expect(restoring([mk({ kind: 'backup_restore', status: 'done' }), mk({ id: 'x' })])).toBe(false);
	});
	it('enseña las activas y las recientes, sin las descartadas ni las viejas', () => {
		const now = Date.parse('2026-12-23T20:10:00Z');
		const list = [
			mk({ id: 'a' }),
			mk({ id: 'b', status: 'done', finished_at: '2026-12-23T20:09:30Z' }),
			mk({ id: 'c', status: 'done', finished_at: '2026-12-23T19:00:00Z' }),
			mk({ id: 'd', kind: 'file.copy' }),
			mk({ id: 'e', status: 'failed', finished_at: '2026-12-23T20:09:59Z' })
		];
		const ids = (hidden: string[]) => visibleTasks(list, (k) => k === 'backup', new Set(hidden), now).map((t) => t.id);
		expect(ids([])).toEqual(['a', 'b', 'e']);
		expect(ids(['b'])).toEqual(['a', 'e']);
	});
	it('entiende el mensaje de tarea del WebSocket y normaliza nulos', () => {
		const m = parseServerMessage(JSON.stringify({ type: 'task', task: { id: 't8', kind: 'backup', status: 'running', step: 'Copiando', done: 1048576, total: 8388608 } }));
		expect(m).toMatchObject({ type: 'task', task: { id: 't8', step: 'Copiando', done: 1048576, finished_at: null, error: '' } });
		expect(parseServerMessage('{"type":"task"}')).toBeNull();
		expect(fromApiTask({ id: 'x', status: 'raro' }).status).toBe('running');
	});
});

describe('vigilancia de tareas', () => {
	it('una tarea terminada no vuelve a «en cola» si la respuesta de la petición llega tarde', async () => {
		const { TaskWatcher } = await import('../src/lib/tasks.svelte');
		const w = Object.create(TaskWatcher.prototype) as InstanceType<typeof TaskWatcher>;
		Object.assign(w, { list: [], finished: new Set(), dead: false });
		const seen: string[] = [];
		w.onFinished((t) => seen.push(t.status));
		w.apply(mk({ id: 'x', status: 'failed', error: 'dañado', finished_at: '2026-12-23T20:00:02Z' }));
		w.apply(mk({ id: 'x', status: 'queued' }));
		expect(w.list.map((t) => t.status)).toEqual(['failed']);
		expect(seen).toEqual(['failed']);
	});
});

describe('vigilancia de tareas: historia', () => {
	it('las tareas que ya estaban terminadas al cargar la lista no avisan', async () => {
		const { TaskWatcher } = await import('../src/lib/tasks.svelte');
		const w = Object.create(TaskWatcher.prototype) as InstanceType<typeof TaskWatcher>;
		Object.assign(w, { list: [], finished: new Set(), dead: false });
		const seen: string[] = [];
		w.onFinished((t) => seen.push(t.id));
		w.apply(mk({ id: 'old', status: 'done', finished_at: '2026-12-23T10:00:00Z' }), true);
		w.apply(mk({ id: 'new', status: 'done', finished_at: '2026-12-23T20:00:00Z' }));
		expect(w.list.map((t) => t.id).sort()).toEqual(['new', 'old']);
		expect(seen).toEqual(['new']);
	});
});
