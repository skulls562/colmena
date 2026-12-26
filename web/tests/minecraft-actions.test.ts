import { readFileSync, existsSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { blockedReason, isBedrockName, isReason, isValidName, layout, move, normalizeName, playerActions, playerState, requestParams, suggestions, togglePin, toggleHidden, validateParam, validateParams, initialValues } from '../src/lib/minecraft/actions';
import { actionById, ActionError, availability, CATALOG, catalogEntry, describe as describeAction, prepare, REASONS, whenText } from '../src/lib/minecraft/catalog';
import type { McActionDef, McActionPrefs, McPlayers } from '../src/lib/minecraft/types';

const def = (id: string, phase = 'running'): McActionDef => describeAction(catalogEntry(id)!, phase);
const all = (phase = 'running') => CATALOG.map((e) => describeAction(e, phase));
const prefs = (over: Partial<McActionPrefs> = {}): McActionPrefs => ({ order: CATALOG.map((a) => a.id), pinned: [], hidden: [], ...over });

describe('catálogo espejo del servidor', () => {
	it('tiene las mismas acciones, en el mismo orden, que internal/mc/players/catalog.go', () => {
		const file = new URL('../../internal/mc/players/catalog.go', import.meta.url);
		if (!existsSync(file)) return; // fuera del repositorio completo no hay con qué comparar
		const ids = [...readFileSync(file, 'utf8').matchAll(/\{ID: "([a-z_]+)"/g)].map((m) => m[1]);
		expect(CATALOG.map((a) => a.id)).toEqual(ids);
	});
	it('es cerrado y sin repetidos', () => {
		expect(new Set(CATALOG.map((a) => a.id)).size).toBe(CATALOG.length);
		expect(catalogEntry('rm -rf')).toBeUndefined();
		expect(actionById('op')).toEqual({ id: 'op', danger: true });
		expect(actionById('weather')?.danger).toBe(false);
	});
	it('las que piden confirmar siempre son las del servidor', () => {
		expect(all().filter((a) => a.danger).map((a) => a.id).sort()).toEqual(['accept_eula', 'ban', 'op', 'reinstall', 'restart', 'stop']);
	});
});

describe('motivos cerrados de kick y ban', () => {
	it('solo hay cuatro y son los del servidor', () => {
		expect([...REASONS]).toEqual(['Trampas', 'Destrozos', 'Mal comportamiento', 'Spam']);
		expect(def('kick').params.find((p) => p.key === 'reason')?.options).toEqual([...REASONS]);
		expect(def('ban').params.find((p) => p.key === 'reason')?.options).toEqual([...REASONS]);
	});
	it('no hay texto libre: cualquier otro motivo se rechaza', () => {
		expect(isReason('Spam')).toBe(true);
		expect(isReason('spam')).toBe(false);
		expect(isReason('Destruyó la casa; stop')).toBe(false);
		expect(validateParams(def('ban'), { player: 'Tomas', reason: 'Destruyó la casa' })).toEqual({ reason: 'option' });
		expect(validateParams(def('ban'), { player: 'Tomas', reason: 'Trampas' })).toEqual({});
		expect(validateParams(def('ban'), { player: 'Tomas', reason: '' })).toEqual({});
		expect(() => prepare('ban', { player: 'Tomas', reason: 'libre' })).toThrow(ActionError);
		expect(prepare('ban', { player: 'Tomas', reason: 'Mal comportamiento' }).command).toBe('ban Tomas Mal comportamiento');
		expect(prepare('kick', { player: 'Tomas' }).command).toBe('kick Tomas');
	});
	it('el único texto libre es el anuncio: una línea de hasta 200 caracteres', () => {
		const text = (v: string) => validateParams(def('say'), { message: v });
		expect(text('Reinicio en 5 minutos')).toEqual({});
		expect(text('')).toEqual({ message: 'required' });
		expect(text('hola\nstop')).toEqual({ message: 'text' });
		expect(text('x'.repeat(201))).toEqual({ message: 'text' });
		expect(def('say').params.filter((p) => p.type === 'text')).toHaveLength(1);
		expect(CATALOG.flatMap((a) => a.params).filter((p) => p.type === 'text')).toHaveLength(1);
	});
});

describe('nombres de jugador', () => {
	it('acepta de 1 a 16 caracteres y el punto inicial de Bedrock', () => {
		for (const ok of ['a', 'Marina_77', '.Gamer_1', 'x'.repeat(16)]) expect(isValidName(ok)).toBe(true);
		for (const bad of ['', 'x'.repeat(17), 'a b', 'x;y', '..a', 'a.b', '<b>x</b>', 'ñandú', '.']) expect(isValidName(bad)).toBe(false);
		expect(isBedrockName('.Gamer_1')).toBe(true);
		expect(isBedrockName('Gamer_1')).toBe(false);
	});
	it('normaliza espacios y caracteres invisibles de los extremos, sin tocar las mayúsculas', () => {
		expect(normalizeName('  Marina_77 ')).toBe('Marina_77');
		expect(normalizeName('\u200bMarina_77\ufeff')).toBe('Marina_77');
		expect(normalizeName('MaRiNa')).toBe('MaRiNa');
		expect(normalizeName('Mari na')).toBe('Mari na'); // no se pega: seguirá siendo inválido
		expect(isValidName(normalizeName('Mari na'))).toBe(false);
	});
	it('un nombre pegado con espacios sí vale; uno con inyección no', () => {
		expect(validateParam(def('op').params[0], ' Tomas \n')).toBeNull();
		expect(validateParam(def('op').params[0], 'Tomas; stop')).toBe('player');
		expect(validateParams(def('tp'), { player: 'Ana', target: 'Ana' })).toEqual({ target: 'player' });
	});
	it('prepare rechaza nombres de más de 16 y acepta el punto', () => {
		expect(() => prepare('op', { player: 'x'.repeat(17) })).toThrow(/nombre/);
		expect(prepare('whitelist_add', { player: '.Gamer_1' }).warning).toMatch(/fwhitelist/);
		expect(prepare('whitelist_add', { player: 'Gamer_1' }).warning).toBeUndefined();
	});
});

describe('comando exacto y peligro, como el servidor', () => {
	it('arma el comando sin barra delante', () => {
		expect(prepare('op', { player: 'Marina_77' }).command).toBe('op Marina_77');
		expect(prepare('gamemode', { player: 'Tomas', mode: 'creative' }).command).toBe('gamemode creative Tomas');
		expect(prepare('time', { when: 'night' }).command).toBe('time set night');
		expect(prepare('save', {}).command).toBe('save-all');
		expect(prepare('give', { player: 'Tomas', item: 'minecraft:bread', count: 16 }).command).toBe('give Tomas minecraft:bread 16');
		expect(prepare('set_ram', { mb: '3072' }).command).toBe('memoria del juego: 3072 MB');
	});
	it('apagar la lista blanca es peligroso; encenderla, no', () => {
		expect(prepare('whitelist_toggle', { state: 'off' }).danger).toBe(true);
		expect(prepare('whitelist_toggle', { state: 'on' }).danger).toBe(false);
		expect(def('whitelist_toggle').danger).toBe(false);
		expect(prepare('stop', {}).danger).toBe(true);
	});
	it('avisa de online-mode apagado y rechaza datos de más o fuera de rango', () => {
		expect(prepare('op', { player: 'Ana' }, { offlineMode: true }).warning).toMatch(/online-mode/);
		expect(() => prepare('give', { player: 'Ana', item: 'minecraft:bread', count: 65 })).toThrow(/entre 1 y 64/);
		expect(() => prepare('give', { player: 'Ana', item: 'minecraft:bread{a:1}', count: 1 })).toThrow(/id de un objeto/);
		expect(() => prepare('op', { player: 'Ana', extra: 'x' })).toThrow(/no usa/);
		expect(() => prepare('nope', {})).toThrow(/catálogo/);
	});
});

describe('disponibilidad de las acciones', () => {
	it('las órdenes de consola piden el servidor encendido y dicen por qué no', () => {
		expect(def('op', 'running').available).toBe(true);
		expect(def('op', 'stopped')).toMatchObject({ available: false, why_not: expect.stringContaining('apagado') });
		expect(def('op', 'crashed').why_not).toMatch(/cayó/);
		expect(def('op', 'starting').why_not).toMatch(/arrancando/);
		expect(def('op', 'stopping').why_not).toMatch(/apagando/);
	});
	it('encender solo con el servidor apagado o caído; apagar, encendido o arrancando', () => {
		expect(def('start', 'stopped').available).toBe(true);
		expect(def('start', 'crashed').available).toBe(true);
		expect(def('start', 'running')).toMatchObject({ available: false, why_not: 'El servidor ya está encendido.' });
		expect(def('stop', 'starting').available).toBe(true);
		expect(def('stop', 'stopped').available).toBe(false);
	});
	it('los ajustes guardados piden el servidor parado; la distancia de vista, siempre', () => {
		for (const id of ['set_ram', 'set_port', 'accept_eula', 'reinstall']) {
			expect(def(id, 'stopped').available).toBe(true);
			expect(def(id, 'running').available).toBe(false);
		}
		for (const p of ['stopped', 'starting', 'running', 'stopping', 'crashed']) expect(def('view_distance', p).available).toBe(true);
		expect(whenText(catalogEntry('view_distance')!)).toBe('En cualquier momento');
		expect(whenText(catalogEntry('start')!)).toBe('Con el servidor apagado o caído');
		expect(availability(catalogEntry('op')!, 'raro').why).toMatch(/Todavía no se sabe/);
	});
	it('quién puede pulsar: primero el rol, luego el servidor', () => {
		const who = (operate: boolean, admin: boolean) => ({ operate, admin });
		expect(blockedReason(def('op'), who(false, false))).toEqual({ kind: 'viewer' });
		expect(blockedReason(def('set_ram', 'stopped'), who(true, false))).toEqual({ kind: 'admin' });
		expect(blockedReason(def('set_ram', 'stopped'), who(true, true))).toBeNull();
		expect(blockedReason(def('op', 'stopped'), who(true, true))).toMatchObject({ kind: 'phase', why: expect.stringContaining('apagado') });
		expect(blockedReason(def('op'), who(true, false))).toBeNull();
		// un viewer ve «solo mirar» aunque el servidor esté apagado: el rol manda
		expect(blockedReason(def('op', 'stopped'), who(false, false))?.kind).toBe('viewer');
	});
});

describe('parámetros y formularios', () => {
	it('valores iniciales: el primero de una lista cerrada, salvo que sea opcional', () => {
		expect(initialValues(def('gamemode'))).toEqual({ player: '', mode: 'survival' });
		expect(initialValues(def('ban'))).toEqual({ player: '', reason: '' });
		expect(initialValues(def('ban'), { player: 'Ana' })).toEqual({ player: 'Ana', reason: '' });
	});
	it('lo que se manda va limpio y sin opcionales vacíos', () => {
		expect(requestParams(def('ban'), { player: ' Ana ', reason: '' })).toEqual({ player: 'Ana' });
		expect(requestParams(def('say'), { message: '  hola  ' })).toEqual({ message: 'hola' });
		expect(validateParams(def('give'), { player: 'Ana', item: 'minecraft:bread', count: '0' })).toEqual({ count: 'range' });
		expect(validateParams(def('give'), { player: 'Ana', item: 'minecraft:bread', count: '1.5' })).toEqual({ count: 'range' });
	});
	it('las sugerencias salen de la lista indicada y solo con nombres válidos', () => {
		const pl = { online: [{ name: 'Ana', since: null }], ops: ['Op_1'], whitelist: ['Wl_1'], banned: [{ name: 'Bad_1', reason: '', at: null }], known: ['Kn_1', 'no valido!'] } as unknown as McPlayers;
		const p = (source: string) => ({ key: 'player', label: '', type: 'player' as const, source: source as never });
		expect(suggestions(p('online'), pl)).toEqual(['Ana']);
		expect(suggestions(p('ops'), pl)).toEqual(['Op_1']);
		expect(suggestions(p('banned'), pl)).toEqual(['Bad_1']);
		expect(suggestions(p('known'), pl)).toEqual(['Ana', 'Kn_1', 'Wl_1', 'Op_1']);
		expect(suggestions(p('known'), null)).toEqual([]);
	});
});

describe('orden, fijadas y ocultas', () => {
	const acts = all();
	it('reparte en fijadas, normales y ocultas siguiendo el orden guardado', () => {
		const p = prefs({ order: ['ban', 'op', ...CATALOG.map((a) => a.id).filter((i) => i !== 'ban' && i !== 'op')], pinned: ['op'], hidden: ['kick'] });
		const l = layout(acts, p, 'players');
		expect(l.pinned.map((a) => a.id)).toEqual(['op']);
		expect(l.hidden.map((a) => a.id)).toEqual(['kick']);
		expect(l.rest[0].id).toBe('ban');
		expect(l.rest.map((a) => a.id)).not.toContain('kick');
		expect(layout(acts, p).rest.some((a) => a.group === 'world')).toBe(true);
	});
	it('fijar quita lo oculto y ocultar quita lo fijado', () => {
		const p1 = togglePin(prefs({ hidden: ['kick'] }), 'kick');
		expect(p1).toMatchObject({ pinned: ['kick'], hidden: [] });
		expect(togglePin(p1, 'kick').pinned).toEqual([]);
		expect(toggleHidden(p1, 'kick')).toMatchObject({ pinned: [], hidden: ['kick'] });
	});
	it('subir y bajar mueve dentro del grupo y no pasa de los extremos', () => {
		const p = prefs();
		const up = move(p, acts, 'deop', -1);
		expect(up.order.indexOf('deop')).toBe(p.order.indexOf('op'));
		expect(move(p, acts, 'op', -1)).toBe(p);
		expect(move(p, acts, 'give', 1)).toBe(p); // la última de «Jugadores»: la siguiente es de otro grupo
		expect(move(p, acts, 'nada', 1)).toBe(p);
		expect(p.order).toEqual(CATALOG.map((a) => a.id)); // no cambia el original
	});
});

describe('ficha de un jugador', () => {
	const pl = { online: [{ name: 'Ana', since: null }], ops: ['Ana'], whitelist: ['Ana', 'Beto'], banned: [{ name: 'Beto', reason: 'Spam', at: null }] } as unknown as McPlayers;
	it('solo ofrece lo que tiene sentido para ese jugador', () => {
		const ids = (n: string) => playerActions(all(), playerState(n, pl)).map((a) => a.id);
		expect(ids('Ana')).toEqual(['deop', 'kick', 'ban', 'whitelist_remove', 'gamemode', 'tp', 'give']);
		expect(ids('Beto')).toEqual(['op', 'pardon', 'whitelist_remove']);
		expect(ids('Carla')).toEqual(['op', 'ban', 'whitelist_add']);
	});
});
