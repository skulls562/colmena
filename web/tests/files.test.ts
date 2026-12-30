import { describe, expect, it } from 'vitest';
import { checkUpload, fileKind, filePerms, isArchive, sortEntries, suggestArchive, textVerdict, uploadConflicts } from '../src/lib/files';
import type { FileEntry } from '../src/lib/types';

const f = (name: string, o: Partial<FileEntry> = {}): FileEntry => ({ name, path: name, type: 'file', size: 10, modified_at: '2026-12-01T00:00:00Z', ...o });

describe('archivos', () => {
	it('las carpetas van primero y se ordena por el criterio', () => {
		const list = [f('b.txt', { size: 5 }), f('a.txt', { size: 50 }), f('zeta', { type: 'dir', size: 0 }), f('Alfa', { type: 'dir', size: 0 })];
		expect(sortEntries(list, { key: 'name', desc: false }).map((e) => e.name)).toEqual(['Alfa', 'zeta', 'a.txt', 'b.txt']);
		expect(sortEntries(list, { key: 'size', desc: true }).map((e) => e.name)).toEqual(['zeta', 'Alfa', 'a.txt', 'b.txt']);
	});
	it('ordena numéricamente los nombres (mod2 antes que mod10)', () => {
		expect(sortEntries([f('mod10'), f('mod2')], { key: 'name', desc: false }).map((e) => e.name)).toEqual(['mod2', 'mod10']);
	});
	it('reconoce archivos comprimidos y tipos', () => {
		expect(isArchive('mundo.tar.gz')).toBe(true);
		expect(isArchive('mundo.TAR.ZST')).toBe(true);
		expect(isArchive('notas.txt')).toBe(false);
		expect(fileKind(f('a.jar'))).toBe('binary');
		expect(fileKind(f('server.properties'))).toBe('text');
		expect(fileKind(f('x.zip'))).toBe('archive');
		expect(fileKind(f('d', { type: 'dir' }))).toBe('folder');
	});
	it('avisa del tamaño antes de abrir como texto', () => {
		expect(textVerdict(f('a.yml', { size: 1000 }))).toBe('ok');
		expect(textVerdict(f('a.log', { size: 300 * 1024 }))).toBe('large');
		expect(textVerdict(f('a.log', { size: 3 * 1024 * 1024 }))).toBe('toobig');
		expect(textVerdict(f('a.jar', { size: 10 }))).toBe('binary');
		expect(textVerdict(f('d', { type: 'dir' }))).toBe('binary');
	});
	it('los permisos siguen el nivel y las claves de la instancia', () => {
		const viewer = filePerms('viewer', false, false);
		expect(viewer.write.ok).toBe(false);
		expect(viewer.write.reason).toContain('mirar');
		expect(viewer.download.ok).toBe(true);
		expect(filePerms('viewer', true, false).download.ok).toBe(false);
		expect(filePerms('operator', true, false).download.ok).toBe(true);
		const editor = filePerms('editor', false, false);
		expect(editor.write.ok).toBe(true);
		expect(editor.emptyTrash.ok).toBe(false);
		const plain = filePerms('operator', false, false);
		expect(plain.write.ok).toBe(false);
		expect(plain.fetch.ok).toBe(false);
		expect(plain.write.reason).toContain('dueño');
		expect(plain.read.ok && plain.download.ok).toBe(true);
		expect(filePerms('owner', false, false).emptyTrash.ok).toBe(true);
		// Descargar de la red local pide ser el dueño y administrar el equipo.
		expect(filePerms('editor', false, true).fetchPrivate.ok).toBe(false);
		expect(filePerms('owner', false, false).fetchPrivate.ok).toBe(false);
		expect(filePerms('owner', false, true).fetchPrivate.ok).toBe(true);
	});
	it('propone nombre de zip y detecta choques al subir', () => {
		expect(suggestArchive('mods', ['sodium.jar'])).toBe('mods/sodium.zip');
		expect(suggestArchive('.', ['a', 'b'])).toBe('archivos.zip');
		expect(uploadConflicts([{ name: 'a.txt' }, { name: 'n.txt' }], [f('a.txt')])).toEqual(['a.txt']);
	});
	it('respeta los límites de subida del servidor', () => {
		expect(checkUpload(Array.from({ length: 1001 }, () => ({ size: 1 })))).toBe('many');
		expect(checkUpload([{ size: 9 * 1024 ** 3 }])).toBe('big');
		expect(checkUpload([{ size: 100 }])).toBeNull();
	});
});
