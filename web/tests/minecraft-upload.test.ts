import { describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { ApiError } from '../src/lib/errors';
import { checkContentFiles, uploadQuestion } from '../src/lib/minecraft/upload';

const MB = 1024 * 1024;
async function createMockBackend() {
	const store = new Map<string, string>([['colmena.mock.admin', 'admin'], ['colmena.mock.session', 'admin']]);
	vi.stubGlobal('localStorage', { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) });
	const { mockFetch, mockRawUpload } = await import('../src/lib/mock');
	return { api: createHttpBackend(mockFetch as unknown as typeof fetch, '', null, undefined, undefined, mockRawUpload), id: 'k3f9x2m7qa' };
}

const f = (name: string, size = MB) => ({ name, size });

describe('subir plugins y mods propios', () => {
	it('solo .jar y .zip, hasta 50, 512 MB cada uno y 1 GB en total (límites del servidor)', () => {
		expect(checkContentFiles([f('a.jar'), f('b.ZIP')])).toBeNull();
		expect(checkContentFiles([])).toBe('none');
		expect(checkContentFiles([f('a.jar'), f('foto.png')])).toBe('type');
		expect(checkContentFiles(Array.from({ length: 51 }, (_, i) => f(`${i}.jar`, 1)))).toBe('many');
		expect(checkContentFiles([f('a.jar', 513 * MB)])).toBe('big');
		expect(checkContentFiles([f('a.jar', 400 * MB), f('b.jar', 400 * MB), f('c.jar', 400 * MB)])).toBe('big');
	});

	it('sabe qué errores se arreglan preguntando', () => {
		expect(uploadQuestion(new ApiError(409, 'x', 'conflict', 'replace'))).toBe('replace');
		expect(uploadQuestion(new ApiError(409, 'x', 'client_only'))).toBe('force');
		expect(uploadQuestion(new ApiError(409, 'x', 'wrong_loader'))).toBe('force');
		expect(uploadQuestion(new ApiError(409, 'x', 'conflict'))).toBeNull();
		expect(uploadQuestion(new ApiError(413, 'x', 'too_large', 'file'))).toBeNull();
	});

	it('el cliente manda todos los archivos a la ruta de subida con las confirmaciones', () => {
		const raw = vi.fn(() => ({ promise: new Promise<never>(() => {}), abort: () => {} }));
		const api = createHttpBackend(vi.fn() as unknown as typeof fetch, '', null, undefined, undefined, raw);
		const files = [new File(['a'], 'a.jar'), new File(['b'], 'b.jar')];
		api.mcContentUpload('i 1', files, {}, () => {});
		api.mcContentUpload('i 1', files, { replace: true, force: true }, () => {});
		const calls = raw.mock.calls as unknown as [string, File[]][];
		expect(calls[0][0]).toBe('/api/instances/i%201/content/upload');
		expect(calls[0][1]).toHaveLength(2);
		expect(calls[1][0]).toBe('/api/instances/i%201/content/upload?replace=true&force=true');
	});

	it('la maqueta instala, pide confirmar el repetido y rechaza lo que no es jar', async () => {
		const mock = await createMockBackend();
		const send = (name: string, opts = {}) => mock.api.mcContentUpload(mock.id, [new File(['x'], name)], opts, () => {}).promise;
		const done = await send('mi-plugin.jar');
		expect(done.installed[0]).toMatchObject({ source: 'local', file: 'mi-plugin.jar' });
		expect((await mock.api.mcContentList(mock.id)).items.some((i) => i.file === 'mi-plugin.jar')).toBe(true);
		await expect(send('mi-plugin.jar')).rejects.toMatchObject({ status: 409, field: 'replace' });
		await expect(send('mi-plugin.jar', { replace: true })).resolves.toBeTruthy();
		await expect(send('solo-client.jar')).rejects.toMatchObject({ code: 'client_only' });
		await expect(send('nota.txt')).rejects.toMatchObject({ status: 400 });
	});
});
