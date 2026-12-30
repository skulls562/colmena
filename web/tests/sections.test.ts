import { describe, expect, it } from 'vitest';
import { headPixels, headSrc, playerRows, serversFor } from '../src/lib/sections';
import type { McPlayers } from '../src/lib/minecraft/types';
import type { Instance } from '../src/lib/types';

const server = (id: string, template: string, caps?: string[]) => ({ id, name: id, template, caps }) as unknown as Instance;

describe('secciones generales', () => {
	it('solo enseña los servidores en los que la cuenta tiene esa área', () => {
		const list = [server('a', 'minecraft-java', ['view', 'backups']), server('b', 'generic', ['view']), server('c', 'generic')];
		expect(serversFor(list, 'backups').map((s) => s.id)).toEqual(['a', 'c']);
		expect(serversFor(list, 'players').map((s) => s.id)).toEqual([]);
		expect(serversFor(list, 'view').map((s) => s.id)).toEqual(['a', 'b', 'c']);
	});

	it('jugadores: solo los servidores de Minecraft', () => {
		const list = [server('a', 'minecraft-java'), server('b', 'generic')];
		expect(serversFor(list, 'players').map((s) => s.id)).toEqual(['a']);
	});

	it('junta cada jugador una vez, con los conectados primero', () => {
		const data = {
			online: [{ name: 'Zoe', since: null }],
			ops: ['Ana'],
			whitelist: ['Ana', 'Zoe'],
			banned: [{ name: 'Troll', reason: '', at: null }],
			known: ['Beto', 'Ana']
		} as unknown as McPlayers;
		expect(playerRows(data)).toEqual([
			{ name: 'Zoe', online: true, op: false, listed: true, banned: false },
			{ name: 'Ana', online: false, op: true, listed: true, banned: false },
			{ name: 'Beto', online: false, op: false, listed: false, banned: false },
			{ name: 'Troll', online: false, op: false, listed: false, banned: true }
		]);
	});

	it('la cabeza dibujada es estable para un nombre y cambia entre nombres', () => {
		expect(headPixels('Marina_77')).toEqual(headPixels('Marina_77'));
		expect(headPixels('Marina_77')).not.toEqual(headPixels('Griefer99'));
		expect(headPixels('x')).toHaveLength(64);
		expect(headPixels('').every((c) => /^#[0-9a-f]{6}$/i.test(c))).toBe(true);
	});
});

describe('cabeza con la skin', () => {
	it('se pide a Colmena, nunca a Mojang', () => {
		expect(headSrc('Jeb_', false)).toBe('/api/minecraft/heads/Jeb_');
	});

	it('no se pide lo que no puede ser una cuenta, ni en la maqueta', () => {
		for (const name of ['', 'ab', '.bedrock', 'con espacio', 'diecisiete_letras', 'a/../b']) expect(headSrc(name, false)).toBe('');
		expect(headSrc('Jeb_', true)).toBe('');
	});
});
