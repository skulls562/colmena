import { afterEach, describe, expect, it } from 'vitest';
import { setLocale, tProp, tRecipe, tRecipeNote, tRecipeWhy, tSoftware } from '../src/lib/i18n';
import { PROPS_EN, SOFTWARE_EN } from '../src/lib/i18n/en.catalog';
import { RECIPES_EN, RECIPE_DEP_WHY_EN } from '../src/lib/i18n/en.recipes';
import { defsFor } from '../src/lib/minecraft/properties';
import type { McSettingDef } from '../src/lib/minecraft/types';

afterEach(() => setLocale('es'));

const SPANISH_WORD = /\b(servidor(es)?|instancia(s)?|copia(s)? de seguridad|contraseña|jugador(es)?|cerrar|guardar|cancelar|eliminar|portería|mundo(s)?)\b|[¿¡ñ]/i;

describe('traducción de catálogos de la API (props y software)', () => {
	it('en español devuelve tal cual lo que manda la API', () => {
		setLocale('es');
		expect(tProp('motd', 'label', 'Mensaje de bienvenida')).toBe('Mensaje de bienvenida');
		expect(tProp('server-port', 'locked', 'lo asigna Colmena; cámbialo en los puertos de la instancia')).toBe(
			'lo asigna Colmena; cámbialo en los puertos de la instancia'
		);
		expect(tSoftware('paper', 'El más usado para plugins.')).toBe('El más usado para plugins.');
	});

	it('en inglés traduce props y software por identificador y cae al texto de la API si falta', () => {
		setLocale('en');
		expect(tProp('motd', 'label', 'Mensaje de bienvenida')).toBe('Welcome message');
		expect(tProp('pause-when-empty-seconds', 'description', 'Segundos que el servidor espera vacío.')).toBe(
			'Seconds the server waits empty before pausing. 0 or less never pauses.'
		);
		expect(tProp('server-port', 'locked', 'lo asigna Colmena; cámbialo en los puertos de la instancia')).toBe(
			'Assigned by Colmena; change it in the server ports.'
		);
		expect(tProp('management-server-host', 'description', '')).toBe('');
		expect(tProp('mod-desconocido', 'label', 'Etiqueta de la API')).toBe('Etiqueta de la API');
		expect(tProp('mod-desconocido', 'description', 'Descripción de la API')).toBe('Descripción de la API');

		expect(tSoftware('vanilla', 'El servidor oficial de Mojang.')).toBe('Mojang’s official server, with no plugins or mods.');
		expect(tSoftware('desconocido', 'Texto de la API')).toBe('Texto de la API');
	});

	it('defsFor traduce label, description y locked en inglés y respeta español y desconocidos', () => {
		const fromApi: McSettingDef[] = [
			{
				key: 'server-port',
				label: 'Puerto',
				description: 'Por el que se conectan los jugadores.',
				group: 'simple',
				type: 'int',
				default: '25565',
				min: 1024,
				max: 65535,
				locked: 'lo asigna Colmena; cámbialo en los puertos de la instancia'
			},
			{
				key: 'spawn-monsters',
				label: 'Monstruos',
				description: 'Aparecen monstruos.',
				group: 'advanced',
				type: 'bool',
				default: 'true'
			},
			{
				key: 'custom-mod-flag',
				label: 'custom-mod-flag',
				description: 'Colmena no conoce este ajuste; consulta la documentación de tu servidor.',
				group: 'advanced',
				type: 'string',
				default: ''
			}
		];

		setLocale('es');
		const esDefs = defsFor(fromApi, '1.21.4');
		expect(esDefs[0].label).toBe('Puerto');
		expect(esDefs[0].help).toBe('Por el que se conectan los jugadores.');
		expect(esDefs[0].lockedReason).toBe('lo asigna Colmena; cámbialo en los puertos de la instancia');
		expect(esDefs[1].help).toBe('Aparecen monstruos.');

		setLocale('en');
		const enDefs = defsFor(fromApi, '1.21.4');
		expect(enDefs[0].label).toBe('Port');
		expect(enDefs[0].help).toBe('The port players connect to.');
		expect(enDefs[0].lockedReason).toBe('Assigned by Colmena; change it in the server ports.');
		expect(enDefs[1].label).toBe('Monsters');
		expect(enDefs[1].help).toBe('Monsters spawn.');
		expect(enDefs[2].label).toBe('custom-mod-flag');
		expect(enDefs[2].help).toBe('Colmena no conoce este ajuste; consulta la documentación de tu servidor.');
	});

	it('todas las traducciones del catálogo están completas y sin palabras españolas evidentes', () => {
		expect(Object.keys(PROPS_EN).length).toBe(79);
		expect(Object.keys(SOFTWARE_EN).sort()).toEqual(['fabric', 'folia', 'forge', 'neoforge', 'paper', 'purpur', 'quilt', 'vanilla']);

		for (const [key, entry] of Object.entries(PROPS_EN)) {
			expect(entry.label.trim(), `${key}.label`).not.toBe('');
			expect(SPANISH_WORD.test(entry.label), `${key}.label`).toBe(false);
			if (entry.description !== undefined) {
				expect(entry.description.trim(), `${key}.description`).not.toBe('');
				expect(SPANISH_WORD.test(entry.description), `${key}.description`).toBe(false);
			}
			if (entry.locked !== undefined) {
				expect(entry.locked.trim(), `${key}.locked`).not.toBe('');
				expect(SPANISH_WORD.test(entry.locked), `${key}.locked`).toBe(false);
			}
		}
		for (const [id, desc] of Object.entries(SOFTWARE_EN)) {
			expect(desc.trim(), id).not.toBe('');
			expect(SPANISH_WORD.test(desc), id).toBe(false);
		}
	});
});

