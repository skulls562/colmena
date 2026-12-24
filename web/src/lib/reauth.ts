import { ApiError } from './errors';
import { cleanCode, isSecondFactor } from './totp';
import type { AdminProof } from './types';

/** Campos de la prueba de identidad en los que el servidor puede señalar un error. */
export type ProofField = 'admin_password' | 'admin_code';

/** Lo que se ve en el diálogo tras un fallo: el error junto a su campo, uno general, o la espera de un 429. */
export interface ProofFailure {
	field: ProofField | '';
	message: string;
	/** Segundos de espera (429); 0 si no hay. */
	wait: number;
}

/** Espera usada si un 429 llega sin `Retry-After` (el servidor siempre lo manda, pero no se confía en ello). */
export const DEFAULT_WAIT_S = 30;

/** Errores locales antes de enviar. Los textos los pone quien llama (i18n). */
export function proofProblems(password: string, code: string, needsCode: boolean): Partial<Record<ProofField, 'password' | 'code' | 'codeFormat'>> {
	const out: Partial<Record<ProofField, 'password' | 'code' | 'codeFormat'>> = {};
	if (!password) out.admin_password = 'password';
	if (needsCode) {
		if (!code.trim()) out.admin_code = 'code';
		else if (!isSecondFactor(code)) out.admin_code = 'codeFormat';
	}
	return out;
}

/** Cuerpo de la prueba: el código solo viaja si la cuenta lo usa, y en su forma normalizada. */
export function buildProof(password: string, code: string, needsCode: boolean): AdminProof {
	return needsCode ? { admin_password: password, admin_code: cleanCode(code) } : { admin_password: password };
}

/** Clasifica un error de la acción confirmada. Devuelve null si no es de la prueba (el diálogo lo muestra como general). */
export function classifyFailure(e: unknown): ProofFailure | null {
	if (!(e instanceof ApiError)) return null;
	if (e.status === 429) return { field: '', message: e.message, wait: e.retryAfter > 0 ? e.retryAfter : DEFAULT_WAIT_S };
	if (e.status === 400 && (e.field === 'admin_password' || e.field === 'admin_code')) return { field: e.field, message: e.message, wait: 0 };
	return null;
}

/** «45 s», «3 min», «14 min 59 s»: la espera de un 429 puede ser de minutos. */
export function formatWait(seconds: number): string {
	const s = Math.max(0, Math.ceil(seconds));
	if (s < 60) return `${s} s`;
	const m = Math.floor(s / 60);
	return s % 60 ? `${m} min ${s % 60} s` : `${m} min`;
}
