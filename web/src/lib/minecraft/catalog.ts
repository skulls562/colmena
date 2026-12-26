/**
 * Espejo del catálogo cerrado de acciones del servidor (`internal/mc/players/catalog.go`). La interfaz real NO lo usa para
 * decidir nada: pide el catálogo con `GET …/actions` y la vista previa con `POST …/actions/preview`. Existe para la maqueta
 * (`VITE_MOCK=1`), que debe responder con las mismas formas, y para saber, sin red, si una acción pide confirmar siempre
 * (la propuesta del asistente). `tests/minecraft-actions.test.ts` comprueba que no se desvíe del archivo de Go.
 */
import type { McActionDef, McActionGroup, McActionKind, McParamDef } from './types';

export type Phase = 'stopped' | 'starting' | 'running' | 'stopping' | 'crashed';

/** Una acción tal como está definida en el servidor, con la plantilla de su comando y las fases en que se puede hacer. */
export interface CatalogEntry {
	id: string;
	group: McActionGroup;
	title: string;
	description: string;
	kind: McActionKind;
	template: string;
	params: McParamDef[];
	phases: Phase[];
	admin?: boolean;
	/** Devuelve si esos valores piden confirmar; sin esto, nunca. */
	danger?: (v: Record<string, string>) => boolean;
	/** `true`: pide confirmar con cualquier valor (lo que dice `danger` en el catálogo). */
	alwaysDanger?: boolean;
}

const RUNNING: Phase[] = ['running'];
const IDLE: Phase[] = ['stopped', 'crashed'];
const ANY: Phase[] = ['stopped', 'starting', 'running', 'stopping', 'crashed'];

export const REASONS = ['Trampas', 'Destrozos', 'Mal comportamiento', 'Spam'] as const;
export const MAX_LINE = 200;

const player = (key: string, label: string, source: McParamDef['source']): McParamDef => ({ key, label, type: 'player', source });
const choice = (key: string, label: string, options: string[], labels?: Record<string, string>): McParamDef => ({ key, label, type: 'enum', options, ...(labels ? { labels } : {}) });
const number = (key: string, label: string, min: number, max: number): McParamDef => ({ key, label, type: 'int', min, max });
const reason: McParamDef = { ...choice('reason', 'Motivo', [...REASONS]), optional: true };

