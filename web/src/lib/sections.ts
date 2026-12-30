// Lógica de las secciones generales (Jugadores, Copias, Archivos): qué servidores entran y quién es cada jugador.
import { hashString } from './covers';
import { MC_TEMPLATE, type McPlayers } from './minecraft/types';
import { hasCap } from './perms';
import type { Cap, Instance } from './types';

/** Los servidores en los que la cuenta tiene esa área. Jugadores solo existe en Minecraft. */
export const serversFor = (list: readonly Instance[], area: Cap): Instance[] =>
	list.filter((i) => hasCap(i, area) && (area !== 'players' || i.template === MC_TEMPLATE));

export interface PlayerRow {
	name: string;
	online: boolean;
	op: boolean;
	listed: boolean;
	banned: boolean;
}

/** Todos los jugadores que el servidor conoce, cada uno una vez: primero los conectados y luego por nombre. */
export function playerRows(data: McPlayers): PlayerRow[] {
	const online = new Set(data.online.map((p) => p.name));
	const banned = data.banned.map((b) => b.name);
	return [...new Set([...online, ...data.ops, ...data.whitelist, ...banned, ...data.known])]
		.map((name) => ({ name, online: online.has(name), op: data.ops.includes(name), listed: data.whitelist.includes(name), banned: banned.includes(name) }))
		.sort((a, b) => Number(b.online) - Number(a.online) || a.name.localeCompare(b.name));
}

const SKINS = ['#f1c7a3', '#d9a066', '#b9784f', '#8d5537', '#6b4028'];
const HAIRS = ['#2b1b12', '#6b3f1d', '#c98d12', '#8a8f99', '#a82a24', '#1f9e93', '#6a3da6'];
const EYES = ['#2f4fa8', '#2f6b1b', '#23150c', '#155f86'];

/**
 * De dónde sale la cabeza con la skin: de la propia Colmena, que es quien pregunta a Mojang. Vacío si el nombre no
 * puede ser de una cuenta (los de Bedrock llevan un punto) o en la maqueta, que no tiene quién conteste una imagen.
 */
export const headSrc = (name: string, mock: boolean): string => (!mock && /^[A-Za-z0-9_]{3,16}$/.test(name) ? `/api/minecraft/heads/${name}` : '');

/**
 * Cara de 8×8 (64 colores, fila a fila) sacada del nombre. Es lo que se ve mientras no haya skin: no se pide
 * a nadie, así que funciona sin Internet.
 */
export function headPixels(name: string): string[] {
	const h = hashString(name) >>> 0;
	const skin = SKINS[h % SKINS.length]!;
	const hair = HAIRS[(h >>> 4) % HAIRS.length]!;
	const eye = EYES[(h >>> 8) % EYES.length]!;
	const fringe = 1 + ((h >>> 12) % 2);
	const long = (h >>> 14) % 2 === 1;
	return Array.from({ length: 64 }, (_, i) => {
		const x = i % 8;
		const y = Math.floor(i / 8);
		if (y < fringe + 1 || ((x === 0 || x === 7) && y < (long ? 7 : 4))) return hair;
		if (y === 4 && (x === 1 || x === 6)) return '#ffffff';
		if (y === 4 && (x === 2 || x === 5)) return eye;
		if (y === 6 && x >= 3 && x <= 4) return '#5c2f1f';
		return skin;
	});
}
