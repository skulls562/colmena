import { describe, expect, it } from 'vitest';
import { isNoSpaceText, nextBackupEstimate, parseExclude, retentionVictims, settingsDiff, sortBackups, totalSize, validateSettings, verifyState } from '../src/lib/backups';
import { fromApiBackup, fromApiBackupSettings } from '../src/lib/model';
import type { Backup } from '../src/lib/types';

const mk = (id: string, hoursAgo: number, o: Partial<Backup> = {}): Backup =>
	fromApiBackup({ id, name: id, status: 'ready', reason: 'manual', size: 100, created_at: new Date(Date.UTC(2026, 11, 23, 12) - hoursAgo * 3.6e6).toISOString(), ...o });

describe('copias', () => {
	it('ordena de más nueva a más vieja y suma el tamaño', () => {
		const l = [mk('a', 5), mk('b', 1), mk('c', 9)];
		expect(sortBackups(l).map((b) => b.id)).toEqual(['b', 'a', 'c']);
		expect(totalSize(l)).toBe(300);
	});
	it('la retención respeta lo fijado, el motivo y lo no terminado', () => {
		const l = [
			mk('m1', 1), mk('m2', 2), mk('m3', 3, { pinned: true }), mk('m4', 4), mk('m5', 5, { status: 'running' }),
			mk('s1', 1, { reason: 'scheduled' }), mk('s2', 2, { reason: 'scheduled' })
		];
		expect(retentionVictims(l, 2).map((b) => b.id)).toEqual(['m4']);
		expect(retentionVictims(l, 1).map((b) => b.id).sort()).toEqual(['m2', 'm4', 's2']);
		expect(retentionVictims(l, 0)).toEqual([]);
	});
	it('estado de verificación', () => {
		expect(verifyState(mk('a', 1))).toBe('never');
		expect(verifyState(mk('a', 1, { verified: { at: 'x', ok: true, error: '' } } as never))).toBe('ok');
		expect(verifyState(fromApiBackup({ id: 'a', verified: { at: 'x', ok: false, error: 'mal' } }))).toBe('failed');
	});
	it('valida los ajustes como el servidor', () => {
		const ok = { dir: '', keep: 10, exclude: ['mapas/**'], min_free_mb: 1024 };
		expect(validateSettings(ok)).toEqual({});
		expect(validateSettings({ ...ok, keep: -1 })).toEqual({ keep: true });
		expect(validateSettings({ ...ok, min_free_mb: 1.5 })).toEqual({ min_free: true });
		expect(validateSettings({ ...ok, dir: '\\\\servidor\\copias' })).toEqual({ dir: true });
		expect(validateSettings({ ...ok, exclude: ['../fuera'] })).toEqual({ exclude: true });
	});
	it('solo manda lo que cambió', () => {
		const now = fromApiBackupSettings({ dir: '', keep: 10, exclude: null, min_free_mb: 1024 });
		expect(now.exclude).toEqual([]);
		expect(settingsDiff(now, { ...now })).toEqual({});
		expect(settingsDiff(now, { ...now, keep: 5, exclude: ['*.log'] })).toEqual({ keep: 5, exclude: ['*.log'] });
	});
	it('lee la lista de exclusiones y los errores de falta de espacio', () => {
		expect(parseExclude('mapas/**\n\n *.log \nmapas/**')).toEqual(['mapas/**', '*.log']);
		expect(isNoSpaceText('no hay espacio en el disco de copias: hacen falta 900 MB y quedan 410 MB')).toBe(true);
		expect(isNoSpaceText('la suma no coincide')).toBe(false);
		expect(nextBackupEstimate([mk('a', 1, { size: 700 }), mk('b', 2, { size: 600 })])).toBe(700);
		expect(nextBackupEstimate([])).toBe(0);
	});
});
