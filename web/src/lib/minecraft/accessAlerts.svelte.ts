import { api } from '../api';
import { t } from '../i18n';
import { can, instances, toast } from '../stores.svelte';
import { applyAccessEvent, cleanName } from './access';
import type { AccessEvent } from './types';

/**
 * Solicitudes que esperan, por instancia. Alimenta el globo de la barra lateral y el aviso del Resumen.
 * Lo escriben el aviso en vivo del WebSocket de la consola, la propia pantalla de Red y una lectura al abrir la instancia.
 */
export const accessAlerts = $state<{ pending: Record<string, number> }>({ pending: {} });

const QUIET_MS = 6000;
let lastToast = 0;

export function setPending(id: string, n: number) {
	const v = Math.max(0, Math.floor(n));
	if (accessAlerts.pending[id] !== v) accessAlerts.pending = { ...accessAlerts.pending, [id]: v };
}

/** Llegó una solicitud nueva. Con una avalancha, el contador sube pero el aviso emergente no se repite cada vez. */
export function onAccessEvent(id: string, ev: AccessEvent, now: number = Date.now()) {
	accessAlerts.pending = applyAccessEvent(accessAlerts.pending, id, ev);
	if (now - lastToast < QUIET_MS) return;
	lastToast = now;
	toast(t(ev.invited ? 'mc.net.liveInvited' : 'mc.net.live', { name: cleanName(ev.name) }));
}

/** Lee cuántas esperan; un fallo se calla (el globo simplemente no aparece). */
export async function refreshPending(id: string) {
	if (!can.sees(instances.list.find((i) => i.id === id), 'players')) return;
	try {
		setPending(id, (await api.mcAccess(id)).pending);
	} catch {
		/* sin acceso o sin ruta: no hay nada que contar */
	}
}
