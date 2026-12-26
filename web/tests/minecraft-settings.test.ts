import { describe, expect, it } from 'vitest';
import { CATALOG, changedKeys, defsFor, draftErrors, restartKeys, rowsFor, validateProp, defOf } from '../src/lib/minecraft/properties';
import type { McSettingDef } from '../src/lib/minecraft/types';
import { sectionFrom } from '../src/lib/minecraft/nav';

const props = { motd: 'Hola', 'max-players': '20', difficulty: 'normal', 'level-seed': '123', 'prefer-jni-in-linux': 'true', 'rcon.password': 'secreto' };

describe('server.properties simple y avanzado', () => {
	it('el modo simple trae unos diez ajustes', () => {
		const rows = rowsFor(props, 'simple', '');
		expect(rows).toHaveLength(10);
		expect(rows.every((r) => r.def.simple)).toBe(true);
	});
	it('el avanzado trae el catálogo y las claves desconocidas como «otros»', () => {
		const rows = rowsFor(props, 'advanced', '');
		expect(rows.length).toBeGreaterThan(CATALOG.length);
		expect(rows.find((r) => r.def.key === 'prefer-jni-in-linux')?.def.group).toBe('other');
	});
	it('la clave de RCON y la del puerto están bloqueadas (las gestiona Colmena)', () => {
		const rows = rowsFor(props, 'advanced', '');
		expect(rows.find((r) => r.def.key === 'rcon.password')?.def.locked).toBe(true);
		expect(rows.find((r) => r.def.key === 'server-port')?.def.locked).toBe(true);
	});
	it('la búsqueda ignora tildes y mayúsculas y mira clave, nombre y ayuda', () => {
		expect(rowsFor(props, 'advanced', 'VISION').map((r) => r.def.key)).toContain('view-distance');
		expect(rowsFor(props, 'advanced', 'level-seed')).toHaveLength(1);
		expect(rowsFor(props, 'simple', 'zzzz')).toEqual([]);
	});
	it('marca lo distinto del valor por defecto', () => {
		const r = rowsFor({ difficulty: 'hard' }, 'simple', '').find((x) => x.def.key === 'difficulty');
		expect(r?.changedFromDefault).toBe(true);
		expect(rowsFor({}, 'simple', '').every((x) => !x.changedFromDefault)).toBe(true);
	});
	it('valida por tipo', () => {
		expect(validateProp(defOf('max-players')!, 'abc')).toBe('int');
		expect(validateProp(defOf('max-players')!, '0')).toBe('range');
		expect(validateProp(defOf('max-players')!, '20')).toBeNull();
		expect(validateProp(defOf('difficulty')!, 'imposible')).toBe('option');
		expect(validateProp(defOf('pvp')!, 'si')).toBe('bool');
		expect(validateProp(defOf('motd')!, 'x'.repeat(60))).toBe('long');
		expect(validateProp(defOf('motd')!, 'a\nb')).toBe('line');
	});
	it('detecta cambios, ignora los bloqueados y dice cuáles piden reinicio', () => {
		const draft = { ...props, motd: 'Nuevo', 'online-mode': 'false', 'server-port': '9999' };
		const keys = changedKeys(props, draft);
		expect(keys.sort()).toEqual(['motd', 'online-mode']);
		expect(restartKeys(keys)).toEqual(['online-mode']);
		expect(draftErrors(props, { ...props, 'max-players': 'x' })).toEqual({ 'max-players': 'int' });
	});
});

describe('navegación', () => {
	it('una sección desconocida cae en el resumen', () => {
		expect(sectionFrom('consola')).toBe('consola');
		expect(sectionFrom('nada')).toBe('resumen');
		expect(sectionFrom('asistente')).toBe('resumen');
		expect(sectionFrom(null)).toBe('resumen');
	});
});

describe('ajustes según la versión instalada', () => {
	const keys = (defs: ReturnType<typeof defsFor>) => defs.map((d) => d.key);
	it('pvp ya no se ofrece desde 1.21.9 (es una regla del mundo)', () => {
		expect(keys(defsFor(undefined, '1.21.4'))).toContain('pvp');
		expect(keys(defsFor(undefined, '1.21.8'))).toContain('pvp');
		expect(keys(defsFor(undefined, '1.21.9'))).not.toContain('pvp');
		expect(keys(defsFor(undefined, '26.3'))).not.toContain('pvp');
		expect(keys(defsFor(undefined, 'latest'))).toContain('pvp');
		expect(rowsFor({}, 'simple', '', defsFor(undefined, '26.3')).map((r) => r.def.key)).not.toContain('pvp');
	});
	it('con servidor real manda su lista: lo que no trae, no se muestra, y lo bloqueado dice por qué', () => {
		const settings: McSettingDef[] = [
			{ key: 'motd', label: 'Mensaje', description: 'Lo que se ve', group: 'simple', type: 'string', default: 'a' },
			{ key: 'max-players', label: 'Máx.', description: '', group: 'simple', type: 'int', default: '20', min: 1, max: 100000 },
			{ key: 'server-port', label: 'Puerto', description: '', group: 'advanced', type: 'int', default: '25565', locked: 'Sale de ports.game' }
		];
		const defs = defsFor(settings, '26.3');
		expect(rowsFor({ motd: 'x' }, 'simple', '', defs).map((r) => r.def.key)).toEqual(['motd', 'max-players']);
		expect(rowsFor({}, 'advanced', '', defs).map((r) => r.def.key)).toEqual(['motd', 'max-players', 'server-port']);
		expect(defs[2]).toMatchObject({ locked: true, lockedReason: 'Sale de ports.game' });
		expect(validateProp(defs[1], '100001')).toBe('range');
		expect(changedKeys({ 'server-port': '1' }, { 'server-port': '2' }, defs)).toEqual([]);
	});
});
