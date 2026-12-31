import { describe, expect, it, vi } from 'vitest';
import type { SetItem, SetPlan } from '../src/lib/minecraft/types';
import { canApply, dragStarted, dropIndex, dropOutcome, insertAt, keyOf, moveTo, planSections, Saver, serversForSet, step, toInput, without } from '../src/lib/sets';

const item = (id: string, over: Partial<SetItem> = {}): SetItem => ({ source: 'modrinth', id, slug: id, name: id, enabled: true, version_id: '', version: '', icon: '', ...over });
const ids = (l: SetItem[]) => l.map((i) => i.id).join('');
const abc = [item('a'), item('b'), item('c')];

describe('orden del perfil', () => {
	it('inserta en su sitio sin repetir ni tocar la lista original', () => {
		expect(ids(insertAt(abc, item('d'), 1))).toBe('adbc');
		expect(ids(insertAt(abc, item('d'), 99))).toBe('abcd');
		expect(insertAt(abc, item('b'), 0)).toBe(abc);
		expect(ids(abc)).toBe('abc');
	});
	it('mueve al hueco señalado contando la lista tal como se ve', () => {
		expect(ids(moveTo(abc, 'modrinth:a', 3))).toBe('bca');
		expect(ids(moveTo(abc, 'modrinth:c', 0))).toBe('cab');
		// Soltarlo justo antes o después de sí mismo no cambia nada.
		expect(moveTo(abc, 'modrinth:b', 1)).toBe(abc);
		expect(moveTo(abc, 'modrinth:b', 2)).toBe(abc);
	});
	it('sube y baja de uno en uno y se para en los extremos', () => {
		expect(ids(step(abc, 'modrinth:b', -1))).toBe('bac');
		expect(ids(step(abc, 'modrinth:b', 1))).toBe('acb');
		expect(step(abc, 'modrinth:a', -1)).toBe(abc);
		expect(step(abc, 'modrinth:c', 1)).toBe(abc);
		expect(step(abc, 'modrinth:zz', 1)).toBe(abc);
	});
	it('quita por tienda e id', () => {
		expect(ids(without(abc, keyOf(abc[1]!)))).toBe('ac');
		expect(ids(without(abc, 'curseforge:b'))).toBe('abc');
	});
	it('al mandar la lista conserva la versión fijada y lo desactivado', () => {
		expect(toInput(item('a'))).toEqual({ source: 'modrinth', id: 'a', enabled: true });
		expect(toInput(item('a', { version_id: 'v1', enabled: false }))).toEqual({ source: 'modrinth', id: 'a', version_id: 'v1', enabled: false });
	});
});

describe('arrastre', () => {
	it('no empieza con un temblor del dedo', () => {
		expect(dragStarted(3, 3)).toBe(false);
		expect(dragStarted(0, 7)).toBe(true);
	});
	it('el hueco sale de las mitades de las filas', () => {
		const rows = [0, 60, 120].map((top) => ({ top, height: 60 }));
		expect(dropIndex(rows, -5)).toBe(0);
		expect(dropIndex(rows, 29)).toBe(0);
		expect(dropIndex(rows, 31)).toBe(1);
		expect(dropIndex(rows, 500)).toBe(3);
		expect(dropIndex([], 10)).toBe(0);
	});
	it('según de dónde sale y dónde cae: añade, mueve, quita o nada', () => {
		expect(dropOutcome('store', 'profile')).toBe('add');
		expect(dropOutcome('store', 'store')).toBe('none');
		expect(dropOutcome('profile', 'profile')).toBe('move');
		expect(dropOutcome('profile', 'store')).toBe('remove');
		expect(dropOutcome('profile', null)).toBe('none');
	});
});

const plan = (over: Partial<SetPlan> = {}): SetPlan => ({
	dry_run: true,
	mode: 'add',
	install: [],
	change: [],
	enable: [],
	disable: [],
	remove: [],
	kept: [],
	manual: [],
	same: 0,
	skipped: [],
	warnings: [],
	needs_stop: false,
	restart_required: false,
	confirm: 'x',
	...over
});
const present = { source: 'modrinth', id: 'a', name: 'A', version: '1', file: 'a.jar', icon: '' };

describe('vista previa', () => {
	it('solo enseña los apartados que tienen algo, con lo que quita antes que lo que se queda', () => {
		const s = planSections(plan({ kept: [present], remove: [present], skipped: [{ name: 'B', reason: 'no hay versión' }] }));
		expect(s.map((x) => x.kind)).toEqual(['remove', 'kept', 'skipped']);
		expect(s[2]!.rows[0]).toMatchObject({ name: 'B', detail: 'no hay versión' });
	});
	it('sin cambios no hay nada que aplicar', () => {
		expect(canApply(plan({ same: 3, kept: [present] }), false)).toBe('empty');
	});
	it('pide apagar solo si hace falta y está encendido', () => {
		const p = plan({ remove: [present], needs_stop: true });
		expect(canApply(p, true)).toBe('stop');
		expect(canApply(p, false)).toBe('ok');
	});
	it('solo se ofrecen los servidores de Minecraft del mismo tipo', () => {
		const srv = (id: string, software: string, template = 'minecraft-java') => ({ id, template, variables: { software } });
		const list = [srv('f', 'fabric'), srv('p', 'paper'), srv('v', 'vanilla'), srv('x', 'fabric', 'otra')];
		expect(serversForSet(list, 'mod').map((i) => i.id)).toEqual(['f']);
		expect(serversForSet(list, 'plugin').map((i) => i.id)).toEqual(['p']);
	});
});

describe('guardado en cola', () => {
	const deferred = () => {
		let resolve!: (v: { rev: number }) => void;
		let reject!: (e: unknown) => void;
		const promise = new Promise<{ rev: number }>((a, b) => ((resolve = a), (reject = b)));
		return { promise, resolve, reject };
	};
	const tick = () => new Promise((r) => setTimeout(r, 0));

	it('manda de uno en uno y, mientras tanto, se queda con la última lista y la revisión nueva', async () => {
		const calls: [string, number][] = [];
		const waits = [deferred(), deferred()];
		const done = vi.fn();
		const s = new Saver<string, { rev: number }>(1, (v, rev) => (calls.push([v, rev]), waits[calls.length - 1]!.promise), done, () => {});
		s.push('uno');
		s.push('dos');
		s.push('tres');
		expect(calls).toEqual([['uno', 1]]);
		expect(s.busy).toBe(true);
		waits[0]!.resolve({ rev: 2 });
		await tick();
		expect(calls).toEqual([['uno', 1], ['tres', 2]]);
		// La respuesta vieja no se pinta: ya hay una lista más nueva en camino.
		expect(done).not.toHaveBeenCalled();
		waits[1]!.resolve({ rev: 3 });
		await tick();
		expect(done).toHaveBeenCalledExactlyOnceWith({ rev: 3 });
		expect(s.busy).toBe(false);
	});
	it('si falla, tira lo pendiente y avisa una vez', async () => {
		const wait = deferred();
		const failed = vi.fn();
		const send = vi.fn(() => wait.promise);
		const s = new Saver<string, { rev: number }>(1, send, () => {}, failed);
		s.push('uno');
		s.push('dos');
		wait.reject(new Error('no'));
		await tick();
		expect(failed).toHaveBeenCalledOnce();
		expect(send).toHaveBeenCalledOnce();
		expect(s.busy).toBe(false);
	});
});
