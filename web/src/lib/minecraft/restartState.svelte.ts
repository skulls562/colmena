import type { McRestartOp } from './types';

/** Última operación de reinicio con aviso recibida por WebSocket o REST, por id de instancia. */
export const restartState = $state<{ byId: Record<string, McRestartOp | null> }>({ byId: {} });

/** Un reinicio que acabó mal o se canceló sin que la persona lo pidiera: se queda a la vista hasta descartarlo. */
export function isRestartProblem(op: McRestartOp | null | undefined): boolean {
	return !!op && (op.phase === 'failed' || op.phase === 'canceled');
}

export function setRestartOp(id: string, op: McRestartOp | null) {
	// El servidor deja de mandar la operación al acabar: un fallo no se borra solo, solo lo quita la persona o una operación nueva.
	if (!op && isRestartProblem(restartState.byId[id])) return;
	restartState.byId[id] = op;
}

export function dismissRestartOp(id: string) {
	restartState.byId[id] = null;
}

export function isRestartActive(op: McRestartOp | null | undefined): boolean {
	return !!op && ['waiting', 'countdown', 'stopping', 'updating', 'starting'].includes(op.phase);
}

export function isRestartCancelable(op: McRestartOp | null | undefined): boolean {
	return !!op && (op.phase === 'waiting' || op.phase === 'countdown');
}
