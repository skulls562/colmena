import { t, tProp, type MessageKey } from '../i18n';
import type { McProperties, McSettingDef } from './types';
import { compareMc, isMcVersion } from './version';

export type PropType = 'string' | 'int' | 'bool' | 'enum';
export type PropGroup = 'game' | 'players' | 'world' | 'performance' | 'network' | 'other';

export interface PropDef {
	key: string;
	type: PropType;
	label: string;
	help: string;
	group: PropGroup;
	/** Sale en el modo simple. */
	simple: boolean;
	/** El servidor solo lo lee al arrancar. */
	restart: boolean;
	options?: readonly string[];
	min?: number;
	max?: number;
	maxLength?: number;
	/** Lo gestiona Colmena (puerto, RCON…): se muestra pero no se edita. */
	locked?: boolean;
	/** Por qué no se edita aquí (lo dice el servidor). */
	lockedReason?: string;
	/** Secreto (rcon.password…): su valor nunca llega; solo se sabe si tiene uno. */
	secret?: boolean;
	/** Desde esta versión del juego el servidor ya no lee el ajuste (p. ej. `pvp`, que pasó a ser una regla del mundo en 1.21.9). */
	removedIn?: string;
	default: string;
}

type PropSpec = Omit<PropDef, 'label' | 'help'> & { label: string; help: string };
/** Los textos se resuelven al leerlos (no al cargar el módulo): el idioma se fija al arrancar la app. */
const d = (x: PropSpec): PropDef => {
	const label = `prop.${x.key}.label` as MessageKey;
	const help = `prop.${x.key}.help` as MessageKey;
	return {
		...x,
		get label() {
			return t(label) === label ? x.label : t(label);
		},
		get help() {
			return x.help === '' ? '' : t(help) === help ? x.help : t(help);
		}
	};
};
export const CATALOG: readonly PropDef[] = [
	d({ key: 'motd', type: 'string', label: 'Mensaje de bienvenida', help: 'Lo que se ve en la lista de servidores del juego.', group: 'game', simple: true, restart: false, maxLength: 59, default: 'A Minecraft Server' }),
	d({ key: 'max-players', type: 'int', label: 'Jugadores máximos', help: 'Cuántos pueden estar conectados a la vez.', group: 'players', simple: true, restart: false, min: 1, max: 500, default: '20' }),
	d({ key: 'difficulty', type: 'enum', label: 'Dificultad', help: 'Cuánto daño hacen los monstruos y si hay hambre.', group: 'game', simple: true, restart: false, options: ['peaceful', 'easy', 'normal', 'hard'], default: 'easy' }),
	d({ key: 'gamemode', type: 'enum', label: 'Modo de juego', help: 'El modo con el que entra quien llega nuevo.', group: 'game', simple: true, restart: false, options: ['survival', 'creative', 'adventure', 'spectator'], default: 'survival' }),
	d({ key: 'hardcore', type: 'bool', label: 'Modo extremo', help: 'Si alguien muere, queda fuera de la partida.', group: 'game', simple: true, restart: true, default: 'false' }),
	d({ key: 'pvp', type: 'bool', label: 'Jugadores se pueden dañar', help: 'Apágalo para un servidor tranquilo entre amigos.', group: 'players', simple: true, restart: false, removedIn: '1.21.9', default: 'true' }),
	d({ key: 'online-mode', type: 'bool', label: 'Exigir cuenta oficial', help: 'Desactívalo solo en redes cerradas: cualquiera podría usar tu nombre.', group: 'players', simple: true, restart: true, default: 'true' }),
	d({ key: 'white-list', type: 'bool', label: 'Solo gente de la lista', help: 'Solo entran los nombres que hayas aprobado.', group: 'players', simple: true, restart: false, default: 'false' }),
	d({ key: 'view-distance', type: 'int', label: 'Distancia de visión', help: 'Chunks que ven los jugadores. Menos es más fluido.', group: 'performance', simple: false, restart: false, min: 3, max: 32, default: '10' }),
	d({ key: 'simulation-distance', type: 'int', label: 'Distancia de simulación', help: 'Hasta dónde se mueven mobs y cultivos.', group: 'performance', simple: false, restart: false, min: 3, max: 32, default: '10' }),
	d({ key: 'allow-flight', type: 'bool', label: 'Permitir volar', help: 'Evita expulsiones por volar con mods o elytras.', group: 'players', simple: true, restart: true, default: 'false' }),
	d({ key: 'enable-command-block', type: 'bool', label: 'Bloques de comandos', help: 'Los mapas de aventura suelen necesitarlos.', group: 'world', simple: true, restart: true, default: 'false' }),

	d({ key: 'level-seed', type: 'string', label: 'Semilla del mundo', help: 'Solo cuenta al crear un mundo nuevo.', group: 'world', simple: false, restart: true, maxLength: 64, default: '' }),
	d({ key: 'level-name', type: 'string', label: 'Carpeta del mundo', help: 'Nombre de la carpeta donde se guarda el mundo.', group: 'world', simple: false, restart: true, maxLength: 64, default: 'world' }),
	d({ key: 'level-type', type: 'enum', label: 'Tipo de mundo', help: 'Cómo se genera el terreno.', group: 'world', simple: false, restart: true, options: ['minecraft:normal', 'minecraft:flat', 'minecraft:large_biomes', 'minecraft:amplified'], default: 'minecraft:normal' }),
	d({ key: 'generate-structures', type: 'bool', label: 'Generar estructuras', help: 'Aldeas, templos y fortalezas.', group: 'world', simple: false, restart: true, default: 'true' }),
	d({ key: 'spawn-protection', type: 'int', label: 'Protección del punto de inicio', help: 'Radio donde solo los operadores pueden construir.', group: 'world', simple: false, restart: false, min: 0, max: 64, default: '16' }),
	d({ key: 'spawn-monsters', type: 'bool', label: 'Aparecen monstruos', help: '', group: 'world', simple: false, restart: false, default: 'true' }),
	d({ key: 'spawn-animals', type: 'bool', label: 'Aparecen animales', help: '', group: 'world', simple: false, restart: false, default: 'true' }),
	d({ key: 'spawn-npcs', type: 'bool', label: 'Aparecen aldeanos', help: '', group: 'world', simple: false, restart: false, default: 'true' }),
	d({ key: 'allow-nether', type: 'bool', label: 'Permitir el Nether', help: '', group: 'world', simple: false, restart: true, default: 'true' }),
	d({ key: 'force-gamemode', type: 'bool', label: 'Forzar el modo de juego', help: 'Al entrar, todos pasan al modo del servidor.', group: 'game', simple: false, restart: false, default: 'false' }),
	d({ key: 'max-world-size', type: 'int', label: 'Tamaño máximo del mundo', help: 'Radio en bloques.', group: 'world', simple: false, restart: true, min: 1, max: 29999984, default: '29999984' }),
	d({ key: 'player-idle-timeout', type: 'int', label: 'Expulsar por inactividad (min)', help: '0 desactiva la expulsión.', group: 'players', simple: false, restart: false, min: 0, max: 1440, default: '0' }),
	d({ key: 'op-permission-level', type: 'int', label: 'Nivel de los operadores', help: '1 a 4; 4 puede todo.', group: 'players', simple: false, restart: true, min: 1, max: 4, default: '4' }),
	d({ key: 'enforce-whitelist', type: 'bool', label: 'Expulsar a quien salga de la lista', help: 'Al activar la lista, saca a los conectados que no estén.', group: 'players', simple: false, restart: false, default: 'false' }),
	d({ key: 'enforce-secure-profile', type: 'bool', label: 'Exigir chat firmado', help: '', group: 'players', simple: false, restart: true, default: 'true' }),
	d({ key: 'network-compression-threshold', type: 'int', label: 'Compresión de red (bytes)', help: '-1 la apaga.', group: 'network', simple: false, restart: true, min: -1, max: 65536, default: '256' }),
	d({ key: 'max-tick-time', type: 'int', label: 'Tiempo máximo por tick (ms)', help: 'Si se pasa, el servidor se detiene. -1 lo desactiva.', group: 'performance', simple: false, restart: true, min: -1, max: 600000, default: '60000' }),
	d({ key: 'entity-broadcast-range-percentage', type: 'int', label: 'Alcance de entidades (%)', help: 'Menos reduce el lag con muchos animales.', group: 'performance', simple: false, restart: false, min: 10, max: 1000, default: '100' }),
	d({ key: 'sync-chunk-writes', type: 'bool', label: 'Escritura sincronizada', help: 'Más seguro ante cortes, algo más lento.', group: 'performance', simple: false, restart: true, default: 'true' }),
	d({ key: 'server-port', type: 'int', label: 'Puerto del juego', help: 'Lo gestiona Colmena; se cambia en Red y túnel.', group: 'network', simple: false, restart: true, min: 1024, max: 65535, locked: true, default: '25565' }),
	d({ key: 'server-ip', type: 'string', label: 'Dirección de escucha', help: 'Lo gestiona Colmena.', group: 'network', simple: false, restart: true, locked: true, default: '' }),
	d({ key: 'enable-rcon', type: 'bool', label: 'Control remoto (RCON)', help: 'Lo gestiona Colmena para enviar comandos.', group: 'network', simple: false, restart: true, locked: true, default: 'false' }),
	d({ key: 'enable-query', type: 'bool', label: 'Consulta de estado', help: '', group: 'network', simple: false, restart: true, default: 'false' }),
	d({ key: 'enable-status', type: 'bool', label: 'Responder en la lista de servidores', help: '', group: 'network', simple: false, restart: true, default: 'true' }),
	d({ key: 'hide-online-players', type: 'bool', label: 'Ocultar la lista de conectados', help: '', group: 'network', simple: false, restart: true, default: 'false' })
];

