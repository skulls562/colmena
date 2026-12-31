/** Prestar un servidor a otra persona: qué se dice y qué se puede pedir (docs/API.md). */
import type { MessageKey } from './i18n';
import type { LoanItem, LoanStatus } from './types';

export type LoanStop = 'lent' | 'sent' | 'half' | 'review';

/** Por qué no se enciende un servidor; `null` si un préstamo no lo impide. */
export function loanStop(s: LoanStatus | undefined): LoanStop | null {
	if (!s?.blocked) return null;
	if (s.state === 'out') return 'lent';
	if (s.state === 'sent') return 'sent';
	return s.state === 'arriving' || s.state === 'placing' ? 'half' : 'review';
}

/** Qué le pasa a cada archivo si no se marca: lo que importa para decidir. */
export const ifRejected = (i: LoanItem): MessageKey => (i.change === 'new' ? 'loan.rejectNew' : 'loan.rejectKeep');

/** Lo que se manda al decidir: la huella de lo que se vio, no solo el nombre. */
export const approvals = (items: readonly LoanItem[], picked: ReadonlySet<string>) =>
	items.filter((i) => picked.has(i.path)).map(({ path, sha256 }) => ({ path, sha256 }));

/** Solo se puede traer de vuelta o recuperar lo que se soltó; `placing` es una devolución que se cortó. */
export const canRecover = (s: LoanStatus) => s.state === 'out' || s.state === 'sent' || s.state === 'placing';
export const canDownload = (s: LoanStatus) => s.state === 'out' || s.state === 'sent';
