import type { Instance, InstanceAction, InstanceState } from './types';

export interface InstanceFilter {
	query: string;
	tags: string[];
	state: InstanceState | 'all';
}

const fold = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();

export function filterInstances(list: Instance[], f: InstanceFilter): Instance[] {
	const q = fold(f.query.trim());
	return list.filter((i) => {
		if (f.state !== 'all' && i.state !== f.state) return false;
		// Todas las etiquetas elegidas deben estar presentes (AND).
		if (f.tags.length && !f.tags.every((t) => i.tags.includes(t))) return false;
		if (!q) return true;
		const hay = fold([i.name, i.template_name, ...i.ports.map((p) => p.port), ...i.tags].join(' '));
		return q.split(/\s+/).every((word) => hay.includes(word));
	});
}

export function allTags(list: Instance[]): string[] {
	return [...new Set(list.flatMap((i) => i.tags))].sort((a, b) => a.localeCompare(b, 'es'));
}

export interface StateSummary {
	running: number;
	busy: number; // starting + stopping
	stopped: number;
	crashed: number;
	total: number;
	players: number;
}

export function summarize(list: Instance[]): StateSummary {
	const s: StateSummary = { running: 0, busy: 0, stopped: 0, crashed: 0, total: list.length, players: 0 };
	for (const i of list) {
		if (i.state === 'running') {
			s.running++;
			s.players += i.players;
		} else if (i.state === 'starting' || i.state === 'stopping') s.busy++;
		else if (i.state === 'crashed') s.crashed++;
		else s.stopped++;
	}
	return s;
}

const ORDER: Record<InstanceState, number> = { crashed: 0, running: 1, starting: 2, stopping: 3, stopped: 4 };

/** Primero lo que necesita atención, luego lo activo; dentro de cada grupo, por nombre. */
export function sortInstances(list: Instance[]): Instance[] {
	return [...list].sort((a, b) => ORDER[a.state] - ORDER[b.state] || a.name.localeCompare(b.name, 'es'));
}

/** Acciones que la interfaz habilita: además del estado, «iniciar» pide la instalación terminada. */
export function actionsFor(i: Pick<Instance, 'state' | 'install'>) {
	const a = allowedActions(i.state);
	const ready = i.install.status === 'ready';
	return { ...a, start: a.start && ready, sleep: a.sleep && ready };
}

export const isActive = (s: InstanceState) => s === 'running' || s === 'starting' || s === 'stopping';

/** Acciones válidas según el estado (lo que la interfaz habilita). */
export function allowedActions(s: InstanceState): Record<InstanceAction, boolean> {
	return {
		start: s === 'stopped' || s === 'crashed',
		stop: s === 'running' || s === 'starting',
		restart: s === 'running',
		sleep: s === 'stopped' || s === 'running' || s === 'starting',
		kill: s === 'running' || s === 'starting' || s === 'stopping'
	};
}

/** «Paper 1.21.4» en Minecraft Java; en lo demás, el nombre de la plantilla. */
export function softwareLabel(i: Pick<Instance, 'template_name' | 'variables'>): string {
	const { software, mc_version } = i.variables;
	if (typeof software !== 'string' || !software) return i.template_name;
	const name = software === 'neoforge' ? 'NeoForge' : software[0].toUpperCase() + software.slice(1);
	return typeof mc_version === 'string' && mc_version ? `${name} ${mc_version}` : name;
}
