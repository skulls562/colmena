import { fileSizeMb } from './format';
import type { Backup, BackupReason, BackupSettings } from './types';

export const sortBackups = (list: readonly Backup[]): Backup[] => [...list].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at));

export type VerifyState = 'never' | 'ok' | 'failed';
export const verifyState = (b: Pick<Backup, 'verified'>): VerifyState => (!b.verified ? 'never' : b.verified.ok ? 'ok' : 'failed');

export const totalSize = (list: readonly Backup[]) => list.reduce((s, b) => s + (b.size || 0), 0);

/** Lo que la retención borraría: de cada motivo, las copias sin fijar y terminadas más allá de las `keep` más nuevas. */
export function retentionVictims(list: readonly Backup[], keep: number): Backup[] {
	if (keep <= 0) return [];
	const out: Backup[] = [];
	for (const reason of ['manual', 'scheduled', 'pre_restore'] as BackupReason[]) {
		const mine = sortBackups(list).filter((b) => b.reason === reason && !b.pinned && b.status === 'ready');
		out.push(...mine.slice(keep));
	}
	return out;
}

export const parseExclude = (text: string): string[] => [...new Set(text.split(/\r?\n/).map((l) => l.trim()).filter(Boolean))];
export const formatExclude = (list: readonly string[]) => list.join('\n');

export type SettingsError = 'keep' | 'min_free' | 'exclude' | 'dir';
export function validateSettings(s: { dir: string; keep: number; exclude: string[]; min_free_mb: number }): Partial<Record<SettingsError, true>> {
	const e: Partial<Record<SettingsError, true>> = {};
	if (!Number.isInteger(s.keep) || s.keep < 0 || s.keep > 1000) e.keep = true;
	if (!Number.isInteger(s.min_free_mb) || s.min_free_mb < 0) e.min_free = true;
	if (s.exclude.length > 100 || s.exclude.some((p) => p.length > 200 || /^[/\\]|\.\.|[A-Za-z]:/.test(p))) e.exclude = true;
	if (/^\\\\|^\/\/|^[a-z]+:\/\//i.test(s.dir.trim())) e.dir = true; // no admite rutas de red
	return e;
}

/** Solo manda lo que cambió: en `PUT`, lo que se omite se queda como está. */
export function settingsDiff(now: BackupSettings, next: BackupSettings): Partial<BackupSettings> {
	const out: Partial<BackupSettings> = {};
	if (next.dir.trim() !== now.dir) out.dir = next.dir.trim();
	if (next.keep !== now.keep) out.keep = next.keep;
	if (next.min_free_mb !== now.min_free_mb) out.min_free_mb = next.min_free_mb;
	if (JSON.stringify(next.exclude) !== JSON.stringify(now.exclude)) out.exclude = next.exclude;
	return out;
}

/** Un fallo por falta de disco: el servidor responde 507 `no_space` o lo dice el texto de la tarea. */
export const isNoSpaceText = (text: string) => /no (hay|queda) espacio/i.test(text);

/** Estimación sencilla del espacio de la próxima copia: lo que pesó la última terminada. */
export function nextBackupEstimate(list: readonly Backup[]): number {
	return sortBackups(list).find((b) => b.status === 'ready' && b.size > 0)?.size ?? 0;
}
export const estimateMb = (list: readonly Backup[]) => fileSizeMb(nextBackupEstimate(list));
