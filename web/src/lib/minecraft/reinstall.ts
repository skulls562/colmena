import { isActive } from '../tasks';
import type { Instance, PatchInstanceBody, Task } from '../types';
import type { McVersion } from './types';
import { compareMc, isMcVersion } from './version';

const NAMES: Record<string, string> = { vanilla: 'Vanilla', paper: 'Paper', purpur: 'Purpur', folia: 'Folia', fabric: 'Fabric', quilt: 'Quilt', forge: 'Forge', neoforge: 'NeoForge' };
export const softwareName = (id: string) => NAMES[id] ?? id;
const MODS = ['fabric', 'quilt', 'forge', 'neoforge'];
const PLUGINS = ['paper', 'purpur', 'folia'];

export interface VersionOption {
	id: string;
	/** La estable más nueva del software. */
	newest: boolean;
	/** Es la elegida, pero ese software no la publica. */
	missing: boolean;
}

/** Lo que ofrece la lista de versiones: las estables, la más nueva primero, sin perder la que ya está elegida. */
export function versionOptions(versions: readonly McVersion[], current: string): VersionOption[] {
	const out = versions.filter((v) => v.stable).map((v, i) => ({ id: v.id, newest: i === 0, missing: false }));
	if (current && current !== 'latest' && !out.some((o) => o.id === current)) out.unshift({ id: current, newest: false, missing: true });
	return out;
}

/** Al cambiar de software, una versión que el nuevo no publica pasa a su estable más nueva. */
export function versionFor(versions: readonly McVersion[], current: string): string {
	const stable = versions.filter((v) => v.stable);
	return current === 'latest' || !stable.length || stable.some((v) => v.id === current) ? current : stable[0].id;
}

export interface ReinstallChange {
	from: { software: string; version: string };
	to: { software: string; version: string };
	software: boolean;
	version: boolean;
	downgrade: boolean;
	/** El de antes cargaba mods (o plugins) y el nuevo no puede usarlos. */
	loses: 'mods' | 'plugins' | null;
}

const text = (v: unknown, fallback = '') => String(v ?? fallback);

/** `null` si lo que se va a guardar no obliga a reinstalar. `installed` es la versión que hay puesta de verdad. */
export function reinstallChange(inst: Pick<Instance, 'variables'>, patch: PatchInstanceBody, installed = ''): ReinstallChange | null {
	const next = patch.variables ?? {};
	const from = { software: text(inst.variables.software, 'paper'), version: text(inst.variables.mc_version, 'latest') };
	const software = next.software !== undefined && next.software !== from.software;
	const version = next.mc_version !== undefined && next.mc_version !== from.version;
	if (!software && !version) return null;
	if (from.version === 'latest' && installed) from.version = installed;
	const to = { software: text(next.software, from.software), version: text(next.mc_version, from.version) };
	// Con «latest» y otro software, el servidor elegiría la más nueva: se queda en la que ya hay.
	if (to.version === 'latest' && installed) to.version = installed;
	const loses =
		MODS.includes(from.software) && to.software !== from.software && !(from.software === 'fabric' && to.software === 'quilt')
			? 'mods'
			: PLUGINS.includes(from.software) && !PLUGINS.includes(to.software)
				? 'plugins'
				: null;
	return { from, to, software, version, downgrade: isMcVersion(to.version) && isMcVersion(from.version) && compareMc(to.version, from.version) < 0, loses };
}

/** El cambio tal como se manda: fija la versión si era «latest» y suelta la del cargador, que era de la combinación anterior. */
export function reinstallPatch(inst: Pick<Instance, 'variables'>, patch: PatchInstanceBody, change: ReinstallChange): PatchInstanceBody {
	const variables: Record<string, unknown> = { ...patch.variables };
	if (change.software && change.to.version !== 'latest') variables.mc_version = change.to.version;
	if (inst.variables.loader_version && variables.loader_version === undefined) variables.loader_version = null;
	return { ...patch, variables };
}

export interface BackupApi {
	createBackup(id: string, body: { name?: string }): Promise<Task>;
	listTasks(id: string): Promise<Task[]>;
}

/** Hace una copia y espera a que termine; si no acaba bien, lanza y no se cambia nada. */
export async function backupAndWait(
	api: BackupApi,
	id: string,
	name: string,
	onTask: (t: Task) => void,
	pause: () => Promise<void> = () => new Promise((r) => setTimeout(r, 1000))
): Promise<void> {
	let task: Task | undefined = await api.createBackup(id, { name });
	const taskId = task.id;
	while (task && isActive(task)) {
		onTask(task);
		await pause();
		task = (await api.listTasks(id)).find((t) => t.id === taskId);
	}
	if (task?.status !== 'done') throw new BackupFailed(task);
}

export class BackupFailed extends Error {
	constructor(public task: Task | undefined) {
		super('backup failed');
	}
}
