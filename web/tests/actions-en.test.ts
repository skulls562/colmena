import { existsSync, readFileSync } from 'node:fs';
import { afterEach, describe, expect, it } from 'vitest';
import { setLocale } from '../src/lib/i18n';
import { ACTIONS_EN, localizeAction, localizeActions, localizeFixTitle, localizePhrase, localizeReason, tAction } from '../src/lib/minecraft/actionsText.en';
import { CATALOG, describe as describeAction } from '../src/lib/minecraft/catalog';
import type { McActionDef } from '../src/lib/minecraft/types';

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
	it('incluye las cuatro reparaciones de repairs.go y respeta español y respaldos', () => {
		const repairIds = ['online_mode_on', 'whitelist_property_off', 'allow_proxies', 'drop_unread_settings'];
		const file = new URL('../../internal/mc/players/repairs.go', import.meta.url);
		if (existsSync(file)) {
			const fromGo = [...readFileSync(file, 'utf8').matchAll(/Repair\w+\s*=\s*"([a-z_]+)"/g)].map((m) => m[1]);
			expect(fromGo).toEqual(repairIds);
		}
		for (const id of repairIds) {
			expect(ACTIONS_EN[id]?.title.trim(), id).toBeTruthy();
			expect(ACTIONS_EN[id]?.description.trim(), id).toBeTruthy();
			expect(ACTIONS_EN[id].title + ACTIONS_EN[id].description, id).not.toMatch(/[áéíóúñ¿¡]/i);
		}

		setLocale('es');
		expect(tAction('online_mode_on', 'title', 'Comprobar cuentas de Minecraft')).toBe('Comprobar cuentas de Minecraft');
		expect(localizeFixTitle('allow_proxies', 'Admitir las conexiones de la portería')).toBe('Admitir las conexiones de la portería');
		expect(localizeReason('Destrozos')).toBe('Destrozos');

		setLocale('en');
		const repair: McActionDef = {
			id: 'allow_proxies',
			group: 'settings',
			title: 'Admitir las conexiones de la portería',
			description: 'Con la portería delante, todas las conexiones llegan desde este equipo. Se aplica al reiniciar.',
			kind: 'setting',
			params: [],
			danger: false,
			admin_only: false,
			when: 'En cualquier momento',
			available: true
		};
		const loc = localizeAction(repair);
		expect(loc.title).toBe('Allow connections from the Gate');
		expect(loc.description).toBe('With the Gate in front, every connection arrives from this machine. Applies on restart.');
		expect(loc.when).toBe('Any time');
		expect(localizeFixTitle('online_mode_on', 'Comprobar cuentas de Minecraft')).toBe('Verify Minecraft accounts');
		expect(localizeFixTitle('accept_eula', 'Aceptar el EULA de Minecraft')).toBe('Accept the Minecraft EULA');
		// Títulos dinámicos del doctor (con cifras propias) no se pisan por el título genérico de la acción.
		expect(localizeFixTitle('set_ram', 'Subir la memoria del juego a 6144 MB')).toBe('Subir la memoria del juego a 6144 MB');
		expect(localizeReason('Trampas')).toBe('Cheating');
		expect(localizeReason('Motivo personalizado')).toBe('Motivo personalizado');
		expect(localizePhrase('El servidor está encendido: apágalo primero.')).toBe('The server is running: stop it first.');
		expect(localizePhrase('Otro aviso de la API')).toBe('Otro aviso de la API');
	});
});
