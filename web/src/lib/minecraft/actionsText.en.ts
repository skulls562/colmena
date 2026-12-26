import { getLocale } from '../i18n';
import { catalogEntry } from './catalog';
import type { McActionDef } from './types';

/**
 * El servidor de Go manda el catálogo de acciones (`internal/mc/players/catalog.go` y `repairs.go`) en español.
 * Con la interfaz en inglés se superpone esta traducción por id de acción (y por clave de parámetro/opción);
 * lo que no esté aquí se deja tal como llegó. Nunca se usa para nada que vuelva a la API.
 */
interface ActionText {
	title: string;
	description: string;
	params?: Record<string, { label: string; labels?: Record<string, string> }>;
}

const PLAYER = { label: 'Player' };
const REASON = { label: 'Reason', labels: { Trampas: 'Cheating', Destrozos: 'Griefing', 'Mal comportamiento': 'Bad behavior', Spam: 'Spam' } };

export const ACTIONS_EN: Record<string, ActionText> = {
	op: { title: 'Make operator', description: 'Gives operator permissions: they will be able to use every server command.', params: { player: PLAYER } },
	deop: { title: 'Remove operator', description: 'Removes their operator permissions.', params: { player: PLAYER } },
	kick: { title: 'Kick', description: 'Removes a connected player from the server; they can join again.', params: { player: PLAYER, reason: REASON } },
	ban: { title: 'Ban', description: 'Prevents them from joining until you pardon them.', params: { player: PLAYER, reason: REASON } },
	pardon: { title: 'Pardon', description: 'Lifts the ban so they can join again.', params: { player: PLAYER } },
	whitelist_add: { title: 'Add to the allowlist', description: 'Lets that name join when the allowlist is on.', params: { player: PLAYER } },
	whitelist_remove: { title: 'Remove from the allowlist', description: 'That name will no longer be able to join while the allowlist is on.', params: { player: PLAYER } },
	gamemode: {
		title: 'Change game mode',
		description: 'Switches a connected player to survival, creative, adventure or spectator.',
		params: { player: PLAYER, mode: { label: 'Mode', labels: { survival: 'Survival', creative: 'Creative', adventure: 'Adventure', spectator: 'Spectator' } } }
	},
	tp: { title: 'Teleport a player to another', description: 'Teleports a player to where another one is.', params: { player: { label: 'Teleport' }, target: { label: 'To' } } },
	give: {
		title: 'Give items',
		description: 'Gives a connected player any item in the game (or from a mod, by its id).',
		params: { player: PLAYER, item: { label: 'Item' }, count: { label: 'Amount' } }
	},
	keep_inventory: { title: 'Keep inventory on death', description: 'World rule: with “Yes”, whoever dies keeps their things.', params: { state: { label: 'Keep', labels: { true: 'Yes', false: 'No' } } } },
	pvp: { title: 'Player versus player (PvP)', description: 'World rule since Minecraft 1.21.9; before that it is a setting that needs a restart.', params: { state: { label: 'Allow', labels: { true: 'Yes', false: 'No' } } } },
	time: { title: 'Change the time', description: 'Sets the time of day for the whole world.', params: { when: { label: 'Time', labels: { day: 'Morning', noon: 'Noon', night: 'Night', midnight: 'Midnight' } } } },
	weather: { title: 'Change the weather', description: 'Changes the current weather.', params: { kind: { label: 'Weather', labels: { clear: 'Clear', rain: 'Rain', thunder: 'Thunderstorm' } } } },
	difficulty: {
		title: 'Change the difficulty',
		description: 'Changes the difficulty until the server restarts.',
		params: { level: { label: 'Level', labels: { peaceful: 'Peaceful', easy: 'Easy', normal: 'Normal', hard: 'Hard' } } }
	},
	save: { title: 'Save the world', description: 'Writes everything that has happened in the world to disk.' },
	say: { title: 'Announce in chat', description: 'Writes a message in the chat for everyone, as “[Server]”.', params: { message: { label: 'Message' } } },
	whitelist_toggle: {
		title: 'Turn the allowlist on or off',
		description: 'With the list on, only people on it can join.',
		params: { state: { label: 'State', labels: { on: 'On', off: 'Off' } } }
	},
	start: { title: 'Start', description: 'Starts the server.' },
	stop: { title: 'Stop', description: 'Saves the world and shuts the server down; anyone playing is disconnected.' },
	restart: { title: 'Restart', description: 'Stops it and starts it again; players are out for a moment.' },
	set_ram: { title: 'Change the game memory', description: 'Changes the RAM the game uses. The server must be stopped.', params: { mb: { label: 'Memory (MB)' } } },
	set_port: { title: 'Change the game port', description: 'Changes the port the game listens on. The server must be stopped.', params: { port: { label: 'Port' } } },
	accept_eula: { title: 'Accept the Minecraft EULA', description: 'Confirms you have read and accept Mojang\'s terms of use.' },
	view_distance: { title: 'Lower the view distance', description: 'Fewer chunks per player: the server runs lighter. Applies on restart.', params: { n: { label: 'Chunks' } } },
	reinstall: { title: 'Reinstall the server', description: 'Downloads the server and its Java again (the world is not touched).' },

	// Arreglos propuestos por la comprobación previa (`internal/mc/players/repairs.go`).
	online_mode_on: {
		title: 'Verify Minecraft accounts',
		description: 'Only purchased, verified accounts can join. Applies on restart; anyone without one will no longer be able to join.'
	},
	whitelist_property_off: {
		title: 'Turn off the allowlist',
		description: 'Anyone who knows the address will be able to join.'
	},
	allow_proxies: {
		title: 'Allow connections from the Gate',
		description: 'With the Gate in front, every connection arrives from this machine. Applies on restart.'
	},
	drop_unread_settings: {
		title: 'Remove settings that are no longer read',
		description: 'Cleans up server.properties. Does not change anything in the game.'
	}
};

