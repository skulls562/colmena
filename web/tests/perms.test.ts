import { describe, expect, it } from 'vitest';
import { mcSections, sectionFrom } from '../src/lib/minecraft/nav';
import { fromApiInstance } from '../src/lib/model';
import { CAPS, canOn, hasCap, stepsCaps, toggleCap } from '../src/lib/perms';
import type { Access, Cap } from '../src/lib/types';

const inst = (access: Access, ...caps: Cap[]) => ({ access, caps });

describe('canOn', () => {
	it('pide el nivel y el área', () => {
		expect(canOn(inst('operator', 'view', 'power'), 'power', 'operator')).toEqual({ ok: true, reason: '' });
		expect(canOn(inst('operator', 'view'), 'power', 'operator').ok).toBe(false);
		expect(canOn(inst('viewer', 'view', 'power'), 'power', 'operator').ok).toBe(false);
		expect(canOn({ caps: ['view', 'power'] }, 'power', 'operator').ok).toBe(false);
		expect(canOn(undefined, 'power', 'viewer').ok).toBe(false);
	});
	it('la razón dice qué falta: nivel, permiso de cambiar archivos, ser el dueño o el área', () => {
		const why = (a: Access, min: Access) => canOn(inst(a, 'view'), 'console', min).reason;
		expect(new Set([why('viewer', 'operator'), why('operator', 'editor'), why('editor', 'owner'), why('owner', 'operator')]).size).toBe(4);
	});
	it('sin caps leídas no esconde nada: manda el servidor', () => {
		expect(hasCap({}, 'files')).toBe(true);
		expect(hasCap(undefined, 'files')).toBe(true);
		expect(hasCap(inst('viewer'), 'view')).toBe(false);
	});
	it('el nivel, las áreas y el dueño llegan de la API; un nivel desconocido no da nada', () => {
		expect(fromApiInstance({ id: 'a', caps: ['view'], access: 'viewer', shared_by: 'ana' })).toMatchObject({ caps: ['view'], access: 'viewer', shared_by: 'ana' });
		expect(fromApiInstance({ id: 'a' }).caps).toBeUndefined();
		expect(fromApiInstance({ id: 'a', access: 'dios' }).access).toBeUndefined();
	});
});

describe('secciones de Minecraft', () => {
	it('solo las del área; una sin permiso cae en el resumen', () => {
		const allowed = mcSections(inst('viewer', 'view', 'console'));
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
});
