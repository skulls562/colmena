import { describe, expect, it } from 'vitest';
import { mcSections, sectionFrom } from '../src/lib/minecraft/nav';
import { fromApiInstance, fromApiUser } from '../src/lib/model';
import { areaChoice, areaPermissions, CAPS, canOn, hasCap, stepsCaps, toggleCap } from '../src/lib/perms';
import type { Cap } from '../src/lib/types';

const inst = (...caps: Cap[]) => ({ caps });

describe('canOn', () => {
	it('pide el rol y el área', () => {
		expect(canOn(inst('view', 'power'), 'power', 'operator', 'operator')).toEqual({ ok: true, reason: '' });
		expect(canOn(inst('view'), 'power', 'operator', 'operator').ok).toBe(false);
		expect(canOn(inst('view', 'power'), 'power', 'operator', 'viewer').ok).toBe(false);
		expect(canOn(inst('view', 'power'), 'power', 'operator', undefined).ok).toBe(false);
	});
	it('la razón dice primero el rol y después el área', () => {
		const role = canOn(inst('view'), 'console', 'operator', 'viewer').reason;
		const area = canOn(inst('view'), 'console', 'operator', 'operator').reason;
		expect(role).not.toBe(area);
		expect(area).toContain('en este servidor');
	});
	it('sin caps leídas no esconde nada: manda el servidor', () => {
		expect(hasCap({}, 'files')).toBe(true);
		expect(hasCap(undefined, 'files')).toBe(true);
		expect(hasCap(inst(), 'view')).toBe(false);
	});
	it('las caps y los permisos llegan de la API', () => {
		expect(fromApiInstance({ id: 'a', caps: ['view'] }).caps).toEqual(['view']);
		expect(fromApiInstance({ id: 'a' }).caps).toBeUndefined();
		expect(fromApiUser({ permissions: { default: ['view'], servers: {} } }).permissions).toEqual({ default: ['view'], servers: {} });
		expect(fromApiUser({}).permissions).toBeUndefined();
	});
});

describe('secciones de Minecraft', () => {
	it('solo las del área; una sin permiso cae en el resumen', () => {
		const allowed = mcSections(inst('view', 'console'));
		expect(allowed).toEqual(['resumen', 'consola', 'graficas']);
		expect(sectionFrom('archivos', allowed)).toBe('resumen');
		expect(sectionFrom('consola', allowed)).toBe('consola');
	});
});

describe('tareas programadas', () => {
	it('junta las áreas de los pasos', () => {
		expect(stepsCaps([{ action: 'backup' }, { action: 'restart' }, { action: 'wait', seconds: 5 }])).toEqual(['power', 'backups']);
		expect(stepsCaps([{ action: 'notify', webhook: 'x', message: '' }])).toEqual(CAPS);
	});
});

describe('elección de áreas', () => {
	it('marcar un área marca ver; quitar ver lo quita todo', () => {
		expect(toggleCap([], 'files', true)).toEqual(['view', 'files']);
		expect(toggleCap(['view', 'files'], 'view', false)).toEqual([]);
		expect(toggleCap(['view', 'files'], 'files', false)).toEqual(['view']);
	});
	it('una cuenta nueva alcanza todos los servidores', () => {
		expect(areaPermissions(areaChoice(undefined, ['a']))).toEqual({ default: [...CAPS], servers: {} });
	});
	it('al elegir, cada servidor lleva su fila y los nuevos no entran solos', () => {
		const c = areaChoice(undefined, ['a', 'b']);
		c.all = false;
		c.rows.b = [];
		expect(areaPermissions(c)).toEqual({ default: [], servers: { a: [...CAPS], b: [] } });
	});
	it('guardar sin tocar conserva lo que la cuenta tenía', () => {
		const p = { default: ['view'] as Cap[], servers: { a: ['view', 'power'] as Cap[] } };
		expect(areaPermissions(areaChoice(p, ['a', 'b']))).toEqual({ default: ['view'], servers: { a: ['view', 'power'], b: ['view'] } });
	});
});