describe('traducción del catálogo de recetas', () => {
	it('en español devuelve tal cual lo que manda la API', () => {
		setLocale('es');
		expect(tRecipe('supervivencia', 'name', 'Supervivencia con amigos')).toBe('Supervivencia con amigos');
		expect(tRecipe('supervivencia', 'summary', 'Resumen de la API')).toBe('Resumen de la API');
		expect(tRecipeWhy('supervivencia', 'Vebnzrzj', 'Motivo de la API')).toBe('Motivo de la API');
		expect(tRecipeNote('supervivencia', 0, 'Nota de la API')).toBe('Nota de la API');
	});

	it('en inglés traduce name, summary, why y notes por identificador y usa la API como respaldo', () => {
		setLocale('en');
		expect(tRecipe('supervivencia', 'name', 'Supervivencia con amigos')).toBe('Survival with friends');
		expect(tRecipe('administrar', 'summary', 'Resumen ES')).toMatch(/strangers can join/);
		expect(tRecipeWhy('supervivencia', 'hXiIvTyT', 'Casas, warps')).toMatch(/Homes, warps/);
		expect(tRecipeWhy('supervivencia', 'otro-dep', 'Lo necesita otro de la receta.')).toBe(RECIPE_DEP_WHY_EN);
		expect(tRecipeNote('administrar', 0, 'Nota 0 ES')).toMatch(/No anti-cheat is perfect/);
		expect(tRecipeNote('administrar', 1, 'Nota 1 ES')).toMatch(/Ask before joining” or the allowlist/);

		// Respaldo de la API para desconocidos o vacíos.
		expect(tRecipe('receta-nueva', 'name', 'Receta de la API')).toBe('Receta de la API');
		expect(tRecipe('supervivencia', 'name', '')).toBe('');
		expect(tRecipeWhy('supervivencia', 'id-nuevo', 'Motivo de la API')).toBe('Motivo de la API');
		expect(tRecipeNote('administrar', 9, 'Nota extra de la API')).toBe('Nota extra de la API');
		expect(tRecipeNote('fabric-rendimiento', 0, 'Nota nueva')).toBe('Nota nueva');
	});

	it('cubre las 8 recetas completas y sin palabras españolas evidentes', () => {
		expect(Object.keys(RECIPES_EN).sort()).toEqual([
			'administrar',
			'creativo',
			'fabric-comodidad',
			'fabric-rendimiento',
			'minijuegos',
			'neoforge-rendimiento',
			'otras-versiones',
			'supervivencia'
		]);

		for (const [id, r] of Object.entries(RECIPES_EN)) {
			expect(r.name.trim(), `${id}.name`).not.toBe('');
			expect(SPANISH_WORD.test(r.name), `${id}.name`).toBe(false);
			expect(r.summary.trim(), `${id}.summary`).not.toBe('');
			expect(SPANISH_WORD.test(r.summary), `${id}.summary`).toBe(false);
			expect(Object.keys(r.why).length, `${id}.why`).toBeGreaterThan(0);
			for (const [itemId, why] of Object.entries(r.why)) {
				expect(why.trim(), `${id}.${itemId}`).not.toBe('');
				expect(SPANISH_WORD.test(why), `${id}.${itemId}`).toBe(false);
				expect(/[áéíóúñ¿¡]/i.test(why), `${id}.${itemId}`).toBe(false);
			}
			for (const [i, note] of (r.notes ?? []).entries()) {
				expect(note.trim(), `${id}.notes[${i}]`).not.toBe('');
				expect(SPANISH_WORD.test(note), `${id}.notes[${i}]`).toBe(false);
				expect(/[áéíóúñ¿¡]/i.test(note), `${id}.notes[${i}]`).toBe(false);
			}
		}
	});
});