const REPAIR_IDS = new Set(['online_mode_on', 'whitelist_property_off', 'allow_proxies', 'drop_unread_settings']);

/** Textos que el servidor manda sueltos (cuándo se puede y por qué no), en español, por coincidencia exacta. */
export const PHRASES_EN: Record<string, string> = {
	'En cualquier momento': 'Any time',
	'Con el servidor encendido': 'With the server running',
	'Con el servidor apagado o caído': 'With the server stopped or crashed',
	'Con el servidor encendido o arrancando': 'With the server running or starting',
	'El servidor está apagado: enciéndelo primero.': 'The server is stopped: start it first.',
	'El servidor se cayó: enciéndelo primero.': 'The server crashed: start it first.',
	'Está arrancando; espera a que termine.': 'It is starting; wait for it to finish.',
	'Se está apagando; espera a que termine.': 'It is shutting down; wait for it to finish.',
	'El servidor está encendido: apágalo primero.': 'The server is running: stop it first.',
	'El servidor ya está encendido.': 'The server is already running.',
	'Todavía no se sabe en qué estado está el servidor.': 'The server state is not known yet.'
};

/** Superpone el inglés sobre una acción del servidor. Sin traducción conocida, la deja igual. */
export function localizeAction(a: McActionDef): McActionDef {
	const x = ACTIONS_EN[a.id];
	return {
		...a,
		title: x?.title ?? a.title,
		description: x?.description ?? a.description,
		when: PHRASES_EN[a.when] ?? a.when,
		...(a.why_not ? { why_not: PHRASES_EN[a.why_not] ?? a.why_not } : {}),
		params: (a.params ?? []).map((p) => {
			const t = x?.params?.[p.key];
			return t ? { ...p, label: t.label, ...(t.labels ? { labels: { ...p.labels, ...t.labels } } : {}) } : p;
		})
	};
}

export const localizeActions = (list: McActionDef[]): McActionDef[] => (getLocale() === 'en' ? list.map(localizeAction) : list);

/** Traduce una frase fija de disponibilidad (`when` o `why_not`) en inglés, con el texto de la API como respaldo. */
export function localizePhrase(text: string): string {
	if (!text || getLocale() !== 'en') return text;
	return PHRASES_EN[text] ?? text;
}

/** Traduce un motivo cerrado de expulsión/veto para mostrarlo (nunca para enviarlo a la API). */
export function localizeReason(reason: string): string {
	if (!reason || getLocale() !== 'en') return reason;
	return REASON.labels[reason as keyof typeof REASON.labels] ?? reason;
}

/** Traduce el título o la descripción de una acción (o arreglo de `repairs.go`) por id, con respaldo de la API. */
export function tAction(id: string, field: 'title' | 'description', fallback: string): string {
	if (!fallback || getLocale() !== 'en') return fallback;
	return ACTIONS_EN[id]?.[field] ?? fallback;
}

/**
 * Traduce el título de un arreglo propuesto (`McFix`) cuando corresponde al título estándar de una reparación
 * o de una acción del catálogo, sin pisar títulos con datos propios (p. ej. «Subir la memoria a 6144 MB»).
 */
export function localizeFixTitle(actionId: string, fallback: string): string {
	if (!fallback || getLocale() !== 'en') return fallback;
	if (REPAIR_IDS.has(actionId)) return ACTIONS_EN[actionId]?.title ?? fallback;
	const entry = catalogEntry(actionId);
	if (entry && entry.title === fallback) return ACTIONS_EN[actionId]?.title ?? fallback;
	return fallback;
}
