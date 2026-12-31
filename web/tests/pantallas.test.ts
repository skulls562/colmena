import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '../src/lib/api';
import { keepFailed } from '../src/lib/hoy';
import { instances, pauseToast, refreshInstances, resumeToast, toast, toasts } from '../src/lib/stores.svelte';

afterEach(() => {
	vi.useRealTimers();
	vi.restoreAllMocks();
	toasts.list = [];
});

describe('avisos: pausa al pasar el puntero', () => {
	it('mientras está en pausa no se va y al soltarlo dura lo que le quedaba', () => {
		vi.useFakeTimers();
		toast('hola');
		const id = toasts.list[0]!.id;
		vi.advanceTimersByTime(3000);
		pauseToast(id);
		pauseToast(id);
		vi.advanceTimersByTime(60000);
		expect(toasts.list).toHaveLength(1);
		resumeToast(id);
		resumeToast(id);
		vi.advanceTimersByTime(999);
		expect(toasts.list).toHaveLength(1);
		vi.advanceTimersByTime(1);
		expect(toasts.list).toHaveLength(0);
	});
});

describe('lista de servidores: hora de la última consulta buena', () => {
	it('solo avanza si la consulta salió bien', async () => {
		vi.useFakeTimers();
		vi.setSystemTime(1000);
		const list = vi.spyOn(api, 'listInstances').mockRejectedValueOnce(new Error('caído'));
		await refreshInstances();
		expect(instances.updatedAt).toBe(0);
		list.mockResolvedValueOnce([]);
		await refreshInstances();
		expect(instances.updatedAt).toBe(1000);
		vi.setSystemTime(9000);
		list.mockRejectedValueOnce(new Error('caído'));
		await refreshInstances();
		expect(instances.updatedAt).toBe(1000);
	});
});

describe('/hoy: solicitudes ante un fallo puntual', () => {
	const g = (id: string, n: number) => ({ inst: { id }, requests: Array(n).fill(0) });
	it('conserva lo que había del servidor que no contestó, en el orden de la lista', () => {
		const out = keepFailed([g('a', 1), g('b', 2)], [g('c', 1)], ['b'], ['a', 'b', 'c']);
		expect(out.map((x) => [x.inst.id, x.requests.length])).toEqual([['b', 2], ['c', 1]]);
	});
});