export const CATALOG: readonly CatalogEntry[] = [
	{ id: 'op', group: 'players', title: 'Hacer operador', kind: 'command', template: 'op {player}', phases: RUNNING, description: 'Le da permisos de operador: podrá usar todos los comandos del servidor.', params: [player('player', 'Jugador', 'known')], alwaysDanger: true, danger: () => true },
	{ id: 'deop', group: 'players', title: 'Quitar de operador', kind: 'command', template: 'deop {player}', phases: RUNNING, description: 'Le quita los permisos de operador.', params: [player('player', 'Jugador', 'ops')] },
	{ id: 'kick', group: 'players', title: 'Expulsar', kind: 'command', template: 'kick {player} {reason}', phases: RUNNING, description: 'Saca del servidor a un jugador conectado; puede volver a entrar.', params: [player('player', 'Jugador', 'online'), reason] },
	{ id: 'ban', group: 'players', title: 'Vetar', kind: 'command', template: 'ban {player} {reason}', phases: RUNNING, description: 'Le prohíbe entrar hasta que lo perdones.', params: [player('player', 'Jugador', 'known'), reason], alwaysDanger: true, danger: () => true },
	{ id: 'pardon', group: 'players', title: 'Quitar el veto', kind: 'command', template: 'pardon {player}', phases: RUNNING, description: 'Quita el veto para que pueda volver a entrar.', params: [player('player', 'Jugador', 'banned')] },
	{ id: 'whitelist_add', group: 'players', title: 'Añadir a la lista blanca', kind: 'command', template: 'whitelist add {player}', phases: RUNNING, description: 'Deja entrar a ese nombre cuando la lista blanca está encendida.', params: [player('player', 'Jugador', 'known')] },
	{ id: 'whitelist_remove', group: 'players', title: 'Quitar de la lista blanca', kind: 'command', template: 'whitelist remove {player}', phases: RUNNING, description: 'Ese nombre ya no podrá entrar con la lista blanca encendida.', params: [player('player', 'Jugador', 'whitelist')] },
	{ id: 'gamemode', group: 'players', title: 'Cambiar el modo de juego', kind: 'command', template: 'gamemode {mode} {player}', phases: RUNNING, description: 'Pasa a un jugador conectado a supervivencia, creativo, aventura o espectador.', params: [player('player', 'Jugador', 'online'), choice('mode', 'Modo', ['survival', 'creative', 'adventure', 'spectator'], { survival: 'Supervivencia', creative: 'Creativo', adventure: 'Aventura', spectator: 'Espectador' })] },
	{ id: 'tp', group: 'players', title: 'Llevar a un jugador con otro', kind: 'command', template: 'tp {player} {target}', phases: RUNNING, description: 'Teletransporta a un jugador hasta donde está otro.', params: [player('player', 'Llevar a', 'online'), player('target', 'Hasta', 'online')] },
	{ id: 'give', group: 'players', title: 'Dar objetos', kind: 'command', template: 'give {player} {item} {count}', phases: RUNNING, description: 'Da a un jugador conectado cualquier objeto del juego (o de un mod, con su id).', params: [player('player', 'Jugador', 'online'), { key: 'item', label: 'Objeto', type: 'item' }, number('count', 'Cantidad', 1, 64)] },

	{ id: 'time', group: 'world', title: 'Cambiar la hora', kind: 'command', template: 'time set {when}', phases: RUNNING, description: 'Pone la hora del día para todo el mundo.', params: [choice('when', 'Hora', ['day', 'noon', 'night', 'midnight'], { day: 'Mañana', noon: 'Mediodía', night: 'Noche', midnight: 'Medianoche' })] },
	{ id: 'weather', group: 'world', title: 'Cambiar el tiempo', kind: 'command', template: 'weather {kind}', phases: RUNNING, description: 'Cambia el tiempo que hace.', params: [choice('kind', 'Tiempo', ['clear', 'rain', 'thunder'], { clear: 'Despejado', rain: 'Lluvia', thunder: 'Tormenta' })] },
	{ id: 'difficulty', group: 'world', title: 'Cambiar la dificultad', kind: 'command', template: 'difficulty {level}', phases: RUNNING, description: 'Cambia la dificultad hasta que se reinicie el servidor.', params: [choice('level', 'Nivel', ['peaceful', 'easy', 'normal', 'hard'], { peaceful: 'Pacífico', easy: 'Fácil', normal: 'Normal', hard: 'Difícil' })] },

	{ id: 'keep_inventory', group: 'world', title: 'Conservar el inventario al morir', kind: 'command', template: 'gamerule keepInventory {state}', phases: RUNNING, description: 'Regla del mundo: con «Sí», quien muere no pierde sus cosas.', params: [choice('state', 'Conservar', ['true', 'false'], { true: 'Sí', false: 'No' })] },
	{ id: 'pvp', group: 'world', title: 'Daño entre jugadores (PvP)', kind: 'command', template: 'gamerule pvp {state}', phases: RUNNING, description: 'Regla del mundo desde Minecraft 1.21.9; antes es un ajuste que pide reiniciar.', params: [choice('state', 'Permitir', ['true', 'false'], { true: 'Sí', false: 'No' })] },
	{ id: 'save', group: 'server', title: 'Guardar el mundo', kind: 'command', template: 'save-all', phases: RUNNING, description: 'Guarda en disco todo lo que ha pasado en el mundo.', params: [] },
	{ id: 'say', group: 'server', title: 'Anunciar en el chat', kind: 'command', template: 'say {message}', phases: RUNNING, description: 'Escribe un mensaje en el chat para todos, como «[Server]».', params: [{ key: 'message', label: 'Mensaje', type: 'text', max: MAX_LINE }] },
	{ id: 'whitelist_toggle', group: 'server', title: 'Encender o apagar la lista blanca', kind: 'command', template: 'whitelist {state}', phases: RUNNING, description: 'Con la lista encendida solo entra quien esté en ella.', params: [choice('state', 'Estado', ['on', 'off'], { on: 'Encendida', off: 'Apagada' })], danger: (v) => v.state === 'off' },
	{ id: 'start', group: 'server', title: 'Encender', kind: 'lifecycle', template: 'start', phases: IDLE, description: 'Arranca el servidor.', params: [] },
	{ id: 'stop', group: 'server', title: 'Apagar', kind: 'lifecycle', template: 'stop', phases: ['running', 'starting'], description: 'Guarda el mundo y cierra el servidor; quien esté jugando sale.', params: [], alwaysDanger: true, danger: () => true },
	{ id: 'restart', group: 'server', title: 'Reiniciar', kind: 'lifecycle', template: 'restart', phases: RUNNING, description: 'Lo apaga y lo vuelve a encender; los jugadores salen un momento.', params: [], alwaysDanger: true, danger: () => true },

	{ id: 'set_ram', group: 'settings', title: 'Cambiar la memoria del juego', kind: 'setting', template: 'memoria del juego: {mb} MB', phases: IDLE, admin: true, description: 'Cambia la RAM que usa el juego. El servidor debe estar apagado.', params: [number('mb', 'Memoria (MB)', 512, 262144)] },
	{ id: 'set_port', group: 'settings', title: 'Cambiar el puerto del juego', kind: 'setting', template: 'puerto del juego: {port}', phases: IDLE, admin: true, description: 'Cambia el puerto donde escucha el juego. El servidor debe estar apagado.', params: [number('port', 'Puerto', 1024, 65535)] },
	{ id: 'accept_eula', group: 'settings', title: 'Aceptar el EULA de Minecraft', kind: 'setting', template: 'aceptar el EULA de Minecraft (https://aka.ms/MinecraftEULA)', phases: IDLE, admin: true, alwaysDanger: true, danger: () => true, description: 'Confirma que has leído y aceptas las condiciones de uso de Mojang.', params: [] },
	{ id: 'view_distance', group: 'settings', title: 'Bajar la distancia de vista', kind: 'setting', template: 'view-distance={n}', phases: ANY, description: 'Menos chunks por jugador: el servidor va más ligero. Se aplica al reiniciar.', params: [number('n', 'Chunks', 2, 32)] },
	{ id: 'reinstall', group: 'settings', title: 'Reinstalar el servidor', kind: 'setting', template: 'reinstalar el servidor', phases: IDLE, admin: true, alwaysDanger: true, danger: () => true, description: 'Vuelve a descargar el servidor y su Java (el mundo no se toca).', params: [] }
];

