import { describe, expect, it } from 'vitest';
import { baseName, copyName, crumbs, join, normalize, parent, validName, validPath } from '../src/lib/paths';

describe('rutas', () => {
	it('normaliza a la forma del servidor', () => {
		expect(normalize('')).toBe('.');
		expect(normalize('./mods//a.jar/')).toBe('mods/a.jar');
		expect(normalize('\\mods\\a.jar')).toBe('mods/a.jar');
		expect(join('.', 'x')).toBe('x');
		expect(join('mods', 'a.jar')).toBe('mods/a.jar');
	});
	it('padre y nombre', () => {
		expect(parent('mods/a.jar')).toBe('mods');
		expect(parent('mods')).toBe('.');
		expect(parent('.')).toBe('.');
		expect(baseName('mods/a.jar')).toBe('a.jar');
		expect(baseName('.')).toBe('');
	});
	it('migas de pan', () => {
		expect(crumbs('.')).toEqual([{ name: '', path: '.' }]);
		expect(crumbs('a/b')).toEqual([
			{ name: '', path: '.' },
			{ name: 'a', path: 'a' },
			{ name: 'b', path: 'a/b' }
		]);
	});
	it('rechaza los nombres que el servidor rechaza', () => {
		expect(validName('')).toBe('empty');
		expect(validName('a/b')).toBe('slash');
		expect(validName('..')).toBe('dots');
		expect(validName('NUL')).toBe('reserved');
		expect(validName('com1.txt')).toBe('reserved');
		expect(validName('termina.')).toBe('reserved');
		expect(validName('.colmena')).toBe('internal');
		expect(validName('a'.repeat(256))).toBe('long');
		expect(validName('mapa nuevo (1).zip')).toBeNull();
	});
	it('valida rutas enteras', () => {
		expect(validPath('mods/ok.jar')).toBeNull();
		expect(validPath('/etc/passwd')).toBe('absolute');
		expect(validPath('C:\\x')).toBe('absolute');
		expect(validPath('a/.colmena/x')).toBe('internal');
		expect(validPath('a/CON/x')).toBe('reserved');
		expect(validPath('.')).toBe('empty');
	});
	it('propone un nombre de copia que no choca', () => {
		expect(copyName('a.txt', new Set(['a.txt']))).toBe('a (copia).txt');
		expect(copyName('a.txt', new Set(['a (copia).txt']))).toBe('a (copia 2).txt');
		expect(copyName('Makefile', new Set())).toBe('Makefile (copia)');
	});
});