export const GROUP_ORDER: readonly PropGroup[] = ['game', 'players', 'world', 'performance', 'network', 'other'];
const SECRET_KEYS = new Set(['rcon.password', 'management-server-secret']);
const BY_KEY = new Map(CATALOG.map((p) => [p.key, p]));
export const defOf = (key: string): PropDef | undefined => BY_KEY.get(key);

/**
 * Los ajustes de la instancia. Con servidor real llegan en `settings` (los de la versión instalada, con su texto y sus límites):
 * esos mandan. Sin ellos (la maqueta) sale el catálogo de la interfaz sin lo que esa versión ya no lee.
 */
export function defsFor(settings: readonly McSettingDef[] | undefined, mc?: string): PropDef[] {
	if (settings?.length) {
		return settings.map((x) => {
			const base = BY_KEY.get(x.key);
			return {
				key: x.key,
				type: x.type,
				// En inglés se traduce por clave desde el diccionario; si falta o en español, queda lo que llega de la API.
				label: tProp(x.key, 'label', x.label || base?.label || x.key),
				help: tProp(x.key, 'description', x.description || base?.help || ''),
				group: base?.group ?? 'other',
				simple: x.group === 'simple',
				restart: base?.restart ?? true,
				options: x.options ?? base?.options,
				min: x.min ?? base?.min,
				max: x.max ?? base?.max,
				maxLength: base?.maxLength,
				locked: !!x.locked || !!x.secret,
				lockedReason: x.locked ? tProp(x.key, 'locked', x.locked) : undefined,
				secret: x.secret,
				default: x.default
			};
		});
	}
	return CATALOG.filter((p) => !(p.removedIn && isMcVersion(mc) && compareMc(mc, p.removedIn) >= 0));
}