export const catalogEntry = (id: string): CatalogEntry | undefined => CATALOG.find((a) => a.id === id);
/** ¿Pide confirmar con cualquier valor? Sirve para la propuesta del asistente, que ya trae su comando. */
export const actionById = (id: string): { id: string; danger: boolean } | undefined => {
	const e = catalogEntry(id);
	return e ? { id: e.id, danger: !!e.alwaysDanger } : undefined;
};

const WHY_NOT: Record<Phase, string> = {
	stopped: 'El servidor está apagado: enciéndelo primero.',
	crashed: 'El servidor se cayó: enciéndelo primero.',
	starting: 'Está arrancando; espera a que termine.',
	stopping: 'Se está apagando; espera a que termine.',
	running: 'El servidor está encendido: apágalo primero.'
};
const PHASE_NAME: Record<Phase, string> = { running: 'encendido', starting: 'arrancando', stopped: 'apagado', crashed: 'caído', stopping: 'apagándose' };

/** Si una acción se puede hacer en una fase y, si no, por qué (mismo texto que el servidor). */
export function availability(e: CatalogEntry, phase: string): { ok: boolean; why?: string } {
	if ((e.phases as string[]).includes(phase)) return { ok: true };
	if (e.id === 'start' && phase === 'running') return { ok: false, why: 'El servidor ya está encendido.' };
	return { ok: false, why: WHY_NOT[phase as Phase] ?? 'Todavía no se sabe en qué estado está el servidor.' };
}

/** Cuándo se puede una acción, en palabras. */
export function whenText(e: CatalogEntry): string {
	if (e.phases.length === ANY.length) return 'En cualquier momento';
	const names = (['running', 'starting', 'stopped', 'crashed'] as Phase[]).filter((p) => e.phases.includes(p)).map((p) => PHASE_NAME[p]);
	if (!names.length) return '';
	return `Con el servidor ${names.length === 1 ? names[0] : `${names.slice(0, -1).join(', ')} o ${names[names.length - 1]}`}`;
}

