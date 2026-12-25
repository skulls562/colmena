import { afterEach, describe, expect, it } from 'vitest';
import { setLocale } from '../src/lib/i18n';
import { localizeActions } from '../src/lib/minecraft/actionsText.en';
import { CATALOG, describe as describeAction } from '../src/lib/minecraft/catalog';

afterEach(() => setLocale('es'));
const fromServer = () => CATALOG.map((e) => describeAction(e, 'running'));

describe('acciones del servidor en inglés', () => {
	it('en español no toca nada', () => {
		const list = fromServer();
		expect(localizeActions(list)).toBe(list);
	});
	it('en inglés traduce título, descripción, parámetros y opciones por id', () => {
		setLocale('en');
		const op = localizeActions(fromServer()).find((a) => a.id === 'op')!;
		expect(op.title).toBe('Make operator');
		expect(op.params[0].label).toBe('Player');
		const gm = localizeActions(fromServer()).find((a) => a.id === 'gamemode')!;
		expect(gm.params[1].labels?.creative).toBe('Creative');
	});
	it('traduce «cuándo» y «por qué no»', () => {
		setLocale('en');
		const stopped = CATALOG.map((e) => describeAction(e, 'stopped')).find((a) => a.id === 'op')!;
		const out = localizeActions([stopped])[0];
		expect(out.when).toBe('With the server running');
		expect(out.why_not).toBe('The server is stopped: start it first.');
	});
	it('todas las acciones del catálogo tienen traducción y ningún texto queda en español', () => {
		setLocale('en');
		for (const a of localizeActions(fromServer())) expect(a.title, a.id).not.toMatch(/[áéíóúñ]|Cambiar|Quitar|Dar /);
		expect(localizeActions(fromServer()).filter((a) => /[áéíóúñ¿¡]/.test(a.description + a.title + a.when))).toEqual([]);
	});
	it('un id desconocido conserva el texto del servidor', () => {
		setLocale('en');
		const raw = { ...describeAction(CATALOG[0], 'running'), id: 'nueva_accion', title: 'Hacer algo', description: 'Algo nuevo.', when: 'Cuando sea', params: [{ key: 'x', label: 'Dato', type: 'text' as const }] };
		const out = localizeActions([raw])[0];
		expect(out.title).toBe('Hacer algo');
		expect(out.description).toBe('Algo nuevo.');
		expect(out.when).toBe('Cuando sea');
		expect(out.params[0].label).toBe('Dato');
	});
});
