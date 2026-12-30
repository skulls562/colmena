/** Sincronización entre los equipos de una persona: qué se dice y qué se puede pedir (docs/API.md). */
import { ApiError } from './errors';
import type { MessageKey } from './i18n';
import type { CloudServer, SyncStatus } from './types';

export type SyncTone = 'ok' | 'busy' | 'warn' | 'bad' | 'dim';
export interface SyncLine {
	key: MessageKey;
	tone: SyncTone;
}

/** La línea corta de un servidor: una sola cosa, la que más importa ahora. */
export function syncLine(s: SyncStatus): SyncLine {
	if (s.saving_copy) return { key: 'sync.line.copying', tone: 'warn' };
	if (s.phase) return { key: `sync.phase.${s.phase}`, tone: 'busy' };
	if (s.where === 'elsewhere') return { key: s.finishing ? 'sync.line.finishing' : 'sync.line.elsewhere', tone: 'warn' };
	if (s.where === 'stale') return { key: 'sync.line.stale', tone: 'warn' };
	if (s.problem?.code === 'cloud.full') return { key: 'sync.line.full', tone: 'bad' };
	if (s.offline_since) return { key: 'sync.line.offline', tone: 'warn' };
	if (s.problem) return { key: 'sync.line.problem', tone: 'bad' };
	if (s.where === 'unknown') return { key: 'sync.line.unknown', tone: 'dim' };
	if (s.pending) return { key: s.saved_at ? 'sync.line.pending' : 'sync.line.first', tone: 'busy' };
	return { key: s.saved_at ? 'sync.line.saved' : 'sync.line.first', tone: s.saved_at ? 'ok' : 'busy' };
}

/**
 * Lo que solo puede confirmar su dueña: quitarle el turno a un equipo que no da señales, o encender sin poder mirar. Nunca
 * se ofrece mientras el otro da señales; el servidor tampoco lo aceptaría.
 */
export function syncAsk(s: SyncStatus | undefined, online: boolean): 'takeover' | 'offline' | null {
	if (!s?.on || online || s.phase || s.saving_copy) return null;
	if (s.where === 'here') return null;
	if (s.offline_since) return 'offline';
	return s.where === 'stale' ? 'takeover' : null;
}

/** Sin Drive o sin clave no hay servidores que listar: ya lo dice el aviso de la nube, no es un fallo que reintentar. */
export const noCloudYet = (e: unknown) => e instanceof ApiError && (e.code === 'cloud.no_key' || e.code === 'cloud.no_drive');

export const percent = (s: Pick<SyncStatus, 'done' | 'total'>) => (s.total > 0 ? Math.min(100, Math.round((s.done / s.total) * 100)) : null);

/** Un servidor de la nube se puede borrar si nadie lo usa y este equipo ya no lo sincroniza. */
export const canDrop = (s: CloudServer) => !s.instance && s.where !== 'elsewhere' && s.where !== 'here';