/** La acción tal como la serviría `GET …/actions` para una fase. */
export function describe(e: CatalogEntry, phase: string): McActionDef {
	const av = availability(e, phase);
	return { id: e.id, group: e.group, title: e.title, description: e.description, kind: e.kind, params: e.params, danger: !!e.alwaysDanger, admin_only: !!e.admin, when: whenText(e), available: av.ok, ...(av.ok ? {} : { why_not: av.why }) };
}

export interface Prepared {
	command: string;
	danger: boolean;
	warning?: string;
	values: Record<string, string>;
}
export class ActionError extends Error {
	constructor(
		message: string,
		readonly field: string
	) {
		super(message);
	}
}

const NAME_RE = /^\.?[A-Za-z0-9_]{1,16}$/;
const INT_RE = /^[0-9]{1,6}$/;

/** Valida y arma el comando exacto, como `players.Prepare`. Lanza `ActionError` con el campo que falla. */
export function prepare(id: string, params: Record<string, unknown>, env: { offlineMode?: boolean } = {}): Prepared {
	const e = catalogEntry(id);
	if (!e) throw new ActionError('esa acción no está en el catálogo', 'action');
	for (const k of Object.keys(params)) if (!e.params.some((p) => p.key === k)) throw new ActionError('esta acción no usa ese dato', `params.${k}`);
	const values: Record<string, string> = {};
	for (const p of e.params) {
		const raw = params[p.key] === undefined || params[p.key] === null ? '' : String(params[p.key]);
		const field = `params.${p.key}`;
		if (raw === '' || (p.type === 'text' && raw.trim() === '')) {
			if (p.optional) continue;
			throw new ActionError(`${p.label}: falta este dato`, field);
		}
		if (p.type === 'player' && !NAME_RE.test(raw)) throw new ActionError(`${p.label}: no es un nombre de Minecraft válido`, field);
		if (p.type === 'item' && !(/^([a-z0-9_.-]+:)?[a-z0-9_./-]+$/.test(raw) && raw.length <= 100)) throw new ActionError(`${p.label}: escribe el id de un objeto`, field);
		if (p.type === 'enum' && !p.options?.includes(raw)) throw new ActionError(`${p.label}: elige una opción de la lista`, field);
		if (p.type === 'int') {
			const n = Number(raw);
			if (!INT_RE.test(raw) || n < (p.min ?? 0) || n > (p.max ?? 0)) throw new ActionError(`${p.label}: un número entre ${p.min} y ${p.max}`, field);
		}
		if (p.type === 'text') {
			// eslint-disable-next-line no-control-regex
			if (raw.length > (p.max ?? MAX_LINE) || /[\u0000-\u001f\u007f]/.test(raw)) throw new ActionError(`${p.label}: una sola línea de texto normal, de hasta ${p.max ?? MAX_LINE} caracteres`, field);
			values[p.key] = raw.trim();
			continue;
		}
		values[p.key] = raw;
	}
	if (id === 'tp' && values.player === values.target) throw new ActionError('elige dos jugadores distintos', 'params.target');
	const command = e.template
		.split(/\s+/)
		.map((w) => w.replace(/\{(\w+)\}/g, (_, k: string) => values[k] ?? ''))
		.filter(Boolean)
		.join(' ');
	const warning = warningFor(id, values, !!env.offlineMode);
	return { command, danger: !!e.danger?.(values), values, ...(warning ? { warning } : {}) };
}

function warningFor(id: string, v: Record<string, string>, offline: boolean): string | undefined {
	if (offline && (id === 'op' || (id === 'whitelist_toggle' && v.state === 'off'))) return 'El servidor tiene online-mode=false: cualquiera puede entrar con ese nombre, también con el de un operador.';
	if (offline && id === 'ban') return 'Con online-mode=false se veta el nombre: podría volver con otro.';
	if ((id === 'whitelist_add' || id === 'whitelist_remove') && v.player?.startsWith('.')) return 'Los jugadores de Bedrock (nombre con punto) necesitan «fwhitelist» de Floodgate, que Colmena todavía no usa: esta orden no los deja entrar. Pendiente.';
	return undefined;
}
