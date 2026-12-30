import { describe, expect, it } from 'vitest';
import { actionsFor, allTags, allowedActions, filterInstances, sortInstances, summarize, softwareLabel } from '../src/lib/filters';
import type { Instance } from '../src/lib/types';

const mk = (o: Partial<Instance> & { id: string; port?: number }): Instance => {
	const { port = 25565, ...rest } = o;
	return {
		name: o.id, template: 'minecraft-paper', template_name: 'Minecraft Java (Paper)', cover: 'x', art: 'x:' + o.id, state: 'stopped', asleep: false, can_sleep: false, port,
		ports: [{ key: 'game', label: 'Puerto del juego', protocol: 'tcp', port }], tags: [], players: 0, players_max: 10, cpu: 0, ram_mb: 0, ram_max_mb: 2048,
		limits: { ram_mb: 2048, cpu_percent: 0 }, restart: { enabled: false, max_attempts: 3, delay_s: 5 }, autostart: false, variables: {}, secrets_set: [],
		install: { status: 'ready', step: '', error: '' }, last_error: '', exit_code: null, warnings: [], player_names: [], timezone: '', zone: '', dir: '', ...rest
	};
};
const list = [
	mk({ id: 'a', name: 'Supervivencia familiar', state: 'running', tags: ['amigos', 'survival'], players: 4, port: 25565 }),
	mk({ id: 'b', name: 'Creativo', state: 'stopped', tags: ['creativo', 'amigos'], port: 25566 }),
	mk({ id: 'c', name: 'Skyblock', state: 'crashed', tags: ['minijuego'], port: 25567 }),
	mk({ id: 'd', name: 'Módulos', state: 'starting', tags: [], port: 25568 })
];

describe('filterInstances', () => {
	const none = { query: '', tags: [], state: 'all' as const };
	it('sin filtros devuelve todo', () => expect(filterInstances(list, none)).toHaveLength(4));
	it('busca sin importar acentos ni mayúsculas', () => {
		expect(filterInstances(list, { ...none, query: 'MODULOS' }).map((i) => i.id)).toEqual(['d']);
	});
	it('busca por puerto y por etiqueta', () => {
		expect(filterInstances(list, { ...none, query: '25567' }).map((i) => i.id)).toEqual(['c']);
		expect(filterInstances(list, { ...none, query: 'minijuego' }).map((i) => i.id)).toEqual(['c']);
	});
	it('varias palabras deben aparecer todas', () => {
		expect(filterInstances(list, { ...none, query: 'super fam' }).map((i) => i.id)).toEqual(['a']);
		expect(filterInstances(list, { ...none, query: 'super sky' })).toEqual([]);
	});
	it('las etiquetas se combinan con AND', () => {
		expect(filterInstances(list, { ...none, tags: ['amigos'] }).map((i) => i.id)).toEqual(['a', 'b']);
		expect(filterInstances(list, { ...none, tags: ['amigos', 'creativo'] }).map((i) => i.id)).toEqual(['b']);
	});
	it('filtra por estado', () => {
		expect(filterInstances(list, { ...none, state: 'crashed' }).map((i) => i.id)).toEqual(['c']);
	});
});

describe('resumen y orden', () => {
	it('summarize cuenta por estado y suma jugadores solo de las que corren', () => {
		expect(summarize(list)).toEqual({ running: 1, busy: 1, stopped: 1, crashed: 1, total: 4, players: 4 });
	});
	it('allTags da etiquetas únicas ordenadas', () => {
		expect(allTags(list)).toEqual(['amigos', 'creativo', 'minijuego', 'survival']);
	});
	it('primero lo que falló, luego lo activo', () => {
		expect(sortInstances(list).map((i) => i.id)).toEqual(['c', 'a', 'd', 'b']);
	});
	it('no muta la lista original', () => {
		const copy = [...list];
		sortInstances(list);
		expect(list).toEqual(copy);
	});
});

describe('actionsFor', () => {
	it('no deja iniciar mientras se instala o si la instalación falló', () => {
		expect(actionsFor(mk({ id: 'x', install: { status: 'installing', step: '', error: '' } })).start).toBe(false);
		expect(actionsFor(mk({ id: 'x', install: { status: 'failed', step: '', error: 'x' } })).start).toBe(false);
		expect(actionsFor(mk({ id: 'x' })).start).toBe(true);
	});
	it('busca también por el nombre de la plantilla', () => {
		expect(filterInstances(list, { query: 'paper', tags: [], state: 'all' })).toHaveLength(4);
	});
});

describe('allowedActions', () => {
	it('habilita según el estado', () => {
		expect(allowedActions('stopped')).toEqual({ start: true, stop: false, restart: false, kill: false, sleep: true });
		expect(allowedActions('running')).toEqual({ start: false, stop: true, restart: true, kill: true, sleep: true });
		// Dormir pide la instalación terminada, como iniciar.
		expect(actionsFor(mk({ id: 'x', install: { status: 'failed', step: '', error: 'x' } })).sleep).toBe(false);
		expect(allowedActions('crashed').start).toBe(true);
		expect(allowedActions('stopping')).toMatchObject({ start: false, stop: false, kill: true });
	});
});

describe('softwareLabel', () => {
	it('dice el software y la versión, o la plantilla si no hay', () => {
		expect(softwareLabel({ template_name: 'Minecraft Java', variables: { software: 'paper', mc_version: '1.21.4' } })).toBe('Paper 1.21.4');
		expect(softwareLabel({ template_name: 'Minecraft Java', variables: { software: 'neoforge' } })).toBe('NeoForge');
		expect(softwareLabel({ template_name: 'Minecraft Bedrock', variables: {} })).toBe('Minecraft Bedrock');
	});
});
