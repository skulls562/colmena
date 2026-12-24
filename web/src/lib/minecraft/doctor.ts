/** Lógica pura de las alertas del doctor: orden, resumen, qué arreglos se pueden aplicar y estado del autoencendido. */
import type { McAutoRestart, McFix, McIncident } from './types';
import type { Viewer } from './actions';

/** Los graves primero y, dentro de cada gravedad, el que pasó más recientemente. No cambia la lista original. */
export function sortIncidents(list: readonly McIncident[]): McIncident[] {
	return [...list].sort((a, b) => (a.severity === b.severity ? Date.parse(b.last_at) - Date.parse(a.last_at) || a.id.localeCompare(b.id) : a.severity === 'bad' ? -1 : 1));
}

export function summarize(list: readonly McIncident[]): { bad: number; warn: number; total: number } {
	const bad = list.filter((i) => i.severity === 'bad').length;
	return { bad, warn: list.length - bad, total: list.length };
}

export type FixBlock = { kind: 'viewer' } | { kind: 'admin' } | { kind: 'needs'; keys: string[] } | { kind: 'phase'; why?: string };

/**
 * Por qué un arreglo propuesto no se puede aplicar ahora, o `null` si sí. «Aplicar» nunca ocurre solo: aun sin bloqueo, quien
 * pulsa pasa por la vista previa del servidor y, si es peligrosa, por la confirmación del comando exacto.
 */
export function fixBlock(f: McFix, who: Viewer): FixBlock | null {
	if (!who.operate) return { kind: 'viewer' };
	if (f.admin_only && !who.admin) return { kind: 'admin' };
	if (f.needs?.length) return { kind: 'needs', keys: f.needs };
	if (!f.available) return { kind: 'phase', why: f.why_not };
	return null;
}

export type AutoRestartState = 'off' | 'watching' | 'retrying' | 'gave_up';

/** Apagado por defecto. Encendido, «retrying» es que ya gastó intentos de la ventana y «gave_up» que llegó al tope. */
export function autoRestartState(a: McAutoRestart): AutoRestartState {
	if (!a.enabled) return 'off';
	if (a.gave_up) return 'gave_up';
	return a.attempts > 0 ? 'retrying' : 'watching';
}

/** La ventana del tope en minutos redondeados hacia arriba (1800 s son 30 min). */
export const windowMinutes = (a: McAutoRestart): number => Math.max(1, Math.ceil(a.window_s / 60));
