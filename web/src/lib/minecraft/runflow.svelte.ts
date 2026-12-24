import { api } from '../api';
import { t } from '../i18n';
import { errorMessage, toast } from '../stores.svelte';
import { isSoon } from './soon';
import type { McActionPreview } from './types';

/**
 * El camino de toda acción del catálogo, venga de donde venga (panel de la consola, ficha de un jugador, arreglo de una alerta):
 * 1) vista previa en el servidor, que valida y dice el comando exacto; 2) si es peligrosa, un diálogo con ese texto;
 * 3) se ejecuta mandando EXACTAMENTE ese comando. Nada se ejecuta sin pasar por aquí ni se aplica solo.
 */
export const confirmState = $state<{ open: boolean; title: string; command: string; warning: string }>({ open: false, title: '', command: '', warning: '' });
let waiting: ((ok: boolean) => void) | null = null;
let doRun: (() => Promise<boolean>) | null = null;

/** Lo llama el diálogo al confirmar: ejecuta lo que se enseñó y devuelve cómo salió. */
export async function confirmPending(): Promise<void> {
	const run = doRun;
	const done = waiting;
	doRun = waiting = null;
	done?.(run ? await run() : false);
}
/** Lo llama el diálogo al cerrarse sin confirmar (Cancelar, Esc, clic fuera). */
export function cancelPending(): void {
	const done = waiting;
	doRun = waiting = null;
	done?.(false);
}
export const hasPending = (): boolean => waiting !== null;

async function send(instanceId: string, action: string, params: Record<string, string>, pv: McActionPreview): Promise<boolean> {
	try {
		const r = await api.mcRunAction(instanceId, { action, params, command: pv.command });
		toast(r.output.length ? t('mc.action.doneOut', { cmd: pv.command, out: r.output[0].slice(0, 120) }) : t('mc.action.done', { cmd: pv.command }));
		return true;
	} catch (e) {
		toast(isSoon(e) ? t('mc.action.soon') : errorMessage(e), 'error');
		return false;
	}
}

/**
 * Pide la vista previa y ejecuta (con confirmación si es peligrosa). Devuelve `true` si se ejecutó.
 * `title` es el nombre de la acción para el diálogo.
 */
export async function runAction(instanceId: string, action: string, params: Record<string, string>, title: string): Promise<boolean> {
	let pv: McActionPreview;
	try {
		pv = await api.mcActionPreview(instanceId, { action, params });
	} catch (e) {
		toast(isSoon(e) ? t('mc.action.soon') : errorMessage(e), 'error');
		return false;
	}
	if (!pv.available) {
		toast(pv.why_not || t('mc.action.notNow'), 'error');
		return false;
	}
	if (!pv.danger) return send(instanceId, action, params, pv);
	cancelPending();
	Object.assign(confirmState, { open: true, title, command: pv.command, warning: pv.warning ?? '' });
	return new Promise<boolean>((resolve) => {
		waiting = resolve;
		doRun = () => send(instanceId, action, params, pv);
	});
}
