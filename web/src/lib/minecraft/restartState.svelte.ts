import type { McRestartOp } from './types';

/** Última operación de reinicio con aviso recibida por WebSocket o REST, por id de instancia. */
export const restartState = $state<{ byId: Record<string, McRestartOp | null> }>({ byId: {} });

export function setRestartOp(id: string, op: McRestartOp | null) {
	restartState.byId[id] = op;
}

export function isRestartActive(op: McRestartOp | null | undefined): boolean {
	return !!op && ['waiting', 'countdown', 'stopping', 'updating', 'starting'].includes(op.phase);
}

export function isRestartCancelable(op: McRestartOp | null | undefined): boolean {
	return !!op && (op.phase === 'waiting' || op.phase === 'countdown');
}