/** Definición para cualquier clave: las que no están en la lista salen como texto en «Otros». */
export function defFor(key: string, value: string, defs?: readonly PropDef[]): PropDef {
	return (
		(defs ? defs.find((d) => d.key === key) : BY_KEY.get(key)) ?? {
			key,
			type: 'string',
			label: key,
			help: t('prop.unknown.help'),
			group: 'other',
			simple: false,
			restart: true,
			locked: SECRET_KEYS.has(key) || key.startsWith('rcon.'),
			default: value
		}
	);
}

const fold = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();

export interface PropRow {
	def: PropDef;
	value: string;
	/** Distinto del valor por defecto del juego. */
	changedFromDefault: boolean;
}

/** Filas a mostrar. Simple: solo las del modo simple. Avanzado: todas más las claves desconocidas, filtradas por texto. */
export function rowsFor(props: McProperties, mode: 'simple' | 'advanced', query: string, defs: readonly PropDef[] = CATALOG): PropRow[] {
	const q = fold(query.trim());
	const known = new Set(defs.map((p) => p.key));
	const keys = mode === 'simple' ? defs.filter((p) => p.simple).map((p) => p.key) : [...defs.map((p) => p.key), ...Object.keys(props).filter((k) => !known.has(k)).sort()];
	const byKey = new Map(defs.map((p) => [p.key, p]));
	const rows: PropRow[] = [];
	for (const key of keys) {
		const value = props[key] ?? byKey.get(key)?.default ?? '';
		const def = byKey.get(key) ?? defFor(key, value, defs);
		if (mode === 'simple' && !def.simple) continue;
		if (q && !fold(`${def.key} ${def.label} ${def.help}`).includes(q)) continue;
		rows.push({ def, value, changedFromDefault: value !== def.default });
	}
	return rows;
}

export type PropError = 'int' | 'range' | 'option' | 'long' | 'bool' | 'line';
export function validateProp(def: PropDef, value: string): PropError | null {
	if (/[\r\n]/.test(value)) return 'line';
	if (def.type === 'int') {
		if (!/^-?\d+$/.test(value.trim())) return 'int';
		const n = Number(value);
		if ((def.min !== undefined && n < def.min) || (def.max !== undefined && n > def.max)) return 'range';
	} else if (def.type === 'enum') {
		if (!def.options?.includes(value)) return 'option';
	} else if (def.type === 'bool') {
		if (value !== 'true' && value !== 'false') return 'bool';
	} else if (def.maxLength !== undefined && value.length > def.maxLength) return 'long';
	return null;
}

/** Claves cuyo valor cambió. */
export function changedKeys(original: McProperties, draft: McProperties, defs?: readonly PropDef[]): string[] {
	return Object.keys(draft).filter((k) => (original[k] ?? '') !== draft[k] && !defFor(k, draft[k], defs).locked);
}
/** De las cambiadas, las que necesitan reiniciar. */
export const restartKeys = (keys: readonly string[], defs?: readonly PropDef[]): string[] => keys.filter((k) => defFor(k, '', defs).restart);
/** Errores por clave de todo el borrador (solo las claves cambiadas). */
export function draftErrors(original: McProperties, draft: McProperties, defs?: readonly PropDef[]): Record<string, PropError> {
	const out: Record<string, PropError> = {};
	for (const k of changedKeys(original, draft, defs)) {
		const e = validateProp(defFor(k, draft[k], defs), draft[k]);
		if (e) out[k] = e;
	}
	return out;
}
