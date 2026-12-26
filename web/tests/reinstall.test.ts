import { describe, expect, it } from 'vitest';
import { BackupFailed, backupAndWait, reinstallChange, reinstallPatch, versionFor, versionOptions } from '../src/lib/minecraft/reinstall';
import type { Task } from '../src/lib/types';

const list = [
	{ id: '26.1-rc', stable: false },
	{ id: '1.21.11', stable: true },
	{ id: '1.20.1', stable: true }
] as never;
const inst = (software: string, mc_version: string, loader_version?: string) => ({ variables: { software, mc_version, ...(loader_version ? { loader_version } : {}) } });

describe('lista de versiones', () => {
	it('solo estables, la más nueva primero y marcada', () => {
		expect(versionOptions(list, '1.20.1').map((o) => [o.id, o.newest])).toEqual([['1.21.11', true], ['1.20.1', false]]);
	});
	it('no pierde la elegida aunque no esté publicada', () => {
		expect(versionOptions(list, '1.19.2')[0]).toEqual({ id: '1.19.2', newest: false, missing: true });
	});
	it('al cambiar de software se queda la versión si existe, o pasa a la más nueva', () => {
		expect(versionFor(list, '1.20.1')).toBe('1.20.1');
		expect(versionFor(list, 'latest')).toBe('latest');
		expect(versionFor(list, '1.19.2')).toBe('1.21.11');
	});
});

describe('cambio que obliga a reinstalar', () => {
	it('nada que reinstalar si no cambian software ni versión', () => {
		expect(reinstallChange(inst('fabric', '1.20.1'), { name: 'x', variables: { motd: 'y' } })).toBeNull();
	});
	it('de mods a Vanilla avisa de los mods y suelta la versión del cargador', () => {
		const i = inst('fabric', '1.20.1', '0.16.0');
		const c = reinstallChange(i, { variables: { software: 'vanilla' } })!;
		expect([c.loses, c.software, c.version]).toEqual(['mods', true, false]);
		expect(reinstallPatch(i, { variables: { software: 'vanilla' } }, c).variables).toEqual({ software: 'vanilla', mc_version: '1.20.1', loader_version: null });
	});
	it('con «latest» y otro software se queda en la versión instalada', () => {
		const i = inst('paper', 'latest');
		const c = reinstallChange(i, { variables: { software: 'fabric' } }, '1.20.1')!;
		expect([c.from.version, c.to.version, c.loses]).toEqual(['1.20.1', '1.20.1', 'plugins']);
		expect(reinstallPatch(i, { variables: { software: 'fabric' } }, c).variables?.mc_version).toBe('1.20.1');
	});
	it('detecta que se baja de versión', () => {
		expect(reinstallChange(inst('paper', '1.21.11'), { variables: { mc_version: '1.20.1' } })!.downgrade).toBe(true);
	});
});

describe('copia antes de cambiar', () => {
	const task = (status: Task['status']) => ({ id: 't1', status }) as Task;
	const api = (end: Task['status']) => ({ createBackup: async () => task('running'), listTasks: async () => [task(end)] });
	it('espera a que termine', async () => {
		await expect(backupAndWait(api('done'), 'i', 'n', () => {}, async () => {})).resolves.toBeUndefined();
	});
	it('si falla, lanza y no se sigue', async () => {
		await expect(backupAndWait(api('failed'), 'i', 'n', () => {}, async () => {})).rejects.toBeInstanceOf(BackupFailed);
	});
});
