/**
 * Maqueta del sello del plan (`confirm`) y del límite de peticiones a las tiendas (`429 too_many_requests`), con las mismas formas que
 * el servidor (docs/API.md). Dos interruptores en la dirección para ver los casos raros a mano:
 *  - `?drift`: el primer «Aplicar» con sello responde `409 plan_changed` (el plan cambió desde la vista previa) y el sello cambia.
 *  - buscar «429»: la búsqueda siguiente responde `429` con `Retry-After: 12`, y las demás también hasta que pasa la espera.
 */
import type { Ctx } from '../mockExtra';

const epochs = new Map<string, number>();
const drifted = new Set<string>();

const search = (): string => globalThis.location?.search ?? '';
const hash = (text: string): string => {
	let h = 5381;
	for (let i = 0; i < text.length; i++) h = ((h << 5) + h + text.charCodeAt(i)) >>> 0;
	return h.toString(16).padStart(8, '0');
};

/** El sello de un plan: cambia si cambia cualquiera de sus líneas o si «el mundo» cambió (`?drift`). */
export function mockSeal(key: string, lines: string[]): string {
	return `sello${hash(`${key}|${epochs.get(key) ?? 0}|${lines.join('|')}`)}${hash(lines.join(';'))}`;
}

/** Comprueba el sello de quien aplica contra el plan de ahora. Sin sello no comprueba nada. */
export function checkMockSeal(c: Ctx, key: string, confirm: unknown, lines: string[]): Response | null {
	if (typeof confirm !== 'string' || confirm === '') return null;
	if (/[?&]drift\b/.test(search()) && !drifted.has(key)) {
		drifted.add(key);
		epochs.set(key, (epochs.get(key) ?? 0) + 1);
	}
	if (confirm === mockSeal(key, lines)) return null;
	return c.fail(409, 'plan_changed', 'lo que se aplicaría cambió desde que lo viste: vuelve a mirarlo y confirma de nuevo', 'confirm');
}

let limitedUntil = 0;
let tripped = false;
/** `429` con `Retry-After` si la búsqueda trae «429» (una vez) o aún dura la espera; null si puede seguir. */
export function mockSearchLimit(q: string): Response | null {
	const now = Date.now();
	if (!q.includes('429')) tripped = false;
	else if (!tripped && now >= limitedUntil) {
		tripped = true;
		limitedUntil = now + 12_000;
	}
	if (now >= limitedUntil) return null;
	const wait = Math.ceil((limitedUntil - now) / 1000);
	return new Response(JSON.stringify({ error: { code: 'too_many_requests', message: `demasiadas búsquedas a las tiendas; espera ${wait} segundos` } }), {
		status: 429,
		headers: { 'Content-Type': 'application/json', 'Retry-After': String(wait) }
	});
}
